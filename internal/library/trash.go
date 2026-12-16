// Copyright © 2026 Jaime C. Acosta

package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"mybackup/internal/storage"
)

type trashEntry struct {
	ID      string    `json:"id"`
	Path    string    `json:"path"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Size    int64     `json:"size"`
	Trashed time.Time `json:"trashed"`
}

type trashResult struct {
	Moved []trashEntry `json:"moved"`
	Error string       `json:"error,omitempty"`
}

var errInvalidTrashRecord = errors.New("invalid Trash metadata")

func (h *handler) trashFiles(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	var request struct {
		Path  string   `json:"path"`
		Paths []string `json:"paths"`
	}
	if !decodeJSONLimit(w, r, &request, 8<<20) {
		return
	}
	if len(request.Paths) > 10000 {
		errorJSON(w, http.StatusBadRequest, "Move up to 10,000 items at a time.")
		return
	}
	folder, valid := relativePath(request.Path, true)
	if !valid || !validSelectionPaths(folder, request.Paths) {
		errorJSON(w, http.StatusBadRequest, "Select files or folders from the current folder.")
		return
	}
	workspace.Mu.Lock()
	defer workspace.Mu.Unlock()
	if workspace.Writers != 0 {
		errorJSON(w, http.StatusConflict, "A file transfer is writing to your backup. Try again when it finishes.")
		return
	}
	entries := make([]trashEntry, 0, len(request.Paths))
	now := time.Now().UTC()
	for _, name := range request.Paths {
		if r.Context().Err() != nil {
			return
		}
		info, err := statPath(workspace.Root, "files/"+name)
		if err != nil {
			fileError(w, err)
			return
		}
		item, err := newTrashEntry(name, info, now)
		if err != nil {
			fileError(w, err)
			return
		}
		entries = append(entries, item)
	}
	moved, err := moveToTrash(r.Context(), workspace, entries, nil)
	if r.Context().Err() != nil {
		return
	}
	writeTrashMoveResult(w, entries, moved, err)
}

func newTrashEntry(name string, info fs.FileInfo, at time.Time) (trashEntry, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return trashEntry{}, err
	}
	item := trashEntry{ID: hex.EncodeToString(id[:]), Path: name, Name: path.Base(name), Kind: "file", Size: info.Size(), Trashed: at}
	if info.IsDir() {
		item.Kind = "folder"
		item.Size = 0
	}
	return item, nil
}

type removalGroup struct {
	Hash   string   `json:"hash"`
	Keep   string   `json:"keep"`
	Remove []string `json:"remove"`
}

const duplicateTrashPathLimit = 2000

func duplicateRemovalProblem(groups []removalGroup, pathLimit int) string {
	const invalid = "Select one file to keep and at least one unique copy to move."
	if len(groups) == 0 {
		return invalid
	}
	paths := make(map[string]bool)
	for _, group := range groups {
		if len(group.Hash) != 64 || !isHex(group.Hash) || len(group.Remove) == 0 {
			return invalid
		}
		for _, name := range append([]string{group.Keep}, group.Remove...) {
			if _, valid := relativePath(name, false); !valid || paths[name] {
				return invalid
			}
			if len(paths) >= pathLimit {
				return fmt.Sprintf("A move request can include up to %d paths, including the files to keep. Split this selection into smaller batches.", pathLimit)
			}
			paths[name] = true
		}
	}
	return ""
}

func isHex(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil
}

func (h *handler) trashDuplicates(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	var request struct {
		Groups []removalGroup `json:"groups"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if problem := duplicateRemovalProblem(request.Groups, duplicateTrashPathLimit); problem != "" {
		errorJSON(w, http.StatusBadRequest, problem)
		return
	}
	entries, moved, err := moveDuplicateBatch(r.Context(), workspace, request.Groups, nil, nil, nil)
	if r.Context().Err() != nil {
		return
	}
	writeTrashMoveResult(w, entries, moved, err)
}

var (
	errDuplicateWrites  = errors.New("a file transfer is writing to the backup")
	errDuplicateChanged = errors.New("a selected file no longer matches the scan")
	errDuplicateAccess  = errors.New("the account no longer has vault access")
)

func moveDuplicateBatch(ctx context.Context, workspace *storage.Workspace, groups []removalGroup, allowed func() bool, observer *duplicateMoveObserver, keeper *verifiedKeeper) ([]trashEntry, int, error) {
	if err := lockDuplicateWorkspace(ctx, workspace, observer); err != nil {
		return nil, 0, err
	}
	defer workspace.Mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if allowed != nil && !allowed() {
		return nil, 0, errDuplicateAccess
	}
	if workspace.Writers != 0 {
		return nil, 0, errDuplicateWrites
	}
	observer.setPhase("verifying")
	files, err := workspace.Root.OpenRoot("files")
	if err != nil {
		return nil, 0, err
	}
	defer files.Close()
	entries, err := verifyRemovals(ctx, files, groups, observer, keeper)
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, 0, err
		}
		return nil, 0, errDuplicateChanged
	}
	if allowed != nil && !allowed() {
		return nil, 0, errDuplicateAccess
	}
	moved, err := moveToTrash(ctx, workspace, entries, observer)
	return entries, moved, err
}

func lockDuplicateWorkspace(ctx context.Context, workspace *storage.Workspace, observer *duplicateMoveObserver) error {
	if workspace.Mu.TryLock() {
		return nil
	}
	observer.setPhase("waiting")
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if workspace.Mu.TryLock() {
				return nil
			}
		}
	}
}

type verifiedKeeper struct {
	path string
	info fs.FileInfo
}

func verifyRemovals(ctx context.Context, root *storage.Root, groups []removalGroup, observer *duplicateMoveObserver, keeper *verifiedKeeper) ([]trashEntry, error) {
	var verified []fs.FileInfo
	var entries []trashEntry
	buffer := make([]byte, 256<<10)
	now := time.Now().UTC()
	for _, group := range groups {
		for index, name := range append([]string{group.Keep}, group.Remove...) {
			var info fs.FileInfo
			var err error
			if index == 0 && keeper != nil && keeper.path == name && changeTime(keeper.info) != 0 {
				// Reuse the hash only while the inode, size and timestamps still match.
				info, err = statPath(root, name)
				if err == nil && (!sameVersion(info, keeper.info) || hardlinked(info)) {
					return nil, errFileChanged
				}
			} else {
				var digest string
				digest, info, err = digestFile(ctx, root, name, buffer, observer)
				if err == nil && !strings.EqualFold(digest, group.Hash) {
					return nil, errFileChanged
				}
			}
			if err != nil {
				return nil, err
			}
			for _, other := range verified {
				if storage.SameFile(info, other) {
					return nil, errFileChanged
				}
			}
			verified = append(verified, info)
			if index == 0 {
				if keeper != nil {
					*keeper = verifiedKeeper{path: name, info: info}
				}
				continue
			}
			item, err := newTrashEntry(name, info, now)
			if err != nil {
				return nil, err
			}
			entries = append(entries, item)
			if observer != nil {
				observer.Verified++
				observer.reportProgress()
			}
		}
	}
	return entries, nil
}

func trashDirectory(id string) string { return "trash/" + id }

var errPrepareTrash = errors.New("prepare Trash")

func moveToTrash(ctx context.Context, workspace *storage.Workspace, entries []trashEntry, observer *duplicateMoveObserver) (int, error) {
	observer.setPhase("preparing")
	root := workspace.Root
	if err := checkFolder(root, "trash"); err != nil {
		return 0, fmt.Errorf("%w: %w", errPrepareTrash, err)
	}
	staged, moved := 0, 0
	// Each record is written before the rename. An interrupted batch still leaves recoverable records.
	defer func() {
		for _, item := range entries[moved:staged] {
			directory := trashDirectory(item.ID)
			// With a network filesystem a failed rename response can mean the move
			// succeeded. Never discard a possibly moved original during cleanup.
			if _, err := root.Lstat(directory + "/file"); errors.Is(err, fs.ErrNotExist) {
				_ = root.Remove(directory + "/info.json")
				_ = root.Remove(directory)
			}
		}
		if moved != 0 {
			workspace.MarkChanged()
		}
	}()
	for _, item := range entries {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		directory := trashDirectory(item.ID)
		if err := root.Mkdir(directory, 0700); err != nil {
			return 0, fmt.Errorf("%w: %w", errPrepareTrash, err)
		}
		staged++
		if err := writeTrashRecord(root, directory, item); err != nil {
			return 0, fmt.Errorf("%w: %w", errPrepareTrash, err)
		}
	}
	observer.setPhase("moving")
	for _, item := range entries {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		original := "files/" + item.Path
		if _, err := shareInfo(root, original, item.Kind); err != nil {
			return moved, err
		}
		if err := root.Rename(original, trashDirectory(item.ID)+"/file"); err != nil {
			return moved, err
		}
		moved++
		if observer != nil {
			observer.Moved++
			observer.reportProgress()
		}
	}
	return moved, nil
}

func writeTrashMoveResult(w http.ResponseWriter, entries []trashEntry, moved int, err error) {
	result := trashResult{Moved: entries[:moved]}
	if err != nil {
		log.Printf("move to Trash stopped after %d of %d items: %v", moved, len(entries), err)
		status, message := trashMoveProblem(err)
		if moved == 0 {
			errorJSON(w, status, message)
			return
		}
		result.Error = message
	}
	jsonResponse(w, result)
}

func trashMoveProblem(err error) (int, string) {
	switch {
	case errors.Is(err, errDuplicateWrites):
		return http.StatusConflict, "A file transfer is writing to your backup. Try again when it finishes."
	case errors.Is(err, errDuplicateChanged):
		return http.StatusConflict, "A selected file no longer matches the scan. Scan again before removing copies."
	case errors.Is(err, errDuplicateAccess):
		return http.StatusForbidden, "The account no longer has access to this vault."
	case errors.Is(err, context.Canceled):
		return http.StatusServiceUnavailable, "The server stopped the move. Scan again to see the remaining copies."
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return http.StatusInsufficientStorage, "Trash storage is full or has reached its quota."
	case errors.Is(err, syscall.EROFS):
		return http.StatusForbidden, "The item or Trash is on read-only storage."
	case errors.Is(err, syscall.EXDEV):
		return http.StatusConflict, "The item and Trash are on different mounts. Keep the Files and Trash directories on the same mount to move items."
	case errors.Is(err, fs.ErrPermission):
		if errors.Is(err, errPrepareTrash) {
			return http.StatusForbidden, "MyBackup needs write access to the account's Trash directory."
		}
		var rename *os.LinkError
		if errors.As(err, &rename) {
			name := strings.TrimPrefix(rename.Old, "files/")
			return http.StatusForbidden, fmt.Sprintf("MyBackup could not move %q. Check write access to its folder and to Trash.", name)
		}
		return http.StatusForbidden, "MyBackup needs access to the selected item's folder and Trash."
	case errors.Is(err, fs.ErrNotExist):
		if errors.Is(err, errPrepareTrash) {
			return http.StatusNotFound, "MyBackup could not find the account's Trash directory."
		}
		return http.StatusNotFound, "An item has moved or disappeared. Refresh the results before trying again."
	default:
		return http.StatusInternalServerError, "The storage operation failed while moving items to Trash. Check the MyBackup logs."
	}
}

func writeTrashRecord(root *storage.Root, directory string, item trashEntry) error {
	file, err := root.OpenFile(directory+"/info.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(file).Encode(item)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func readTrashRecord(root *storage.Root, id string) (trashEntry, error) {
	directory := trashDirectory(id)
	info, err := statPath(root, directory+"/file")
	if err != nil {
		return trashEntry{}, err
	}
	metadata, _, err := openRegular(root, directory+"/info.json")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return trashEntry{}, fmt.Errorf("%w: %w", errInvalidTrashRecord, err)
		}
		return trashEntry{}, err
	}
	defer metadata.Close()
	record, err := io.ReadAll(metadata)
	if err != nil {
		return trashEntry{}, err
	}
	var item trashEntry
	if err := json.Unmarshal(record, &item); err != nil {
		return trashEntry{}, fmt.Errorf("%w: cannot decode info.json", errInvalidTrashRecord)
	}
	if _, valid := relativePath(item.Path, false); !valid || item.ID != id {
		return trashEntry{}, fmt.Errorf("%w: invalid path or ID", errInvalidTrashRecord)
	}
	if item.Kind == "" {
		item.Kind = "file"
	}
	switch {
	case item.Kind == "file" && info.Mode().IsRegular():
		item.Size = info.Size()
	case item.Kind == "folder" && info.IsDir():
		item.Size = 0
	default:
		return trashEntry{}, fmt.Errorf("%w: wrong item type", errInvalidTrashRecord)
	}
	return item, nil
}

func (h *handler) trash(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	query := r.URL.Query()
	field, order := query.Get("sort"), query.Get("order")
	switch field {
	case "", "name", "trashed", "size":
	default:
		errorJSON(w, http.StatusBadRequest, "Select a valid Trash sort column.")
		return
	}
	if order != "" && order != "asc" && order != "desc" {
		errorJSON(w, http.StatusBadRequest, "Select ascending or descending order.")
		return
	}
	matches, ok := filenameFilter(w, query)
	if !ok {
		return
	}
	workspace.Mu.Lock()
	defer workspace.Mu.Unlock()
	revision := workspaceRevision(workspace)
	if err := checkFolder(workspace.Root, "trash"); err != nil {
		log.Printf("open Trash directory: %v", err)
		fileError(w, err)
		return
	}
	directories, err := fs.ReadDir(workspace.Root.FS(), "trash")
	if err != nil {
		log.Printf("list Trash directory: %v", err)
		fileError(w, err)
		return
	}
	items := make([]trashEntry, 0)
	var total int64
	unavailable := 0
	for _, directory := range directories {
		if r.Context().Err() != nil {
			return
		}
		id := directory.Name()
		if !directory.IsDir() || !validTrashID(id) {
			continue
		}
		item, err := readTrashRecord(workspace.Root, id)
		if errors.Is(err, errInvalidTrashRecord) || errors.Is(err, fs.ErrPermission) {
			log.Printf("skip unreadable Trash entry %s: %v", id, err)
			unavailable++
			continue
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			log.Printf("read Trash entry %s: %v", id, err)
			fileError(w, err)
			return
		}
		if matches != nil && !matches(item.Name) {
			continue
		}
		items = append(items, item)
		total += item.Size
	}
	descending := order == "desc" || (order == "" && field != "name")
	slices.SortFunc(items, func(a, b trashEntry) int {
		var comparison int
		switch field {
		case "name":
			comparison = cmp.Compare(a.Name, b.Name)
		case "size":
			comparison = cmp.Compare(a.Size, b.Size)
		default:
			comparison = a.Trashed.Compare(b.Trashed)
		}
		if comparison == 0 {
			return cmp.Compare(a.Path, b.Path)
		}
		if descending {
			return -comparison
		}
		return comparison
	})
	jsonResponse(w, struct {
		Items            []trashEntry `json:"items"`
		TotalBytes       int64        `json:"totalBytes"`
		Revision         string       `json:"revision"`
		UnavailableItems int          `json:"unavailableItems,omitempty"`
	}{items, total, revision, unavailable})
}

func decodeTrashSelection(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	var request struct {
		ID  string   `json:"id"`
		IDs []string `json:"ids"`
	}
	if !decodeJSON(w, r, &request) {
		return nil, false
	}
	ids := request.IDs
	single := request.ID != "" && ids == nil
	if single {
		ids = []string{request.ID}
	}
	if (request.ID != "" && request.IDs != nil) || len(ids) == 0 || len(ids) > 10000 {
		errorJSON(w, http.StatusBadRequest, "Select 1 to 10,000 Trash entries.")
		return nil, false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !validTrashID(id) || seen[id] {
			errorJSON(w, http.StatusBadRequest, "Select unique, valid Trash entries.")
			return nil, false
		}
		seen[id] = true
	}
	return ids, single
}

func validTrashID(id string) bool {
	return len(id) == 32 && isHex(id)
}

var errTrashOriginalFolder = errors.New("The original folder is unavailable. Make it accessible and try again.")

func (h *handler) restore(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	ids, single := decodeTrashSelection(w, r)
	if ids == nil {
		return
	}
	workspace.Mu.Lock()
	defer workspace.Mu.Unlock()
	items := make([]trashEntry, 0, len(ids))
	for _, id := range ids {
		if r.Context().Err() != nil {
			return
		}
		item, err := readTrashRecord(workspace.Root, id)
		if err != nil {
			fileError(w, err)
			return
		}
		items = append(items, item)
	}
	// Restore a selected parent folder before a separately trashed child can recreate it.
	sort.SliceStable(items, func(i, j int) bool {
		return strings.Count(items[i].Path, "/") < strings.Count(items[j].Path, "/")
	})
	restored := make([]string, 0, len(items))
	defer func() {
		if len(restored) > 0 {
			workspace.MarkChanged()
		}
	}()
	var firstError error
	for _, item := range items {
		if r.Context().Err() != nil {
			return
		}
		if err := restoreTrashEntry(r.Context(), workspace.Root, item); err != nil {
			if firstError == nil {
				firstError = err
			}
			continue
		}
		restored = append(restored, item.ID)
	}
	if len(restored) == 0 {
		switch {
		case errors.Is(firstError, errTrashOriginalFolder):
			errorJSON(w, http.StatusConflict, errTrashOriginalFolder.Error())
		case errors.Is(firstError, fs.ErrExist):
			errorJSON(w, http.StatusConflict, "A file or folder already exists at the original path.")
		default:
			fileError(w, firstError)
		}
		return
	}
	if single {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var message string
	if firstError != nil {
		message = "Some items could not be restored and remain in Trash."
	}
	jsonResponse(w, struct {
		Restored []string `json:"restored"`
		Error    string   `json:"error,omitempty"`
	}{restored, message})
}

func restoreTrashEntry(ctx context.Context, root *storage.Root, item trashEntry) error {
	if _, err := ensureFolder(ctx, root, path.Dir(item.Path)); err != nil {
		return errTrashOriginalFolder
	}
	directory := trashDirectory(item.ID)
	if err := restoreTrashItem(root, directory, "files/"+item.Path, item.Kind); err != nil {
		return err
	}
	_ = root.RemoveAll(directory)
	return nil
}

func restoreTrashItem(root *storage.Root, directory, destination, kind string) error {
	source := directory + "/file"
	if root.IsRemote() {
		return root.RemoteRename(source, destination, false)
	}
	if kind == "folder" {
		from, err := openTrashFolder(root, directory)
		if err != nil {
			return err
		}
		defer from.Close()
		to, err := openTrashFolder(root, path.Dir(destination))
		if err != nil {
			return err
		}
		defer to.Close()
		return renameTrashFolder(from.(*os.File), "file", to.(*os.File), path.Base(destination))
	}
	if err := root.Link(source, destination); err != nil {
		return err
	}
	if err := root.Remove(source); err != nil {
		_ = root.Remove(destination)
		return err
	}
	return nil
}

func openTrashFolder(root *storage.Root, name string) (storage.File, error) {
	info, err := shareInfo(root, name, "folder")
	if err != nil {
		return nil, err
	}
	folder, err := openVerifiedFolder(root, name, info)
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	return folder.Open(".")
}

func (h *handler) purge(w http.ResponseWriter, r *http.Request) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return
	}
	ids, single := decodeTrashSelection(w, r)
	if ids == nil {
		return
	}
	workspace.Mu.Lock()
	defer workspace.Mu.Unlock()
	purged := make([]string, 0, len(ids))
	defer func() {
		if len(purged) > 0 {
			workspace.MarkChanged()
		}
	}()
	for _, id := range ids {
		if r.Context().Err() != nil {
			return
		}
		if _, err := readTrashRecord(workspace.Root, id); err != nil {
			fileError(w, err)
			return
		}
	}
	var message string
	for _, id := range ids {
		if r.Context().Err() != nil {
			return
		}
		directory := trashDirectory(id)
		if err := workspace.Root.RemoveAll(directory + "/file"); err != nil {
			if len(purged) == 0 {
				fileError(w, err)
				return
			}
			message = "Some items could not be deleted. Check Trash before trying again."
			break
		}
		_ = workspace.Root.RemoveAll(directory)
		purged = append(purged, id)
	}
	if single {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	jsonResponse(w, struct {
		Purged []string `json:"purged"`
		Error  string   `json:"error,omitempty"`
	}{purged, message})
}
