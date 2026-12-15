// Copyright © 2026 Jaime C. Acosta

package library

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image/jpeg"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"runtime"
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

func TestDownloadSelectionAsJPGArchive(t *testing.T) {
	if _, err := exec.LookPath("heif-thumbnailer"); err != nil && runtime.GOOS != "darwin" {
		t.Skip("The full-size HEIF converter is optional for native installs")
	}
	workspace, mux := testLibrary(t)
	heic, err := os.ReadFile("testdata/tiled-primary.heic")
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.Root.MkdirAll("files/Album/Nested", 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"Camera.HEIC": heic, "Camera.heif": heic, "Camera.JPG": []byte("original JPG"),
		"Broken.heic": []byte("invalid"), "Nested/Photo.HEIC": heic, "Nested/notes.txt": []byte("notes"),
	} {
		if err := workspace.Root.WriteFile("files/Album/"+name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	progressURL := "/api/download/progress"
	created := request(t, mux, http.MethodPost, progressURL, "", http.StatusOK)
	var progress zipProgressStatus
	if err := json.Unmarshal(created.Body.Bytes(), &progress); err != nil || progress.ID == "" || progress.State != "waiting" {
		t.Fatalf("unexpected ZIP progress reservation: %s, %v", created.Body, err)
	}
	endpoint := "/api/files/download?progress=" + url.QueryEscape(progress.ID)
	response := requestSelectionDownload(t, mux, endpoint, url.Values{"path": {"Album"}, "format": {"jpg"}},
		[]string{"Album/Camera.HEIC", "Album/Camera.heif", "Album/Camera.JPG", "Album/Broken.heic", "Album/Nested"})
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("expected ZIP download, got %d %v", response.Code, response.Header())
	}
	want := map[string]string{
		"Camera (2).jpg": "", "Camera (3).jpg": "", "Nested/Photo.jpg": "",
		"Camera.JPG": "original JPG", "Broken.heic": "invalid", "Nested/notes.txt": "notes", "Nested/": "",
		"JPG conversion notes.txt": "Broken.heic",
	}
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range archive.File {
		expected, exists := want[entry.Name]
		if !exists {
			t.Fatalf("unexpected archive entry %s", entry.Name)
		}
		delete(want, entry.Name)
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasSuffix(entry.Name, ".jpg"):
			photo, err := jpeg.DecodeConfig(bytes.NewReader(data))
			if err != nil || photo.Width != 2560 || photo.Height != 1920 {
				t.Fatalf("%s did not contain a full-resolution JPEG: %dx%d, %v", entry.Name, photo.Width, photo.Height, err)
			}
		case entry.Name == "JPG conversion notes.txt":
			if !bytes.Contains(data, []byte(expected)) {
				t.Fatalf("conversion notes did not list %s", expected)
			}
		default:
			if string(data) != expected {
				t.Fatalf("original entry %s changed", entry.Name)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing ZIP entries: %v", want)
	}
	statusURL := progressURL + "/" + progress.ID
	finished := request(t, mux, http.MethodGet, statusURL, "", http.StatusOK)
	if err := json.Unmarshal(finished.Body.Bytes(), &progress); err != nil || progress.State != "completed" ||
		progress.Total != 4 || progress.Processed != 4 || progress.Originals != 1 || progress.Current != "" {
		t.Fatalf("unexpected ZIP conversion progress: %s, %v", finished.Body, err)
	}
	request(t, mux, http.MethodDelete, statusURL, "", http.StatusNoContent)
	request(t, mux, http.MethodGet, statusURL, "", http.StatusNotFound)

	original := requestSelectionDownload(t, mux, "/api/download", url.Values{"format": {"original"}},
		[]string{"Album/Camera.HEIC"})
	assertShareArchive(t, original, "Camera.HEIC.zip", map[string]string{"Album/Camera.HEIC": string(heic)})
}

func TestTrackedZIPFailureDoesNotNavigate(t *testing.T) {
	_, mux := testLibrary(t)
	created := request(t, mux, http.MethodPost, "/api/download/progress", "", http.StatusOK)
	var progress zipProgressStatus
	if err := json.Unmarshal(created.Body.Bytes(), &progress); err != nil || progress.ID == "" {
		t.Fatalf("unexpected ZIP progress reservation: %s, %v", created.Body, err)
	}
	failed := requestSelectionDownload(t, mux, "/api/download?progress="+url.QueryEscape(progress.ID),
		url.Values{"format": {"jpg"}}, []string{"missing.heic"})
	if failed.Code != http.StatusNoContent || failed.Body.Len() != 0 || failed.Header().Get("Content-Disposition") != "" {
		t.Fatalf("failed tracked ZIP turned into a navigation: %d %v %q", failed.Code, failed.Header(), failed.Body)
	}
	status := request(t, mux, http.MethodGet, "/api/download/progress/"+progress.ID, "", http.StatusOK)
	if err := json.Unmarshal(status.Body.Bytes(), &progress); err != nil || progress.State != "failed" {
		t.Fatalf("ZIP progress did not record the failure: %s, %v", status.Body, err)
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
