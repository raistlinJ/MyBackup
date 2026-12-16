// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os/exec"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"mybackup/internal/storage"
)

type handler struct {
	workspace        func(*http.Request) *storage.Workspace
	ffmpeg           string
	heifConverter    string
	workers          chan struct{}
	scans            chan struct{}
	cache            thumbnailCache
	fullSizeCache    thumbnailCache
	mediaIndex       *mediaIndex
	descriptionIndex *descriptionIndex
	trashQueue       *duplicateTrashQueue
	zipProgress      zipProgressStore
	moveAccess       func(*http.Request) func() bool
}

// Register adds the library routes to a mux behind the caller's authentication middleware.
// The returned function stops queued moves before the caller closes its workspaces.
func Register(mux *http.ServeMux, workspace func(*http.Request) *storage.Workspace, moveAccess func(*http.Request) func() bool) func() {
	return RegisterWithIndexes(mux, workspace, moveAccess, BackgroundIndexes{})
}

type BackgroundIndexes struct {
	DataDir           string
	VisitSFTP         func(context.Context, func(*storage.Workspace))
	VisitDescriptions func(context.Context, func(*storage.Workspace))
}

func newPreviewHandler() *handler {
	ffmpeg, _ := exec.LookPath("ffmpeg")
	heifConverter, _ := exec.LookPath("heif-thumbnailer")
	if heifConverter == "" && runtime.GOOS == "darwin" {
		heifConverter = "/usr/bin/sips"
	}
	return &handler{
		ffmpeg: ffmpeg, heifConverter: heifConverter, workers: make(chan struct{}, 2),
		fullSizeCache: thumbnailCache{maxBytes: 64 << 20},
	}
}

// RegisterWithIndexes runs background work independently of browser sessions.
func RegisterWithIndexes(mux *http.ServeMux, workspace func(*http.Request) *storage.Workspace, moveAccess func(*http.Request) func() bool, indexes BackgroundIndexes) func() {
	h := newPreviewHandler()
	h.workspace = workspace
	h.scans = make(chan struct{}, 2)
	h.mediaIndex = newMediaIndex()
	h.trashQueue = newDuplicateTrashQueue()
	h.moveAccess = moveAccess
	mux.HandleFunc("GET /api/files", h.files)
	mux.HandleFunc("GET /api/files/selection", h.fileSelection)
	mux.HandleFunc("POST /api/files/download", func(w http.ResponseWriter, r *http.Request) {
		h.downloadSelection(w, r, true)
	})
	mux.HandleFunc("POST /api/download", func(w http.ResponseWriter, r *http.Request) {
		h.downloadSelection(w, r, false)
	})
	mux.HandleFunc("POST /api/download/progress", h.createZIPProgress)
	mux.HandleFunc("GET /api/download/progress/{id}", h.getZIPProgress)
	mux.HandleFunc("DELETE /api/download/progress/{id}", h.deleteZIPProgress)
	mux.HandleFunc("POST /api/files/trash", h.trashFiles)
	mux.HandleFunc("GET /api/media", h.media)
	mux.HandleFunc("GET /api/media/timeline", h.mediaTimeline)
	mux.HandleFunc("GET /api/media/month", h.mediaMonth)
	mux.HandleFunc("POST /api/media/matches", h.mediaMatches)
	mux.HandleFunc("GET /api/media/selection", h.mediaMonthSelection)
	mux.HandleFunc("GET /api/changes", h.changes)
	mux.HandleFunc("GET /api/file", h.download)
	mux.HandleFunc("GET /api/file/info", h.fileInfo)
	mux.HandleFunc("HEAD /api/file/checksum", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/file/checksum", h.fileChecksum)
	mux.HandleFunc("GET /api/preview", h.preview)
	mux.HandleFunc("GET /api/thumb", h.thumbnail)
	mux.HandleFunc("GET /api/duplicates", h.duplicates)
	mux.HandleFunc("POST /api/duplicates/trash", h.trashDuplicates)
	mux.HandleFunc("GET /api/duplicates/trash/job", h.duplicateTrashStatus)
	mux.HandleFunc("POST /api/duplicates/trash/job", h.queueDuplicateTrash)
	mux.HandleFunc("DELETE /api/duplicates/trash/job/{id}", h.cancelDuplicateTrash)
	mux.HandleFunc("GET /api/trash", h.trash)
	mux.HandleFunc("POST /api/trash/restore", h.restore)
	mux.HandleFunc("DELETE /api/trash", h.purge)
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	if indexes.DataDir != "" && indexes.VisitDescriptions != nil {
		var err error
		h.descriptionIndex, err = openDescriptionIndex(ctx, indexes.DataDir)
		if err == nil {
			workers.Go(func() { h.descriptionIndex.run(ctx, h, indexes.VisitDescriptions) })
		} else {
			log.Printf("open description index: %v", err)
		}
		h.descriptionRoutes(mux)
	}
	if indexes.VisitSFTP != nil {
		workers.Go(func() {
			for {
				indexes.VisitSFTP(ctx, func(w *storage.Workspace) {
					if _, err := h.mediaIndex.forWorkspace(w).snapshot(ctx, h, false); err != nil && ctx.Err() == nil {
						log.Printf("refresh SFTP library index: %v", err)
					}
				})
				timer := time.NewTimer(time.Minute)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		})
	}
	return func() { cancel(); workers.Wait(); h.trashQueue.stop() }
}

type entry struct {
	Path             string    `json:"path"`
	Name             string    `json:"name"`
	Kind             string    `json:"kind"`
	Size             int64     `json:"size"`
	Modified         time.Time `json:"modified"`
	Version          string    `json:"version"`
	MIME             string    `json:"mime,omitempty"`
	Previewable      bool      `json:"previewable,omitempty"`
	ConvertedPreview bool      `json:"convertedPreview,omitempty"`
}

type pathSelection struct {
	Paths []string `json:"paths"`
}

func fileVersion(info fs.FileInfo) string {
	version := strconv.FormatInt(info.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(changeTime(info), 36)
	if storage.RemoteFileInfo(info) {
		version += "-" + strconv.FormatInt(info.Size(), 36)
	}
	return version
}

func (h *handler) entry(name string, info fs.FileInfo) entry {
	item := entry{Path: name, Name: path.Base(name), Kind: "file", Size: info.Size(), Modified: info.ModTime().UTC(), Version: fileVersion(info)}
	if info.IsDir() {
		item.Kind = "folder"
		item.Size = 0
	} else if media := mediaFor(name); media.kind != "" {
		item.Kind = media.kind
		item.MIME = media.mime
		item.Previewable = media.inline || h.canRenderImage(media)
		item.ConvertedPreview = media.needsConvertedPreview()
	} else {
		item.Previewable = textPreviewSupported(name)
	}
	return item
}

func (h *handler) changes(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	if workspace.Root.IsRemote() {
		if _, err := h.mediaIndex.forWorkspace(workspace).snapshot(r.Context(), h, false); err != nil {
			fileError(w, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	jsonResponse(w, struct {
		Revision string `json:"revision"`
	}{workspaceRevision(workspace)})
}

func workspaceRevision(workspace *storage.Workspace) string {
	return strconv.FormatUint(workspace.Revision(), 10)
}

func (h *handler) withFiles(w http.ResponseWriter, r *http.Request) (*storage.Root, bool) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return nil, false
	}
	root, err := workspace.Root.OpenRoot("files")
	if err != nil {
		fileError(w, err)
		return nil, false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return root, true
}

func relativePath(value string, rootAllowed bool) (string, bool) {
	if value == "" && rootAllowed {
		return ".", true
	}
	return value, !storage.IsSFTPIndexMetadata(value) && value != "." && fs.ValidPath(value) && !strings.ContainsRune(value, 0)
}

// statPath excludes symbolic links and non-file entries, including in parent directories.
func statPath(root *storage.Root, name string) (fs.FileInfo, error) {
	if root.IsRemote() {
		return root.Lstat(name)
	} // The SFTP adapter already checks each ancestor.
	parts := strings.Split(name, "/")
	for index := range parts {
		part := strings.Join(parts[:index+1], "/")
		info, err := root.Lstat(part)
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return nil, fs.ErrNotExist
		}
		if index == len(parts)-1 {
			return info, nil
		}
		if !info.IsDir() {
			return nil, fs.ErrNotExist
		}
	}
	return nil, fs.ErrNotExist
}

func openRegular(root *storage.Root, name string) (storage.File, fs.FileInfo, error) {
	before, err := statPath(root, name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, fs.ErrNotExist
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil && !storage.SameFile(before, info) {
		err = fs.ErrNotExist
	}
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file, info, nil
}

func fileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		errorJSON(w, http.StatusNotFound, "That file or folder could not be found.")
	case errors.Is(err, fs.ErrPermission):
		errorJSON(w, http.StatusForbidden, "That file or folder is unavailable.")
	default:
		errorJSON(w, http.StatusInternalServerError, "The storage operation failed.")
	}
}

func jsonResponse(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}

func errorJSON(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	return decodeJSONLimit(w, r, value, 1<<20)
}

func decodeJSONLimit(w http.ResponseWriter, r *http.Request, value any, byteLimit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, byteLimit))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		errorJSON(w, http.StatusBadRequest, "The request body is invalid.")
		return false
	}
	return true
}

func pagination(r *http.Request) (int, int) {
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 {
		limit = 60
	}
	return max(0, offset), min(limit, 200)
}

func paginated(w http.ResponseWriter, r *http.Request, items []entry, revision string) {
	offset, limit := pagination(r)
	if r.URL.Query().Get("clamp") == "1" && offset >= len(items) {
		offset = max(0, len(items)-1) / limit * limit
	}
	start := min(offset, len(items))
	end := start + min(limit, len(items)-start)
	jsonResponse(w, struct {
		Items    []entry `json:"items"`
		Total    int     `json:"total"`
		Offset   int     `json:"offset"`
		Limit    int     `json:"limit"`
		Revision string  `json:"revision"`
	}{items[start:end], len(items), offset, limit, revision})
}
