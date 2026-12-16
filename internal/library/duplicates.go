// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"mybackup/internal/storage"
	"net/http"
	"sort"
	"time"
)

type duplicateGroup struct {
	Hash  string  `json:"hash"`
	Size  int64   `json:"size"`
	Files []entry `json:"files"`
}

type duplicateResults struct {
	Groups           []duplicateGroup `json:"groups"`
	FilesScanned     int              `json:"filesScanned"`
	SkippedFiles     int              `json:"skippedFiles"`
	ReclaimableBytes int64            `json:"reclaimableBytes"`
	Revision         string           `json:"revision"`
}

type duplicateScope struct {
	folder string
	from   time.Time
	until  time.Time
}

func scanScope(r *http.Request) (duplicateScope, bool) {
	query := r.URL.Query()
	result := duplicateScope{folder: "."}
	switch query.Get("scope") {
	case "all", "":
		return result, true
	case "folder":
		name, valid := relativePath(query.Get("folder"), true)
		result.folder = name
		return result, valid
	case "date":
		from, fromErr := time.Parse(time.DateOnly, query.Get("from"))
		to, toErr := time.Parse(time.DateOnly, query.Get("to"))
		result.from = from
		result.until = to.AddDate(0, 0, 1)
		return result, fromErr == nil && toErr == nil && !to.Before(from)
	default:
		return result, false
	}
}

func (h *handler) duplicates(w http.ResponseWriter, r *http.Request) {
	scope, valid := scanScope(r)
	if !valid {
		errorJSON(w, http.StatusBadRequest, "Select a valid folder or date range.")
		return
	}
	root, ok := h.withFiles(w, r)
	if !ok {
		return
	}
	defer root.Close()
	select {
	case <-r.Context().Done():
		return
	case h.scans <- struct{}{}:
	}
	defer func() { <-h.scans }()
	revision := workspaceRevision(h.workspace(r))
	result, err := h.scanDuplicates(r.Context(), root, scope)
	if err != nil {
		if r.Context().Err() == nil {
			fileError(w, err)
		}
		return
	}
	result.Revision = revision
	jsonResponse(w, result)
}

type candidate struct {
	name string
	info fs.FileInfo
}

func (h *handler) scanDuplicates(ctx context.Context, root *storage.Root, scope duplicateScope) (duplicateResults, error) {
	result := duplicateResults{Groups: make([]duplicateGroup, 0)}
	bySize := make(map[int64][]candidate)
	err := walkFiles(ctx, root, scope.folder, func(name string, file fs.DirEntry) error {
		info, err := file.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || (!scope.until.IsZero() && (info.ModTime().Before(scope.from) || !info.ModTime().Before(scope.until))) {
			return nil
		}
		result.FilesScanned++
		if hardlinked(info) {
			result.SkippedFiles++
			return nil
		}
		bySize[info.Size()] = append(bySize[info.Size()], candidate{name: name, info: info})
		return nil
	})
	if err != nil {
		return result, err
	}
	buffer := make([]byte, 256<<10)
	for size, candidates := range bySize {
		if len(candidates) < 2 {
			continue
		}
		byHash := make(map[string][]entry)
		for _, candidate := range candidates {
			info := candidate.info
			var digest string
			var err error
			catalog, id := root.Catalog()
			generation := root.Generation()
			if catalog != nil {
				digest, err = catalog.Hash(ctx, id, candidate.name, info)
			}
			if digest == "" && err == nil {
				digest, info, err = digestFile(ctx, root, candidate.name, buffer, nil)
				if err == nil && catalog != nil {
					err = root.CacheIfCurrent(generation, func() error { return catalog.SaveHash(ctx, id, candidate.name, digest, info) })
				}
			}
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if err != nil || !sameVersion(info, candidate.info) {
				result.SkippedFiles++
				continue
			}
			byHash[digest] = append(byHash[digest], h.entry(candidate.name, info))
		}
		for digest, files := range byHash {
			if len(files) < 2 {
				continue
			}
			sort.Slice(files, func(i, j int) bool {
				if files[i].Modified.Equal(files[j].Modified) {
					return files[i].Path < files[j].Path
				}
				return files[i].Modified.Before(files[j].Modified)
			})
			result.Groups = append(result.Groups, duplicateGroup{Hash: digest, Size: size, Files: files})
			result.ReclaimableBytes += size * int64(len(files)-1)
		}
	}
	sort.Slice(result.Groups, func(i, j int) bool {
		first, second := result.Groups[i], result.Groups[j]
		firstBytes := first.Size * int64(len(first.Files)-1)
		secondBytes := second.Size * int64(len(second.Files)-1)
		if firstBytes == secondBytes {
			return first.Hash < second.Hash
		}
		return firstBytes > secondBytes
	})
	return result, ctx.Err()
}

var errFileChanged = errors.New("file changed during hashing")

func digestFile(ctx context.Context, root *storage.Root, name string, buffer []byte, observer *duplicateMoveObserver) (string, fs.FileInfo, error) {
	return digestCurrentFile(ctx, root, name, buffer, false, observer)
}

func digestCurrentFile(ctx context.Context, root *storage.Root, name string, buffer []byte, allowHardlinks bool, observer *duplicateMoveObserver) (string, fs.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	file, before, err := openRegular(root, name)
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	if !allowHardlinks && hardlinked(before) {
		return "", nil, errFileChanged
	}
	digest := sha256.New()
	reader := contextReader{ctx: ctx, input: file}
	if observer != nil {
		reader.onRead = func(n int) {
			observer.BytesRead += int64(n)
			observer.reportProgress()
		}
	}
	read, err := io.CopyBuffer(digest, reader, buffer)
	if err != nil {
		return "", nil, err
	}
	after, err := file.Stat()
	if err != nil {
		return "", nil, err
	}
	current, err := statPath(root, name)
	if err != nil {
		return "", nil, err
	}
	if after.Size() != read || !sameVersion(after, before) || !sameVersion(after, current) || (!allowHardlinks && hardlinked(after)) {
		return "", nil, errFileChanged
	}
	return hex.EncodeToString(digest.Sum(nil)), after, nil
}

type contextReader struct {
	ctx    context.Context
	input  io.Reader
	onRead func(int)
}

func (reader contextReader) Read(p []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := reader.input.Read(p)
	if reader.onRead != nil {
		reader.onRead(n)
	}
	return n, err
}
