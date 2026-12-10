// Copyright © 2026 Jaime C. Acosta

package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

type Workspace struct {
	Root            *Root
	uploadCatalog   *Catalog
	uploadCatalogID string

	// Mu serializes changes to paths. Writers counts open SFTP write handles.
	Mu       sync.Mutex
	Writers  int
	revision atomic.Uint64
}

// Revision identifies the last published change to the workspace.
func (w *Workspace) Revision() uint64 { return w.revision.Load() }

// MarkChanged publishes a completed change to the workspace.
func (w *Workspace) MarkChanged() { w.revision.Add(1) }

var vaultDirectories = [...]string{"files", "trash"}

func CreateVault(base *os.Root, name string) (*Workspace, error) {
	if err := base.Mkdir(name, 0700); err != nil {
		return nil, err
	}
	for _, directory := range vaultDirectories {
		if err := base.Mkdir(filepath.Join(name, directory), 0700); err != nil {
			return nil, errors.Join(err, RemoveEmptyVault(base, name))
		}
	}
	workspace, err := OpenVault(base, name)
	if err != nil {
		return nil, errors.Join(err, RemoveEmptyVault(base, name))
	}
	return workspace, nil
}

func OpenVault(base *os.Root, name string) (*Workspace, error) {
	if err := checkDirectory(base, name); err != nil {
		return nil, err
	}
	root, err := base.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	for _, directory := range vaultDirectories {
		if err := checkDirectory(root, directory); err != nil {
			root.Close()
			return nil, err
		}
	}
	return &Workspace{Root: &Root{local: root}}, nil
}

func checkDirectory(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s must be a directory at %s", name, root.Name())
	}
	return nil
}

// RemoveEmptyVault removes the empty directories left by a failed account creation.
func RemoveEmptyVault(base *os.Root, name string) error {
	var err error
	for _, directory := range vaultDirectories {
		removeErr := base.Remove(filepath.Join(name, directory))
		if !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}
	removeErr := base.Remove(name)
	if !errors.Is(removeErr, fs.ErrNotExist) {
		err = errors.Join(err, removeErr)
	}
	return err
}
