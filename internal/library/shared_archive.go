// Copyright © 2026 Jaime C. Acosta

package library

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"

	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

type archiveScope struct {
	path string
	info fs.FileInfo
}

type archiveTarget struct {
	scope    archiveScope
	relative string
	name     string
	info     fs.FileInfo
}

type archiveJPEGRenderer func(context.Context, storage.File, fs.FileInfo, string) []byte

type zipDownload struct {
	writer        *zip.Writer
	buffer        []byte
	renderJPEG    archiveJPEGRenderer
	names         map[string]bool
	siblingDir    string
	siblingNames  map[string]bool
	fallbacks     []string
	fallbackCount int
	progress      *zipProgressJob
}

// DownloadShareArchive streams the selected guest-visible items as a ZIP.
func DownloadShareArchive(w http.ResponseWriter, r *http.Request, workspace *storage.Workspace, share shares.Share, folder shares.Folder, paths []string) {
	ctx := r.Context()
	targets, err := sharedArchiveTargets(ctx, workspace.Root, share, folder, paths)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, ErrInvalidSharePath) {
			errorJSON(w, http.StatusBadRequest, "Choose valid files or folders in this share.")
		} else {
			fileError(w, err)
		}
		return
	}

	filename := "Shared files"
	if share.Kind == "collection" && folder.Name != "" {
		filename = folder.Name
	} else if share.Kind == "folder" && share.Path != "" {
		filename = path.Base(share.Path)
	}
	writeArchive(w, r, workspace.Root, filename, targets, nil, nil)
}

func writeArchive(w http.ResponseWriter, r *http.Request, vault *storage.Root, filename string, targets []archiveTarget, renderJPEG archiveJPEGRenderer, progress *zipProgressJob) {
	ctx := r.Context()
	if progress != nil {
		total, err := countArchiveHEIF(ctx, vault, targets)
		if err != nil {
			if ctx.Err() == nil {
				fileError(w, err)
			}
			return
		}
		progress.startArchive(total)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
		"filename": portableArchiveSegment(filename) + ".zip",
	}))
	archive := zipDownload{writer: zip.NewWriter(w), buffer: make([]byte, 128<<10), renderJPEG: renderJPEG, progress: progress}
	if renderJPEG != nil {
		archive.names = make(map[string]bool)
		// Hand the streaming download to the browser before preparing its first photo.
		_ = http.NewResponseController(w).Flush()
	}
	for _, target := range targets {
		if err := walkArchiveTarget(ctx, vault, target, func(root *storage.Root, relative, name string, expected fs.FileInfo) error {
			if expected != nil && expected.IsDir() {
				_, err := archive.createEntry(name, expected)
				return err
			}
			return archive.writeFile(ctx, root, relative, name, expected)
		}); err != nil {
			if ctx.Err() != nil && progress == nil {
				return
			}
			panic(http.ErrAbortHandler)
		}
	}
	if err := archive.writeConversionNotes(); err != nil && (ctx.Err() == nil || progress != nil) {
		panic(http.ErrAbortHandler)
	}
	if err := archive.writer.Close(); err != nil {
		if ctx.Err() == nil || progress != nil {
			panic(http.ErrAbortHandler)
		}
		return
	}
	if ctx.Err() == nil {
		progress.complete()
	} else if progress != nil {
		panic(http.ErrAbortHandler)
	}
}

func countArchiveHEIF(ctx context.Context, vault *storage.Root, targets []archiveTarget) (int, error) {
	total := 0
	for _, target := range targets {
		err := walkArchiveTarget(ctx, vault, target, func(_ *storage.Root, relative, _ string, expected fs.FileInfo) error {
			if (expected == nil || !expected.IsDir()) && mediaFor(relative).isHEIF() {
				total++
			}
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

func sharedArchiveTargets(ctx context.Context, vault *storage.Root, share shares.Share, folder shares.Folder, paths []string) ([]archiveTarget, error) {
	if len(paths) == 0 || (share.Kind != "folder" && share.Kind != "collection") {
		return nil, ErrInvalidSharePath
	}
	refs := make(map[string]shares.Reference)
	if share.Kind == "folder" {
		refs[""] = shares.Reference{Path: share.Path, Kind: "folder"}
	} else {
		for _, reference := range folder.Items {
			if reference.Path != "" {
				refs[reference.Alias] = reference
			}
		}
	}

	paths = slices.Compact(slices.Sorted(slices.Values(paths)))
	scopes := make(map[string]archiveScope)
	var targets []archiveTarget
	for _, name := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, valid := relativePath(name, false); !valid {
			return nil, ErrInvalidSharePath
		}
		alias, relative := "", name
		if share.Kind == "collection" {
			alias, relative, _ = strings.Cut(name, "/")
			if relative == "" {
				relative = "."
			}
		}
		reference, exists := refs[alias]
		if !exists || (reference.Kind == "file" && relative != ".") {
			return nil, fs.ErrNotExist
		}
		scope, cached := scopes[alias]
		if !cached {
			vaultPath, err := shareVaultPath(reference.Path)
			if err != nil {
				return nil, err
			}
			info, err := shareInfo(vault, vaultPath, reference.Kind)
			if err != nil {
				return nil, err
			}
			scope = archiveScope{path: vaultPath, info: info}
			scopes[alias] = scope
		}
		info := scope.info
		if relative != "." {
			var err error
			info, err = statPath(vault, path.Join(scope.path, relative))
			if err != nil {
				return nil, err
			}
		}
		targets = append(targets, archiveTarget{scope: scope, relative: relative, name: name, info: info})
	}
	return withoutCoveredArchiveTargets(targets), nil
}

func withoutCoveredArchiveTargets(targets []archiveTarget) []archiveTarget {
	directories := make(map[string]bool)
	for _, target := range targets {
		if target.info.IsDir() {
			directories[target.name] = true
		}
	}
	return slices.DeleteFunc(targets, func(target archiveTarget) bool {
		for parent := path.Dir(target.name); parent != "."; parent = path.Dir(parent) {
			if directories[parent] {
				return true
			}
		}
		return false
	})
}

func walkArchiveTarget(ctx context.Context, vault *storage.Root, target archiveTarget, visit func(*storage.Root, string, string, fs.FileInfo) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !target.scope.info.IsDir() {
		return visit(vault, target.scope.path, target.name, target.info)
	}
	root, err := openVerifiedFolder(vault, target.scope.path, target.scope.info)
	if err != nil {
		return err
	}
	defer root.Close()
	if !target.info.IsDir() {
		return visit(root, target.relative, target.name, target.info)
	}
	if target.relative != "." {
		selected, err := openVerifiedFolder(root, target.relative, target.info)
		if err != nil {
			return err
		}
		defer selected.Close()
		root = selected
	}
	return fs.WalkDir(root.FS(), ".", func(relative string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, fs.ErrNotExist) && relative != "." {
			return nil
		}
		if err != nil {
			return err
		}
		if relative != "." {
			if _, valid := relativePath(relative, false); !valid {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
		}
		name := path.Join(target.name, relative)
		if entry.IsDir() {
			info, err := statPath(root, relative)
			if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
				return fs.SkipDir
			}
			if err != nil {
				return err
			}
			return visit(root, relative, name, info)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		err = visit(root, relative, name, nil)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

func (archive *zipDownload) writeFile(ctx context.Context, root *storage.Root, relative, name string, expected fs.FileInfo) error {
	file, info, err := openRegular(root, relative)
	if err != nil {
		return err
	}
	defer file.Close()
	if expected != nil && !storage.SameFile(expected, info) {
		return fs.ErrNotExist
	}
	keptOriginal := false
	if archive.renderJPEG != nil && mediaFor(relative).isHEIF() {
		archive.progress.startPhoto(name)
		jpegName, err := archive.jpegName(root, relative, name)
		if err == nil {
			if data := archive.renderJPEG(ctx, file, info, name); len(data) > 0 {
				writer, err := archive.createEntry(jpegName, info)
				if err != nil {
					return err
				}
				_, err = writer.Write(data)
				if err == nil {
					archive.progress.finishPhoto(false)
				}
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		archive.fallbackCount++
		keptOriginal = true
		if len(archive.fallbacks) < 100 {
			archive.fallbacks = append(archive.fallbacks, portableArchivePath(name))
		}
	}
	writer, err := archive.createEntry(name, info)
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(writer, contextReader{ctx: ctx, input: file}, archive.buffer)
	if keptOriginal && err == nil {
		archive.progress.finishPhoto(true)
	}
	return err
}

func (archive *zipDownload) jpegName(root *storage.Root, relative, name string) (string, error) {
	dir := path.Dir(name)
	if archive.siblingNames == nil || archive.siblingDir != dir {
		siblings, err := fs.ReadDir(root.FS(), path.Dir(relative))
		if err != nil {
			return "", err
		}
		archive.siblingDir = dir
		archive.siblingNames = make(map[string]bool, len(siblings))
		for _, sibling := range siblings {
			archive.siblingNames[archivePathKey(path.Join(dir, sibling.Name()))] = true
		}
	}
	stem := strings.TrimSuffix(name, path.Ext(name))
	return archive.availableName(stem, ".jpg", archive.siblingNames), nil
}

func (archive *zipDownload) availableName(stem, extension string, reserved map[string]bool) string {
	name := stem + extension
	for number := 2; archive.names[archivePathKey(name)] || reserved[archivePathKey(name)]; number++ {
		name = fmt.Sprintf("%s (%d)%s", stem, number, extension)
	}
	return name
}

func (archive *zipDownload) writeConversionNotes() error {
	if archive.fallbackCount == 0 {
		return nil
	}
	writer, err := archive.writer.Create(archive.availableName("JPG conversion notes", ".txt", nil))
	if err != nil {
		return err
	}
	notes := fmt.Sprintf("%d photo(s) could not be converted to JPG. Their originals are included.\n\n", archive.fallbackCount)
	notes += strings.Join(archive.fallbacks, "\n") + "\n"
	if remaining := archive.fallbackCount - len(archive.fallbacks); remaining > 0 {
		notes += fmt.Sprintf("…and %d more.\n", remaining)
	}
	_, err = io.WriteString(writer, notes)
	return err
}

func (archive *zipDownload) createEntry(name string, info fs.FileInfo) (io.Writer, error) {
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return nil, err
	}
	header.Name = portableArchivePath(name)
	if archive.names != nil {
		archive.names[strings.ToLower(header.Name)] = true
	}
	header.SetMode(info.Mode().Type() | info.Mode().Perm())
	if info.IsDir() {
		header.Name += "/"
	}
	return archive.writer.CreateHeader(header)
}

func archivePathKey(name string) string {
	return strings.ToLower(portableArchivePath(name))
}

func portableArchivePath(name string) string {
	parts := strings.Split(name, "/")
	for index := range parts {
		parts[index] = portableArchiveSegment(parts[index])
	}
	return strings.Join(parts, "/")
}

// Encode ambiguous path characters before giving names to ZIP extractors.
func portableArchiveSegment(name string) string {
	const hexDigits = "0123456789ABCDEF"
	end := len(strings.TrimRight(name, ". "))
	device, _, _ := strings.Cut(strings.ToUpper(name), ".")
	device = strings.TrimRight(device, " ")
	reserved := slices.Contains([]string{"CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$"}, device)
	if len(device) > 3 && (device[:3] == "COM" || device[:3] == "LPT") {
		suffix := device[3:]
		reserved = strings.Contains("123456789¹²³", suffix) && len([]rune(suffix)) == 1
	}
	var result strings.Builder
	for i := range len(name) {
		char := name[i]
		if i >= end || i == 0 && reserved || char <= 31 || strings.ContainsRune(`%/\:<>"|?*`, rune(char)) {
			result.WriteByte('%')
			result.WriteByte(hexDigits[char>>4])
			result.WriteByte(hexDigits[char&15])
		} else {
			result.WriteByte(char)
		}
	}
	return result.String()
}
