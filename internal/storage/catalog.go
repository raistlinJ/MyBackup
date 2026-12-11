// Copyright © 2026 Jaime C. Acosta
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// The catalog is derived state. Only complete directory scans reconcile its
// inventory. Guest permissions and account records remain in their own stores.
type Catalog struct {
	db  *sql.DB
	dir string
}
type CatalogEntry struct {
	Size, Modified int64
	Kind, Date     string
}

func (e CatalogEntry) Matches(info fs.FileInfo) bool {
	return e.Modified == info.ModTime().UnixNano() && e.Size == info.Size()
}
func openCatalog(dir string) (*Catalog, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, "catalog.sqlite")
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA journal_mode=WAL;
 CREATE TABLE IF NOT EXISTS inventory(library TEXT,path TEXT,size INTEGER,mtime INTEGER,kind TEXT,date TEXT,PRIMARY KEY(library,path));
 CREATE TABLE IF NOT EXISTS hashes(library TEXT,path TEXT,size INTEGER,mtime INTEGER,hash TEXT,PRIMARY KEY(library,path));
 CREATE TABLE IF NOT EXISTS upload_hashes(library TEXT,path TEXT,version TEXT,hash TEXT,PRIMARY KEY(library,path));
 CREATE TABLE IF NOT EXISTS thumbnails(library TEXT,path TEXT,edge INTEGER,size INTEGER,mtime INTEGER,created INTEGER,jpeg BLOB,PRIMARY KEY(library,path,edge));`)
	if err == nil {
		err = migrateThumbnailCache(db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Catalog{db: db, dir: dir}, nil
}

func (c *Catalog) CreatePreviewFile() (*os.File, error) {
	return os.CreateTemp(c.dir, "preview-*")
}

func migrateThumbnailCache(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 1 {
		if _, err := tx.Exec(`DELETE FROM thumbnails WHERE lower(path) LIKE '%.heic' OR lower(path) LIKE '%.heif';
			PRAGMA user_version=1;`); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (r *Root) Catalog() (*Catalog, string) {
	if !r.IsRemote() {
		return nil, ""
	}
	return r.remote.store.catalog, r.remote.identity
}
func (c *Catalog) Entries(ctx context.Context, id string) (map[string]CatalogEntry, error) {
	rows, err := c.db.QueryContext(ctx, "SELECT path,size,mtime,kind,date FROM inventory WHERE library=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]CatalogEntry{}
	for rows.Next() {
		var path string
		var e CatalogEntry
		if err = rows.Scan(&path, &e.Size, &e.Modified, &e.Kind, &e.Date); err != nil {
			return nil, err
		}
		result[path] = e
	}
	return result, rows.Err()
}
func (c *Catalog) Reconcile(ctx context.Context, id string, previous, current map[string]CatalogEntry) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for p := range previous {
		if _, ok := current[p]; !ok {
			if err = invalidate(tx, id, p, false); err != nil {
				return err
			}
		}
	}
	for p, e := range current {
		if old, ok := previous[p]; ok {
			if old == e {
				continue
			}
			if old.Size != e.Size || old.Modified != e.Modified {
				if err = invalidate(tx, id, p, false); err != nil {
					return err
				}
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO inventory VALUES(?,?,?,?,?,?)", id, p, e.Size, e.Modified, e.Kind, e.Date); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func invalidate(tx *sql.Tx, id, p string, tree bool) error {
	for _, table := range []string{"inventory", "thumbnails", "hashes", "upload_hashes"} {
		query := "DELETE FROM " + table + " WHERE library=? AND (path=?"
		args := []any{id, p}
		if tree {
			query += " OR substr(path,1,length(?))=?"
			prefix := p + "/"
			args = append(args, prefix, prefix)
		}
		if p == "." {
			query += " OR 1=1"
		}
		if _, err := tx.Exec(query+")", args...); err != nil {
			return err
		}
	}
	return nil
}
func (c *Catalog) Invalidate(id, p string) error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = invalidate(tx, id, p, true); err != nil {
		return err
	}
	return tx.Commit()
}
func (c *Catalog) Thumbnail(ctx context.Context, id, p string, edge int, info fs.FileInfo) []byte {
	var b []byte
	_ = c.db.QueryRowContext(ctx, "SELECT jpeg FROM thumbnails WHERE library=? AND path=? AND edge=? AND size=? AND mtime=?", id, p, edge, info.Size(), info.ModTime().UnixNano()).Scan(&b)
	return b
}
func (c *Catalog) SaveThumbnail(ctx context.Context, id, p string, edge int, info fs.FileInfo, b []byte) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO thumbnails VALUES(?,?,?,?,?,?,?)", id, p, edge, info.Size(), info.ModTime().UnixNano(), time.Now().UnixNano(), b)
	if err != nil {
		return err
	}
	// Bound the combined persistent thumbnail cache across every library.
	var total int64
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(length(jpeg)),0) FROM thumbnails").Scan(&total); err != nil {
		return err
	}
	if total > 256<<20 {
		_, err = tx.ExecContext(ctx, `DELETE FROM thumbnails WHERE rowid IN (SELECT rowid FROM (SELECT rowid,sum(length(jpeg)) OVER(ORDER BY created DESC,rowid DESC) AS used FROM thumbnails) WHERE used>?)`, 224<<20)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (c *Catalog) Hash(ctx context.Context, id, p string, info fs.FileInfo) (string, error) {
	var h string
	err := c.db.QueryRowContext(ctx, "SELECT hash FROM hashes WHERE library=? AND path=? AND size=? AND mtime=?", id, p, info.Size(), info.ModTime().UnixNano()).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return h, err
}
func (c *Catalog) SaveHash(ctx context.Context, id, p, h string, info fs.FileInfo) error {
	if len(h) != 64 {
		return fmt.Errorf("invalid SHA256 digest")
	}
	_, err := c.db.ExecContext(ctx, "INSERT OR REPLACE INTO hashes VALUES(?,?,?,?,?)", id, p, info.Size(), info.ModTime().UnixNano(), h)
	return err
}
