// Copyright © 2026 Jaime C. Acosta

package library

import (
	"net/http"
	"strconv"
)

// ShareDownloads tracks native attachment responses for the guest who started them.
type ShareDownloads struct{ jobs zipProgressStore }

func (downloads *ShareDownloads) Status(w http.ResponseWriter, r *http.Request, session string) {
	job := downloads.jobs.find(r.PathValue("transfer"), downloadScope{session: session})
	if job == nil {
		errorJSON(w, http.StatusNotFound, "This download is unavailable.")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	jsonResponse(w, job.snapshot())
}

func (downloads *ShareDownloads) Track(w http.ResponseWriter, r *http.Request, session string, download http.HandlerFunc) {
	id := r.URL.Query().Get("progress")
	// The browser can always download the attachment even when tracking is unavailable.
	if len(id) != 32 || !isHex(id) || r.Method == http.MethodHead || r.Header.Get("Range") != "" {
		download(w, r)
		return
	}
	job := downloads.jobs.add(id, downloadScope{session: session})
	if job == nil {
		download(w, r)
		return
	}
	ctx, ok := job.start(r.Context())
	if !ok {
		download(w, r)
		return
	}
	defer job.finish(ctx)
	writer := &shareDownloadResponse{zipProgressResponse: zipProgressResponse{ResponseWriter: w}, job: job}
	download(writer, r.WithContext(ctx))
	status := job.snapshot()
	if ctx.Err() == nil && writer.success && !writer.failed &&
		(status.TotalBytes == 0 || status.BytesSent == status.TotalBytes) {
		job.complete()
	}
}

type shareDownloadResponse struct {
	zipProgressResponse
	job     *zipProgressJob
	started bool
	success bool
	failed  bool
}

func (w *shareDownloadResponse) WriteHeader(code int) {
	if w.started {
		return
	}
	w.started = true
	w.success = code == http.StatusOK
	if w.success {
		length, _ := strconv.ParseInt(w.Header().Get("Content-Length"), 10, 64)
		w.job.mu.Lock()
		w.job.status.State = "downloading"
		w.job.status.TotalBytes = max(0, length)
		w.job.mu.Unlock()
	}
	w.zipProgressResponse.WriteHeader(code)
}

func (w *shareDownloadResponse) Write(data []byte) (int, error) {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.zipProgressResponse.Write(data)
	w.failed = w.failed || err != nil || n != len(data)
	if w.success {
		w.job.mu.Lock()
		w.job.status.BytesSent += int64(n)
		w.job.mu.Unlock()
	}
	return n, err
}
