// Copyright © 2026 Jaime C. Acosta
package storage

import (
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
)

// File is the seekable handle shared by the HTTP library and the SFTP listener.
type File interface {
	fs.File
	io.ReaderAt
	io.Writer
	io.WriterAt
	io.Seeker
	Name() string
	Sync() error
	Chmod(fs.FileMode) error
	Truncate(int64) error
	Readdir(int) ([]fs.FileInfo, error)
}

// Root provides a workspace-relative view. Remote workspaces present the same
// logical files/ and trash/ directories as local vaults, at independent paths.
type Root struct {
	local  *os.Root
	remote *remoteWorkspace
	prefix string
}
type remoteWorkspace struct {
	cacheMu                  sync.Mutex
	generation               atomic.Uint64
	store                    *RemoteStore
	library, state, identity string
}

func (r *Root) IsRemote() bool { return r.remote != nil }
func (r *Root) Name() string {
	if !r.IsRemote() {
		return r.local.Name()
	}
	return r.remote.identity + "/" + r.prefix
}
func (r *Root) Close() error {
	if r.IsRemote() {
		return nil
	}
	return r.local.Close()
}
func (r *Root) remotePath(name string) (string, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\x00\\") {
		return "", fs.ErrInvalid
	}
	virtual := path.Join(r.prefix, name)
	first, rest, _ := strings.Cut(virtual, "/")
	switch {
	case first == "files":
		return path.Join(r.remote.library, rest), nil
	case first == "." || first == "trash" || strings.HasPrefix(first, ".upload-"):
		return path.Join(r.remote.state, virtual), nil
	default:
		return "", fs.ErrPermission
	}
}

// SFTP v3 lacks openat. Every component is checked and member sessions can
// neither create links nor modify the operator-owned ancestors of their root.
func safePath(c *sftp.Client, name string, missingLeaf bool) (fs.FileInfo, error) {
	current := "/"
	if name == "/" {
		return c.Lstat("/")
	}
	parts := strings.Split(strings.TrimPrefix(name, "/"), "/")
	var info fs.FileInfo
	for i, part := range parts {
		current = path.Join(current, part)
		var err error
		info, err = c.Lstat(current)
		if err != nil {
			if missingLeaf && i == len(parts)-1 && errors.Is(err, fs.ErrNotExist) {
				return nil, nil
			}
			return nil, err
		}
		if !info.IsDir() && (!info.Mode().IsRegular() || i < len(parts)-1) {
			return nil, fs.ErrPermission
		}
	}
	return info, nil
}

func (r *Root) Generation() uint64 {
	if !r.IsRemote() {
		return 0
	}
	return r.remote.generation.Load()
}
func (r *Root) CacheIfCurrent(version uint64, save func() error) error {
	r.remote.cacheMu.Lock()
	defer r.remote.cacheMu.Unlock()
	if r.Generation() != version {
		return nil
	}
	return save()
}
func (r *Root) invalidate(name string) {
	virtual := path.Join(r.prefix, name)
	if virtual != "files" && !strings.HasPrefix(virtual, "files/") {
		return
	}
	p := strings.TrimPrefix(virtual, "files/")
	if virtual == "files" {
		p = "."
	}
	r.remote.cacheMu.Lock()
	defer r.remote.cacheMu.Unlock()
	r.remote.generation.Add(1)
	if err := r.remote.store.catalog.Invalidate(r.remote.identity, p); err != nil {
		log.Printf("invalidate SFTP catalog: %v", err)
	}
}

type remoteInfo struct {
	fs.FileInfo
	key string
}

func RemoteFileInfo(info fs.FileInfo) bool { _, ok := info.(remoteInfo); return ok }

func SameFile(a, b fs.FileInfo) bool {
	if a == nil || b == nil {
		return false
	}
	if left, ok := a.(remoteInfo); ok {
		right, ok := b.(remoteInfo)
		return ok && left.key == right.key && left.Mode().Type() == right.Mode().Type()
	}
	return os.SameFile(a, b)
}

type remoteTarget struct {
	client *sftp.Client
	name   string
	info   fs.FileInfo
}

func (r *Root) target(name string, create bool) (remoteTarget, error) {
	p, err := r.remotePath(name)
	if err != nil {
		return remoteTarget{}, err
	}
	c, err := r.remote.store.client()
	if err != nil {
		return remoteTarget{}, err
	}
	info, err := safePath(c, p, create)
	return remoteTarget{c, p, info}, err
}
func (r *Root) Lstat(name string) (fs.FileInfo, error) {
	if !r.IsRemote() {
		return r.local.Lstat(name)
	}
	r.remote.store.namespaceMu.RLock()
	defer r.remote.store.namespaceMu.RUnlock()
	t, err := r.target(name, false)
	if err != nil {
		return nil, err
	}
	return remoteInfo{t.info, t.name}, nil
}
func (r *Root) Stat(name string) (fs.FileInfo, error) {
	if !r.IsRemote() {
		return r.local.Stat(name)
	}
	return r.Lstat(name)
}
func (r *Root) OpenRoot(name string) (*Root, error) {
	if !r.IsRemote() {
		v, err := r.local.OpenRoot(name)
		if err != nil {
			return nil, err
		}
		return &Root{local: v}, nil
	}
	info, err := r.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fs.ErrInvalid
	}
	return &Root{remote: r.remote, prefix: path.Join(r.prefix, name)}, nil
}
func (r *Root) Open(name string) (File, error) { return r.OpenFile(name, os.O_RDONLY, 0) }
func (r *Root) OpenFile(name string, flags int, mode fs.FileMode) (File, error) {
	if !r.IsRemote() {
		return r.local.OpenFile(name, flags, mode)
	}
	r.remote.store.namespaceMu.RLock()
	defer r.remote.store.namespaceMu.RUnlock()
	t, err := r.target(name, flags&os.O_CREATE != 0)
	if err != nil {
		return nil, err
	}
	f := &remoteFile{client: t.client, name: t.name, store: r.remote.store}
	if t.info != nil && t.info.IsDir() {
		if flags != os.O_RDONLY {
			return nil, fs.ErrPermission
		}
		f.dir = t.info
		return f, nil
	}
	if t.info != nil && flags&os.O_EXCL != 0 && flags&os.O_CREATE != 0 {
		return nil, fs.ErrExist
	}
	if flags&(os.O_WRONLY|os.O_RDWR) != 0 {
		f.onClose = func() { r.invalidate(name) }
	}
	f.File, err = t.client.OpenFile(t.name, flags)
	if err != nil {
		return nil, err
	}
	if flags&os.O_CREATE != 0 && t.info == nil {
		if err := f.Chmod(mode.Perm()); err != nil {
			f.Close()
			return nil, err
		}
	}
	return f, nil
}

type remoteFile struct {
	store   *RemoteStore
	onClose func()
	*sftp.File
	client  *sftp.Client
	name    string
	dir     fs.FileInfo
	entries []fs.FileInfo
	listed  bool
}

func (f *remoteFile) Name() string { return f.name }
func (f *remoteFile) Stat() (fs.FileInfo, error) {
	if f.dir != nil {
		return remoteInfo{f.dir, f.name}, nil
	}
	i, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return remoteInfo{i, f.name}, nil
}
func (f *remoteFile) Close() error {
	if f.dir != nil {
		return nil
	}
	err := f.File.Close()
	if f.onClose != nil {
		f.onClose()
		f.onClose = nil
	}
	return err
}
func (f *remoteFile) Sync() error {
	if _, ok := f.client.HasExtension("fsync@openssh.com"); !ok {
		return nil
	}
	return f.File.Sync()
}
func (f *remoteFile) Readdir(n int) ([]fs.FileInfo, error) {
	if f.dir == nil {
		return nil, fs.ErrInvalid
	}
	if !f.listed {
		f.store.namespaceMu.RLock()
		defer f.store.namespaceMu.RUnlock()
		current, err := safePath(f.client, f.name, false)
		if err != nil {
			return nil, err
		}
		if !current.IsDir() {
			return nil, fs.ErrInvalid
		}
		values, err := f.client.ReadDir(f.name)
		if err != nil {
			return nil, err
		}
		for _, info := range values {
			name := info.Name()
			if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "/\x00") || (!info.IsDir() && !info.Mode().IsRegular()) {
				continue
			}
			f.entries = append(f.entries, remoteInfo{info, path.Join(f.name, name)})
		}
		f.listed = true
	}
	if n > 0 && len(f.entries) == 0 {
		return nil, io.EOF
	}
	if n <= 0 || n > len(f.entries) {
		n = len(f.entries)
	}
	batch := f.entries[:n]
	f.entries = f.entries[n:]
	return batch, nil
}

type remoteFS struct{ r *Root }

func (v remoteFS) Open(name string) (fs.File, error) { return v.r.Open(name) }
func (v remoteFS) ReadDir(name string) ([]fs.DirEntry, error) {
	f, err := v.r.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	items, err := f.Readdir(-1)
	if err != nil {
		return nil, err
	}
	result := make([]fs.DirEntry, 0, len(items))
	for _, i := range items {
		result = append(result, fs.FileInfoToDirEntry(i))
	}
	slices.SortFunc(result, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return result, nil
}
func (r *Root) FS() fs.FS {
	if r.IsRemote() {
		return remoteFS{r}
	}
	return r.local.FS()
}
func (r *Root) Mkdir(name string, perm fs.FileMode) error {
	if !r.IsRemote() {
		return r.local.Mkdir(name, perm)
	}
	r.remote.store.namespaceMu.Lock()
	defer r.remote.store.namespaceMu.Unlock()
	t, err := r.target(name, true)
	if err != nil {
		return err
	}
	if t.info != nil {
		return fs.ErrExist
	}
	return mkdirPrivate(t.client, t.name)
}
func mkdirPrivate(c *sftp.Client, name string) error {
	if err := c.Mkdir(name); err != nil {
		return err
	}
	if err := c.Chmod(name, 0700); err != nil {
		_ = c.RemoveDirectory(name)
		return err
	}
	return nil
}
func (r *Root) Remove(name string) error {
	if !r.IsRemote() {
		return r.local.Remove(name)
	}
	r.remote.store.namespaceMu.Lock()
	defer r.remote.store.namespaceMu.Unlock()
	t, err := r.target(name, false)
	if err != nil {
		return err
	}
	defer r.invalidate(name)
	if t.info.IsDir() {
		return t.client.RemoveDirectory(t.name)
	}
	return t.client.Remove(t.name)
}
func (r *Root) RemoveAll(name string) error {
	if !r.IsRemote() {
		return r.local.RemoveAll(name)
	}
	r.remote.store.namespaceMu.Lock()
	defer r.remote.store.namespaceMu.Unlock()
	t, err := r.target(name, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return t.client.RemoveAll(t.name)
}
func (r *Root) Rename(from, to string) error {
	if !r.IsRemote() {
		return r.local.Rename(from, to)
	}
	return r.RemoteRename(from, to, false)
}
func (r *Root) RemoteRename(from, to string, replace bool) error {
	r.remote.store.namespaceMu.Lock()
	defer r.remote.store.namespaceMu.Unlock()
	a, err := r.target(from, false)
	if err != nil {
		return err
	}
	b, err := r.target(to, true)
	if err != nil {
		return err
	}
	defer r.invalidate(from)
	defer r.invalidate(to)
	if replace {
		return a.client.PosixRename(a.name, b.name)
	}
	if b.info != nil {
		return fs.ErrExist
	}
	// Standard SFTP rename requires an absent destination.
	return a.client.Rename(a.name, b.name)
}
func (r *Root) Chmod(name string, mode fs.FileMode) error {
	if !r.IsRemote() {
		return r.local.Chmod(name, mode)
	}
	r.remote.store.namespaceMu.RLock()
	defer r.remote.store.namespaceMu.RUnlock()
	t, err := r.target(name, false)
	if err != nil {
		return err
	}
	return t.client.Chmod(t.name, mode)
}
func (r *Root) Chtimes(name string, a, m time.Time) error {
	if !r.IsRemote() {
		return r.local.Chtimes(name, a, m)
	}
	r.remote.store.namespaceMu.RLock()
	defer r.remote.store.namespaceMu.RUnlock()
	t, err := r.target(name, false)
	if err != nil {
		return err
	}
	defer r.invalidate(name)
	return t.client.Chtimes(t.name, a, m)
}

func (r *Root) ResetCatalog() error {
	r.remote.cacheMu.Lock()
	defer r.remote.cacheMu.Unlock()
	r.remote.generation.Add(1)
	return r.remote.store.catalog.Invalidate(r.remote.identity, ".")
}
func (r *Root) Create(name string) (File, error) {
	return r.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
}
func (r *Root) ReadFile(name string) ([]byte, error) {
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
func (r *Root) WriteFile(name string, b []byte, mode fs.FileMode) error {
	f, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}
func (r *Root) MkdirAll(name string, mode fs.FileMode) error {
	if !r.IsRemote() {
		return r.local.MkdirAll(name, mode)
	}
	r.remote.store.namespaceMu.Lock()
	defer r.remote.store.namespaceMu.Unlock()
	if !fs.ValidPath(name) {
		return fs.ErrInvalid
	}
	current := "."
	for _, part := range strings.Split(name, "/") {
		current = path.Join(current, part)
		t, err := r.target(current, true)
		if err != nil {
			return err
		}
		if t.info == nil {
			if err = mkdirPrivate(t.client, t.name); err != nil {
				return err
			}
		} else if !t.info.IsDir() {
			return fs.ErrExist
		}
	}
	return nil
}
func (r *Root) Link(old, new string) error {
	if r.IsRemote() {
		return fs.ErrPermission
	}
	return r.local.Link(old, new)
}
func (r *Root) Symlink(old, new string) error {
	if r.IsRemote() {
		return fs.ErrPermission
	}
	return r.local.Symlink(old, new)
}
