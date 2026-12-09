// Copyright © 2026 Jaime C. Acosta

package library

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"mybackup/internal/shares"
)

func TestDownloadSharedCollectionArchive(t *testing.T) {
	workspace, _ := testLibrary(t)
	for _, name := range []string{"files/Photos/Nested/Empty", "files/Scans", "files/Other"} {
		if err := workspace.Root.MkdirAll(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, contents := range map[string]string{
		"files/Photos/Nested/beach.jpg": "photo",
		"files/Photos/date:notes.txt":   "notes",
		"files/Scans/beach.jpg":         "scan",
		"files/Other/hidden.txt":        "hidden",
	} {
		if err := workspace.Root.WriteFile(name, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := workspace.Root.Symlink("../Other", "files/Photos/link"); err != nil {
		t.Fatal(err)
	}
	folder := shares.Folder{Name: "Trip notes", Items: []shares.Reference{
		{Alias: "Trip", Path: "Photos", Kind: "folder"},
		{Alias: "beach (2).jpg", Path: "Scans/beach.jpg", Kind: "file"},
	}}
	archive := httptest.NewRecorder()
	DownloadShareArchive(archive, httptest.NewRequest(http.MethodPost, "/archive", nil), workspace, shares.Share{Kind: "collection"}, folder,
		[]string{"Trip/Nested/beach.jpg", "Trip", "beach (2).jpg", "Trip"})
	assertShareArchive(t, archive, "Trip notes.zip", map[string]string{
		"Trip/":                 "",
		"Trip/Nested/":          "",
		"Trip/Nested/Empty/":    "",
		"Trip/Nested/beach.jpg": "photo",
		"Trip/date%3Anotes.txt": "notes",
		"beach (2).jpg":         "scan",
	})

	for _, test := range []struct {
		name  string
		paths []string
		code  int
	}{
		{name: "no selection", code: http.StatusBadRequest},
		{name: "empty path", paths: []string{""}, code: http.StatusBadRequest},
		{name: "traversal", paths: []string{"Trip/../Other/hidden.txt"}, code: http.StatusBadRequest},
		{name: "absolute path", paths: []string{"/Trip"}, code: http.StatusBadRequest},
		{name: "unshared original path", paths: []string{"Trip", "Photos/Nested/beach.jpg"}, code: http.StatusNotFound},
		{name: "unshared file", paths: []string{"Other/hidden.txt"}, code: http.StatusNotFound},
		{name: "symlink", paths: []string{"Trip/link/hidden.txt"}, code: http.StatusNotFound},
		{name: "file descendant", paths: []string{"beach (2).jpg/hidden.txt"}, code: http.StatusNotFound},
		{name: "missing descendant", paths: []string{"Trip", "Trip/Nested/missing.txt"}, code: http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			DownloadShareArchive(response, httptest.NewRequest(http.MethodPost, "/archive", nil), workspace, shares.Share{Kind: "collection"}, folder, test.paths)
			if response.Code != test.code || response.Header().Get("Content-Disposition") != "" {
				t.Fatalf("invalid selection returned %d or started an attachment: %s", response.Code, response.Body)
			}
		})
	}
}

func TestDownloadDirectFolderArchive(t *testing.T) {
	workspace, _ := testLibrary(t)
	if err := workspace.Root.MkdirAll("files/Shared/Folder", 0700); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Root.WriteFile("files/Shared/Folder/note.txt", []byte("note"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Root.WriteFile("files/Shared/other.txt", []byte("outside selection"), 0600); err != nil {
		t.Fatal(err)
	}
	share := shares.Share{Kind: "folder", Path: "Shared"}
	response := httptest.NewRecorder()
	DownloadShareArchive(response, httptest.NewRequest(http.MethodPost, "/archive", nil), workspace, share, shares.Folder{}, []string{"Folder/note.txt"})
	assertShareArchive(t, response, "Shared.zip", map[string]string{"Folder/note.txt": "note"})

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	response = httptest.NewRecorder()
	DownloadShareArchive(response, httptest.NewRequest(http.MethodPost, "/archive", nil).WithContext(cancelled), workspace, share, shares.Folder{}, []string{"Folder"})
	if response.Body.Len() != 0 || response.Header().Get("Content-Type") != "" {
		t.Fatal("cancelled request started a response")
	}
}

func TestPortableArchiveSegment(t *testing.T) {
	for name, expected := range map[string]string{
		"Ordinary file.txt":  "Ordinary file.txt",
		"../back\\slash:ads": "..%2Fback%5Cslash%3Aads",
		"date%3Anotes.txt":   "date%253Anotes.txt",
		".. ":                "%2E%2E%20",
		"trailing.":          "trailing%2E",
		"CON.txt":            "%43ON.txt",
		"com².txt":           "%63om².txt",
		"\nlinebreak":        "%0Alinebreak",
	} {
		if actual := portableArchiveSegment(name); actual != expected {
			t.Errorf("portable archive segment for %q = %q, want %q", name, actual, expected)
		}
	}
}

func assertShareArchive(t *testing.T, response *httptest.ResponseRecorder, filename string, want map[string]string) {
	t.Helper()
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/zip" ||
		response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("unexpected ZIP response: %d %v", response.Code, response.Header())
	}
	typ, parameters, err := mime.ParseMediaType(response.Header().Get("Content-Disposition"))
	if err != nil || typ != "attachment" || parameters["filename"] != filename {
		t.Fatalf("unexpected archive filename: %v %v %v", typ, parameters, err)
	}
	contents := response.Body.Bytes()
	archive, err := zip.NewReader(bytes.NewReader(contents), int64(len(contents)))
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string)
	for _, entry := range archive.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		contents, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := got[entry.Name]; exists {
			t.Fatalf("archive contains duplicate entry %q", entry.Name)
		}
		got[entry.Name] = string(contents)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("archive contents = %v, want %v", got, want)
	}
}
