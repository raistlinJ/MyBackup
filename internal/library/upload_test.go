// Copyright © 2026 Jaime C. Acosta

package library

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMediaUploadFolderUsesUTC(t *testing.T) {
	for _, test := range []struct {
		local string
		want  string
	}{
		{"2026-12-31T18:00:00-07:00", "Photos/January-2027"},
		{"2027-01-01T07:00:00+09:00", "Photos/December-2026"},
	} {
		at, err := time.Parse(time.RFC3339, test.local)
		if err != nil {
			t.Fatal(err)
		}
		if got := mediaUploadFolder(at); got != test.want {
			t.Fatalf("upload at %s goes to %q, want %q", test.local, got, test.want)
		}
	}
}

func TestVaultMediaUploads(t *testing.T) {
	workspace, _ := testLibrary(t)
	upload := func(name, body string, allowed bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		UploadMedia(response, httptest.NewRequest("PUT", "/?name="+url.QueryEscape(name), strings.NewReader(body)), workspace, func() bool { return allowed })
		if response.Code != status {
			t.Fatalf("upload %q: got %d, want %d: %s", name, response.Code, status, response.Body)
		}
		return response
	}
	upload("Album/nested.jpg", "outside", true, http.StatusBadRequest)
	upload("../photo.png", "outside", true, http.StatusBadRequest)
	upload("notes.txt", "unsupported", true, http.StatusUnsupportedMediaType)
	upload("revoked.jpg", "unauthorized", false, http.StatusUnauthorized)
	if _, err := workspace.Root.Lstat("files/Photos"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("invalid requests created an upload folder: %v", err)
	}
	for _, name := range []string{"Mountain trip.JPG", "clip.mp4", "recording.m4a"} {
		response := upload(name, "original bytes", true, http.StatusCreated)
		var saved struct{ Path string }
		if err := json.Unmarshal(response.Body.Bytes(), &saved); err != nil {
			t.Fatal(err)
		}
		if want := mediaUploadFolder(time.Now()) + "/" + name; saved.Path != want {
			t.Fatalf("saved path %q, want %q", saved.Path, want)
		}
		upload(name, "replacement", true, http.StatusConflict)
		if content, err := workspace.Root.ReadFile("files/" + saved.Path); err != nil || string(content) != "original bytes" {
			t.Fatalf("uploaded media: %q, %v", content, err)
		}
	}
	if revision := workspace.Revision(); revision != 4 {
		t.Fatalf("got revision %d after creating the upload folder and saving three files", revision)
	}
}

func TestVaultMediaUploadRejectsLinkedFolder(t *testing.T) {
	workspace, _ := testLibrary(t)
	if err := workspace.Root.Symlink("../trash", "files/Photos"); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	UploadMedia(response, httptest.NewRequest("PUT", "/?name=photo.jpg", strings.NewReader("outside")), workspace, func() bool { return true })
	if response.Code != http.StatusConflict {
		t.Fatalf("linked media folder: %d %s", response.Code, response.Body)
	}
	if children, err := fs.ReadDir(workspace.Root.FS(), "trash"); err != nil || len(children) != 0 {
		t.Fatalf("media escaped the files folder: %v, %v", children, err)
	}
}

func TestVaultFolderAndFileUploads(t *testing.T) {
	workspace, _ := testLibrary(t)
	allowed := func() bool { return true }
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /folder", func(w http.ResponseWriter, r *http.Request) {
		CreateFolder(w, r, workspace, allowed)
	})
	mux.HandleFunc("PUT /file", func(w http.ResponseWriter, r *http.Request) {
		UploadFile(w, r, workspace, allowed)
	})
	const file = "Trips/Coast/photo.png"
	const body = "\x00PNG\xff"
	request(t, mux, "PUT", "/file?path="+file, body, http.StatusNotFound)
	request(t, mux, "PUT", "/folder?path=Trips/Coast", "", http.StatusNoContent)
	request(t, mux, "PUT", "/folder?path=Trips/Coast", "", http.StatusNoContent)
	request(t, mux, "PUT", "/file?path="+file, body, http.StatusNoContent)
	request(t, mux, "PUT", "/file?path="+file, "replacement", http.StatusConflict)
	request(t, mux, "PUT", "/file?path="+file+"&replace=1", "replacement", http.StatusBadRequest)
	request(t, mux, "PUT", "/folder?path="+file+"/Nested", "", http.StatusConflict)
	request(t, mux, "PUT", "/folder?path=../trash/Nested", "", http.StatusBadRequest)
	request(t, mux, "PUT", "/file?path=../trash/file.txt", "outside", http.StatusBadRequest)
	if content, err := workspace.Root.ReadFile("files/" + file); err != nil || string(content) != body {
		t.Fatalf("uploaded file: %q, %v", content, err)
	}
	if workspace.Revision() != 2 {
		t.Fatalf("revision after folder creation and file upload: %d", workspace.Revision())
	}
	if err := workspace.Root.Symlink("../trash", "files/alias"); err != nil {
		t.Fatal(err)
	}
	request(t, mux, "PUT", "/folder?path=alias/Nested", "", http.StatusConflict)
	request(t, mux, "PUT", "/file?path=alias/file.txt", "outside", http.StatusNotFound)
	if children, err := fs.ReadDir(workspace.Root.FS(), "trash"); err != nil || len(children) != 0 {
		t.Fatalf("writes escaped the files directory: %v, %v", children, err)
	}
	repair := "/file?path=" + file + "&replace=1&ifSHA256=" + fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	request(t, mux, "PUT", repair, "restored", http.StatusNoContent)
	request(t, mux, "PUT", repair, "stale replacement", http.StatusConflict)
	if content, err := workspace.Root.ReadFile("files/" + file); err != nil || string(content) != "restored" {
		t.Fatalf("stale repair changed the restored file: %q, %v", content, err)
	}

}

func TestCreateFolderExclusive(t *testing.T) {
	workspace, _ := testLibrary(t)
	create := func(path string, status int) {
		t.Helper()
		response := httptest.NewRecorder()
		CreateFolder(response, httptest.NewRequest("PUT", "/?exclusive=1&path="+path, nil), workspace, func() bool { return true })
		if response.Code != status {
			t.Fatalf("create %s: got %d, want %d: %s", path, response.Code, status, response.Body)
		}
	}
	create("Trips/Coast", http.StatusNotFound)
	if _, err := workspace.Root.Lstat("files/Trips"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("exclusive creation created a missing parent: %v", err)
	}
	create("Trips", http.StatusNoContent)
	create("Trips/Coast", http.StatusNoContent)
	create("Trips/Coast", http.StatusConflict)
	if err := workspace.Root.WriteFile("files/Trips/notes.txt", []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	create("Trips/notes.txt", http.StatusConflict)
	if err := workspace.Root.Symlink("../trash", "files/alias"); err != nil {
		t.Fatal(err)
	}
	create("alias/Outside", http.StatusNotFound)
	if _, err := workspace.Root.Lstat("trash/Outside"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("exclusive creation followed a symbolic link: %v", err)
	}
	if revision := workspace.Revision(); revision != 2 {
		t.Fatalf("got revision %d for two successful creations", revision)
	}
}

func TestVaultUploadPublicationChecks(t *testing.T) {
	workspace, _ := testLibrary(t)
	allowed := func() bool { return true }
	revoked := func() bool { return false }
	upload := func(path string, body io.Reader, check func() bool, status int) {
		t.Helper()
		response := httptest.NewRecorder()
		UploadFile(response, httptest.NewRequest("PUT", "/?path="+path, body), workspace, check)
		if response.Code != status {
			t.Fatalf("upload %q: %d %s", path, response.Code, response.Body)
		}
	}
	upload("revoked.txt", strings.NewReader("revoked"), revoked, http.StatusUnauthorized)
	if _, err := workspace.Root.Lstat("files/revoked.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a revoked upload was published: %v", err)
	}
	response := httptest.NewRecorder()
	CreateFolder(response, httptest.NewRequest("PUT", "/?path=Revoked/Subfolder", nil), workspace, revoked)
	if _, err := workspace.Root.Lstat("files/Revoked"); response.Code != http.StatusUnauthorized || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("folder creation after revocation: %d, %v", response.Code, err)
	}
	workspace.Writers = 1
	upload("busy.txt", strings.NewReader("busy"), allowed, http.StatusConflict)
	workspace.Writers = 0
	upload("existing.txt", &shareUploadHook{
		Reader: strings.NewReader("queued bytes"),
		onRead: func() {
			if err := workspace.Root.WriteFile("files/existing.txt", []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
		},
	}, allowed, http.StatusConflict)
	if content, err := workspace.Root.ReadFile("files/existing.txt"); err != nil || string(content) != "original" {
		t.Fatalf("the concurrent file was replaced: %q, %v", content, err)
	}
	if entries, err := fs.ReadDir(workspace.Root.FS(), "."); err != nil || len(entries) != 2 {
		t.Fatalf("incomplete upload left behind staging files: %v, %v", entries, err)
	}
	if workspace.Revision() != 0 {
		t.Fatalf("failed uploads changed the revision: %d", workspace.Revision())
	}
}

type uploadDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (r *uploadDeadlineRecorder) SetReadDeadline(deadline time.Time) error {
	r.deadlines = append(r.deadlines, deadline)
	return nil
}

func TestUploadRenewsReadDeadlineAsBytesArrive(t *testing.T) {
	workspace, _ := testLibrary(t)
	response := &uploadDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	body := strings.Repeat("original bytes", 8192)
	request := httptest.NewRequest("PUT", "/?path=movie.mov", strings.NewReader(body))
	UploadFile(response, request, workspace, func() bool { return true })
	if response.Code != http.StatusNoContent {
		t.Fatalf("upload returned %d: %s", response.Code, response.Body)
	}
	if len(response.deadlines) < 4 || !response.deadlines[len(response.deadlines)-1].IsZero() {
		t.Fatalf("expected the read deadline to renew during streaming and clear afterward: %v", response.deadlines)
	}
}

func TestUploadChecksLengthAndOriginalChecksumBeforePublishing(t *testing.T) {
	workspace, _ := testLibrary(t)
	body := "movie bytes"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	for _, tc := range []struct {
		name     string
		offset   int64
		checksum string
		status   int
	}{
		{"short", 4, sum, http.StatusBadRequest},
		{"changed", 0, strings.Repeat("0", 64), http.StatusBadRequest},
		{"complete", 0, sum, http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest("PUT", "/?path="+tc.name+".MOV", strings.NewReader(body))
			request.ContentLength += tc.offset
			request.Header.Set(contentSHA256Header, tc.checksum)
			response := httptest.NewRecorder()
			UploadFile(response, request, workspace, func() bool { return true })
			if response.Code != tc.status {
				t.Fatalf("upload returned %d, want %d: %s", response.Code, tc.status, response.Body)
			}
			_, err := workspace.Root.Lstat("files/" + tc.name + ".MOV")
			if tc.status == http.StatusNoContent {
				if err != nil || response.Header().Get(contentSHA256Header) != sum {
					t.Fatalf("verified bytes were not published and acknowledged: %v", err)
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("failed upload appeared at its destination: %v", err)
			}
		})
	}
}
