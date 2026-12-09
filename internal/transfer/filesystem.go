// Copyright © 2026 Jaime C. Acosta

package transfer

import (
	"errors"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"unicode/utf8"

	"github.com/pkg/sftp"
	"mybackup/internal/storage"
)

type filesystem struct {
	root      *storage.Root
	workspace *storage.Workspace
	handles   chan struct{}
}

func localName(name string) (string, error) {
	relative := strings.TrimPrefix(path.Clean("/"+name), "/")
	if relative == "" {
		return ".", nil
	}
	return filepath.Localize(relative)
}

// Avoid disclosing the server's storage paths in SFTP status packets.
func clientError(err error) error {
	var pathError *os.PathError
	if errors.As(err, &pathError) {
		return pathError.Err
	}
	var linkError *os.LinkError
	if errors.As(err, &linkError) {
		return linkError.Err
	}
	return err
}

func isVisible(info os.FileInfo) bool {
	return (info.IsDir() || info.Mode().IsRegular()) && utf8.ValidString(info.Name())
}

func (f *filesystem) stat(name string) (os.FileInfo, error) {
	info, err := f.root.Lstat(name)
	if err != nil {
		return nil, clientError(err)
	}
	if !isVisible(info) {
		return nil, sftp.ErrSSHFxPermissionDenied
	}
	return info, nil
}

func (f *filesystem) open(r *sftp.Request, mode int, permission os.FileMode, directory bool) (*fileHandle, error) {
	name, err := localName(r.Filepath)
	if err != nil {
		return nil, err
	}
	f.workspace.Mu.Lock()
	defer f.workspace.Mu.Unlock()

	info, err := f.stat(name)
	switch {
	case err != nil:
		if !errors.Is(err, os.ErrNotExist) || mode&os.O_CREATE == 0 {
			return nil, err
		}
	case directory && !info.IsDir():
		return nil, syscall.ENOTDIR
	case !directory && info.IsDir():
		return nil, syscall.EISDIR
	}

	select {
	case f.handles <- struct{}{}:
	default:
		return nil, errors.New("too many open SFTP handles")
	}
	file, err := f.root.OpenFile(name, mode, permission)
	if err != nil {
		<-f.handles
		return nil, clientError(err)
	}
	writable := mode&(os.O_WRONLY|os.O_RDWR) != 0
	if writable {
		f.workspace.Writers++
	}
	handle := &fileHandle{
		File:       file,
		append:     mode&os.O_APPEND != 0,
		writable:   writable,
		filesystem: f,
	}
	if writable && (mode&os.O_TRUNC != 0 || info == nil) {
		handle.changed.Store(true)
	}
	return handle, nil
}

type fileHandle struct {
	storage.File
	append     bool
	writable   bool
	filesystem *filesystem
	changed    atomic.Bool
}

func (h *fileHandle) ReadAt(data []byte, offset int64) (int, error) {
	count, err := h.File.ReadAt(data, offset)
	return count, clientError(err)
}

func (h *fileHandle) WriteAt(data []byte, offset int64) (int, error) {
	var count int
	var err error
	if h.append {
		count, err = h.File.Write(data)
	} else {
		count, err = h.File.WriteAt(data, offset)
	}
	if count > 0 {
		h.changed.Store(true)
	}
	return count, clientError(err)
}

func (h *fileHandle) Close() error {
	var syncErr error
	if h.writable {
		syncErr = clientError(h.File.Sync())
	}
	closeErr := clientError(h.File.Close())
	if h.writable {
		workspace := h.filesystem.workspace
		workspace.Mu.Lock()
		workspace.Writers--
		if h.changed.Load() {
			workspace.MarkChanged()
		}
		workspace.Mu.Unlock()
	}
	<-h.filesystem.handles
	return errors.Join(syncErr, closeErr)
}

func (f *filesystem) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	return f.open(r, os.O_RDONLY, 0, false)
}

func (f *filesystem) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	return f.OpenFile(r)
}

func (f *filesystem) OpenFile(r *sftp.Request) (sftp.WriterAtReaderAt, error) {
	flags := r.Pflags()
	mode := os.O_WRONLY
	if flags.Read {
		mode = os.O_RDWR
	}
	if flags.Append {
		mode |= os.O_APPEND
	}
	if flags.Creat {
		mode |= os.O_CREATE
	}
	if flags.Trunc {
		mode |= os.O_TRUNC
	}
	if flags.Excl {
		mode |= os.O_EXCL
	}
	permission := os.FileMode(0600)
	if flags.Creat && r.AttrFlags().Permissions {
		attrs := r.Attributes()
		if attrs == nil {
			return nil, os.ErrInvalid
		}
		permission = attrs.FileMode().Perm()
	}
	return f.open(r, mode, permission, false)
}

type directoryHandle struct{ *fileHandle }

func (d directoryHandle) ListAt(entries []os.FileInfo, _ int64) (int, error) {
	// RequestServer dispatches directory entries sequentially for each handle.
	var count int
	for count < len(entries) {
		batch, err := d.Readdir(len(entries) - count)
		for _, info := range batch {
			if isVisible(info) {
				entries[count] = info
				count++
			}
		}
		if err != nil {
			return count, clientError(err)
		}
	}
	return count, nil
}

type fileStat struct{ os.FileInfo }

func (info fileStat) ListAt(entries []os.FileInfo, offset int64) (int, error) {
	if offset != 0 || len(entries) == 0 {
		return 0, io.EOF
	}
	entries[0] = info.FileInfo
	return 1, io.EOF
}

func (f *filesystem) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "List" {
		handle, err := f.open(r, os.O_RDONLY, 0, true)
		if err != nil {
			return nil, err
		}
		return directoryHandle{handle}, nil
	}
	if r.Method != "Stat" {
		return nil, sftp.ErrSSHFxOpUnsupported
	}
	name, err := localName(r.Filepath)
	if err != nil {
		return nil, err
	}
	info, err := f.stat(name)
	if err != nil {
		return nil, err
	}
	return fileStat{info}, nil
}

func (f *filesystem) Filecmd(r *sftp.Request) error {
	name, err := localName(r.Filepath)
	if err != nil {
		return err
	}
	if name == "." {
		return sftp.ErrSSHFxPermissionDenied
	}
	f.workspace.Mu.Lock()
	defer f.workspace.Mu.Unlock()

	switch r.Method {
	case "Mkdir":
		err = f.root.Mkdir(name, 0700)
	case "Rmdir", "Remove":
		info, statErr := f.stat(name)
		if statErr != nil {
			return statErr
		}
		if r.Method == "Rmdir" && !info.IsDir() {
			return syscall.ENOTDIR
		}
		if r.Method == "Remove" && info.IsDir() {
			return syscall.EISDIR
		}
		err = f.root.Remove(name)
	case "Setstat":
		return f.setstat(name, r)
	case "Rename":
		return f.rename(name, r.Target, false)
	default:
		return sftp.ErrSSHFxOpUnsupported
	}
	if err == nil {
		f.workspace.MarkChanged()
	}
	return clientError(err)
}

func (f *filesystem) setstat(name string, r *sftp.Request) error {
	flags := r.AttrFlags()
	attrs := r.Attributes()
	if attrs == nil || flags.Size && attrs.Size > math.MaxInt64 {
		return os.ErrInvalid
	}
	if flags.UidGid {
		return sftp.ErrSSHFxOpUnsupported
	}
	if _, err := f.stat(name); err != nil {
		return err
	}
	changed := false
	defer func() {
		if changed {
			f.workspace.MarkChanged()
		}
	}()
	if flags.Size {
		file, err := f.root.OpenFile(name, os.O_WRONLY, 0)
		if err != nil {
			return clientError(err)
		}
		truncateErr := clientError(file.Truncate(int64(attrs.Size)))
		changed = truncateErr == nil
		if err := errors.Join(truncateErr, clientError(file.Close())); err != nil {
			return err
		}
	}
	if flags.Permissions {
		if err := f.root.Chmod(name, attrs.FileMode().Perm()); err != nil {
			return clientError(err)
		}
		changed = true
	}
	if flags.Acmodtime {
		if err := f.root.Chtimes(name, attrs.AccessTime(), attrs.ModTime()); err != nil {
			return clientError(err)
		}
		changed = true
	}
	return nil
}

func (f *filesystem) rename(name, destination string, replace bool) error {
	target, err := localName(destination)
	if err != nil {
		return err
	}
	if name == "." || target == "." {
		return sftp.ErrSSHFxPermissionDenied
	}
	if _, err := f.stat(name); err != nil {
		return err
	}
	_, err = f.stat(target)
	if err == nil && !replace {
		return os.ErrExist
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if f.root.IsRemote() {
		err = f.root.RemoteRename(name, target, replace)
	} else {
		err = f.root.Rename(name, target)
	}
	if err != nil {
		return clientError(err)
	}
	f.workspace.MarkChanged()
	return nil
}

func (f *filesystem) PosixRename(r *sftp.Request) error {
	name, err := localName(r.Filepath)
	if err != nil {
		return err
	}
	f.workspace.Mu.Lock()
	defer f.workspace.Mu.Unlock()
	return f.rename(name, r.Target, true)
}
