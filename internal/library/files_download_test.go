// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"mybackup/internal/storage"
)

func TestDownloadFileSelection(t *testing.T) {
	workspace, mux := testLibrary(t)
	if err := workspace.Root.MkdirAll("files/Album/Subfolder/Empty", 0700); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"files/Album/café.txt":                 "original",
		"files/Album/Subfolder/some:notes.txt": "nested",
		"files/Album/unselected.txt":           "unselected",
	} {
		if err := workspace.Root.WriteFile(name, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := workspace.Root.Symlink("../unselected.txt", "files/Album/Subfolder/link"); err != nil {
		t.Fatal(err)
	}

	original := requestFileDownload(t, mux, "Album", []string{"Album/café.txt"})
	disposition, parameters, err := mime.ParseMediaType(original.Header().Get("Content-Disposition"))
	if err != nil || original.Code != http.StatusOK || original.Body.String() != "original" ||
		original.Header().Get("Content-Type") != "application/octet-stream" || disposition != "attachment" || parameters["filename"] != "café.txt" {
		t.Fatalf("unexpected original download: %d %v %q", original.Code, original.Header(), original.Body)
	}

	folderEntries := map[string]string{
		"Subfolder/":                 "",
		"Subfolder/Empty/":           "",
		"Subfolder/some%3Anotes.txt": "nested",
	}
	folder := requestFileDownload(t, mux, "Album", []string{"Album/Subfolder"})
	assertShareArchive(t, folder, "Subfolder.zip", folderEntries)

	mixed := requestFileDownload(t, mux, "Album", []string{"Album/café.txt", "Album/Subfolder"})
	folderEntries["café.txt"] = "original"
	assertShareArchive(t, mixed, "Album.zip", folderEntries)
}

func TestDownloadFileSelectionScope(t *testing.T) {
	workspace, mux := testLibrary(t)
	if err := workspace.Root.MkdirAll("files/Folder", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"files/Folder/inside.txt", "files/other.txt"} {
		if err := workspace.Root.WriteFile(name, []byte("sample"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"files/alias": "Folder", "files/Folder/link": "../other.txt"} {
		if err := workspace.Root.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		name   string
		folder string
		paths  []string
		status int
	}{
		{"empty selection", "", nil, http.StatusBadRequest},
		{"empty path", "", []string{""}, http.StatusBadRequest},
		{"parent navigation", "", []string{"../other.txt"}, http.StatusBadRequest},
		{"absolute path", "", []string{"/other.txt"}, http.StatusBadRequest},
		{"cross-folder selection", "Folder", []string{"Folder/inside.txt", "other.txt"}, http.StatusBadRequest},
		{"duplicate selection", "", []string{"other.txt", "other.txt"}, http.StatusBadRequest},
		{"symlink folder", "alias", []string{"alias/inside.txt"}, http.StatusNotFound},
		{"symlink child", "Folder", []string{"Folder/inside.txt", "Folder/link"}, http.StatusNotFound},
		{"missing child", "Folder", []string{"Folder/inside.txt", "Folder/missing.txt"}, http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := requestFileDownload(t, mux, test.folder, test.paths)
			if response.Code != test.status || response.Header().Get("Content-Disposition") != "" {
				t.Fatalf("invalid selection started a download: %d %v %q", response.Code, response.Header(), response.Body)
			}
		})
	}

	root := requestFileDownload(t, mux, "", []string{"Folder", "other.txt"})
	assertShareArchive(t, root, "Selected files.zip", map[string]string{
		"Folder/":           "",
		"Folder/inside.txt": "sample",
		"other.txt":         "sample",
	})

	unauthenticated := http.NewServeMux()
	t.Cleanup(Register(unauthenticated, func(*http.Request) *storage.Workspace { return nil }, nil))
	response := requestFileDownload(t, unauthenticated, "", []string{"other.txt"})
	if response.Code != http.StatusUnauthorized || response.Header().Get("Content-Disposition") != "" {
		t.Fatalf("download without a workspace returned %d %v", response.Code, response.Header())
	}
}

func TestDownloadMediaSelectionAcrossFolders(t *testing.T) {
	workspace, mux := testLibrary(t)
	for _, dir := range []string{"files/Photos/January", "files/Photos/February"} {
		if err := workspace.Root.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	first := "Photos/January/photo.heic"
	second := "Photos/February/photo.heic"
	for name, contents := range map[string]string{
		first: "first original", second: "second original", "Photos/January/unselected.jpg": "unselected",
	} {
		if err := workspace.Root.WriteFile("files/"+name, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}

	original := requestSelectionDownload(t, mux, "/api/download", url.Values{}, []string{first})
	_, parameters, err := mime.ParseMediaType(original.Header().Get("Content-Disposition"))
	if err != nil || original.Code != http.StatusOK || original.Body.String() != "first original" ||
		parameters["filename"] != "photo.heic" {
		t.Fatalf("unexpected original download: %d %v %q", original.Code, original.Header(), original.Body)
	}

	archive := requestSelectionDownload(t, mux, "/api/download", url.Values{}, []string{second, first})
	assertShareArchive(t, archive, "Selected files.zip", map[string]string{
		first: "first original", second: "second original",
	})

	invalid := requestSelectionDownload(t, mux, "/api/download", url.Values{}, []string{first, "../trash/photo.heic"})
	if invalid.Code != http.StatusBadRequest || invalid.Header().Get("Content-Disposition") != "" {
		t.Fatalf("invalid selection started a download: %d %v", invalid.Code, invalid.Header())
	}
}

func requestFileDownload(t *testing.T, mux http.Handler, folder string, paths []string) *httptest.ResponseRecorder {
	t.Helper()
	return requestSelectionDownload(t, mux, "/api/files/download", url.Values{"path": {folder}}, paths)
}

func requestSelectionDownload(t *testing.T, mux http.Handler, endpoint string, fields url.Values, paths []string) *httptest.ResponseRecorder {
	t.Helper()
	selected, err := json.Marshal(paths)
	if err != nil {
		t.Fatal(err)
	}
	fields.Set("paths", string(selected))
	request := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(fields.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}
