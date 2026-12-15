// Copyright © 2026 Jaime C. Acosta

package main

import (
	"errors"
	"io/fs"
	"log"
	"net/http"

	"mybackup/internal/library"
	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

const sharedFolderSelectionBodyLimit = 8 << 20

func (app *webApp) registerSharedFolders(api *http.ServeMux) {
	api.HandleFunc("GET /api/shared-folders", app.listSharedFolders)
	api.HandleFunc("GET /api/shared-folders/inbox", app.listGuestUploads)
	api.HandleFunc("POST /api/shared-folders/{id}/inbox/{upload}/review", app.reviewGuestUpload)
	api.Handle("POST /api/shared-folders", app.withWorkspace(http.HandlerFunc(app.createSharedFolder)))
	api.HandleFunc("DELETE /api/shared-folders/{id}", app.removeSharedFolder)
	api.HandleFunc("POST /api/shared-folders/{id}/restore", app.restoreSharedFolder)
	api.Handle("POST /api/shared-folders/{id}/items", app.withWorkspace(http.HandlerFunc(app.addSharedFolderItems)))
	api.HandleFunc("DELETE /api/shared-folders/{id}/items", app.removeSharedFolderItem)
	api.Handle("PUT /api/shared-folders/{id}/file", app.vaultWrite(app.uploadOwnSharedFolder))
	api.Handle("PATCH /api/shared-folders/{id}/file", app.vaultWrite(app.uploadOwnSharedFolder))
}

func (app *webApp) listSharedFolders(w http.ResponseWriter, r *http.Request) {
	folders, removed := app.shares.FolderLists(currentUser(r).ID)
	writeJSON(w, http.StatusOK, struct {
		Folders          []shares.Folder `json:"folders"`
		RemovedFolders   []shares.Folder `json:"removedFolders"`
		GuestUploadInbox bool            `json:"guestUploadInbox"`
	}{folders, removed, true})
}

func (app *webApp) listGuestUploads(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Uploads []shares.InboxItem `json:"uploads"`
	}{app.shares.Inbox(currentUser(r).ID)})
}

func (app *webApp) reviewGuestUpload(w http.ResponseWriter, r *http.Request) {
	folder, err := app.shares.ReviewGuestUpload(currentUser(r).ID, r.PathValue("id"), r.PathValue("upload"))
	if err := sharedFolderCommitError(folder, err); err != nil {
		sharedFolderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		NewGuestUploads int `json:"newGuestUploads"`
	}{folder.NewGuestUploads})
}

func (app *webApp) createSharedFolder(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name  string   `json:"name"`
		Paths []string `json:"paths"`
		// Accept requests from clients with the former upload destination form.
		UploadDestination string `json:"uploadDestination"`
	}
	if !readJSONLimit(w, r, &input, sharedFolderSelectionBodyLimit) {
		return
	}
	items, err := sharedFolderReferences(r, input.Paths)
	if err != nil {
		sharedFolderError(w, err)
		return
	}
	folder, err := app.shares.CreateFolder(currentUser(r).ID, input.Name, items)
	if err := sharedFolderCommitError(folder, err); err != nil {
		sharedFolderError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, folder)
}

func (app *webApp) removeSharedFolder(w http.ResponseWriter, r *http.Request) {
	folder, err := app.shares.RemoveFolder(currentUser(r).ID, r.PathValue("id"))
	if err := sharedFolderCommitError(folder, err); err != nil {
		sharedFolderError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) restoreSharedFolder(w http.ResponseWriter, r *http.Request) {
	folder, err := app.shares.RestoreFolder(currentUser(r).ID, r.PathValue("id"))
	if err := sharedFolderCommitError(folder, err); err != nil {
		sharedFolderError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) addSharedFolderItems(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Paths []string `json:"paths"`
	}
	if !readJSONLimit(w, r, &input, sharedFolderSelectionBodyLimit) {
		return
	}
	ownerID, folderID := currentUser(r).ID, r.PathValue("id")
	if _, err := app.shares.Folder(ownerID, folderID); err != nil {
		sharedFolderError(w, err)
		return
	}
	items, err := sharedFolderReferences(r, input.Paths)
	if err != nil {
		sharedFolderError(w, err)
		return
	}
	folder, err := app.shares.AddFolderItems(ownerID, folderID, items)
	if err := sharedFolderCommitError(folder, err); err != nil {
		sharedFolderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, folder)
}

func (app *webApp) removeSharedFolderItem(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	folder, err := app.shares.RemoveFolderItem(currentUser(r).ID, r.PathValue("id"), input.Path)
	if err := sharedFolderCommitError(folder, err); err != nil {
		sharedFolderError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func sharedFolderReferences(r *http.Request, paths []string) ([]shares.Reference, error) {
	if len(paths) > shares.MaxFolderItems {
		return nil, shares.ErrInvalid
	}
	workspace := r.Context().Value(requestWorkspace{}).(*storage.Workspace)
	items := make([]shares.Reference, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, name := range paths {
		if name == "" {
			return nil, fs.ErrInvalid
		}
		if seen[name] {
			continue
		}
		kind, err := library.ShareKind(workspace, name)
		if err != nil {
			return nil, err
		}
		items = append(items, shares.Reference{Path: name, Kind: kind})
		seen[name] = true
	}
	return items, nil
}

func (app *webApp) uploadOwnSharedFolder(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, stillAllowed func() bool) {
	ownerID, folderID := currentUser(r).ID, r.PathValue("id")
	app.uploadToSharedFolder(w, r, workspace, ownerID, folderID, library.ShareUploadPolicy{}, stillAllowed, func(reference shares.Reference, _ string, _ int64) (shares.Folder, error) {
		return app.shares.AddFolderItems(ownerID, folderID, []shares.Reference{reference})
	})
}

func (app *webApp) uploadToSharedFolder(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, ownerID, folderID string,
	policy library.ShareUploadPolicy, stillAllowed func() bool, addReference func(shares.Reference, string, int64) (shares.Folder, error)) {
	folder, err := app.shares.Folder(ownerID, folderID)
	if err != nil {
		sharedFolderError(w, err)
		return
	}
	library.UploadSharedFolder(w, r, workspace, folder, policy, stillAllowed, func(reference shares.Reference, uploadedPath string, size int64) error {
		folder, err := addReference(reference, uploadedPath, size)
		if errors.Is(err, shares.ErrUnavailable) {
			return fs.ErrNotExist
		}
		return sharedFolderCommitError(folder, err)
	})
}

// A registry write can commit before a directory sync or link cleanup fails.
func sharedFolderCommitError(folder shares.Folder, err error) error {
	if err != nil && folder.ID != "" {
		log.Printf("Shared folder change for %s committed with a storage error: %v", folder.ID, err)
		return nil
	}
	return err
}

func sharedFolderError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, shares.ErrUnavailable):
		writeError(w, http.StatusNotFound, "the shared folder is unavailable")
	case errors.Is(err, shares.ErrInvalid):
		writeError(w, http.StatusBadRequest, "choose a valid shared folder name and selection")
	default:
		shareError(w, err)
	}
}
