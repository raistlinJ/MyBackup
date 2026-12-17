// Copyright © 2026 Jaime C. Acosta

package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mybackup/internal/accounts"
	"mybackup/internal/shares"
)

func TestPublicShareVideoHandoff(t *testing.T) {
	state := t.TempDir()
	users, err := accounts.Open(state, filepath.Join(state, "vaults"), "admin", "temporary test password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(users.Close)
	owner, _ := users.Lookup("admin")
	vault, err := users.Workspace(owner.Username, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Root.Mkdir("files/Shared", 0700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		"files/Shared/Clip.mov":  "original video",
		"files/Shared/Notes.txt": "not a video",
		"files/Private.mov":      "private video",
	} {
		if err := vault.Root.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := shares.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	assets, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	app := &webApp{users: users, shares: store}
	handler := app.handler(assets)
	t.Cleanup(app.stopDuplicateMoves)
	options := shares.LinkOptions{Lifetime: time.Hour, MaxUses: 1}
	folder, err := store.CreateFolder(owner.ID, "Shared folder", []shares.Reference{
		{Path: "Shared", Kind: "folder"},
		{Path: "Shared/Clip.mov", Kind: "file"},
	})
	if err != nil {
		t.Fatal(err)
	}
	collection, collectionToken, err := store.CreateFolderLink(owner.Username, owner.ID, folder.ID, "read", options)
	if err != nil {
		t.Fatal(err)
	}
	fileShare, fileToken, err := store.Create(owner.Username, owner.ID, "Shared/Clip.mov", "file", "read", options)
	if err != nil {
		t.Fatal(err)
	}
	folderShare, folderToken, err := store.Create(owner.Username, owner.ID, "Shared", "folder", "read", options)
	if err != nil {
		t.Fatal(err)
	}
	never := 0
	openShare, openToken, err := store.Create(owner.Username, owner.ID, "Shared", "folder", "read",
		shares.LinkOptions{SessionHours: &never, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, id, link, path string
	}{
		{"single file", fileShare.ID, fileToken, ""},
		{"directory", folderShare.ID, folderToken, "Clip.mov"},
		{"collection folder", collection.ID, collectionToken, "Shared/Clip.mov"},
		{"no session deadline", openShare.ID, openToken, "Clip.mov"},
	} {
		t.Run(test.name, func(t *testing.T) {
			send := func(method, path, body, bearer string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				if cookie != nil {
					r.AddCookie(cookie)
				}
				if bearer != "" {
					r.Header.Set("Authorization", "Bearer "+bearer)
				}
				rr := httptest.NewRecorder()
				handler.ServeHTTP(rr, r)
				if rr.Code != want {
					t.Fatalf("%s %s returned %d, want %d: %s", method, path, rr.Code, want, rr.Body)
				}
				return rr
			}
			claimBody, _ := json.Marshal(map[string]string{"token": test.link})
			claim := send("POST", "/api/public/shares/claim", string(claimBody), "", nil, 200)
			cookie := claim.Result().Cookies()[0]
			if test.id == openShare.ID {
				if !cookie.Expires.After(time.Now().Add(24 * time.Hour)) {
					t.Fatal("no-expiration session did not receive a persistent cookie")
				}
				res := send("GET", "/api/public/shares/"+test.id, "", "", cookie, 200)
				var listing struct{ SessionNeverExpires bool }
				if err := json.Unmarshal(res.Body.Bytes(), &listing); err != nil || !listing.SessionNeverExpires {
					t.Fatalf("public listing did not report the unbounded session: %s, %v", res.Body, err)
				}
			}
			handoff := "/api/public/shares/" + test.id + "/video-handoff"
			videoBody, _ := json.Marshal(map[string]string{"path": test.path})
			send("POST", handoff, string(videoBody), "", nil, 404)
			send("POST", handoff, `{"path":"../Private.mov"}`, "", cookie, 400)
			if test.name == "directory" {
				send("POST", handoff, `{"path":"Notes.txt"}`, "", cookie, 415)
			}
			prepared := send("POST", handoff, string(videoBody), "", cookie, 200)
			var grant struct {
				Token     string
				ExpiresAt time.Time
			}
			if err := json.Unmarshal(prepared.Body.Bytes(), &grant); err != nil || len(grant.Token) != 64 || grant.Token == cookie.Value {
				t.Fatalf("invalid scoped handoff: %v", err)
			}
			send("GET", handoff, "", "", cookie, 404)
			send("GET", handoff, "", cookie.Value, nil, 404)
			send("GET", "/api/public/shares/"+test.id, "", grant.Token, nil, 404)
			send("GET", "/api/public/shares/11111111111111111111111111111111/video-handoff", "", grant.Token, nil, 404)
			download := send("GET", handoff+"?path=Private.mov&view=preview", "", grant.Token, nil, 200)
			if download.Body.String() != "original video" ||
				download.Header().Get("Content-Disposition") != "attachment; filename=Clip.mov" {
				t.Fatal("handoff failed to serve the scoped original")
			}
			if _, valid := app.shareVideoGrants.lookup(test.id, grant.Token, grant.ExpiresAt); valid {
				t.Fatal("expired handoff still valid")
			}
			if session, err := store.Session(test.id, cookie.Value); err != nil || session.Uses != 1 {
				t.Fatalf("handoff changed the number of link uses: %v, %v", session.Uses, err)
			}
			probe := httptest.NewRequest("HEAD", handoff, nil)
			probe.Header.Set("Authorization", "Bearer "+grant.Token)
			probe.Header.Set(videoResumeHeader, "1")
			probed := httptest.NewRecorder()
			handler.ServeHTTP(probed, probe)
			resume := probed.Header().Get(videoResumeHeader)
			etag := probed.Header().Get("ETag")
			if probed.Code != 200 || probed.Header().Get("Content-Length") != "14" || resume == "" || etag == "" {
				t.Fatalf("missing resumable video metadata: %d %v", probed.Code, probed.Header())
			}
			app.shareVideoGrants.mu.Lock()
			delete(app.shareVideoGrants.grants, grant.Token)
			app.shareVideoGrants.mu.Unlock()
			send("GET", handoff, "", grant.Token, nil, 404)
			send("GET", "/api/public/shares/"+test.id, "", resume, nil, 404)
			send("GET", "/api/public/shares/11111111111111111111111111111111/video-handoff", "", resume, nil, 404)
			opened, err := shares.Open(state)
			if err != nil {
				t.Fatal(err)
			}
			path, secret, err := opened.OpenVideoResume(test.id, resume)
			if err != nil || path != test.path || secret != cookie.Value {
				t.Fatalf("resume credential could not be read after opening the store: %v", err)
			}
			part := httptest.NewRequest("GET", handoff, nil)
			part.Header.Set("Authorization", "Bearer "+resume)
			part.Header.Set("Range", "bytes=9-13")
			part.Header.Set("If-Match", etag)
			received := httptest.NewRecorder()
			handler.ServeHTTP(received, part)
			if received.Code != 206 || received.Header().Get("Content-Range") != "bytes 9-13/14" || received.Body.String() != "video" {
				t.Fatalf("resume returned %d %v %q", received.Code, received.Header(), received.Body.String())
			}
			part.Header.Set("If-Match", "\"old-version\"")
			stale := httptest.NewRecorder()
			handler.ServeHTTP(stale, part)
			if stale.Code != http.StatusPreconditionFailed {
				t.Fatalf("a stale resume validator returned %d", stale.Code)
			}
			if err := store.Revoke(owner.ID, test.id); err != nil {
				t.Fatal(err)
			}
			send("GET", handoff, "", grant.Token, nil, 404)
			send("GET", handoff, "", resume, nil, 404)
		})
	}
}
