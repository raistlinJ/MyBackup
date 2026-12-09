// Copyright © 2026 Jaime C. Acosta
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"mybackup/internal/accounts"
	"mybackup/internal/shares"
	"mybackup/internal/storage"
	"mybackup/internal/transfer"
)

// Exercise a real SSH transport and the system OpenSSH SFTP subsystem where installed.
func upstreamFixture(t *testing.T, dir string) (int, string, string) {
	t.Helper()
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := ssh.MarshalPrivateKey(key, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(dir, "storage-key")
	if err = os.WriteFile(keyFile, pem.EncodeToMemory(priv), 0600); err != nil {
		t.Fatal(err)
	}
	clientKey, _ := ssh.NewSignerFromKey(key)
	config := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == "storage-os" && bytes.Equal(k.Marshal(), clientKey.PublicKey().Marshal()) {
				return nil, nil
			}
			return nil, fs.ErrPermission
		},
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if (c.User() == "storage-os" && string(p) == "host fixture password") || (c.User() == "maya-mobile" && string(p) == "separate fixture password") {
				return nil, nil
			}
			return nil, fs.ErrPermission
		},
	}
	config.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var subsystem string
	for _, file := range []string{"/usr/libexec/sftp-server", "/usr/lib/openssh/sftp-server", "/usr/libexec/openssh/sftp-server"} {
		if _, err := os.Stat(file); err == nil {
			subsystem = file
			break
		}
	}
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer raw.Close()
				conn, channels, requests, err := ssh.NewServerConn(raw, config)
				if err != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(requests)
				for request := range channels {
					if request.ChannelType() != "session" {
						request.Reject(ssh.UnknownChannelType, "session required")
						continue
					}
					ch, reqs, err := request.Accept()
					if err != nil {
						return
					}
					go func() {
						defer ch.Close()
						for req := range reqs {
							var sub struct{ Name string }
							if req.Type != "subsystem" || ssh.Unmarshal(req.Payload, &sub) != nil || sub.Name != "sftp" {
								req.Reply(false, nil)
								continue
							}
							req.Reply(true, nil)
							if subsystem != "" {
								cmd := exec.Command(subsystem, "-u", "077")
								cmd.Stdin = ch
								cmd.Stdout = ch
								_ = cmd.Run()
							} else {
								server, err := sftp.NewServer(ch)
								if err == nil {
									_ = server.Serve()
									server.Close()
								}
							}
							return
						}
					}()
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, ssh.FingerprintSHA256(signer.PublicKey()), keyFile
}

func TestDirectSFTPStorage(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "service")
	members := filepath.Join(dir, "member-libraries")
	private := filepath.Join(dir, "private")
	album := filepath.Join(members, "Family Album")
	for _, p := range []string{state, album, private} {
		if err = os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	var jpg bytes.Buffer
	if err = jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(album, "photo.jpg"), jpg.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	port, pin, key := upstreamFixture(t, dir)
	cfg := map[string]any{"host": "127.0.0.1", "port": port, "username": "storage-os", "fingerprint": pin, "privateKeyFile": key, "membersRoot": members, "stateRoot": private, "vaultAdmin": "owner"}
	data, _ := json.Marshal(cfg)
	configFile := filepath.Join(dir, "remote.json")
	os.WriteFile(configFile, data, 0600)
	cache := filepath.Join(state, "sftp-cache")
	bad := filepath.Join(dir, "bad-pin.json")
	badData := bytes.Replace(data, []byte(pin), []byte("SHA256:"+strings.Repeat("A", 43)), 1)
	if err = os.WriteFile(bad, badData, 0600); err != nil {
		t.Fatal(err)
	}
	if untrusted, err := storage.OpenRemoteStore(bad, cache); err == nil {
		untrusted.Close()
		t.Fatal("accepted incorrect SSH host key")
	}
	remote, err := storage.OpenRemoteStore(configFile, cache)
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	users, err := accounts.OpenWithRemote(state, "", "owner", "native fixture password", remote)
	if err != nil {
		t.Fatal(err)
	}
	defer users.Close()
	gateway, err := directAdminGateway(remote, users)
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.close()
	ss, err := shares.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	app := &webApp{users: users, external: gateway, shares: ss, sessions: map[string]browserSession{}, loginLimits: map[string]loginLimit{}}
	assets, _ := fs.Sub(webFiles, "web")
	mux := app.handler(assets)
	defer app.stopDuplicateMoves()
	call := func(cookie *http.Cookie, method, url, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, url, res.Code, want, res.Body.String())
		}
		return res
	}
	login := func(name string) *http.Cookie {
		t.Helper()
		return call(nil, "POST", "/api/login", fmt.Sprintf(`{"username":%q,"password":"member fixture password"}`, name), 200).Result().Cookies()[0]
	}
	// The same OS account in member mode cannot provision app users.
	ordinary := call(nil, "POST", "/api/sftp/login", `{"username":"storage-os","password":"host fixture password"}`, 200).Result().Cookies()[0]
	call(ordinary, "GET", "/api/users", "", 403)
	native := call(nil, "POST", "/api/login", `{"username":"owner","password":"native fixture password"}`, 200).Result().Cookies()[0]
	call(native, "GET", "/api/users", "", 403)
	// The native app writes a proof over its pinned upstream SFTP connection.
	owner, _ := users.Lookup("owner")
	secret := strings.Repeat("a", 64)
	digest := sha256.Sum256([]byte(secret))
	proof := strings.Repeat("b", 32)
	if err = os.WriteFile(filepath.Join(private, owner.ID, ".mybackup-login", proof), []byte(hex.EncodeToString(digest[:])), 0600); err != nil {
		t.Fatal(err)
	}
	admin := call(nil, "POST", "/api/sftp/login", fmt.Sprintf(`{"username":"storage-os","proofID":%q,"secret":%q,"admin":true}`, proof, secret), 200).Result().Cookies()[0]
	for _, name := range []string{"alice", "bob"} {
		folder := ""
		if name == "alice" {
			folder = "Family Album"
		}
		call(admin, "POST", "/api/users", fmt.Sprintf(`{"username":%q,"password":"member fixture password","storageFolder":%q}`, name, folder), 201)
	}
	call(admin, "POST", "/api/users", `{"username":"cory","password":"member fixture password","storageFolder":"Family Album"}`, 400)
	call(admin, "POST", "/api/users", `{"username":"other","password":"member fixture password","admin":true}`, 400)
	alice, bob := login("alice"), login("bob")
	call(alice, "GET", "/api/users", "", 403)
	call(bob, "GET", "/api/file?path=photo.jpg", "", 404)
	call(alice, "GET", "/api/file?path=../private", "", 400)
	if err = os.Symlink(private, filepath.Join(album, "alias")); err != nil {
		t.Fatal(err)
	}
	call(alice, "GET", "/api/file?path=alias/private", "", 403)
	if got := call(alice, "GET", "/api/file?path=photo.jpg", "", 200).Body.Bytes(); !bytes.Equal(got, jpg.Bytes()) {
		t.Fatal("remote original differs")
	}
	call(alice, "PUT", "/api/file?path=copy.jpg", jpg.String(), 204)
	call(alice, "PUT", "/api/file?path=copy.jpg", "collision", 409)
	call(alice, "GET", "/api/media/timeline", "", 200)
	matchQuery := fmt.Sprintf(`{"originals":[{"sha256":"%x","size":%d}]}`, sha256.Sum256(jpg.Bytes()), jpg.Len())
	if got := call(alice, "POST", "/api/media/matches", matchQuery, 200).Body.String(); !strings.Contains(got, "copy.jpg") || !strings.Contains(got, "photo.jpg") {
		t.Fatalf("SFTP Files matches: %s", got)
	}
	if got := call(bob, "POST", "/api/media/matches", matchQuery, 200).Body.String(); strings.TrimSpace(got) != "{}" {
		t.Fatalf("unexpected cross-account match: %s", got)
	}
	if got := call(alice, "GET", "/api/thumb?path=photo.jpg", "", 200); got.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal("missing thumbnail")
	}
	if got := call(alice, "GET", "/api/duplicates?scope=all", "", 200).Body.String(); !strings.Contains(got, "copy.jpg") || !strings.Contains(got, "photo.jpg") {
		t.Fatalf("duplicate scan: %s", got)
	}
	db, err := sql.Open("sqlite", filepath.Join(cache, "catalog.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, table := range []string{"inventory", "thumbnails", "hashes"} {
		var count int
		if err = db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count == 0 {
			t.Fatalf("empty local %s: %v", table, err)
		}
	}
	var moved struct{ Moved []struct{ ID string } }
	res := call(alice, "POST", "/api/files/trash", `{"path":"","paths":["copy.jpg"]}`, 200)
	if err = json.Unmarshal(res.Body.Bytes(), &moved); err != nil || len(moved.Moved) != 1 {
		t.Fatalf("trash: %s", res.Body.String())
	}
	call(alice, "PUT", "/api/file?path=copy.jpg", "occupant", 204)
	call(alice, "POST", "/api/trash/restore", fmt.Sprintf(`{"id":%q}`, moved.Moved[0].ID), 409)
	if err = os.Remove(filepath.Join(album, "copy.jpg")); err != nil {
		t.Fatal(err)
	}
	call(alice, "POST", "/api/trash/restore", fmt.Sprintf(`{"id":%q}`, moved.Moved[0].ID), 204)
	if err = os.WriteFile(filepath.Join(album, "external.jpg"), jpg.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	call(alice, "GET", "/api/media/timeline?refresh=1", "", 200)
	if err = os.Remove(filepath.Join(album, "external.jpg")); err != nil {
		t.Fatal(err)
	}
	call(alice, "GET", "/api/media/timeline?refresh=1", "", 200)
	var stale int
	if err = db.QueryRow("SELECT count(*) FROM inventory WHERE path='external.jpg'").Scan(&stale); err != nil || stale != 0 {
		t.Fatalf("removed file in index: %d %v", stale, err)
	}
	var link struct{ URL, ID string }
	res = call(alice, "POST", "/api/shares", `{"path":"photo.jpg","mode":"read","expiresInHours":2}`, 201)
	json.Unmarshal(res.Body.Bytes(), &link)
	call(alice, "POST", "/api/logout", "", 204)
	guest := call(nil, "POST", "/api/public/shares/claim", fmt.Sprintf(`{"token":%q}`, strings.TrimPrefix(link.URL, "/share#")), 200).Result().Cookies()[0]
	if got := call(guest, "GET", "/api/public/shares/"+link.ID+"/file", "", 200).Body.Bytes(); !bytes.Equal(got, jpg.Bytes()) {
		t.Fatal("guest download differs")
	}
	// Use a virtual member's credentials at the application's SFTP listener.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, err := transfer.New(state, func(name, password string) bool { _, ok := users.Authenticate(name, password); return ok }, users.AllowsKey, func(name string) (*storage.Workspace, error) { return users.Workspace(name, "") })
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	defer listener.Close()
	defer server.Close()
	sshClient, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{User: "alice", Auth: []ssh.AuthMethod{ssh.Password("member fixture password")}, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if ssh.FingerprintSHA256(k) != server.Fingerprint() {
			return fs.ErrPermission
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer sshClient.Close()
	client, err := sftp.NewClient(sshClient)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	f, err := client.Create("/camera.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(f, "camera original"); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(album, "camera.txt")); err != nil || string(got) != "camera original" {
		t.Fatalf("SFTP to SFTP write: %q %v", got, err)
	}
	if entries, err := client.ReadDir("/"); err != nil || len(entries) != 3 {
		t.Fatalf("member SFTP listing: %v, %v", entries, err)
	}
	alice = login("alice")
	thumb := call(alice, "GET", "/api/thumb?path=photo.jpg", "", 200).Body.Bytes()
	// Reopen the persistent catalog and mapped account on a new storage connection.
	other, err := storage.OpenRemoteStore(configFile, cache)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	reopened, err := accounts.OpenWithRemote(state, "", "owner", "", other)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	member, ok := reopened.Lookup("alice")
	if !ok || member.StorageFolder != "Family Album" {
		t.Fatal("member folder assignment was lost")
	}
	w, err := reopened.Workspace(member.Username, member.ID)
	if err != nil {
		t.Fatal(err)
	}
	catalog, id := w.Root.Catalog()
	rows, err := catalog.Entries(context.Background(), id)
	if err != nil || rows["photo.jpg"].Date == "" {
		t.Fatalf("persisted media index: %v", err)
	}
	info, err := w.Root.Lstat("files/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if stored := catalog.Thumbnail(context.Background(), id, "photo.jpg", 480, info); !bytes.Equal(stored, thumb) {
		t.Fatal("thumbnail did not survive reopening the catalog")
	}

}
