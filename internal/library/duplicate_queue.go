// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"encoding/json"
	"iter"
	"log"
	"net/http"
	"sync"

	"mybackup/internal/storage"
)

const (
	duplicateJobPathLimit = 100000
	duplicateJobBodyLimit = 16 << 20
	duplicateBatchPaths   = 256
	duplicateWaitingLimit = 8
)

type duplicateTrashJobStatus struct {
	ID    uint64 `json:"id"`
	State string `json:"state"`
	Total int    `json:"total"`
	Moved int    `json:"moved"`
	Error string `json:"error,omitempty"`
}

type duplicateTrashJob struct {
	key       string
	workspace *storage.Workspace
	groups    []removalGroup
	allowed   func() bool
}

type duplicateTrashQueue struct {
	mu      sync.Mutex
	pending []duplicateTrashJob
	latest  map[string]duplicateTrashJobStatus
	nextID  uint64
	running bool

	ctx    context.Context
	cancel context.CancelFunc
	worker sync.WaitGroup
}

func newDuplicateTrashQueue() *duplicateTrashQueue {
	ctx, cancel := context.WithCancel(context.Background())
	return &duplicateTrashQueue{ctx: ctx, cancel: cancel, latest: make(map[string]duplicateTrashJobStatus)}
}

func (q *duplicateTrashQueue) stop() {
	q.mu.Lock()
	q.cancel()
	q.pending = nil
	q.mu.Unlock()
	q.worker.Wait()
}

func (h *handler) queueDuplicateTrash(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	var request struct {
		Groups []removalGroup `json:"groups"`
	}
	if !decodeJSONLimit(w, r, &request, duplicateJobBodyLimit) {
		return
	}
	if problem := duplicateRemovalProblem(request.Groups, duplicateJobPathLimit); problem != "" {
		errorJSON(w, http.StatusBadRequest, problem)
		return
	}
	total := 0
	for _, group := range request.Groups {
		total += len(group.Remove)
	}
	job := duplicateTrashJob{key: workspace.Root.Name(), workspace: workspace, groups: request.Groups}
	if h.moveAccess != nil {
		job.allowed = h.moveAccess(r)
	}
	q := h.trashQueue
	q.mu.Lock()
	current := q.latest[job.key]
	if current.State == "queued" || current.State == "running" {
		q.mu.Unlock()
		errorJSON(w, http.StatusConflict, "A duplicate move is already queued or running for this account.")
		return
	}
	if q.ctx.Err() != nil || len(q.pending) >= duplicateWaitingLimit {
		q.mu.Unlock()
		errorJSON(w, http.StatusServiceUnavailable, "The duplicate move queue is unavailable. Try again shortly.")
		return
	}
	q.nextID++
	status := duplicateTrashJobStatus{ID: q.nextID, State: "queued", Total: total}
	q.latest[job.key] = status
	q.pending = append(q.pending, job)
	if !q.running {
		q.running = true
		q.worker.Go(q.run)
	}
	q.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(status)
}

func (h *handler) duplicateTrashStatus(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	q := h.trashQueue
	q.mu.Lock()
	status, exists := q.latest[workspace.Root.Name()]
	q.mu.Unlock()
	if !exists {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	jsonResponse(w, status)
}

func (q *duplicateTrashQueue) run() {
	for {
		q.mu.Lock()
		if len(q.pending) == 0 || q.ctx.Err() != nil {
			q.running = false
			q.mu.Unlock()
			return
		}
		job := q.pending[0]
		q.pending[0] = duplicateTrashJob{}
		q.pending = q.pending[1:]
		status := q.latest[job.key]
		status.State = "running"
		q.latest[job.key] = status
		q.mu.Unlock()

		for batch := range duplicateTrashBatches(job.groups) {
			_, moved, err := moveDuplicateBatch(q.ctx, job.workspace, batch, job.allowed)
			status.Moved += moved
			if err != nil {
				log.Printf("queued duplicate move stopped after %d of %d files: %v", status.Moved, status.Total, err)
				_, status.Error = trashMoveProblem(err)
				status.State = "stopped"
			} else if status.Moved == status.Total {
				status.State = "done"
			}
			q.mu.Lock()
			q.latest[job.key] = status
			q.mu.Unlock()
			if err != nil {
				break
			}
		}
	}
}

// Each batch includes a keeper for every group it touches, even across splits.
func duplicateTrashBatches(groups []removalGroup) iter.Seq[[]removalGroup] {
	return func(yield func([]removalGroup) bool) {
		var batch []removalGroup
		paths := 0
		for _, group := range groups {
			for len(group.Remove) > 0 {
				if duplicateBatchPaths-paths < 2 {
					if !yield(batch) {
						return
					}
					batch = nil
					paths = 0
				}
				n := min(len(group.Remove), duplicateBatchPaths-paths-1)
				batch = append(batch, removalGroup{Hash: group.Hash, Keep: group.Keep, Remove: group.Remove[:n]})
				paths += n + 1
				group.Remove = group.Remove[n:]
			}
		}
		if len(batch) > 0 {
			yield(batch)
		}
	}
}
