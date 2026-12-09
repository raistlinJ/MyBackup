// Copyright © 2026 Jaime C. Acosta
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mybackup/internal/accounts"
	"mybackup/internal/shares"
)

func TestExternalSFTPWorkspaceAndRoles(t *testing.T) {
	state := t.TempDir()
	cfg := externalSFTP{Host: "sftp.example", Port: 22, Fingerprint: "SHA256:" + strings.Repeat("A", 43), AccountsURL: "https://sftp.example:9090"}
	for _, name := range []string{"admin", "member"} {
		w := filepath.Join(state, name)
		for _, dir := range []string{"files", "trash", ".mybackup-login"} {
			if err := os.MkdirAll(filepath.Join(w, dir), 0700); err != nil {
				t.Fatal(err)
			}
		}
		cfg.Users = append(cfg.Users, &sftpBinding{Username: name, ID: "id-" + name, Workspace: w, RemoteWorkspace: "/backup", AllowAdmin: name == "admin"})
	}
	data, err := json.Marshal(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(state, "gateway.json")
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	external, err := openExternalSFTP(file)
	if err != nil {
		t.Fatal(err)
	}
	defer external.close()
	users, err := accounts.Open(state, filepath.Join(state, "native"), "admin", "my native fixture password")
	if err != nil {
		t.Fatal(err)
	}
	defer users.Close()
	shareStore, err := shares.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	app := &webApp{external: external, users: users, shares: shareStore, sessions: make(map[string]browserSession), loginLimits: make(map[string]loginLimit)}
	assets, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	handler := app.handler(assets)
	defer app.stopDuplicateMoves()
	call := func(method, path, body string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: %d, expected %d: %s", method, path, res.Code, status, res.Body.String())
		}
		return res
	}
	const id = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	secret := strings.Repeat("b", 64)
	sum := sha256.Sum256([]byte(secret))
	proof := func(name string) string {
		t.Helper()
		file := filepath.Join(state, name, ".mybackup-login", id)
		if err := os.WriteFile(file, []byte(hex.EncodeToString(sum[:])), 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	login := func(name string, admin bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"username":%q,"proofID":%q,"secret":%q,"admin":%t}`, name, id, secret, admin)
		return call("POST", "/api/sftp/login", body, nil, want)
	}
	stale := proof("admin")
	past := time.Now().Add(-5 * time.Minute)
	if err := os.Chtimes(stale, past, past); err != nil {
		t.Fatal(err)
	}
	login("admin", true, 401)
	proof("admin")
	login("member", false, 401)
	res := login("admin", true, 200)
	session := res.Result().Cookies()[0]
	login("admin", true, 401)
	signed := call("GET", "/api/session", "", session, 200).Body.String()
	if !strings.Contains(signed, cfg.AccountsURL) || !strings.Contains(signed, `"admin":false`) || !strings.Contains(signed, `"filesRoot":"/backup/files"`) {
		t.Fatalf("unexpected host-admin session %s", signed)
	}
	call("GET", "/api/users", "", session, 403)
	call("PATCH", "/api/account", "{}", session, 403)
	proof("member")
	login("member", true, 403)
	proof("member")
	member := login("member", false, 200).Result().Cookies()[0]
	if strings.Contains(call("GET", "/api/session", "", member, 200).Body.String(), "systemAccountsURL") {
		t.Fatal("member received host settings")
	}
	call("PUT", "/api/file?path=photo.jpg", "external contents", session, 204)
	call("GET", "/api/file?path=photo.jpg", "", member, 404)
	call("GET", "/api/file?path=photo.jpg", "", session, 200)
	original, err := os.ReadFile(filepath.Join(state, "admin/files/photo.jpg"))
	if err != nil || string(original) != "external contents" {
		t.Fatalf("external file: %q, %v", original, err)
	}
	native := call("POST", "/api/login", `{"username":"admin","password":"my native fixture password"}`, nil, 200).Result().Cookies()[0]
	call("GET", "/api/file?path=photo.jpg", "", native, 404)
	link := call("POST", "/api/shares", `{"path":"photo.jpg","mode":"read","expiresInHours":1}`, session, 201)
	var created struct{ URL, ID string }
	if err := json.Unmarshal(link.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/logout", "", session, 204)
	claim := call("POST", "/api/public/shares/claim", fmt.Sprintf(`{"token":%q}`, strings.TrimPrefix(created.URL, "/share#")), nil, 200)
	got := call("GET", "/api/public/shares/"+created.ID+"/file", "", claim.Result().Cookies()[0], 200)
	if got.Body.String() != string(original) {
		t.Fatal("guest received wrong file")
	}
	proof("admin")
	if strings.Contains(login("admin", false, 200).Body.String(), "systemAccountsURL") {
		t.Fatal("did not honor sign-in without admin mode")
	}
}
