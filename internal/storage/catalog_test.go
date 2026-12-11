// Copyright © 2026 Jaime C. Acosta

package storage

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestThumbnailMigrationInvalidatesOnlyHEIF(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "source")
	if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	catalog, err := openCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"photo.HEIC", "photo.heif", "photo.jpg"} {
		if err := catalog.SaveThumbnail(ctx, "test", name, 480, info, []byte("cached JPEG")); err != nil {
			t.Fatal(err)
		}
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("original")))
	if err := catalog.SaveHash(ctx, "test", "photo.HEIC", digest, info); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.db.Exec("PRAGMA user_version=0"); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Close(); err != nil {
		t.Fatal(err)
	}
	catalog, err = openCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	for _, name := range []string{"photo.HEIC", "photo.heif"} {
		if data := catalog.Thumbnail(ctx, "test", name, 480, info); data != nil {
			t.Errorf("stale HEIF thumbnail was reused for %s", name)
		}
	}
	if data := catalog.Thumbnail(ctx, "test", "photo.jpg", 480, info); string(data) != "cached JPEG" {
		t.Errorf("JPEG thumbnail was changed: %s", data)
	}
	if hash, err := catalog.Hash(ctx, "test", "photo.HEIC", info); hash != digest || err != nil {
		t.Errorf("original hash was changed: %q, %v", hash, err)
	}
}
