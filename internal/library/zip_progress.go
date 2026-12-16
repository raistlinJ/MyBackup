// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"crypto/rand"
	"net/http"
	"sync"
	"time"

	"mybackup/internal/storage"
)

const zipProgressLifetime = 2 * time.Minute

type zipProgressStatus struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	Total      int    `json:"total"`
	Processed  int    `json:"processed"`
	Originals  int    `json:"originals"`
	Current    string `json:"current,omitempty"`
	BytesSent  int64  `json:"bytesSent,omitempty"`
	TotalBytes int64  `json:"totalBytes,omitempty"`
}

type downloadScope struct {
	workspace *storage.Workspace
	session   string
}

type zipProgressJob struct {
	owner  downloadScope
	mu     sync.Mutex
	status zipProgressStatus
	expiry time.Time
	cancel context.CancelFunc
}

type zipProgressStore struct {
	mu   sync.Mutex
	jobs map[string]*zipProgressJob
}

// A tracked download reports preparation errors through the queue. A 204 keeps
// the native form submission from replacing the page with an error response.
type zipProgressResponse struct {
	http.ResponseWriter
	suppressed bool
}

func (w *zipProgressResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *zipProgressResponse) WriteHeader(status int) {
	if status >= 400 {
		w.suppressed = true
		status = http.StatusNoContent
		w.Header().Del("Content-Type")
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *zipProgressResponse) Write(data []byte) (int, error) {
	if w.suppressed {
		return len(data), nil
	}
	return w.ResponseWriter.Write(data)
}

func (h *handler) createZIPProgress(w http.ResponseWriter, r *http.Request) {
	owner := h.workspace(r)
	if owner == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	job := h.zipProgress.add(rand.Text(), downloadScope{workspace: owner})
	if job == nil {
		errorJSON(w, http.StatusServiceUnavailable, "The ZIP download queue is busy. Try again shortly.")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	jsonResponse(w, job.snapshot())
}

func (store *zipProgressStore) add(id string, owner downloadScope) *zipProgressJob {
	store.mu.Lock()
	defer store.mu.Unlock()
	now := time.Now()
	for id, job := range store.jobs {
		if job.expired(now) {
			delete(store.jobs, id)
		}
	}
	if len(store.jobs) >= 256 || store.jobs[id] != nil {
		return nil
	}
	if store.jobs == nil {
		store.jobs = make(map[string]*zipProgressJob)
	}
	status := zipProgressStatus{ID: id, State: "waiting"}
	job := &zipProgressJob{owner: owner, status: status, expiry: now.Add(zipProgressLifetime)}
	store.jobs[id] = job
	return job
}

func (store *zipProgressStore) find(id string, owner downloadScope) *zipProgressJob {
	store.mu.Lock()
	defer store.mu.Unlock()
	job := store.jobs[id]
	if job == nil || job.owner != owner || job.expired(time.Now()) {
		return nil
	}
	return job
}

func (job *zipProgressJob) expired(now time.Time) bool {
	job.mu.Lock()
	defer job.mu.Unlock()
	return !job.expiry.IsZero() && !job.expiry.After(now)
}

func (h *handler) getZIPProgress(w http.ResponseWriter, r *http.Request) {
	job := h.zipProgress.find(r.PathValue("id"), downloadScope{workspace: h.workspace(r)})
	if job == nil {
		errorJSON(w, http.StatusNotFound, "This ZIP download is unavailable.")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	jsonResponse(w, job.snapshot())
}

func (job *zipProgressJob) snapshot() zipProgressStatus {
	job.mu.Lock()
	defer job.mu.Unlock()
	return job.status
}

func (h *handler) deleteZIPProgress(w http.ResponseWriter, r *http.Request) {
	store := &h.zipProgress
	owner := downloadScope{workspace: h.workspace(r)}
	store.mu.Lock()
	id := r.PathValue("id")
	if job := store.jobs[id]; job != nil && job.owner == owner {
		job.mu.Lock()
		if job.cancel != nil {
			job.cancel()
		}
		job.status.State = "canceled"
		job.mu.Unlock()
		delete(store.jobs, id)
	}
	store.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (job *zipProgressJob) start(parent context.Context) (context.Context, bool) {
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.status.State != "waiting" || !job.expiry.After(time.Now()) {
		return nil, false
	}
	ctx, cancel := context.WithCancel(parent)
	job.cancel = cancel
	job.expiry = time.Time{}
	job.status.State = "scanning"
	return ctx, true
}

func (job *zipProgressJob) finish(ctx context.Context) {
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.status.State != "completed" {
		job.status.State = "failed"
		if ctx.Err() != nil {
			job.status.State = "canceled"
		}
	}
	job.status.Current = ""
	job.expiry = time.Now().Add(zipProgressLifetime)
	job.cancel()
	job.cancel = nil
}

func (job *zipProgressJob) startArchive(total int) {
	job.mu.Lock()
	defer job.mu.Unlock()
	job.status.State, job.status.Total = "archiving", total
}

func (job *zipProgressJob) startPhoto(name string) {
	if job == nil {
		return
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	job.status.Current = name
}

func (job *zipProgressJob) finishPhoto(original bool) {
	if job == nil {
		return
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	job.status.Processed++
	job.status.Total = max(job.status.Total, job.status.Processed)
	if original {
		job.status.Originals++
	}
	job.status.Current = ""
}

func (job *zipProgressJob) complete() {
	if job == nil {
		return
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	job.status.State = "completed"
	job.status.Total = job.status.Processed
}
