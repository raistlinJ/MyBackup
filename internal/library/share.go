// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"sync"
	"time"

	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

var ErrInvalidSharePath = errors.New("choose a valid file or folder")

type sharedItem struct {
	Path             string    `json:"path"`
	Name             string    `json:"name"`
	Kind             string    `json:"kind"`
	Media            string    `json:"media,omitempty"`
	MediaType        string    `json:"mediaType,omitempty"`
	Size             int64     `json:"size"`
	Modified         time.Time `json:"modified"`
	Version          string    `json:"version,omitempty"`
	ConvertedPreview bool      `json:"convertedPreview,omitempty"`
}

type shareListing struct {
	Name                 string       `json:"name"`
	Kind                 string       `json:"kind"`
	Mode                 string       `json:"mode"`
	MaxUploadMB          int64        `json:"maxUploadMB,omitempty"`
	MaxTotalUploadMB     int64        `json:"maxTotalUploadMB,omitempty"`
	RemainingUploadBytes *int64       `json:"remainingUploadBytes,omitempty"`
	ExpiresAt            time.Time    `json:"expiresAt"` // Browser session expiration.
	SessionNeverExpires  bool         `json:"sessionNeverExpires,omitempty"`
	LinkExpiresAt        time.Time    `json:"linkExpiresAt,omitzero"`
	NeverExpires         bool         `json:"neverExpires,omitempty"`
	Path                 string       `json:"path"`
	Items                []sharedItem `json:"items"`
	MediaOnly            bool         `json:"mediaOnly,omitempty"`
}

func writeShareListing(w http.ResponseWriter, listing shareListing, share shares.Share) {
	listing.Mode = share.Mode
	listing.ExpiresAt = share.SessionExpiresAt
	listing.SessionNeverExpires = share.SessionExpiresAt.IsZero()
	if listing.SessionNeverExpires {
		// Keep the date field for clients that predate unbounded sessions.
		listing.ExpiresAt = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	}
	listing.NeverExpires = share.NeverExpires
	if !share.NeverExpires {
		listing.LinkExpiresAt = share.ExpiresAt
	}
	limits := share.Limits
	listing.MaxUploadMB = limits.PerFileMB
	if limits.TotalMB > 0 && listing.Mode == "write" {
		listing.MaxTotalUploadMB = limits.TotalMB
		listing.RemainingUploadBytes = &limits.RemainingBytes
	}
	w.Header().Set("Cache-Control", "private, no-store")
	jsonResponse(w, listing)
}

func sharedItemFrom(relative string, info fs.FileInfo) sharedItem {
	item := sharedItem{Path: relative, Name: info.Name(), Kind: "file", Size: info.Size(), Modified: info.ModTime().UTC()}
	if info.IsDir() {
		item.Kind, item.Size = "folder", 0
	} else {
		media := mediaFor(info.Name())
		item.Media = media.kind
		if media.kind == "image" || media.kind == "video" {
			item.MediaType = media.mime
		}
		item.ConvertedPreview = media.needsConvertedPreview()
		item.Version = fileVersion(info)
	}
	return item
}

func shareVaultPath(ownerPath string) (string, error) {
	name, ok := relativePath(ownerPath, true)
	if !ok {
		return "", ErrInvalidSharePath
	}
	return path.Join("files", name), nil
}

func ShareKind(workspace *storage.Workspace, ownerPath string) (string, error) {
	name, err := shareVaultPath(ownerPath)
	if err != nil {
		return "", err
	}
	info, err := statPath(workspace.Root, name)
	if err != nil {
		return "", err
	}
	return sharedItemFrom("", info).Kind, nil
}

func shareInfo(root *storage.Root, vaultPath, kind string) (fs.FileInfo, error) {
	info, err := statPath(root, vaultPath)
	if err != nil {
		return nil, err
	}
	if (kind == "file" && info.Mode().IsRegular()) || (kind == "folder" && info.IsDir()) {
		return info, nil
	}
	return nil, fs.ErrNotExist
}

func openVerifiedFolder(vault *storage.Root, name string, before fs.FileInfo) (*storage.Root, error) {
	root, err := vault.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !storage.SameFile(before, info) {
		root.Close()
		return nil, fs.ErrNotExist
	}
	return root, nil
}

func ListShare(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, share shares.Share) {
	name, err := shareVaultPath(share.Path)
	kind := share.Kind
	requested := r.URL.Query().Get("path")
	relative, valid := relativePath(requested, true)
	if err != nil || !valid || (kind == "file" && requested != "") {
		errorJSON(w, http.StatusBadRequest, "Choose a valid folder in this share.")
		return
	}
	info, err := shareInfo(workspace.Root, name, kind)
	if err != nil {
		fileError(w, err)
		return
	}
	label := info.Name()
	if share.Path == "" {
		label = "Files"
	}
	items := []sharedItem{sharedItemFrom("", info)}
	mediaOnly := items[0].Media != ""
	if kind == "folder" {
		root, err := openVerifiedFolder(workspace.Root, name, info)
		if err != nil {
			fileError(w, err)
			return
		}
		defer root.Close()
		items, err = listSharedFolder(r, root, relative)
		if err != nil {
			if r.Context().Err() == nil {
				fileError(w, err)
			}
			return
		}
		if requested == "" && r.URL.Query().Get("classify") == "1" {
			mediaOnly = shareContainsOnlyMedia(items, func(folder string, visit sharedMediaVisitor) error {
				return walkSharedMedia(r.Context(), root, folder, visit)
			})
		}
	}
	writeShareListing(w, shareListing{
		Name: label, Kind: kind, Path: requested, Items: items, MediaOnly: mediaOnly,
	}, share)
}

type sharedMediaVisitor func(string) error

func shareContainsOnlyMedia(items []sharedItem, scan func(string, sharedMediaVisitor) error) bool {
	foundMedia := false
	for _, item := range items {
		if item.Kind != "folder" {
			if item.Media == "" {
				return false
			}
			foundMedia = true
		}
	}
	nonMedia := errors.New("share contains non-media files")
	for _, item := range items {
		if item.Kind != "folder" {
			continue
		}
		if err := scan(item.Path, func(name string) error {
			if mediaFor(name).kind == "" {
				return nonMedia
			}
			foundMedia = true
			return nil
		}); err != nil {
			return false
		}
	}
	return foundMedia
}

func walkSharedMedia(ctx context.Context, root *storage.Root, folder string, visit sharedMediaVisitor) error {
	return walkFiles(ctx, root, folder, func(name string, _ fs.DirEntry) error {
		if _, valid := relativePath(name, false); !valid {
			return nil
		}
		return visit(name)
	})
}

func listSharedFolder(r *http.Request, root *storage.Root, relative string) ([]sharedItem, error) {
	if err := checkFolder(root, relative); err != nil {
		return nil, err
	}
	children, err := fs.ReadDir(root.FS(), relative)
	if err != nil {
		return nil, err
	}
	folders, files := make([]sharedItem, 0), make([]sharedItem, 0)
	for _, child := range children {
		if err := r.Context().Err(); err != nil {
			return nil, err
		}
		name, valid := relativePath(path.Join(relative, child.Name()), false)
		if !valid || (!child.IsDir() && !child.Type().IsRegular()) {
			continue
		}
		info, err := child.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			folders = append(folders, sharedItemFrom(name, info))
		} else if info.Mode().IsRegular() {
			files = append(files, sharedItemFrom(name, info))
		}
	}
	return append(folders, files...), nil
}

func DownloadShare(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, ownerPath, kind string) {
	downloadShare(w, r, workspace, ownerPath, kind, r.URL.Query().Get("path"), nil)
}

// SharedVideo handles the same paths as guest downloads but only accepts videos
// and always serves the original. A check-only request validates the handoff scope.
func SharedVideo(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, ownerPath, kind, requested string, folder *shares.Folder, ready func()) {
	if folder != nil {
		reference, relative, ok := sharedFolderDownloadPath(w, *folder, requested)
		if !ok {
			return
		}
		ownerPath, kind, requested = reference.Path, reference.Kind, relative
	}
	downloadShare(w, r, workspace, ownerPath, kind, requested, func(file storage.File, info fs.FileInfo) {
		if mediaFor(info.Name()).kind != "video" || info.Size() <= 0 {
			errorJSON(w, http.StatusUnsupportedMediaType, "Choose a video in this share.")
			return
		}
		if ready != nil {
			ready()
			return
		}
		version := fmt.Sprintf("%q/%q/%q/%q/%d", workspace.Root.Name(), ownerPath, requested, fileVersion(info), info.Size())
		w.Header().Set("ETag", fmt.Sprintf("\"%x\"", sha256.Sum256([]byte(version))))
		serveOriginal(w, r, file, info, info.Name())
	})
}

func downloadShare(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, ownerPath, kind, requested string, original func(storage.File, fs.FileInfo)) {
	name, err := shareVaultPath(ownerPath)
	if _, valid := relativePath(requested, kind == "file"); err != nil || !valid || (kind == "file" && requested != "") {
		errorJSON(w, http.StatusBadRequest, "Choose a valid file in this share.")
		return
	}
	root := workspace.Root
	shared, err := shareInfo(root, name, kind)
	if err != nil {
		fileError(w, err)
		return
	}
	if kind == "folder" {
		root, err = openVerifiedFolder(root, name, shared)
		if err != nil {
			fileError(w, err)
			return
		}
		defer root.Close()
		name = requested
	}
	file, info, err := openRegular(root, name)
	if err != nil {
		fileError(w, err)
		return
	}
	defer file.Close()
	if kind == "file" && !storage.SameFile(shared, info) {
		fileError(w, fs.ErrNotExist)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if original != nil {
		original(file, info)
		return
	}
	switch r.URL.Query().Get("view") {
	case "thumbnail", "preview":
		serveSharedMedia(w, r, file, info, workspace.Root, path.Join(ownerPath, requested))
	default:
		if r.URL.Query().Get("format") == "jpg" {
			sharedPreviewHandler().downloadHEIFAsJPEG(w, r, file, info, path.Join(ownerPath, requested), workspace.Root, true)
			return
		}
		serveOriginal(w, r, file, info, info.Name())
	}
}

var sharedPreviewHandler = sync.OnceValue(newPreviewHandler)

func serveSharedMedia(w http.ResponseWriter, r *http.Request, file storage.File, info fs.FileInfo, root *storage.Root, name string) {
	media := mediaFor(name)
	query := r.URL.Query()
	if query.Get("view") == "thumbnail" {
		h := sharedPreviewHandler()
		if media.kind == "image" || media.kind == "video" && h.ffmpeg != "" {
			h.serveJPEG(w, r, file, info, name, thumbnailEdge, root, true, "")
			return
		}
		errorJSON(w, http.StatusUnsupportedMediaType, "This file is available as an original download.")
		return
	}
	edge := previewEdge
	if query.Get("size") == "full" {
		if !media.isHEIF() {
			errorJSON(w, http.StatusUnsupportedMediaType, "Full-size viewing is available for HEIC and HEIF images.")
			return
		}
		edge = fullSizeEdge
	}
	if media.inline || (media.isHEIF() && query.Get("original") == "1") {
		serveInlineMedia(w, r, file, info, media, path.Base(name))
		return
	} else if h := sharedPreviewHandler(); h.canRenderImage(media) {
		h.serveJPEG(w, r, file, info, name, edge, root, true, "")
		return
	}
	errorJSON(w, http.StatusUnsupportedMediaType, "This file is available as an original download.")
}

func UploadShare(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, ownerPath, kind string, policy ShareUploadPolicy, stillAllowed func() bool, afterPublish func(int64) error) {
	scope, err := shareVaultPath(ownerPath)
	requested := r.URL.Query().Get("path")
	if kind == "folder" && r.URL.Query().Has("replace") {
		errorJSON(w, http.StatusForbidden, "Only the share owner can replace files in a shared folder.")
		return
	}
	replace := kind == "file" && r.URL.Query().Get("replace") == "1"
	relative, valid := relativePath(requested, kind == "file")
	if err != nil || !valid || (kind == "file" && (requested != "" || !replace)) {
		errorJSON(w, http.StatusBadRequest, "Choose a valid upload destination in this share.")
		return
	}
	if _, ok := stageUpload(w, r, workspace, uploadTarget{scope: scope, name: path.Join(scope, relative), kind: kind, replace: replace,
		shared: true, policy: policy, afterPublish: afterPublish}, stillAllowed); ok {
		w.WriteHeader(http.StatusNoContent)
	}
}
