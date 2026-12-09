// Copyright © 2026 Jaime C. Acosta
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"mybackup/internal/storage"
)

func TestAdminAppliesStandaloneStorage(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	members, state := filepath.Join(dir, "members"), filepath.Join(dir, "state")
	album := filepath.Join(members, "Family")
	for _, p := range []string{album, state} {
		if err = os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(album, "original.txt"), []byte("already here"), 0600); err != nil {
		t.Fatal(err)
	}
	port, pin, keyFile := upstreamFixture(t, dir)
	key, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	assets, _ := fs.Sub(webFiles, "web")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := sftpDetails{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	v := &vaultRuntime{memberEndpoint: endpoint, data: dir, vaultDir: filepath.Join(dir, "vaults"), assets: assets}
	if err = v.start("", "owner", "my sample password"); err != nil {
		t.Fatal(err)
	}
	defer v.close()
	done := make(chan error, 1)
	go func() { done <- v.serveMembers(listener) }()
	defer func() { listener.Close(); <-done }()
	endpoint.Fingerprint = v.transfers.Fingerprint()
	dial := func(address, fingerprint, username, password string) *sftp.Client {
		t.Helper()
		transport, err := ssh.Dial("tcp", address, &ssh.ClientConfig{User: username, Timeout: 3 * time.Second, Auth: []ssh.AuthMethod{ssh.Password(password)}, HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if ssh.FingerprintSHA256(key) != fingerprint {
				return fs.ErrPermission
			}
			return nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { transport.Close() })
		client, err := sftp.NewClient(transport)
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	connect := func(username string) *sftp.Client {
		t.Helper()
		return dial(listener.Addr().String(), endpoint.Fingerprint, username, "my sample password")
	}
	put := func(c *sftp.Client, name string) {
		t.Helper()
		f, err := c.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(f, "camera upload"); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	call := func(cookie *http.Cookie, method, url string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, url, bytes.NewReader(data))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		v.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: %d %s", method, url, res.Code, res.Body.String())
		}
		return res
	}
	login := func(name string) *http.Cookie {
		return call(nil, "POST", "/api/login", map[string]string{"username": name, "password": "my sample password"}, 200).Result().Cookies()[0]
	}
	admin := login("owner")
	call(admin, "POST", "/api/users", map[string]string{"username": "maya", "password": "my sample password"}, 201)
	maya := login("maya")
	call(nil, "GET", upstreamPath, nil, 401)
	call(maya, "GET", upstreamPath, nil, 403)
	call(maya, "PUT", upstreamPath, nil, 403)
	previous := connect("maya")
	put(previous, "local-camera.txt")
	call(maya, "GET", "/api/file?path=local-camera.txt", nil, 200)
	member, _ := v.app.users.Lookup("maya")
	in := upstreamInput{upstreamFields: upstreamFields{RemoteConfig: storage.RemoteConfig{Host: "127.0.0.1", Port: port, Username: "storage-os", Fingerprint: "SHA256:" + strings.Repeat("A", 43), MembersRoot: members, StateRoot: state, Libraries: map[string]string{member.ID: album}}, Clients: map[string]clientLogin{member.ID: {"maya-mobile", album}}}, PrivateKey: string(key)}
	call(admin, "PUT", upstreamPath, in, 400)
	if _, err = os.Stat(v.configFile()); !os.IsNotExist(err) {
		t.Fatalf("bad config persisted: %v", err)
	}
	call(admin, "GET", "/api/session", nil, 200)
	if _, err = previous.Stat("local-camera.txt"); err != nil {
		t.Fatal("failed configuration interrupted member SFTP", err)
	}
	in.Fingerprint = pin
	call(admin, "PUT", upstreamPath, in, 200)
	call(admin, "GET", "/api/session", nil, 401)
	if _, err = previous.Stat("local-camera.txt"); err == nil {
		t.Fatal("old member SFTP connection survived activation")
	}
	maya = login("maya")
	check := func() {
		t.Helper()
		var session struct {
			SFTP           sftpDetails
			StandaloneSFTP bool
			DirectSFTP     struct {
				sftpDetails
				clientLogin
			}
		}
		if err = json.Unmarshal(call(maya, "GET", "/api/session", nil, 200).Body.Bytes(), &session); err != nil {
			t.Fatal(err)
		}
		if session.StandaloneSFTP || session.SFTP != endpoint || session.DirectSFTP.Port != port || session.DirectSFTP.Fingerprint != pin || session.DirectSFTP.Folder != album || session.DirectSFTP.Username != "maya-mobile" {
			t.Fatalf("incorrect direct endpoint: %+v", session)
		}
		if got := call(maya, "GET", "/api/file?path=original.txt", nil, 200).Body.String(); got != "already here" {
			t.Fatalf("wrong library: %q", got)
		}
	}
	check()
	client := connect("maya")
	put(client, "member-camera.txt")
	if b, err := os.ReadFile(filepath.Join(album, "member-camera.txt")); err != nil || string(b) != "camera upload" {
		t.Fatal("upstream member upload missing", err)
	}
	if _, err = connect("owner").Stat("member-camera.txt"); err == nil {
		t.Fatal("member file visible to another account")
	}
	// Both services resolve the same relative paths as the vault, including filenames
	// preserved from older libraries. The standalone account sees a different root.
	direct := dial(net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), pin, "maya-mobile", "separate fixture password")
	relativeDir := "Photos/2026-12/Family trip"
	if err = client.MkdirAll("/" + relativeDir); err != nil {
		t.Fatal(err)
	}
	checkOriginal := func(c *sftp.Client, name string) {
		t.Helper()
		f, err := c.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err != nil || string(b) != "camera upload" {
			t.Fatalf("read %q: %q, %v", name, b, err)
		}
	}
	fromMember := path.Join(relativeDir, "Café.jpg")
	put(client, "/"+fromMember)
	checkOriginal(direct, path.Join(album, fromMember))
	fromStandalone := path.Join(relativeDir, "Live clip.mov")
	put(direct, path.Join(album, fromStandalone))
	checkOriginal(client, "/"+fromStandalone)
	admin = login("owner")
	settings := call(admin, "GET", upstreamPath, nil, 200).Body.String()
	if !strings.Contains(settings, `"hasKey":true`) || strings.Contains(settings, "PRIVATE KEY") || strings.Contains(settings, `"privateKey"`) {
		t.Fatal("incorrect secret handling in settings")
	}
	info, err := os.Stat(v.configFile())
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("saved settings must be owner-only", err)
	}
	before, err := os.ReadFile(v.configFile())
	if err != nil {
		t.Fatal(err)
	}
	in.PrivateKey = ""
	in.Libraries[member.ID] = "/does-not-exist"
	call(admin, "PUT", upstreamPath, in, 400)
	after, _ := os.ReadFile(v.configFile())
	if !bytes.Equal(before, after) {
		t.Fatal("failed change replaced working config")
	}
	check()
	in.Libraries[member.ID] = album
	call(admin, "PUT", upstreamPath, in, 200)
	v.mu.Lock()
	v.close()
	if err = v.start("/missing/legacy-config", "", ""); err != nil {
		t.Fatal(err)
	}
	v.mu.Unlock()
	maya = login("maya")
	check()
	active := connect("maya")
	call(login("owner"), "PATCH", "/api/users/maya", map[string]bool{"disabled": true}, 204)
	if _, err = active.Stat("member-camera.txt"); err == nil {
		t.Fatal("disabled user kept a member SFTP session")
	}
}
