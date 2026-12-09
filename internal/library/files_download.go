// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/json"
	"errors"
	"io/fs"
	"mybackup/internal/storage"
	"net/http"
	"path"
	"slices"
)

func (h *handler) downloadFiles(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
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
	folder, valid := relativePath(r.PostForm.Get("path"), true)
	if err := json.Unmarshal([]byte(r.PostForm.Get("paths")), &paths); err != nil || !valid || !validFolderSelection(folder, paths) {
		errorJSON(w, http.StatusBadRequest, "Select files or folders from the current folder.")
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
		name := path.Base(file)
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
	if len(targets) == 1 && !targets[0].info.IsDir() {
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
		serveOriginal(w, r, file, info, target.name)
		return
	}

	filename := "Selected files"
	if len(targets) == 1 {
		filename = targets[0].name
	} else if folder != "." {
		filename = path.Base(folder)
	}
	writeArchive(w, r, root, filename, targets)
}
