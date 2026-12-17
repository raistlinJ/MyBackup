// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mybackup/internal/shares"
)

func TestSharedFolderListingAndDownload(t *testing.T) {
	workspace, _ := testLibrary(t)
	root := workspace.Root
	if err := root.MkdirAll("files/Guests/Nested", 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("files/Guests/Nested/report.txt", []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("files/private.txt", []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink("../private.txt", "files/Guests/alias.txt"); err != nil {
		t.Fatal(err)
	}
	if kind, err := ShareKind(workspace, "Guests"); err != nil || kind != "folder" {
		t.Fatalf("folder kind: %q, %v", kind, err)
	}
	if _, err := ShareKind(workspace, "Guests/alias.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("symbolic link was shareable: %v", err)
	}
	result := httptest.NewRecorder()
	ListShare(result, httptest.NewRequest("GET", "/", nil), workspace, shares.Share{
		Path: "Guests", Kind: "folder", Mode: "read", SessionExpiresAt: time.Now(),
	})
	var listing struct {
		Items []sharedItem `json:"items"`
	}
	if err := json.Unmarshal(result.Body.Bytes(), &listing); err != nil || result.Code != http.StatusOK || len(listing.Items) != 1 || listing.Items[0].Path != "Nested" {
		t.Fatalf("unexpected shared folder listing: %d %s", result.Code, result.Body)
	}
	result = httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/?path=Nested/report.txt", nil)
	r.Header.Set("Range", "bytes=1-2")
	DownloadShare(result, r, workspace, "Guests", "folder")
	if result.Code != http.StatusPartialContent || result.Body.String() != "ex" || result.Header().Get("Content-Disposition") != "attachment; filename=report.txt" {
		t.Fatalf("unexpected shared download: %d %s %v", result.Code, result.Body, result.Header())
	}
	result = httptest.NewRecorder()
	DownloadShare(result, httptest.NewRequest("GET", "/?path=alias.txt", nil), workspace, "Guests", "folder")
	if result.Code != http.StatusNotFound {
		t.Fatalf("symbolic link became downloadable: %d %s", result.Code, result.Body)
	}
}

func TestSharedUploadChecksPermissionsAndExistingFiles(t *testing.T) {
	workspace, _ := testLibrary(t)
	root := workspace.Root
	if err := root.MkdirAll("files/Guests/Nested", 0700); err != nil {
		t.Fatal(err)
	}
	upload := func(query, owner, kind string, body io.Reader, allowed bool, status int) {
		t.Helper()
		result := httptest.NewRecorder()
		UploadShare(result, httptest.NewRequest("PUT", "/"+query, body), workspace, owner, kind, ShareUploadPolicy{}, func() bool { return allowed }, nil)
		if result.Code != status {
			t.Fatalf("upload %q: %d %s", query, result.Code, result.Body)
		}
	}
	const uploaded = "files/Guests/Nested/report.txt"
	upload("?path=Nested/report.txt", "Guests", "folder", strings.NewReader("first"), true, http.StatusNoContent)
	upload("?path=Nested/report.txt", "Guests", "folder", strings.NewReader("unexpected"), true, http.StatusConflict)
	upload("?replace=1", "Guests/Nested/report.txt", "file", strings.NewReader("revoked"), false, http.StatusNotFound)
	upload("?replace=1", "Guests/Nested/report.txt", "file", &shareUploadHook{
		Reader: strings.NewReader("other content"),
		onRead: func() {
			if err := root.WriteFile(uploaded, []byte("owner changed it"), 0600); err != nil {
				t.Fatal(err)
			}
		},
	}, true, http.StatusConflict)
	if got, err := root.ReadFile(uploaded); err != nil || string(got) != "owner changed it" {
		t.Fatalf("the concurrent change was lost: %q, %v", got, err)
	}
	upload("?replace=1", "Guests/Nested/report.txt", "file", strings.NewReader("replacement"), true, http.StatusNoContent)
	if got, err := root.ReadFile(uploaded); err != nil || string(got) != "replacement" {
		t.Fatalf("replacement missing: %q, %v", got, err)
	}
	if workspace.Revision() != 2 {
		t.Fatalf("workspace revision after two successful writes: %d", workspace.Revision())
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil || len(entries) != 2 || entries[0].Name() != "files" || entries[1].Name() != "trash" {
		t.Fatalf("upload staging files survived: %v, %v", entries, err)
	}
}

func TestSharedUploadLimitChecksUnknownLength(t *testing.T) {
	workspace, _ := testLibrary(t)
	if err := workspace.Root.Mkdir("files/Guests", 0700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		limits    shares.UploadLimits
		errorText string
	}{
		{shares.UploadLimits{PerFileMB: 1}, "1 MB per file"},
		{shares.UploadLimits{TotalMB: 2, RemainingBytes: 1_000_000}, "2 MB total upload limit"},
	} {
		request := httptest.NewRequest("PUT", "/?path=oversized.bin", io.NopCloser(strings.NewReader(strings.Repeat("x", 1_000_001))))
		if request.ContentLength != -1 {
			t.Fatalf("test request has a known length: %d", request.ContentLength)
		}
		response := httptest.NewRecorder()
		UploadShare(response, request, workspace, "Guests", "folder", ShareUploadPolicy{Limits: test.limits}, func() bool { return true }, nil)
		if response.Code != http.StatusRequestEntityTooLarge || !strings.Contains(response.Body.String(), test.errorText) {
			t.Fatalf("streaming upload exceeded the limit: %d %s", response.Code, response.Body)
		}
	}
	if items, err := fs.ReadDir(workspace.Root.FS(), "files/Guests"); err != nil || len(items) != 0 {
		t.Fatalf("rejected upload published files: %v, %v", items, err)
	}
	if items, err := fs.ReadDir(workspace.Root.FS(), "."); err != nil || len(items) != 2 {
		t.Fatalf("rejected upload left staging files: %v, %v", items, err)
	}
}

type shareUploadHook struct {
	io.Reader
	onRead func()
}

func (r *shareUploadHook) Read(buffer []byte) (int, error) {
	if r.onRead != nil {
		r.onRead()
		r.onRead = nil
	}
	return r.Reader.Read(buffer)
}
