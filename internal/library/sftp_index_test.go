// Copyright © 2026 Jaime C. Acosta
package library

import (
	"context"
	"io/fs"
	"testing"
)

func TestSFTPIndexExcludedFromLibrary(t *testing.T) {
	work, _ := testLibrary(t)
	root, err := work.Root.OpenRoot("files")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	index := ".mybackup-index-v1-0123456789abcdef0123456789abcdef"
	files := []string{index, index + ".previous", index + "-stage.partial", index + "-notes.txt"}
	for _, name := range files {
		if err := root.WriteFile(name, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := root.Mkdir(index+".lock", 0700); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	if err := walkFiles(context.Background(), root, ".", func(path string, _ fs.DirEntry) error { names = append(names, path); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != files[3] {
		t.Fatalf("visible files: %v", names)
	}
	for _, name := range files[:3] {
		if _, ok := relativePath(name, false); ok {
			t.Fatalf("reserved path accepted: %s", name)
		}
	}
	if _, ok := relativePath(files[3], false); !ok {
		t.Fatal("ordinary file hidden")
	}
}
