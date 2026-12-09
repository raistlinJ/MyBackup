// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"iter"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"mybackup/internal/storage"
)

const (
	duplicateJobPathLimit = 100000
	duplicateJobBodyLimit = 16 << 20
	duplicateBatchPaths   = 16
	duplicateWaitingLimit = 8
)

type duplicateTrashJobStatus struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Total int    `json:"total"`
	Error string `json:"error,omitempty"`
	duplicateMoveProgress
}

func (s duplicateTrashJobStatus) active() bool {
	return s.State == "queued" || s.State == "running" || s.State == "canceling"
}

type duplicateMoveProgress struct {
	Phase     string `json:"phase,omitempty"`
	Moved     int    `json:"moved"`
	Verified  int    `json:"verified"`
	BytesRead int64  `json:"bytesRead"`
}

type duplicateMoveObserver struct {
	duplicateMoveProgress
	report     func(duplicateMoveProgress)
	lastReport time.Time
}

func (o *duplicateMoveObserver) setPhase(phase string) {
	if o == nil || o.Phase == phase {
		return
	}
	o.Phase = phase
	o.report(o.duplicateMoveProgress)
	o.lastReport = time.Now()
}

func (o *duplicateMoveObserver) reportProgress() {
	if time.Since(o.lastReport) >= 200*time.Millisecond {
		o.report(o.duplicateMoveProgress)
		o.lastReport = time.Now()
	}
}

type duplicateTrashJob struct {
	key       string
	workspace *storage.Workspace
	groups    []removalGroup
	allowed   func() bool
}

type duplicateTrashQueue struct {
	mu           sync.Mutex
	pending      []duplicateTrashJob
	cancelActive context.CancelFunc
	latest       map[string]duplicateTrashJobStatus
	running      bool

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
	if current.active() {
		q.mu.Unlock()
		errorJSON(w, http.StatusConflict, "A duplicate move is already queued or running for this account.")
		return
	}
	if q.ctx.Err() != nil || len(q.pending) >= duplicateWaitingLimit {
		q.mu.Unlock()
		errorJSON(w, http.StatusServiceUnavailable, "The duplicate move queue is unavailable. Try again shortly.")
		return
	}
	status := duplicateTrashJobStatus{ID: rand.Text(), State: "queued", Total: total}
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

func (h *handler) cancelDuplicateTrash(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	id := r.PathValue("id")
	key := workspace.Root.Name()
	q := h.trashQueue
	q.mu.Lock()
	status := q.latest[key]
	if id == "" || status.ID != id {
		q.mu.Unlock()
		errorJSON(w, http.StatusNotFound, "That duplicate move is no longer available.")
		return
	}
	switch status.State {
	case "queued":
		q.pending = slices.DeleteFunc(q.pending, func(job duplicateTrashJob) bool { return job.key == key })
		status.State = "canceled"
	case "running":
		q.cancelActive()
		status.State = "canceling"
	}
	q.latest[key] = status
	q.mu.Unlock()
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
		ctx, cancel := context.WithCancel(q.ctx)
		q.cancelActive = cancel
		status := q.latest[job.key]
		status.State = "running"
		q.latest[job.key] = status
		q.mu.Unlock()

		observer := &duplicateMoveObserver{report: func(progress duplicateMoveProgress) {
			q.mu.Lock()
			current := q.latest[job.key]
			current.duplicateMoveProgress = progress
			q.latest[job.key] = current
			q.mu.Unlock()
		}}
		var keeper verifiedKeeper
		var err error
		for batch := range duplicateTrashBatches(job.groups) {
			_, _, err = moveDuplicateBatch(ctx, job.workspace, batch, job.allowed, observer, &keeper)
			if err != nil {
				break
			}
		}
		cancel()
		status.duplicateMoveProgress = observer.duplicateMoveProgress
		status.Phase = ""
		switch {
		case err == nil:
			status.State = "done"
		case errors.Is(err, context.Canceled) && q.ctx.Err() == nil:
			status.State = "canceled"
		default:
			log.Printf("queued duplicate move stopped after %d of %d files: %v", status.Moved, status.Total, err)
			_, status.Error = trashMoveProblem(err)
			status.State = "stopped"
		}
		q.mu.Lock()
		q.latest[job.key] = status
		q.cancelActive = nil
		q.mu.Unlock()
	}
}

// Each batch includes a keeper for every group it touches, even across splits.
func duplicateTrashBatches(groups []removalGroup) iter.Seq[[]removalGroup] {
	return func(yield func([]removalGroup) bool) {
		var batch []removalGroup
		paths := 0
		limit := 2 // Move the first verified copy without waiting to fill a batch.
		for _, group := range groups {
			for len(group.Remove) > 0 {
				if limit-paths < 2 {
					if !yield(batch) {
						return
					}
					batch = nil
					paths = 0
					limit = duplicateBatchPaths
				}
				n := min(len(group.Remove), limit-paths-1)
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
