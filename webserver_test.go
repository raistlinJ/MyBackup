// Copyright © 2026 Jaime C. Acosta

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"mybackup/internal/accounts"
)

func TestVaultUploadRequiresActiveSession(t *testing.T) {
	state := t.TempDir()
	users, err := accounts.Open(state, filepath.Join(state, "vaults"), "admin", "temporary owner password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(users.Close)
	admin, _ := users.Lookup("admin")
	member, err := users.Create(admin, "member", "temporary member password", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	vault, err := users.Workspace(member.Username, member.ID)
	if err != nil {
		t.Fatal(err)
	}
	assets, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	app := webApp{users: users, sessions: make(map[string]browserSession)}
	handler := app.handler(assets)
	t.Cleanup(app.stopDuplicateMoves)
	session := httptest.NewRecorder()
	app.newSession(session, httptest.NewRequest("POST", "/api/login", nil), member)
	cookie := session.Result().Cookies()[0]
	request := func(method, path string, body io.Reader, authenticated bool, status int) {
		t.Helper()
		r := httptest.NewRequest(method, path, body)
		if authenticated {
			r.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, r)
		if response.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, status, response.Body)
		}
	}
	request("PUT", "/api/folder?path=Docs/Nested", nil, false, http.StatusUnauthorized)
	request("PUT", "/api/folder?path=Docs/Nested", nil, true, http.StatusNoContent)
	const file = "/api/file?path=Docs/Nested/example.txt"
	request("PUT", file, strings.NewReader("first upload"), true, http.StatusNoContent)
	request("GET", file, nil, true, http.StatusOK)
	request("PUT", file, strings.NewReader("second upload"), true, http.StatusConflict)
	const media = "/api/media?name=photo.png"
	request("PUT", media, strings.NewReader("photo"), false, http.StatusUnauthorized)
	request("PUT", media, strings.NewReader("photo"), true, http.StatusCreated)
	request("GET", "/api/media", nil, true, http.StatusOK)
	request("PUT", "/api/file?path=Docs/Nested/revoked.txt", &firstUploadRead{
		Reader: strings.NewReader("in progress"),
		first: func() {
			request("POST", "/api/logout", nil, true, http.StatusNoContent)
		},
	}, true, http.StatusUnauthorized)
	if _, err := vault.Root.Stat("files/Docs/Nested/revoked.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("upload published after sign-out: %v", err)
	}
	if data, err := vault.Root.ReadFile("files/Docs/Nested/example.txt"); err != nil || string(data) != "first upload" {
		t.Fatalf("original upload got %q, %v", data, err)
	}
	info, err := vault.Root.Lstat("files/Docs/Nested/example.txt")
	if err != nil {
		t.Fatal(err)
	}
	sum := vault.UploadHash(context.Background(), "Docs/Nested/example.txt", info)
	if want := fmt.Sprintf("%x", sha256.Sum256([]byte("first upload"))); sum != want {
		t.Fatalf("saved upload checksum %q, want %q", sum, want)
	}

}

type firstUploadRead struct {
	io.Reader
	first func()
}

func (r *firstUploadRead) Read(buffer []byte) (int, error) {
	if r.first != nil {
		r.first()
		r.first = nil
	}
	return r.Reader.Read(buffer)
}

func TestLoginClientIP(t *testing.T) {
	for _, test := range []struct {
		name, remote, expected string
		trusted                bool
		header                 []string
	}{
		{"direct ignores proxy header", "192.0.2.18:2345", "192.0.2.18", false, []string{"198.51.100.9"}},
		{"single trusted IP", "192.0.2.18:2345", "198.51.100.9", true, []string{"198.51.100.9"}},
		{"mapped IPv4", "192.0.2.18:2345", "198.51.100.9", true, []string{"::ffff:198.51.100.9"}},
		{"IPv6 normalization", "192.0.2.18:2345", "2001:db8::9", true, []string{"2001:0DB8:0000:0:0:0000:0:0009"}},
		{"multiple headers", "192.0.2.18:2345", "192.0.2.18", true, []string{"198.51.100.9", "198.51.100.10"}},
		{"comma-separated header", "192.0.2.18:2345", "192.0.2.18", true, []string{"198.51.100.9, 198.51.100.10"}},
		{"scope in header", "[::ffff:192.0.2.18]:2345", "192.0.2.18", true, []string{"fe80::1%eth0"}},
		{"missing header", "[2001:0db8::9]:2345", "2001:db8::9", true, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := webApp{trustProxyHeaders: test.trusted}
			request := httptest.NewRequest(http.MethodPost, "/api/login", nil)
			request.RemoteAddr = test.remote
			for _, value := range test.header {
				request.Header.Add("X-Real-IP", value)
			}
			if got := app.loginClient(request); got != test.expected {
				t.Fatalf("loginClient returned %q, want %q", got, test.expected)
			}
		})
	}
}

func TestProxyAuthenticationSharesLoginThrottle(t *testing.T) {
	app := webApp{trustProxyHeaders: true, loginLimits: make(map[string]loginLimit)}
	request := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	request.Header.Set("X-Real-IP", "198.51.100.9")
	for range loginBurst {
		if !app.takeLoginAttempt(request) {
			t.Fatal("login attempt denied before the burst limit")
		}
	}
	for _, test := range []struct {
		method, path, body string
		handler            http.HandlerFunc
	}{
		{http.MethodPost, "/api/login", `{"username":"admin","password":"incorrect password"}`, app.login},
		{http.MethodPatch, "/api/account", `{"currentPassword":"incorrect password","sshKeys":[]}`, app.updateAccount},
	} {
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		request.Header.Set("X-Real-IP", "::ffff:198.51.100.9")
		request = request.WithContext(context.WithValue(request.Context(), requestUser{}, accounts.User{}))
		response := httptest.NewRecorder()
		test.handler.ServeHTTP(response, request)
		if got := response.Code; got != http.StatusTooManyRequests {
			t.Fatalf("%s returned %d, want %d", test.path, got, http.StatusTooManyRequests)
		}
	}
	request.Header.Set("X-Real-IP", "198.51.100.10")
	if !app.takeLoginAttempt(request) {
		t.Fatal("distinct proxied clients shared a rate limit")
	}
}
