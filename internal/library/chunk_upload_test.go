// Copyright © 2026 Jaime C. Acosta

package library

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"mybackup/internal/storage"
)

func TestChunkUploadPublishesOnlyCompleteFile(t *testing.T) {
	workspace, _ := testLibrary(t)
	other, _ := testLibrary(t)
	var uploads ChunkUploads
	t.Cleanup(uploads.Close)

	const id = "0123456789abcdef0123456789abcdef"
	const name = "archive.zip"
	chunk := func(owner *storage.Workspace, offset int, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPatch, "/api/file?path="+name, strings.NewReader(body))
		request.Header.Set(chunkUploadIDHeader, id)
		request.Header.Set("X-MyBackup-Upload-Length", "6")
		request.Header.Set("X-MyBackup-Upload-Offset", strconv.Itoa(offset))
		request.Header.Set("X-MyBackup-Chunk-Length", strconv.Itoa(len(body)))
		request.Header.Set(contentSHA256Header, "1")
		response := httptest.NewRecorder()
		UploadFile(response, request.WithContext(uploads.Context(request.Context())), owner, func() bool { return true })
		if response.Code != want {
			t.Fatalf("chunk at %d returned %d, want %d: %s", offset, response.Code, want, response.Body)
		}
		return response
	}

	chunk(workspace, 3, "def", http.StatusConflict)
	response := chunk(workspace, 0, "abc", http.StatusAccepted)
	if response.Body.String() != "{\"offset\":3}\n" {
		t.Fatalf("unexpected upload offset: %s", response.Body)
	}
	if _, err := workspace.Root.Lstat("files/" + name); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("partial upload was visible: %v", err)
	}
	chunk(other, 3, "xyz", http.StatusConflict)
	chunk(workspace, 0, "abc", http.StatusAccepted)
	response = chunk(workspace, 3, "def", http.StatusNoContent)
	chunk(workspace, 3, "def", http.StatusNoContent)

	data, err := workspace.Root.ReadFile("files/" + name)
	if err != nil || string(data) != "abcdef" {
		t.Fatalf("completed upload got %q, %v", data, err)
	}
	if got, want := response.Header().Get(contentSHA256Header), fmt.Sprintf("%x", sha256.Sum256(data)); got != want {
		t.Fatalf("upload checksum %q, want %q", got, want)
	}
}

func TestChunkUploadCanStartAndCancelLargeFile(t *testing.T) {
	workspace, _ := testLibrary(t)
	var uploads ChunkUploads
	t.Cleanup(uploads.Close)

	const id = "abcdef0123456789abcdef0123456789"
	request := httptest.NewRequest(http.MethodPatch, "/api/file?path=large.zip", strings.NewReader("abc"))
	request.Header.Set(chunkUploadIDHeader, id)
	request.Header.Set("X-MyBackup-Upload-Length", strconv.FormatInt(5<<30, 10))
	request.Header.Set("X-MyBackup-Upload-Offset", "0")
	request.Header.Set("X-MyBackup-Chunk-Length", "3")
	response := httptest.NewRecorder()
	allowed := func() bool { return true }
	UploadFile(response, request.WithContext(uploads.Context(request.Context())), workspace, allowed)
	if response.Code != http.StatusAccepted {
		t.Fatalf("start 5 GiB upload: %d %s", response.Code, response.Body)
	}

	job := uploads.jobs[id]
	stage := job.stage.stage
	request = httptest.NewRequest(http.MethodDelete, "/api/chunk-uploads/"+id, nil)
	request.SetPathValue("id", id)
	response = httptest.NewRecorder()
	uploads.Cancel(response, request, workspace, allowed)
	if _, err := workspace.Root.Stat(stage); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("cancelled upload left a staging file: %v", err)
	}
	if response.Code != http.StatusNoContent || uploads.jobs[id] != nil {
		t.Fatalf("cancelled upload remained active: %d", response.Code)
	}
}
