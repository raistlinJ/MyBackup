// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

const contentSHA256Header = "X-MyBackup-Content-SHA256"
const uploadReadIdleTimeout = 30 * time.Minute

type uploadTarget struct {
	scope          string
	name           string
	kind           string
	parentToCreate string
	replace        bool
	expectedSHA256 string
	shared         bool
	policy         ShareUploadPolicy
	afterPublish   func(int64) error
}

type ShareUploadPolicy struct {
	Limits    shares.UploadLimits
	CheckSize func(int64) error
}

type uploadDestination struct {
	scope  fs.FileInfo
	parent fs.FileInfo
	file   fs.FileInfo
}

type preparedUpload struct {
	vault  *storage.Root
	file   storage.File
	stage  string
	before uploadDestination
}

func (upload *preparedUpload) close() {
	if upload.file != nil {
		_ = upload.file.Close()
	}
	_ = upload.vault.Remove(upload.stage)
	_ = upload.vault.Close()
}

func UploadFile(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, stillAllowed func() bool) {
	query := r.URL.Query()
	name, valid := relativePath(query.Get("path"), false)
	expected := query.Get("ifSHA256")
	replacing := query.Has("replace")
	if !valid || replacing != query.Has("ifSHA256") {
		errorJSON(w, http.StatusBadRequest, "Choose a valid file path and replacement condition.")
		return
	}
	if replacing {
		sum, err := hex.DecodeString(expected)
		if query.Get("replace") != "1" || err != nil || len(sum) != sha256.Size {
			errorJSON(w, http.StatusBadRequest, "A verified SHA-256 checksum is required for repair.")
			return
		}
	}
	if _, ok := stageUpload(w, r, workspace, uploadTarget{scope: "files", name: path.Join("files", name), kind: "folder",
		replace: replacing, expectedSHA256: strings.ToLower(expected)}, stillAllowed); ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

func UploadMedia(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, stillAllowed func() bool) {
	query := r.URL.Query()
	name, valid := relativePath(query.Get("name"), false)
	if !valid || path.Base(name) != name || query.Has("replace") {
		errorJSON(w, http.StatusBadRequest, "Choose a valid media filename.")
		return
	}
	if mediaFor(name).kind == "" {
		errorJSON(w, http.StatusUnsupportedMediaType, "Choose a supported photo, video, or audio file.")
		return
	}
	folder := mediaUploadFolder(time.Now())
	savedPath := path.Join(folder, name)
	target := uploadTarget{scope: "files", name: path.Join("files", savedPath), kind: "folder", parentToCreate: folder}
	if uploaded, ok := stageUpload(w, r, workspace, target, stillAllowed); ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"path": strings.TrimPrefix(uploaded, "files/")})
	}
}

func mediaUploadFolder(uploadedAt time.Time) string {
	return path.Join("Photos", uploadedAt.UTC().Format("January-2006"))
}

func CreateFolder(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, stillAllowed func() bool) {
	query := r.URL.Query()
	name, valid := relativePath(query.Get("path"), false)
	if !valid {
		errorJSON(w, http.StatusBadRequest, "Choose a valid folder path.")
		return
	}
	if createFolder(w, r, workspace, name, query.Get("exclusive") == "1", stillAllowed) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func createFolder(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, name string, exclusive bool, stillAllowed func() bool) bool {
	workspace.Mu.Lock()
	defer workspace.Mu.Unlock()
	if r.Context().Err() != nil {
		return false
	}
	if !stillAllowed() {
		errorJSON(w, http.StatusUnauthorized, "Sign in to continue.")
		return false
	}
	var created bool
	var err error
	if exclusive {
		err = mkdirInExistingFolder(workspace.Root, name)
		created = err == nil
	} else {
		created, err = ensureFolder(r.Context(), workspace.Root, name)
	}
	if created {
		workspace.MarkChanged()
	}
	if r.Context().Err() != nil {
		return false
	}
	if errors.Is(err, fs.ErrExist) {
		errorJSON(w, http.StatusConflict, "That path is already in use.")
		return false
	}
	if err != nil {
		fileError(w, err)
		return false
	}
	return true
}

func mkdirInExistingFolder(vault *storage.Root, name string) error {
	parent := path.Join("files", path.Dir(name))
	info, err := shareInfo(vault, parent, "folder")
	if err != nil {
		return err
	}
	root, err := openVerifiedFolder(vault, parent, info)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Mkdir(path.Base(name), 0700)
}

// ensureFolder creates missing parents under the files directory without following links.
// The caller holds the workspace mutation lock.
func ensureFolder(ctx context.Context, vault *storage.Root, name string) (bool, error) {
	info, err := shareInfo(vault, "files", "folder")
	if err != nil {
		return false, err
	}
	if name == "." {
		return false, nil
	}
	root, err := openVerifiedFolder(vault, "files", info)
	if err != nil {
		return false, err
	}
	defer root.Close()
	var created bool
	var current string
	for _, part := range strings.Split(name, "/") {
		if err := ctx.Err(); err != nil {
			return created, err
		}
		current = path.Join(current, part)
		info, err := root.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			if err := root.Mkdir(current, 0700); err != nil {
				return created, err
			}
			created = true
			continue
		}
		if err != nil {
			return created, err
		}
		if !info.IsDir() {
			return created, fs.ErrExist
		}
	}
	return created, nil
}

func (target uploadTarget) destination(vault *storage.Root) (uploadDestination, error) {
	scope, err := shareInfo(vault, target.scope, target.kind)
	if err != nil {
		return uploadDestination{}, err
	}
	parent, err := statPath(vault, path.Dir(target.name))
	if err != nil {
		return uploadDestination{}, err
	}
	if !parent.IsDir() {
		return uploadDestination{}, fs.ErrNotExist
	}
	file, err := statPath(vault, target.name)
	if err != nil && (target.replace || !errors.Is(err, fs.ErrNotExist)) {
		return uploadDestination{}, err
	}
	if file != nil && (!target.replace || !file.Mode().IsRegular()) {
		return uploadDestination{}, fs.ErrExist
	}
	return uploadDestination{scope: scope, parent: parent, file: file}, nil
}

func stageUpload(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, target uploadTarget, stillAllowed func() bool) (string, bool) {
	if r.Method == http.MethodPatch {
		uploads, _ := r.Context().Value(chunkUploadContextKey{}).(*ChunkUploads)
		if uploads == nil || target.replace {
			errorJSON(w, http.StatusBadRequest, "This destination does not support chunked uploads.")
			return "", false
		}
		return uploads.put(w, r, workspace, target, stillAllowed)
	}
	return target.name, stageSingleUpload(w, r, workspace, target, stillAllowed)
}

func stageSingleUpload(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, target uploadTarget, stillAllowed func() bool) bool {
	maxBytes, limitErr := target.policy.Limits.Bound()
	if limitErr != nil {
		if r.ContentLength > maxBytes {
			errorJSON(w, http.StatusRequestEntityTooLarge, limitErr.Error())
			return false
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	}
	upload := prepareUpload(w, r, workspace, target, stillAllowed)
	if upload == nil {
		return false
	}
	defer upload.close()
	checksum, stagedInfo, ok := receiveUpload(w, r, upload.file, upload.before.file, limitErr)
	upload.file = nil
	if !ok {
		return false
	}
	return commitStagedUpload(w, r, workspace, upload.vault, target, upload.before, upload.stage, checksum, stagedInfo, stillAllowed)
}

func prepareUpload(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, target uploadTarget, stillAllowed func() bool) *preparedUpload {
	if target.parentToCreate != "" && !createFolder(w, r, workspace, target.parentToCreate, false, stillAllowed) {
		return nil
	}
	vault, err := workspace.Root.OpenRoot(".")
	if err != nil {
		fileError(w, err)
		return nil
	}
	workspace.Mu.Lock()
	before, err := target.destination(vault)
	workspace.Mu.Unlock()
	if err != nil {
		_ = vault.Close()
		if errors.Is(err, fs.ErrExist) {
			errorJSON(w, http.StatusConflict, "That destination is already in use.")
		} else {
			fileError(w, err)
		}
		return nil
	}
	stage := ".upload-" + rand.Text()
	temp, err := vault.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		_ = vault.Close()
		fileError(w, err)
		return nil
	}
	return &preparedUpload{vault: vault, file: temp, stage: stage, before: before}
}

func commitStagedUpload(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, vault *storage.Root, target uploadTarget,
	before uploadDestination, stage, checksum string, stagedInfo fs.FileInfo, stillAllowed func() bool) bool {
	if target.expectedSHA256 != "" {
		observed, verified, err := digestFile(r.Context(), vault, target.name, make([]byte, 64*1024), nil)
		if err != nil || observed != target.expectedSHA256 || !sameVersion(before.file, verified) {
			uploadConflict(w, target.shared)
			return false
		}
	}
	workspace.Mu.Lock()
	defer workspace.Mu.Unlock()
	if r.Context().Err() != nil {
		return false
	}
	if !stillAllowed() {
		if target.shared {
			errorJSON(w, http.StatusNotFound, "This share is no longer available.")
		} else {
			errorJSON(w, http.StatusUnauthorized, "Sign in to continue.")
		}
		return false
	}
	if workspace.Writers != 0 {
		errorJSON(w, http.StatusConflict, "A file transfer is writing to this vault. Try uploading again when it finishes.")
		return false
	}
	current, err := target.destination(vault)
	if err != nil || !storage.SameFile(before.scope, current.scope) || !storage.SameFile(before.parent, current.parent) || (target.replace && !sameVersion(before.file, current.file)) {
		uploadConflict(w, target.shared)
		return false
	}
	size := stagedInfo.Size()
	if check := target.policy.CheckSize; check != nil {
		if err := check(size); err != nil {
			uploadPublishError(w, target.shared, err)
			return false
		}
	}
	var afterPublish func() error
	if target.afterPublish != nil {
		afterPublish = func() error { return target.afterPublish(size) }
	}
	if vault.IsRemote() {
		err = publishRemoteUpload(r.Context(), workspace, vault, stage, target, afterPublish)
	} else {
		err = publishUpload(vault, stage, target.name, current.parent, target.replace, afterPublish)
	}
	if err != nil {
		uploadPublishError(w, target.shared, err)
		return false
	}
	_ = vault.Remove(stage)
	if name, ok := strings.CutPrefix(target.name, "files/"); ok && stagedInfo != nil {
		if info, err := vault.Lstat(target.name); err == nil && info.Mode().IsRegular() &&
			info.Size() == stagedInfo.Size() && info.ModTime().Equal(stagedInfo.ModTime()) &&
			(vault.IsRemote() || storage.SameFile(stagedInfo, info)) {
			workspace.RememberUploadHash(context.WithoutCancel(r.Context()), name, checksum, info)
		}
	}
	workspace.MarkChanged()
	if r.Header.Get(contentSHA256Header) != "" {
		w.Header().Set(contentSHA256Header, checksum)
	}
	return true
}

func uploadConflict(w http.ResponseWriter, shared bool) {
	if shared {
		errorJSON(w, http.StatusConflict, "The destination changed during the upload. Refresh the share and try again.")
		return
	}
	errorJSON(w, http.StatusConflict, "The destination changed during the upload. Refresh the folder and try again.")
}

func uploadPublishError(w http.ResponseWriter, shared bool, err error) {
	var limitErr *shares.UploadLimitError
	switch {
	case errors.As(err, &limitErr):
		errorJSON(w, http.StatusRequestEntityTooLarge, limitErr.Error())
	case errors.Is(err, shares.ErrUnavailable):
		errorJSON(w, http.StatusNotFound, "This share is no longer available.")
	case errors.Is(err, fs.ErrExist) || errors.Is(err, errFileChanged):
		uploadConflict(w, shared)
	default:
		fileError(w, err)
	}
}

func receiveUpload(w http.ResponseWriter, r *http.Request, temp storage.File, existing fs.FileInfo, limitErr *shares.UploadLimitError) (string, fs.FileInfo, bool) {
	defer temp.Close()
	controller := http.NewResponseController(w)
	// Apply the read timeout to idle time so a progressing upload can run to completion.
	renewDeadline := func() { _ = controller.SetReadDeadline(time.Now().Add(uploadReadIdleTimeout)) }
	renewDeadline()
	defer controller.SetReadDeadline(time.Time{})
	defer r.Body.Close()
	digest := sha256.New()
	body := contextReader{ctx: r.Context(), input: r.Body, onRead: func(n int) {
		if n > 0 {
			renewDeadline()
		}
	}}
	written, err := io.Copy(io.MultiWriter(temp, digest), body)
	if r.Context().Err() != nil {
		return "", nil, false
	}
	var tooLarge *http.MaxBytesError
	switch {
	case limitErr != nil && errors.As(err, &tooLarge):
		errorJSON(w, http.StatusRequestEntityTooLarge, limitErr.Error())
		return "", nil, false
	case os.IsTimeout(err):
		errorJSON(w, http.StatusRequestTimeout, "The upload stopped sending data. Try again.")
		return "", nil, false
	case errors.Is(err, unix.EFBIG):
		w.Header().Set("X-MyBackup-Storage-Limit", "1")
		errorJSON(w, http.StatusRequestEntityTooLarge, "The server’s storage rejected the file size.")
		return "", nil, false
	case errors.Is(err, io.ErrUnexpectedEOF):
		errorJSON(w, http.StatusBadRequest, "The upload was incomplete. Try again.")
		return "", nil, false
	case err != nil:
		fileError(w, err)
		return "", nil, false
	}
	checksum := hex.EncodeToString(digest.Sum(nil))
	if r.ContentLength >= 0 && written != r.ContentLength {
		errorJSON(w, http.StatusBadRequest, "The upload was incomplete. Try again.")
		return "", nil, false
	}
	if expected := r.Header.Get(contentSHA256Header); expected != "" && !strings.EqualFold(checksum, expected) {
		errorJSON(w, http.StatusBadRequest, "The uploaded copy did not match the original.")
		return "", nil, false
	}
	if existing != nil {
		err = temp.Chmod(existing.Mode().Perm())
	}
	if err == nil {
		err = temp.Sync()
	}
	var info fs.FileInfo
	if err == nil {
		info, err = temp.Stat()
		if err == nil && (!info.Mode().IsRegular() || info.Size() != written) {
			err = io.ErrShortWrite
		}
	}
	if err = errors.Join(err, temp.Close()); err != nil {
		fileError(w, err)
		return "", nil, false
	}
	return checksum, info, true
}

func publishRemoteUpload(ctx context.Context, workspace *storage.Workspace, vault *storage.Root, stage string, target uploadTarget, afterPublish func() error) error {
	if err := vault.RemoteRename(stage, target.name, target.replace); err != nil {
		return err
	}
	if afterPublish == nil {
		return nil
	}
	commitErr := afterPublish()
	if commitErr == nil {
		return nil
	}
	// Leave a recoverable original if the sharing registry could not commit.
	// Releasing the target path also lets a subsequent upload retry normally.
	info, err := vault.Lstat(target.name)
	if err != nil {
		return errors.Join(commitErr, err)
	}
	item, err := newTrashEntry(strings.TrimPrefix(target.name, "files/"), info, time.Now().UTC())
	if err != nil {
		return errors.Join(commitErr, err)
	}
	_, err = moveToTrash(context.WithoutCancel(ctx), workspace, []trashEntry{item}, nil)
	return errors.Join(commitErr, err)
}
func publishUpload(vault *storage.Root, stage, name string, expectedParent fs.FileInfo, replace bool, afterPublish func() error) error {
	// Keep the verified parent open so a concurrently changed path cannot redirect publication.
	destination, err := vault.Open(path.Dir(name))
	if err != nil {
		return err
	}
	defer destination.Close()
	parent, err := destination.Stat()
	if err != nil || !storage.SameFile(expectedParent, parent) {
		return errFileChanged
	}
	source, err := vault.Open(".")
	if err != nil {
		return err
	}
	defer source.Close()
	sourceFD, destinationFD := int(source.(*os.File).Fd()), int(destination.(*os.File).Fd())
	basename := path.Base(name)
	if replace {
		return unix.Renameat(sourceFD, stage, destinationFD, basename)
	}
	if err := unix.Linkat(sourceFD, stage, destinationFD, basename, 0); err != nil {
		return err
	}
	if afterPublish != nil {
		if err := afterPublish(); err != nil {
			return errors.Join(err, unlinkPublishedUpload(sourceFD, stage, destinationFD, basename))
		}
	}
	return nil
}

func unlinkPublishedUpload(sourceFD int, stage string, destinationFD int, basename string) error {
	var source, published unix.Stat_t
	if err := unix.Fstatat(sourceFD, stage, &source, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if err := unix.Fstatat(destinationFD, basename, &published, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if source.Dev != published.Dev || source.Ino != published.Ino {
		return errFileChanged
	}
	return unix.Unlinkat(destinationFD, basename, 0)
}
