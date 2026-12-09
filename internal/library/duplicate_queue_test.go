// Copyright © 2026 Jaime C. Acosta

package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mybackup/internal/storage"
)

const duplicateJobURL = "/api/duplicates/trash/job"

func TestQueuedDuplicateMoveOutlivesRequest(t *testing.T) {
	workspace, mux := testLibrary(t)
	group, body := queueCopies(t, workspace, duplicateTrashPathLimit+1)
	request(t, mux, http.MethodPost, "/api/duplicates/trash", string(body), http.StatusBadRequest)
	request(t, mux, http.MethodGet, duplicateJobURL, "", http.StatusNoContent)

	func() {
		// Keep the worker waiting until after the HTTP request ends.
		workspace.Mu.Lock()
		defer workspace.Mu.Unlock()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequestWithContext(ctx, http.MethodPost, duplicateJobURL, bytes.NewReader(body)))
		if response.Code != http.StatusAccepted {
			t.Fatalf("queue response: %d %s", response.Code, response.Body)
		}
		request(t, mux, http.MethodPost, duplicateJobURL, string(body), http.StatusConflict)
	}()

	status := waitForDuplicateJob(t, mux)
	if status.State != "done" || status.Total != len(group.Remove) || status.Moved != status.Total || status.Verified != status.Total {
		t.Fatalf("move did not finish: %+v", status)
	}
	files, err := fs.ReadDir(workspace.Root.FS(), "files")
	if err != nil || len(files) != 1 || files[0].Name() != group.Keep {
		t.Fatalf("expected only the keeper: %v %v", files, err)
	}
	trash, err := fs.ReadDir(workspace.Root.FS(), "trash")
	if err != nil || len(trash) != status.Total {
		t.Fatalf("expected %d copies in Trash, got %d: %v", status.Total, len(trash), err)
	}
}

func TestQueuedDuplicateMoveRechecksKeeperInNextBatch(t *testing.T) {
	workspace, _ := testLibrary(t)
	group, body := queueCopies(t, workspace, duplicateBatchPaths)
	mux := http.NewServeMux()
	checks := 0
	t.Cleanup(Register(mux, func(*http.Request) *storage.Workspace { return workspace }, func(*http.Request) func() bool {
		return func() bool {
			checks++
			if checks == 3 {
				// Simulate a direct edit after the first batch moved its files.
				if err := workspace.Root.WriteFile("files/"+group.Keep, []byte("changed"), 0600); err != nil {
					t.Error(err)
				}
			}
			return true
		}
	}))
	request(t, mux, http.MethodPost, duplicateJobURL, string(body), http.StatusAccepted)
	status := waitForDuplicateJob(t, mux)
	_, changedMessage := trashMoveProblem(errDuplicateChanged)
	if status.State != "stopped" || status.Moved != 1 || status.Total != duplicateBatchPaths || status.Error != changedMessage {
		t.Fatalf("move should stop after the first batch: %+v", status)
	}
	if _, err := workspace.Root.Stat("files/" + group.Remove[0]); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("first copy should have moved: %v", err)
	}
	if _, err := workspace.Root.Stat("files/" + group.Remove[len(group.Remove)-1]); err != nil {
		t.Fatalf("last copy should remain: %v", err)
	}
}

func TestCancelDuplicateMoveWhileWaitingForVault(t *testing.T) {
	workspace, mux := testLibrary(t)
	group, body := queueCopies(t, workspace, 2)
	workspace.Mu.Lock()
	defer workspace.Mu.Unlock()
	request(t, mux, http.MethodPost, duplicateJobURL, string(body), http.StatusAccepted)
	waiting := waitForDuplicateState(t, mux, func(status duplicateTrashJobStatus) bool { return status.Phase == "waiting" })
	request(t, mux, http.MethodDelete, duplicateJobURL+"/other-job", "", http.StatusNotFound)
	request(t, mux, http.MethodDelete, duplicateJobURL+"/"+waiting.ID, "", http.StatusOK)
	status := waitForDuplicateJob(t, mux)
	if status.State != "canceled" || status.Moved != 0 {
		t.Fatalf("expected cancellation while the lock is held: %+v", status)
	}
	if _, err := workspace.Root.Stat("files/" + group.Remove[0]); err != nil {
		t.Fatalf("the copy should remain in Files: %v", err)
	}
}

func TestCancelPendingDuplicateMoveIsScopedToItsVault(t *testing.T) {
	first, _ := testLibrary(t)
	second, _ := testLibrary(t)
	_, firstBody := queueCopies(t, first, 1)
	group, secondBody := queueCopies(t, second, 1)
	mux := http.NewServeMux()
	t.Cleanup(Register(mux, func(r *http.Request) *storage.Workspace {
		if r.URL.Query().Has("second") {
			return second
		}
		return first
	}, nil))
	first.Mu.Lock()
	defer first.Mu.Unlock()
	request(t, mux, http.MethodPost, duplicateJobURL, string(firstBody), http.StatusAccepted)
	request(t, mux, http.MethodPost, duplicateJobURL+"?second", string(secondBody), http.StatusAccepted)
	response := request(t, mux, http.MethodGet, duplicateJobURL+"?second", "", http.StatusOK)
	var pending duplicateTrashJobStatus
	if err := json.Unmarshal(response.Body.Bytes(), &pending); err != nil || pending.State != "queued" {
		t.Fatalf("second job should be waiting: %s, %v", response.Body, err)
	}
	url := duplicateJobURL + "/" + pending.ID
	request(t, mux, http.MethodDelete, url, "", http.StatusNotFound)
	response = request(t, mux, http.MethodDelete, url+"?second", "", http.StatusOK)
	var canceled duplicateTrashJobStatus
	if err := json.Unmarshal(response.Body.Bytes(), &canceled); err != nil || canceled.State != "canceled" || canceled.Moved != 0 {
		t.Fatalf("pending job should stop immediately: %s, %v", response.Body, err)
	}
	if _, err := second.Root.Stat("files/" + group.Remove[0]); err != nil {
		t.Fatalf("the copy should remain in Files: %v", err)
	}
}

func TestCancelDuplicateMovePreservesFirstMove(t *testing.T) {
	workspace, _ := testLibrary(t)
	group, body := queueCopies(t, workspace, 3)
	mux := http.NewServeMux()
	checks := 0
	nextBatch := make(chan struct{})
	cancelled := make(chan struct{})
	defer close(cancelled)
	t.Cleanup(Register(mux, func(*http.Request) *storage.Workspace { return workspace }, func(*http.Request) func() bool {
		return func() bool {
			checks++
			if checks == 3 {
				close(nextBatch)
				<-cancelled
			}
			return true
		}
	}))
	response := request(t, mux, http.MethodPost, duplicateJobURL, string(body), http.StatusAccepted)
	var job duplicateTrashJobStatus
	if err := json.Unmarshal(response.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	select {
	case <-nextBatch:
	case <-time.After(10 * time.Second):
		t.Fatal("first copy was not moved")
	}
	request(t, mux, http.MethodDelete, duplicateJobURL+"/"+job.ID, "", http.StatusOK)
	cancelled <- struct{}{}
	status := waitForDuplicateJob(t, mux)
	if status.State != "canceled" || status.Moved != 1 || status.Verified != 1 {
		t.Fatalf("expected just the first copy to move before cancellation: %+v", status)
	}
	trash, err := fs.ReadDir(workspace.Root.FS(), "trash")
	if err != nil || len(trash) != 1 {
		t.Fatalf("expected one recoverable copy: %v %v", trash, err)
	}
	for _, remaining := range append([]string{group.Keep}, group.Remove[1:]...) {
		if _, err := workspace.Root.Stat("files/" + remaining); err != nil {
			t.Fatalf("%s should remain in Files: %v", remaining, err)
		}
	}
}

func queueCopies(t *testing.T, workspace *storage.Workspace, copies int) (removalGroup, []byte) {
	t.Helper()
	contents := []byte("duplicate contents")
	group := removalGroup{Hash: fmt.Sprintf("%x", sha256.Sum256(contents)), Keep: "keeper.txt", Remove: make([]string, copies)}
	if err := workspace.Root.WriteFile("files/"+group.Keep, contents, 0600); err != nil {
		t.Fatal(err)
	}
	for i := range group.Remove {
		name := fmt.Sprintf("copy-%04d.txt", i)
		if err := workspace.Root.WriteFile("files/"+name, contents, 0600); err != nil {
			t.Fatal(err)
		}
		group.Remove[i] = name
	}
	body, err := json.Marshal(map[string][]removalGroup{"groups": {group}})
	if err != nil {
		t.Fatal(err)
	}
	return group, body
}

func waitForDuplicateJob(t *testing.T, mux http.Handler) duplicateTrashJobStatus {
	t.Helper()
	return waitForDuplicateState(t, mux, func(status duplicateTrashJobStatus) bool { return !status.active() })
}

func waitForDuplicateState(t *testing.T, mux http.Handler, ready func(duplicateTrashJobStatus) bool) duplicateTrashJobStatus {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		response := request(t, mux, http.MethodGet, duplicateJobURL, "", http.StatusOK)
		var status duplicateTrashJobStatus
		if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		if ready(status) {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for the move: %+v", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
