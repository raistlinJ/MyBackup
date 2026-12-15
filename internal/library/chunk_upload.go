// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"crypto/sha256"
	"encoding"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"mybackup/internal/storage"
)

const (
	chunkUploadIDHeader = "X-MyBackup-Upload-ID"
	uploadChunkBytes    = 16 << 20
)

type chunkUploadContextKey struct{}

// ChunkUploads holds staged uploads between authenticated requests.
type ChunkUploads struct {
	mu   sync.Mutex
	jobs map[string]*chunkUpload
}

type chunkUpload struct {
	mu       sync.Mutex
	id       string
	owner    *storage.Workspace
	url      string
	total    int64
	offset   int64
	target   uploadTarget
	stage    *preparedUpload
	digest   hash.Hash
	info     fs.FileInfo
	complete bool
	closed   bool
	expires  time.Time
	timer    *time.Timer
}

func (uploads *ChunkUploads) Context(ctx context.Context) context.Context {
	return context.WithValue(ctx, chunkUploadContextKey{}, uploads)
}

func (uploads *ChunkUploads) put(w http.ResponseWriter, r *http.Request, owner *storage.Workspace, target uploadTarget, stillAllowed func() bool) (string, bool) {
	id := r.Header.Get(chunkUploadIDHeader)
	_, idErr := hex.DecodeString(id)
	total, totalErr := strconv.ParseInt(r.Header.Get("X-MyBackup-Upload-Length"), 10, 64)
	offset, offsetErr := strconv.ParseInt(r.Header.Get("X-MyBackup-Upload-Offset"), 10, 64)
	length, lengthErr := strconv.ParseInt(r.Header.Get("X-MyBackup-Chunk-Length"), 10, 64)
	if idErr != nil || len(id) != 32 || totalErr != nil || offsetErr != nil || lengthErr != nil ||
		total <= 0 || offset < 0 || offset > total || length <= 0 || length > total-offset ||
		(r.ContentLength >= 0 && r.ContentLength != length) {
		errorJSON(w, http.StatusBadRequest, "The upload chunk is invalid.")
		return "", false
	}
	if length > uploadChunkBytes {
		errorJSON(w, http.StatusRequestEntityTooLarge, "Send a smaller upload chunk.")
		return "", false
	}

	job := uploads.findOrStart(id, owner, r.URL.RequestURI(), total, offset)
	if job == nil {
		errorJSON(w, http.StatusConflict, "The upload expired. Select the file to start again.")
		return "", false
	}
	job.mu.Lock()
	defer job.mu.Unlock()
	if job.closed || job.owner != owner || job.url != r.URL.RequestURI() || job.total != total {
		errorJSON(w, http.StatusConflict, "The upload does not match this request.")
		return "", false
	}
	defer uploads.refresh(job)

	if !stillAllowed() {
		uploads.remove(job)
		errorJSON(w, http.StatusUnauthorized, "Sign in to continue.")
		return "", false
	}
	if job.complete {
		if !discardUploadChunk(w, r, length) {
			return "", false
		}
		if r.Header.Get(contentSHA256Header) != "" {
			w.Header().Set(contentSHA256Header, hex.EncodeToString(job.digest.Sum(nil)))
		}
		return job.target.name, true
	}
	if job.stage == nil {
		job.stage = prepareUpload(w, r, owner, target, stillAllowed)
		if job.stage == nil {
			uploads.remove(job)
			return "", false
		}
		job.target = target
		job.digest = sha256.New()
	}
	switch {
	case offset == job.offset:
		if !uploads.writeChunk(w, r, job, length) {
			return "", false
		}
	case offset+length > job.offset:
		errorJSON(w, http.StatusConflict, "This upload chunk arrived out of order.")
		return "", false
	default:
		if !discardUploadChunk(w, r, length) {
			return "", false
		}
	}
	if job.offset < total {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(struct {
			Offset int64 `json:"offset"`
		}{job.offset})
		return "", false
	}
	return uploads.commit(w, r, job, stillAllowed)
}

func (uploads *ChunkUploads) findOrStart(id string, owner *storage.Workspace, url string, total, offset int64) *chunkUpload {
	uploads.mu.Lock()
	defer uploads.mu.Unlock()
	job := uploads.jobs[id]
	if job == nil && offset == 0 {
		if uploads.jobs == nil {
			uploads.jobs = make(map[string]*chunkUpload)
		}
		job = &chunkUpload{id: id, owner: owner, url: url, total: total}
		uploads.jobs[id] = job
	}
	return job
}

func readUploadChunk(w http.ResponseWriter, r *http.Request, length int64, output io.Writer) (int64, error) {
	controller := http.NewResponseController(w)
	renew := func() { _ = controller.SetReadDeadline(time.Now().Add(uploadReadIdleTimeout)) }
	renew()
	defer controller.SetReadDeadline(time.Time{})
	body := contextReader{ctx: r.Context(), input: r.Body, onRead: func(n int) {
		if n > 0 {
			renew()
		}
	}}
	return io.Copy(output, io.LimitReader(body, length+1))
}

func discardUploadChunk(w http.ResponseWriter, r *http.Request, length int64) bool {
	read, err := readUploadChunk(w, r, length, io.Discard)
	return checkUploadChunk(w, r, length, read, err)
}

func checkUploadChunk(w http.ResponseWriter, r *http.Request, length, read int64, err error) bool {
	if err != nil || read != length {
		if r.Context().Err() == nil {
			if os.IsTimeout(err) || errors.Is(err, io.ErrUnexpectedEOF) || read < length {
				errorJSON(w, http.StatusRequestTimeout, "The upload chunk was incomplete. Try again.")
			} else {
				errorJSON(w, http.StatusBadRequest, "The upload chunk was invalid.")
			}
		}
		return false
	}
	return r.Context().Err() == nil
}

type chunkFileWriter struct {
	io.Writer
	err error
}

func (writer *chunkFileWriter) Write(data []byte) (int, error) {
	n, err := writer.Writer.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	writer.err = err
	return n, err
}

func (uploads *ChunkUploads) writeChunk(w http.ResponseWriter, r *http.Request, job *chunkUpload, length int64) bool {
	file := job.stage.file
	// Preserve the acknowledged file and checksum so an interrupted chunk can be sent again.
	checkpoint, err := job.digest.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		uploads.remove(job)
		fileError(w, err)
		return false
	}
	writer := &chunkFileWriter{Writer: file}
	read, err := readUploadChunk(w, r, length, io.MultiWriter(writer, job.digest))
	if err == nil && read == length && r.Context().Err() == nil {
		job.offset += length
		return true
	}
	if err := file.Truncate(job.offset); err != nil {
		uploads.remove(job)
	} else if _, err := file.Seek(job.offset, io.SeekStart); err != nil {
		uploads.remove(job)
	} else if err := job.digest.(encoding.BinaryUnmarshaler).UnmarshalBinary(checkpoint); err != nil {
		uploads.remove(job)
	}
	if writer.err == nil {
		return checkUploadChunk(w, r, length, read, err)
	}
	if r.Context().Err() == nil {
		if errors.Is(writer.err, unix.EFBIG) {
			w.Header().Set("X-MyBackup-Storage-Limit", "1")
			errorJSON(w, http.StatusRequestEntityTooLarge, "The server’s storage rejected the file size.")
		} else {
			fileError(w, writer.err)
		}
	}
	return false
}

func (uploads *ChunkUploads) commit(w http.ResponseWriter, r *http.Request, job *chunkUpload, stillAllowed func() bool) (string, bool) {
	checksum := hex.EncodeToString(job.digest.Sum(nil))
	if expected := r.Header.Get(contentSHA256Header); expected != "" && !strings.EqualFold(checksum, expected) {
		uploads.remove(job)
		errorJSON(w, http.StatusBadRequest, "The uploaded copy did not match the original.")
		return "", false
	}
	stage := job.stage
	if job.info == nil {
		file := stage.file
		err := file.Sync()
		if err == nil {
			job.info, err = file.Stat()
			if err == nil && (!job.info.Mode().IsRegular() || job.info.Size() != job.total) {
				err = io.ErrShortWrite
			}
		}
		err = errors.Join(err, file.Close())
		stage.file = nil
		if err != nil {
			uploads.remove(job)
			fileError(w, err)
			return "", false
		}
	}
	if !commitStagedUpload(w, r, job.owner, stage.vault, job.target, stage.before, stage.stage, checksum, job.info, stillAllowed) {
		if r.Context().Err() == nil {
			uploads.remove(job)
		}
		return "", false
	}
	stage.close()
	job.stage = nil
	job.complete = true
	return job.target.name, true
}

// refresh and remove run with the upload's lock held.
func (uploads *ChunkUploads) refresh(job *chunkUpload) {
	if job.closed {
		return
	}
	lifetime := uploadReadIdleTimeout
	if job.complete {
		lifetime = 2 * time.Minute
	}
	job.expires = time.Now().Add(lifetime)
	if job.timer == nil {
		job.timer = time.AfterFunc(lifetime, func() {
			job.mu.Lock()
			defer job.mu.Unlock()
			if job.closed {
				return
			}
			if remaining := time.Until(job.expires); remaining > 0 {
				job.timer.Reset(remaining)
			} else {
				uploads.remove(job)
			}
		})
	}
}

func (uploads *ChunkUploads) remove(job *chunkUpload) {
	job.closed = true
	if job.timer != nil {
		job.timer.Stop()
	}
	if job.stage != nil {
		job.stage.close()
		job.stage = nil
	}
	uploads.mu.Lock()
	if uploads.jobs[job.id] == job {
		delete(uploads.jobs, job.id)
	}
	uploads.mu.Unlock()
}

func (uploads *ChunkUploads) Cancel(w http.ResponseWriter, r *http.Request, owner *storage.Workspace, _ func() bool) {
	uploads.mu.Lock()
	job := uploads.jobs[r.PathValue("id")]
	uploads.mu.Unlock()
	if job != nil && job.owner == owner {
		job.mu.Lock()
		uploads.remove(job)
		job.mu.Unlock()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (uploads *ChunkUploads) Close() {
	uploads.mu.Lock()
	jobs := make([]*chunkUpload, 0, len(uploads.jobs))
	for _, job := range uploads.jobs {
		jobs = append(jobs, job)
	}
	uploads.mu.Unlock()
	for _, job := range jobs {
		job.mu.Lock()
		uploads.remove(job)
		job.mu.Unlock()
	}
}
