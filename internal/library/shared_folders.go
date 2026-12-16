// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

// ListSharedFolder presents vault references as entries in a virtual root.
// Each reference's alias identifies the only real file or subtree it can expose.
func ListSharedFolder(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, folder shares.Folder, mode string, expiresAt time.Time, limits shares.UploadLimits) {
	requested := r.URL.Query().Get("path")
	if _, valid := relativePath(requested, true); !valid {
		errorJSON(w, http.StatusBadRequest, "Choose a valid folder in this share.")
		return
	}
	var items []sharedItem
	var err error
	if requested == "" {
		items, err = listSharedFolderReferences(r, workspace, folder)
	} else {
		items, err = listSharedFolderDescendants(r, workspace, folder, requested)
	}
	if err != nil {
		if r.Context().Err() == nil {
			fileError(w, err)
		}
		return
	}
	mediaOnly := requested == "" && r.URL.Query().Get("classify") == "1" && sharedFolderContainsOnlyMedia(r, workspace, folder, items)
	writeShareListing(w, shareListing{
		Name: folder.Name, Kind: "collection", Mode: mode, ExpiresAt: expiresAt, Path: requested, Items: items, MediaOnly: mediaOnly,
	}, limits)
}

func sharedFolderContainsOnlyMedia(r *http.Request, workspace *storage.Workspace, folder shares.Folder, items []sharedItem) bool {
	paths := make(map[string]string)
	for _, reference := range folder.Items {
		if reference.Kind == "folder" {
			paths[reference.Alias] = reference.Path
		}
	}
	return shareContainsOnlyMedia(items, func(alias string, visit sharedMediaVisitor) error {
		name, err := shareVaultPath(paths[alias])
		if err != nil || paths[alias] == "" {
			return fs.ErrNotExist
		}
		info, err := shareInfo(workspace.Root, name, "folder")
		if err != nil {
			return err
		}
		root, err := openVerifiedFolder(workspace.Root, name, info)
		if err != nil {
			return err
		}
		defer root.Close()
		return walkSharedMedia(r.Context(), root, ".", visit)
	})
}

func listSharedFolderReferences(r *http.Request, workspace *storage.Workspace, folder shares.Folder) ([]sharedItem, error) {
	items := make([]sharedItem, 0, len(folder.Items))
	for _, reference := range folder.Items {
		if err := r.Context().Err(); err != nil {
			return nil, err
		}
		name, err := shareVaultPath(reference.Path)
		if err != nil || reference.Path == "" {
			continue
		}
		info, err := shareInfo(workspace.Root, name, reference.Kind)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
			continue
		}
		if err != nil {
			return nil, err
		}
		item := sharedItemFrom(reference.Alias, info)
		item.Name = reference.Alias
		items = append(items, item)
	}
	return items, nil
}

func listSharedFolderDescendants(r *http.Request, workspace *storage.Workspace, folder shares.Folder, requested string) ([]sharedItem, error) {
	reference, relative, ok := resolveSharedFolderPath(folder, requested)
	if !ok || reference.Kind != "folder" {
		return nil, fs.ErrNotExist
	}
	name, err := shareVaultPath(reference.Path)
	if err != nil {
		return nil, err
	}
	info, err := shareInfo(workspace.Root, name, "folder")
	if err != nil {
		return nil, err
	}
	root, err := openVerifiedFolder(workspace.Root, name, info)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if relative == "" {
		relative = "."
	}
	items, err := listSharedFolder(r, root, relative)
	for i := range items {
		items[i].Path = path.Join(reference.Alias, items[i].Path)
	}
	return items, err
}

func DownloadSharedFolder(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, folder shares.Folder) {
	reference, relative, ok := sharedFolderDownloadPath(w, folder, r.URL.Query().Get("path"))
	if ok {
		downloadShare(w, r, workspace, reference.Path, reference.Kind, relative, nil)
	}
}

func sharedFolderDownloadPath(w http.ResponseWriter, folder shares.Folder, requested string) (shares.Reference, string, bool) {
	requested, valid := relativePath(requested, false)
	if !valid {
		errorJSON(w, http.StatusBadRequest, "Choose a valid file in this share.")
		return shares.Reference{}, "", false
	}
	reference, relative, ok := resolveSharedFolderPath(folder, requested)
	if !ok || (reference.Kind == "file") != (relative == "") {
		fileError(w, fs.ErrNotExist)
		return shares.Reference{}, "", false
	}
	return reference, relative, true
}

func resolveSharedFolderPath(folder shares.Folder, requested string) (shares.Reference, string, bool) {
	alias, relative, _ := strings.Cut(requested, "/")
	for _, reference := range folder.Items {
		if reference.Alias == alias && reference.Path != "" {
			return reference, relative, true
		}
	}
	return shares.Reference{}, "", false
}

// UploadSharedFolder stores new bytes in this shared folder's upload directory,
// then publishes a reference to the new file or the top-level uploaded folder.
func UploadSharedFolder(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, folder shares.Folder, policy ShareUploadPolicy, stillAllowed func() bool, addReference func(shares.Reference, string, int64) error) {
	query := r.URL.Query()
	relative, valid := relativePath(query.Get("path"), false)
	if _, err := hex.DecodeString(folder.ID); !valid || len(folder.ID) != 32 || err != nil || query.Has("replace") {
		errorJSON(w, http.StatusBadRequest, "Choose a path for a new upload in this shared folder.")
		return
	}
	rootName, _, nested := strings.Cut(relative, "/")
	kind := "file"
	if nested {
		kind = "folder"
	}
	base := sharedFolderUploadPath(folder)
	savedPath := path.Join(base, relative)
	reference := shares.Reference{Path: path.Join(base, rootName), Kind: kind}
	target := uploadTarget{
		scope:          path.Join("files", base),
		name:           path.Join("files", savedPath),
		kind:           "folder",
		parentToCreate: path.Dir(savedPath),
		shared:         true,
		policy:         policy,
		afterPublish:   func(size int64) error { return addReference(reference, savedPath, size) },
	}
	if uploaded, ok := stageUpload(w, r, workspace, target, stillAllowed); ok {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"path": strings.TrimPrefix(uploaded, "files/")})
	}
}

func sharedFolderUploadPath(folder shares.Folder) string {
	parts := strings.FieldsFunc(folder.Name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) && r != '-' && r != '_'
	})
	name := strings.Join(parts, " ")
	// Leave room in a single filesystem component for the stable folder ID.
	const maxNameBytes = 200
	for len(name) > maxNameBytes {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	name = strings.Trim(name, " -_")
	if name == "" {
		name = "Shared folder"
	}
	return path.Join("Shared uploads", name+"--"+folder.ID)
}
