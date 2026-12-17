// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"mybackup/internal/shares"
)

func TestSharedFolderReferencesAndDescendants(t *testing.T) {
	workspace, _ := testLibrary(t)
	for _, dir := range []string{"files/A/Nested", "files/B"} {
		if err := workspace.Root.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"files/A/Nested/photo.jpg": "photo", "files/B/photo.jpg": "other photo", "files/private.txt": "outside",
	} {
		if err := workspace.Root.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := workspace.Root.Symlink("../../private.txt", "files/A/Nested/alias.txt"); err != nil {
		t.Fatal(err)
	}
	folder := shares.Folder{Name: "Trip", Items: []shares.Reference{
		{Alias: "Travel", Path: "A", Kind: "folder"},
		{Alias: "photo (2).jpg", Path: "B/photo.jpg", Kind: "file"},
		{Alias: "Missing", Path: "missing", Kind: "folder"},
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /folder", func(w http.ResponseWriter, r *http.Request) {
		ListSharedFolder(w, r, workspace, folder, shares.Share{Mode: "read", SessionExpiresAt: time.Now()})
	})
	mux.HandleFunc("GET /file", func(w http.ResponseWriter, r *http.Request) {
		DownloadSharedFolder(w, r, workspace, folder)
	})
	list := func(folderPath string, want ...string) {
		t.Helper()
		res := request(t, mux, "GET", "/folder?path="+url.QueryEscape(folderPath), "", http.StatusOK)
		var listing shareListing
		if err := json.Unmarshal(res.Body.Bytes(), &listing); err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, item := range listing.Items {
			paths = append(paths, item.Path)
			if item.Name != path.Base(item.Path) {
				t.Fatalf("listed label did not match its public path: %+v", item)
			}
		}
		if listing.Name != "Trip" || listing.Kind != "collection" || listing.Mode != "read" || listing.Path != folderPath || !slices.Equal(paths, want) {
			t.Fatalf("listing %q: got %+v with paths %v, want %v", folderPath, listing, paths, want)
		}
	}
	list("", "Travel", "photo (2).jpg")
	list("Travel", "Travel/Nested")
	list("Travel/Nested", "Travel/Nested/photo.jpg")
	for relative, want := range map[string]string{"Travel/Nested/photo.jpg": "photo", "photo (2).jpg": "other photo"} {
		res := request(t, mux, "GET", "/file?path="+url.QueryEscape(relative), "", http.StatusOK)
		if res.Body.String() != want || res.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("download %q: got %q, want %q", relative, res.Body.String(), want)
		}
	}
	request(t, mux, "GET", "/file?path=private.txt", "", http.StatusNotFound)
	request(t, mux, "GET", "/file?path=A/Nested/photo.jpg", "", http.StatusNotFound)
	request(t, mux, "GET", "/file?path=Travel/../private.txt", "", http.StatusBadRequest)
	request(t, mux, "GET", "/file?path=Travel/Nested/alias.txt", "", http.StatusNotFound)
	request(t, mux, "GET", "/file?path=Travel", "", http.StatusNotFound)
	request(t, mux, "GET", "/folder?path=Travel/Nested/alias.txt", "", http.StatusNotFound)
	request(t, mux, "GET", "/folder?path="+url.QueryEscape("photo (2).jpg"), "", http.StatusNotFound)
}

func TestSharedFolderUploadsCommitReferencesAndKeepOriginals(t *testing.T) {
	workspace, _ := testLibrary(t)
	const folderID = "1234567890abcdef1234567890abcdef"
	folder := shares.Folder{ID: folderID, Name: "Traveler"}
	base := sharedFolderUploadPath(folder)
	root := workspace.Root
	var recorded []shares.Reference
	var recordErr error
	allowed := true
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /file", func(w http.ResponseWriter, r *http.Request) {
		UploadSharedFolder(w, r, workspace, folder, ShareUploadPolicy{}, func() bool { return allowed }, func(reference shares.Reference, _ string, _ int64) error {
			if recordErr != nil {
				return recordErr
			}
			recorded = append(recorded, reference)
			return nil
		})
	})
	if err := root.WriteFile("files/notes.txt", []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	request(t, mux, "PUT", "/file?path=../notes.txt", "blocked", http.StatusBadRequest)
	request(t, mux, "PUT", "/file?path=notes.txt&replace=1", "blocked", http.StatusBadRequest)
	allowed = false
	request(t, mux, "PUT", "/file?path=blocked.txt", "blocked", http.StatusUnauthorized)
	allowed = true
	if _, err := root.Lstat("files/Shared uploads"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("invalid uploads created a destination: %v", err)
	}
	for _, relative := range []string{"notes.txt", "Trip/photo.jpg", "Trip/Deep/story.txt"} {
		res := request(t, mux, "PUT", "/file?path="+relative, "uploaded", http.StatusCreated)
		var saved struct{ Path string }
		if err := json.Unmarshal(res.Body.Bytes(), &saved); err != nil || saved.Path != path.Join(base, relative) {
			t.Fatalf("upload %q returned %s: %v", relative, res.Body, err)
		}
		if content, err := root.ReadFile(path.Join("files", saved.Path)); err != nil || string(content) != "uploaded" {
			t.Fatalf("uploaded file missing: %q, %v", content, err)
		}
	}
	wantReferences := []shares.Reference{
		{Path: path.Join(base, "notes.txt"), Kind: "file"},
		{Path: path.Join(base, "Trip"), Kind: "folder"},
		{Path: path.Join(base, "Trip"), Kind: "folder"},
	}
	if !slices.Equal(recorded, wantReferences) {
		t.Fatalf("recorded refs: got %+v, want %+v", recorded, wantReferences)
	}
	request(t, mux, "PUT", "/file?path=notes.txt", "blocked", http.StatusConflict)
	if err := root.Symlink("../../..", path.Join("files", base, "linked")); err != nil {
		t.Fatal(err)
	}
	request(t, mux, "PUT", "/file?path=linked/escaped.txt", "blocked", http.StatusConflict)
	workspace.Writers = 1
	request(t, mux, "PUT", "/file?path=busy.txt", "blocked", http.StatusConflict)
	workspace.Writers = 0
	revoked := httptest.NewRecorder()
	mux.ServeHTTP(revoked, httptest.NewRequest("PUT", "/file?path=revoked.txt", &shareUploadHook{
		Reader: strings.NewReader("blocked"), onRead: func() { allowed = false },
	}))
	if revoked.Code != http.StatusNotFound {
		t.Fatalf("revoked upload: got %d: %s", revoked.Code, revoked.Body)
	}
	allowed = true
	recordErr = errors.New("save failed")
	request(t, mux, "PUT", "/file?path=failed.txt", "blocked", http.StatusInternalServerError)
	for _, failed := range []string{path.Join("files", base, "failed.txt"), path.Join("files", base, "busy.txt"), path.Join("files", base, "revoked.txt"), "files/escaped.txt"} {
		if _, err := root.Lstat(failed); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("a failed upload survived at %q: %v", failed, err)
		}
	}
	if content, err := root.ReadFile("files/notes.txt"); err != nil || string(content) != "original" {
		t.Fatalf("original changed: %q, %v", content, err)
	}
	if names, err := fs.ReadDir(root.FS(), "."); err != nil || len(names) != 2 {
		t.Fatalf("staging files survived: %v, %v", names, err)
	}
}

func TestSharedFolderUploadPath(t *testing.T) {
	const id = "1234567890abcdef1234567890abcdef"
	folder := shares.Folder{ID: id, Name: "../ Trip / 日本"}
	if got := sharedFolderUploadPath(folder); got != "Shared uploads/Trip 日本--"+id {
		t.Fatalf("upload path did not use a safe name and stable ID: %q", got)
	}
	folder.Name = strings.Repeat("日本", 64)
	name := path.Base(sharedFolderUploadPath(folder))
	if len(name) > 255 || !utf8.ValidString(name) || !strings.HasSuffix(name, "--"+id) {
		t.Fatalf("an upload directory name must fit a filesystem component: %q", name)
	}
	folder.Name = "../ 🌄"
	if got := sharedFolderUploadPath(folder); got != "Shared uploads/Shared folder--"+id {
		t.Fatalf("upload path did not use a safe fallback name: %q", got)
	}
}

func TestMixedSharedFolderUploadsAndLegacyReferences(t *testing.T) {
	workspace, _ := testLibrary(t)
	const folderID = "1234567890abcdef1234567890abcdef"
	legacy := "Photos/January-2000/Mountain Trip--" + folderID + "/Old.HEIC"
	folder := shares.Folder{
		ID: folderID, Name: "Mountain Trip",
		Items: []shares.Reference{{Path: legacy, Kind: "file", Alias: "Old.HEIC"}},
	}
	root := workspace.Root
	if err := root.MkdirAll(path.Join("files", path.Dir(legacy)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(path.Join("files", legacy), []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /file", func(w http.ResponseWriter, r *http.Request) {
		UploadSharedFolder(w, r, workspace, folder, ShareUploadPolicy{}, func() bool { return true }, func(ref shares.Reference, _ string, _ int64) error {
			ref.Alias = path.Base(ref.Path)
			if !slices.Contains(folder.Items, ref) {
				folder.Items = append(folder.Items, ref)
			}
			return nil
		})
	})
	mux.HandleFunc("GET /folder", func(w http.ResponseWriter, r *http.Request) {
		ListSharedFolder(w, r, workspace, folder, shares.Share{Mode: "write", SessionExpiresAt: time.Now()})
	})
	mux.HandleFunc("GET /file", func(w http.ResponseWriter, r *http.Request) {
		DownloadSharedFolder(w, r, workspace, folder)
	})
	base := "Shared uploads/Mountain Trip--" + folderID
	for _, item := range []struct {
		name, ref       string
		legacyPhotoFlag bool
	}{
		{name: "Summit.HEIC", ref: "Summit.HEIC"},
		{name: "Mixed/details/Clouds.MOV", ref: "Mixed", legacyPhotoFlag: true},
		{name: "Mixed/Snow.jpg", ref: "Mixed", legacyPhotoFlag: true},
		{name: "Mixed/Report.txt", ref: "Mixed", legacyPhotoFlag: true},
		{name: "Story.mp3", ref: "Story.mp3"},
	} {
		params := url.Values{"path": {item.name}}
		if item.legacyPhotoFlag {
			params.Set("photos", "1")
		}
		res := request(t, mux, "PUT", "/file?"+params.Encode(), item.name, http.StatusCreated)
		var saved struct{ Path string }
		if err := json.Unmarshal(res.Body.Bytes(), &saved); err != nil {
			t.Fatal(err)
		}
		if expected := path.Join(base, item.name); saved.Path != expected {
			t.Fatalf("upload %q went to %q, want %q", item.name, saved.Path, expected)
		}
		content, err := root.ReadFile(path.Join("files", saved.Path))
		if err != nil || string(content) != item.name {
			t.Fatalf("upload content missing: %q, %v", content, err)
		}
		kind := "file"
		if item.name != item.ref {
			kind = "folder"
		}
		if !slices.Contains(folder.Items, shares.Reference{Path: path.Join(base, item.ref), Kind: kind, Alias: item.ref}) {
			t.Fatalf("upload %q has no virtual reference: %v", item.name, folder.Items)
		}
		if download := request(t, mux, "GET", "/file?path="+url.QueryEscape(item.name), "", http.StatusOK); download.Body.String() != item.name {
			t.Fatalf("could not retrieve the uploaded %q by its virtual path", item.name)
		}
	}
	if download := request(t, mux, "GET", "/file?path=Old.HEIC", "", http.StatusOK); download.Body.String() != "legacy" {
		t.Fatalf("could not retrieve old Photos upload: %q", download.Body.String())
	}
	var photoPaths []string
	if err := fs.WalkDir(root.FS(), "files/Photos", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			photoPaths = append(photoPaths, name)
		}
		return err
	}); err != nil || !slices.Equal(photoPaths, []string{path.Join("files", legacy)}) {
		t.Fatalf("existing Photos data changed during shared uploads: %v, %v", photoPaths, err)
	}
	listing := request(t, mux, "GET", "/folder", "", http.StatusOK)
	if strings.Contains(listing.Body.String(), "photoExtensions") || strings.Contains(listing.Body.String(), "uploadDestination") {
		t.Fatalf("listing advertises an upload destination option: %s", listing.Body)
	}
	request(t, mux, "PUT", "/file?path=Summit.HEIC", "replacement", http.StatusConflict)
}
