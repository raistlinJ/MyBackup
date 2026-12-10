// Copyright © 2026 Jaime C. Acosta

package storage

import (
	"context"
	"fmt"
	"io/fs"
)

func OpenCatalog(directory string) (*Catalog, error) { return openCatalog(directory) }
func (c *Catalog) Close() error                      { return c.db.Close() }

// Attach the server's derived catalog before the workspace is shared.
func (w *Workspace) SetUploadCatalog(c *Catalog, id string) {
	w.uploadCatalog, w.uploadCatalogID = c, id
}

func (w *Workspace) uploadHashes() (*Catalog, string) {
	if w.Root.IsRemote() {
		return w.Root.Catalog()
	}
	return w.uploadCatalog, w.uploadCatalogID
}

func (w *Workspace) UploadHash(ctx context.Context, name string, info fs.FileInfo) string {
	catalog, id := w.uploadHashes()
	if catalog == nil {
		return ""
	}
	var sum string
	_ = catalog.db.QueryRowContext(ctx,
		"SELECT hash FROM upload_hashes WHERE library=? AND path=? AND version=?",
		id, name, uploadVersion(info)).Scan(&sum)
	return sum
}

func (w *Workspace) RememberUploadHash(ctx context.Context, name, sum string, info fs.FileInfo) {
	catalog, id := w.uploadHashes()
	if catalog == nil {
		return
	}
	_, _ = catalog.db.ExecContext(ctx, "INSERT OR REPLACE INTO upload_hashes VALUES(?,?,?,?)",
		id, name, uploadVersion(info), sum)
}

func uploadVersion(info fs.FileInfo) string {
	return fmt.Sprintf("%d:%d:%s", info.Size(), info.ModTime().UnixNano(), fileChangeIdentity(info))
}

// SameContentVersion compares the file identity and metadata that can detect a write.
func SameContentVersion(a, b fs.FileInfo) bool {
	return SameFile(a, b) && uploadVersion(a) == uploadVersion(b)
}
