// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"slices"

	"mybackup/internal/storage"
)

func (h *handler) downloadSelection(w http.ResponseWriter, r *http.Request, currentFolder bool) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	var progress *zipProgressJob
	if id := r.URL.Query().Get("progress"); id != "" {
		progress = h.zipProgress.find(id, downloadScope{workspace: workspace})
		if progress == nil {
			errorJSON(w, http.StatusNotFound, "This ZIP download is unavailable.")
			return
		}
		ctx, ok := progress.start(r.Context())
		if !ok {
			errorJSON(w, http.StatusConflict, "This ZIP download has already started or expired.")
			return
		}
		defer progress.finish(ctx)
		r = r.WithContext(ctx)
		w = &zipProgressResponse{ResponseWriter: w}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	if err := r.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			errorJSON(w, http.StatusRequestEntityTooLarge, "Select fewer items for each download.")
		} else {
			errorJSON(w, http.StatusBadRequest, "The download selection is invalid.")
		}
		return
	}
	var paths []string
	folder, valid := "", true
	invalidSelection := "Select files or folders to download."
	if currentFolder {
		folder, valid = relativePath(r.PostForm.Get("path"), true)
		invalidSelection = "Select files or folders from the current folder."
	}
	if err := json.Unmarshal([]byte(r.PostForm.Get("paths")), &paths); err != nil || !valid || !validSelectionPaths(folder, paths) {
		errorJSON(w, http.StatusBadRequest, invalidSelection)
		return
	}
	format := r.PostForm.Get("format")
	if (format != "" && format != "original" && format != "jpg") || (progress != nil && format != "jpg") {
		errorJSON(w, http.StatusBadRequest, "Choose an original or JPG download.")
		return
	}

	folderPath := path.Join("files", folder)
	info, err := shareInfo(workspace.Root, folderPath, "folder")
	if err != nil {
		fileError(w, err)
		return
	}
	root, err := openVerifiedFolder(workspace.Root, folderPath, info)
	if err != nil {
		fileError(w, err)
		return
	}
	defer root.Close()

	slices.Sort(paths)
	targets := make([]archiveTarget, 0, len(paths))
	for _, file := range paths {
		if r.Context().Err() != nil {
			return
		}
		name := file
		if currentFolder {
			name = path.Base(file)
		}
		info, err := statPath(root, name)
		if err != nil {
			fileError(w, err)
			return
		}
		targets = append(targets, archiveTarget{
			scope: archiveScope{path: name, info: info}, relative: ".", name: name, info: info,
		})
	}

	w.Header().Set("Cache-Control", "private, no-store")
	if format == "" && len(targets) == 1 && !targets[0].info.IsDir() {
		target := targets[0]
		file, info, err := openRegular(root, target.name)
		if err != nil {
			fileError(w, err)
			return
		}
		defer file.Close()
		if !storage.SameFile(target.info, info) {
			fileError(w, fs.ErrNotExist)
			return
		}
		serveOriginal(w, r, file, info, path.Base(target.name))
		return
	}

	filename := "Selected files"
	if len(targets) == 1 {
		filename = path.Base(targets[0].name)
	} else if currentFolder && folder != "." {
		filename = path.Base(folder)
	}
	var renderJPEG archiveJPEGRenderer
	if format == "jpg" {
		filename += " - JPG"
		renderJPEG = func(ctx context.Context, file storage.File, info fs.FileInfo, name string) []byte {
			if !h.canRenderImage(mediaFor(name)) {
				return nil
			}
			return h.jpegPreview(ctx, file, info, path.Join(folder, name), fullSizeEdge, workspace.Root, false)
		}
	}
	writeArchive(w, r, root, filename, withoutCoveredArchiveTargets(targets), renderJPEG, progress)
}
