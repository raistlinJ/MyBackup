// Copyright © 2026 Jaime C. Acosta

package library

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"mime"
	"mybackup/internal/storage"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (h *handler) files(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	field, order := query.Get("sort"), query.Get("order")
	switch field {
	case "", "name", "modified", "size":
	default:
		errorJSON(w, http.StatusBadRequest, "Select a valid Files sort column.")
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
	root, name, ok := h.folderListingRoot(w, r)
	if !ok {
		return
	}
	defer root.Close()
	revision := workspaceRevision(h.workspace(r))
	items, err := listFolder(r.Context(), root, name, matches, h.entry)
	if err != nil {
		if r.Context().Err() == nil {
			fileError(w, err)
		}
		return
	}
	if order == "desc" || field == "size" || field == "modified" {
		sortFolder(items, field, order == "desc")
	}
	paginated(w, r, items, revision)
}

func (h *handler) fileSelection(w http.ResponseWriter, r *http.Request) {
	matches, ok := filenameFilter(w, r.URL.Query())
	if !ok {
		return
	}
	root, name, ok := h.folderListingRoot(w, r)
	if !ok {
		return
	}
	defer root.Close()
	paths, err := listFolder(r.Context(), root, name, matches, func(name string, _ fs.FileInfo) string { return name })
	if err != nil {
		if r.Context().Err() == nil {
			fileError(w, err)
		}
		return
	}
	jsonResponse(w, pathSelection{Paths: paths})
}

func filenameFilter(w http.ResponseWriter, query url.Values) (func(string) bool, bool) {
	const maxLength = 512
	filter := query.Get("q")
	if len(filter) > maxLength*utf8.UTFMax || utf8.RuneCountInString(filter) > maxLength {
		errorJSON(w, http.StatusBadRequest, "Search terms can be at most 512 characters.")
		return nil, false
	}
	if filter == "" {
		return nil, true
	}
	if query.Get("regex") == "1" {
		pattern, err := regexp.Compile(filter)
		if err != nil {
			errorJSON(w, http.StatusBadRequest, "Invalid regular expression. "+err.Error())
			return nil, false
		}
		return pattern.MatchString, true
	}
	needle := strings.ToLower(filter)
	return func(name string) bool {
		return strings.Contains(strings.ToLower(name), needle)
	}, true
}

func sortFolder(items []entry, field string, descending bool) {
	slices.SortFunc(items, func(a, b entry) int {
		if a.Kind == "folder" && b.Kind != "folder" {
			return -1
		}
		if b.Kind == "folder" && a.Kind != "folder" {
			return 1
		}
		var order int
		switch field {
		case "modified":
			order = a.Modified.Compare(b.Modified)
		case "size":
			order = cmp.Compare(a.Size, b.Size)
		default:
			order = cmp.Compare(a.Name, b.Name)
		}
		if order == 0 {
			return cmp.Compare(a.Name, b.Name)
		}
		if descending {
			return -order
		}
		return order
	})
}

func (h *handler) folderListingRoot(w http.ResponseWriter, r *http.Request) (*storage.Root, string, bool) {
	name, valid := relativePath(r.URL.Query().Get("path"), true)
	if !valid {
		errorJSON(w, http.StatusBadRequest, "Select a valid folder.")
		return nil, "", false
	}
	root, ok := h.withFiles(w, r)
	return root, name, ok
}

// An empty folder allows selections from anywhere in the vault.
func validSelectionPaths(folder string, paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	seen := make(map[string]bool, len(paths))
	for _, name := range paths {
		if _, valid := relativePath(name, false); !valid || (folder != "" && path.Dir(name) != folder) || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

func listFolder[T any](ctx context.Context, root *storage.Root, name string, matches func(string) bool, item func(string, fs.FileInfo) T) ([]T, error) {
	if err := checkFolder(root, name); err != nil {
		return nil, err
	}
	children, err := fs.ReadDir(root.FS(), name)
	if err != nil {
		return nil, err
	}
	folders, files := make([]T, 0), make([]T, 0)
	for _, child := range children {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if matches != nil && !matches(child.Name()) {
			continue
		}
		childPath := path.Join(name, child.Name())
		if _, valid := relativePath(childPath, false); !valid {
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
			folders = append(folders, item(childPath, info))
		} else if info.Mode().IsRegular() {
			files = append(files, item(childPath, info))
		}
	}
	return append(folders, files...), nil
}

func (h *handler) media(w http.ResponseWriter, r *http.Request) {
	name, valid := relativePath(r.URL.Query().Get("path"), true)
	kind := r.URL.Query().Get("kind")
	if !valid || (kind != "" && kind != "image" && kind != "video" && kind != "audio") {
		errorJSON(w, http.StatusBadRequest, "Select a valid folder and media type.")
		return
	}
	root, ok := h.withFiles(w, r)
	if !ok {
		return
	}
	defer root.Close()
	revision := workspaceRevision(h.workspace(r))
	items := make([]entry, 0)
	err := walkFiles(r.Context(), root, name, func(name string, file fs.DirEntry) error {
		media := mediaFor(name)
		if media.kind == "" || (kind != "" && kind != media.kind) {
			return nil
		}
		info, err := file.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			items = append(items, h.entry(name, info))
		}
		return nil
	})
	if err != nil {
		if r.Context().Err() == nil {
			fileError(w, err)
		}
		return
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Modified.Equal(items[j].Modified) {
			return items[i].Path < items[j].Path
		}
		return items[i].Modified.After(items[j].Modified)
	})
	paginated(w, r, items, revision)
}

func checkFolder(root *storage.Root, name string) error {
	info, err := statPath(root, name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fs.ErrNotExist
	}
	return nil
}

func walkFiles(ctx context.Context, root *storage.Root, start string, visit func(string, fs.DirEntry) error) error {
	if err := checkFolder(root, start); err != nil {
		return err
	}
	return fs.WalkDir(root.FS(), start, func(name string, file fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, fs.ErrNotExist) && name != start {
			return nil
		}
		if err != nil {
			return err
		}
		if storage.IsSFTPIndexMetadata(name) {
			if file.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if name == start || file.IsDir() && fs.ValidPath(name) {
			return nil
		}
		if file.IsDir() {
			return fs.SkipDir
		}
		if !file.Type().IsRegular() || !fs.ValidPath(name) {
			return nil
		}
		err = visit(name, file)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

type mediaFormat struct {
	kind   string
	mime   string
	inline bool
}

var mediaFormats = map[string]mediaFormat{
	".avif": {"image", "image/avif", true},
	".bmp":  {"image", "image/bmp", true},
	".gif":  {"image", "image/gif", true},
	".heic": {"image", "image/heic", false},
	".heif": {"image", "image/heif", false},
	".jpeg": {"image", "image/jpeg", true},
	".jpg":  {"image", "image/jpeg", true},
	".png":  {"image", "image/png", true},
	".tif":  {"image", "image/tiff", false},
	".tiff": {"image", "image/tiff", false},
	".webp": {"image", "image/webp", true},
	".3gp":  {"video", "video/3gpp", false},
	".avi":  {"video", "video/x-msvideo", false},
	".flv":  {"video", "video/x-flv", false},
	".m4v":  {"video", "video/mp4", true},
	".mkv":  {"video", "video/x-matroska", false},
	".mov":  {"video", "video/quicktime", true},
	".mp4":  {"video", "video/mp4", true},
	".mpeg": {"video", "video/mpeg", false},
	".mpg":  {"video", "video/mpeg", false},
	".mts":  {"video", "video/mp2t", false},
	".ogv":  {"video", "video/ogg", true},
	".webm": {"video", "video/webm", true},
	".wmv":  {"video", "video/x-ms-wmv", false},
	".aac":  {"audio", "audio/aac", true},
	".aif":  {"audio", "audio/aiff", false},
	".aiff": {"audio", "audio/aiff", false},
	".flac": {"audio", "audio/flac", true},
	".m4a":  {"audio", "audio/mp4", true},
	".mp3":  {"audio", "audio/mpeg", true},
	".oga":  {"audio", "audio/ogg", true},
	".ogg":  {"audio", "audio/ogg", true},
	".opus": {"audio", "audio/ogg", true},
	".wav":  {"audio", "audio/wav", true},
}

func mediaFor(name string) mediaFormat {
	return mediaFormats[strings.ToLower(path.Ext(name))]
}

func (format mediaFormat) needsConvertedPreview() bool {
	return format.kind == "image" && !format.inline
}

func (h *handler) mediaFile(w http.ResponseWriter, r *http.Request) (storage.File, fs.FileInfo, string, bool) {
	name, valid := relativePath(r.URL.Query().Get("path"), false)
	if !valid {
		errorJSON(w, http.StatusBadRequest, "Select a valid file.")
		return nil, nil, "", false
	}
	root, ok := h.withFiles(w, r)
	if !ok {
		return nil, nil, "", false
	}
	defer root.Close()
	file, info, err := openRegular(root, name)
	if err != nil {
		fileError(w, err)
		return nil, nil, "", false
	}
	return file, info, name, true
}

func (h *handler) fileInfo(w http.ResponseWriter, r *http.Request) {
	file, info, name, ok := h.mediaFile(w, r)
	if !ok {
		return
	}
	defer file.Close()
	jsonResponse(w, struct {
		entry
		Created *time.Time `json:"created,omitempty"`
	}{h.entry(name, info), creationTime(localHandle(file), info)})
}

func (h *handler) fileChecksum(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	name, valid := relativePath(query.Get("path"), false)
	size, err := strconv.ParseInt(query.Get("size"), 10, 64)
	if !valid || err != nil || size < 0 {
		errorJSON(w, http.StatusBadRequest, "Select a valid file and expected size.")
		return
	}
	root, ok := h.withFiles(w, r)
	if !ok {
		return
	}
	defer root.Close()
	before, err := statPath(root, name)
	if err != nil {
		fileError(w, err)
		return
	}
	if !before.Mode().IsRegular() || before.Size() != size {
		errorJSON(w, http.StatusConflict, "The server file differs from the expected original.")
		return
	}
	// Re-read the current file even when a catalog or upload receipt has a digest.
	digest, after, err := digestCurrentFile(r.Context(), root, name, make([]byte, 128<<10), true, nil)
	if r.Context().Err() != nil {
		return
	}
	if errors.Is(err, errFileChanged) || (err == nil && !sameVersion(before, after)) {
		errorJSON(w, http.StatusConflict, "The server file changed during verification.")
		return
	}
	if err != nil {
		fileError(w, err)
		return
	}
	jsonResponse(w, struct {
		SHA256 string `json:"sha256"`
	}{digest})
}

func (h *handler) download(w http.ResponseWriter, r *http.Request) {
	file, info, name, ok := h.mediaFile(w, r)
	if !ok {
		return
	}
	defer file.Close()
	if r.URL.Query().Get("format") == "jpg" {
		h.downloadHEIFAsJPEG(w, r, file, info, name, h.workspace(r).Root, false)
		return
	}
	serveOriginal(w, r, file, info, path.Base(name))
}

func serveOriginal(w http.ResponseWriter, r *http.Request, file storage.File, info fs.FileInfo, name string) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeContent(w, r, name, info.ModTime(), file)
}

func (h *handler) preview(w http.ResponseWriter, r *http.Request) {
	file, info, name, ok := h.mediaFile(w, r)
	if !ok {
		return
	}
	defer file.Close()
	media := mediaFor(name)
	if r.URL.Query().Get("size") == "full" {
		if !media.isHEIF() {
			errorJSON(w, http.StatusUnsupportedMediaType, "Full-size viewing is available for HEIC and HEIF images.")
			return
		}
		if r.URL.Query().Get("original") == "1" {
			serveInlineMedia(w, r, file, info, media, path.Base(name))
			return
		}
		if !h.canRenderImage(media) {
			errorJSON(w, http.StatusUnsupportedMediaType, "A full-size preview is unavailable.")
			return
		}
		h.serveJPEG(w, r, file, info, name, fullSizeEdge, h.workspace(r).Root, false, "")
		return
	}
	if media.inline {
		serveInlineMedia(w, r, file, info, media, path.Base(name))
		return
	}
	if h.canRenderImage(media) {
		h.serveJPEG(w, r, file, info, name, previewEdge, h.workspace(r).Root, false, "")
		return
	}
	if textPreviewSupported(name) {
		const limit = 256 << 10
		content, err := io.ReadAll(io.LimitReader(file, limit+1))
		if err != nil {
			fileError(w, err)
			return
		}
		if bytes.IndexByte(content, 0) >= 0 {
			errorJSON(w, http.StatusUnsupportedMediaType, "This file is available as an original download.")
			return
		}
		jsonResponse(w, struct {
			Text      string `json:"text"`
			Truncated bool   `json:"truncated"`
		}{string(content[:min(len(content), limit)]), len(content) > limit})
		return
	}
	errorJSON(w, http.StatusUnsupportedMediaType, "This file is available as an original download.")
}

func serveInlineMedia(w http.ResponseWriter, r *http.Request, file storage.File, info fs.FileInfo, media mediaFormat, name string) {
	w.Header().Set("Content-Type", media.mime)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, name, info.ModTime(), file)
}

func textPreviewSupported(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".txt", ".md", ".csv", ".tsv", ".json", ".log", ".yaml", ".yml", ".toml", ".ini":
		return true
	default:
		return false
	}
}

func localHandle(file storage.File) *os.File { f, _ := file.(*os.File); return f }
