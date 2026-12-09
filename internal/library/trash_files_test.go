// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"
)

func TestSearchAndSortTrash(t *testing.T) {
	workspace, mux := testLibrary(t)
	for name, content := range map[string]string{"alpha.txt": "ab", "beta.txt": "c", "photo.png": "def"} {
		if err := workspace.Root.WriteFile("files/"+name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	request(t, mux, "POST", "/api/files/trash", `{"paths":["alpha.txt","beta.txt"]}`, http.StatusOK)
	request(t, mux, "POST", "/api/files/trash", `{"paths":["photo.png"]}`, http.StatusOK)

	for _, test := range []struct {
		query url.Values
		want  []string
		bytes int64
	}{
		{nil, []string{"photo.png", "alpha.txt", "beta.txt"}, 6},
		{url.Values{"q": {"TXT"}, "sort": {"name"}, "order": {"desc"}}, []string{"beta.txt", "alpha.txt"}, 3},
		{url.Values{"q": {`^(alpha|beta)\.txt$`}, "regex": {"1"}, "sort": {"size"}, "order": {"desc"}}, []string{"alpha.txt", "beta.txt"}, 3},
		{url.Values{"sort": {"trashed"}, "order": {"asc"}}, []string{"alpha.txt", "beta.txt", "photo.png"}, 6},
		{url.Values{"q": {"absent"}}, nil, 0},
	} {
		response := request(t, mux, "GET", "/api/trash?"+test.query.Encode(), "", http.StatusOK)
		var listing struct {
			Items      []trashEntry
			TotalBytes int64
		}
		if err := json.Unmarshal(response.Body.Bytes(), &listing); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, item := range listing.Items {
			names = append(names, item.Name)
		}
		if !slices.Equal(names, test.want) || listing.TotalBytes != test.bytes {
			t.Errorf("Unexpected Trash results for %s: %s", test.query.Encode(), response.Body)
		}
	}
	request(t, mux, "GET", "/api/trash?q=%5B&regex=1", "", http.StatusBadRequest)
	request(t, mux, "GET", "/api/trash?sort=invalid", "", http.StatusBadRequest)
}

func TestPurgeTrashSelection(t *testing.T) {
	workspace, mux := testLibrary(t)
	if err := workspace.Root.Mkdir("files/Album", 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"files/first.txt", "files/untouched.txt", "files/Album/photo.jpg"} {
		if err := workspace.Root.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	move := request(t, mux, "POST", "/api/files/trash", `{"paths":["first.txt","Album","untouched.txt"]}`, http.StatusOK)
	var batch trashResult
	if err := json.Unmarshal(move.Body.Bytes(), &batch); err != nil || len(batch.Moved) != 3 {
		t.Fatalf("unexpected move result: %s", move.Body)
	}
	ids := []string{batch.Moved[0].ID, batch.Moved[1].ID}
	request(t, mux, "DELETE", "/api/trash", `{"ids":["`+ids[0]+`","`+ids[0]+`"]}`, http.StatusBadRequest)
	request(t, mux, "DELETE", "/api/trash", `{"ids":["`+ids[0]+`","00000000000000000000000000000000"]}`, http.StatusNotFound)
	for _, id := range ids {
		if _, err := readTrashRecord(workspace.Root, id); err != nil {
			t.Fatalf("validation changed Trash: %v", err)
		}
	}
	response := request(t, mux, "DELETE", "/api/trash", `{"ids":["`+ids[0]+`","`+ids[1]+`"]}`, http.StatusOK)
	var result struct {
		Purged []string
		Error  string
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || !slices.Equal(result.Purged, ids) || result.Error != "" {
		t.Fatalf("unexpected purge result: %s", response.Body)
	}
	for _, id := range ids {
		if _, err := readTrashRecord(workspace.Root, id); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("purged record remains accessible: %v", err)
		}
	}
	if _, err := readTrashRecord(workspace.Root, batch.Moved[2].ID); err != nil {
		t.Fatalf("unselected record changed: %v", err)
	}
	if revision := workspace.Revision(); revision != 2 {
		t.Fatalf("expected one revision per successful batch, got %d", revision)
	}
}

func TestRestoreTrashSelection(t *testing.T) {
	workspace, mux := testLibrary(t)
	root := workspace.Root
	if err := root.Mkdir("files/Album", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Album/selected.jpg", "Album/inside.jpg", "0-conflict.txt", "unselected.txt"} {
		if err := root.WriteFile("files/"+name, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	child := request(t, mux, "POST", "/api/files/trash", `{"path":"Album","paths":["Album/selected.jpg"]}`, http.StatusOK)
	var childBatch trashResult
	if err := json.Unmarshal(child.Body.Bytes(), &childBatch); err != nil || len(childBatch.Moved) != 1 {
		t.Fatalf("unexpected child move result: %s", child.Body)
	}
	move := request(t, mux, "POST", "/api/files/trash", `{"paths":["Album","0-conflict.txt","unselected.txt"]}`, http.StatusOK)
	var batch trashResult
	if err := json.Unmarshal(move.Body.Bytes(), &batch); err != nil || len(batch.Moved) != 3 {
		t.Fatalf("unexpected move result: %s", move.Body)
	}
	childID, parentID, conflictID := childBatch.Moved[0].ID, batch.Moved[0].ID, batch.Moved[1].ID
	if err := root.WriteFile("files/0-conflict.txt", []byte("new file"), 0600); err != nil {
		t.Fatal(err)
	}
	const restore = "/api/trash/restore"
	request(t, mux, "POST", restore, `{"ids":["`+childID+`","`+childID+`"]}`, http.StatusBadRequest)
	request(t, mux, "POST", restore, `{"ids":["`+parentID+`","00000000000000000000000000000000"]}`, http.StatusNotFound)
	if revision := workspace.Revision(); revision != 2 {
		t.Fatalf("expected invalid selections to leave Trash unchanged, revision %d", revision)
	}

	response := request(t, mux, "POST", restore, `{"ids":["`+conflictID+`","`+childID+`","`+parentID+`"]}`, http.StatusOK)
	var result struct {
		Restored []string
		Error    string
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil ||
		!slices.Equal(result.Restored, []string{parentID, childID}) || result.Error == "" {
		t.Fatalf("unexpected restore result: %s", response.Body)
	}
	for name, want := range map[string]string{
		"Album/selected.jpg": "Album/selected.jpg", "Album/inside.jpg": "Album/inside.jpg", "0-conflict.txt": "new file",
	} {
		if content, err := root.ReadFile("files/" + name); err != nil || string(content) != want {
			t.Fatalf("unexpected contents for %s: %q, %v", name, content, err)
		}
	}
	for _, id := range []string{conflictID, batch.Moved[2].ID} {
		if _, err := readTrashRecord(root, id); err != nil {
			t.Fatalf("unrestored entry %s is missing: %v", id, err)
		}
	}
	request(t, mux, "POST", restore, `{"ids":["`+conflictID+`"]}`, http.StatusConflict)
	if revision := workspace.Revision(); revision != 3 {
		t.Fatalf("expected one revision for the partial restore, got %d", revision)
	}
}

func TestTrashFilesAndFolders(t *testing.T) {
	workspace, mux := testLibrary(t)
	root := workspace.Root
	if err := root.MkdirAll("files/Projects/Archive", 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"Projects/notes.txt": "notes", "Projects/Archive/photo.jpg": "photo", "keeper.txt": "kept",
	} {
		if err := root.WriteFile("files/"+name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const move = `{"path":"Projects","paths":["Projects/notes.txt","Projects/Archive"]}`
	workspace.Writers = 1
	request(t, mux, "POST", "/api/files/trash", move, http.StatusConflict)
	workspace.Writers = 0
	result := request(t, mux, "POST", "/api/files/trash", move, http.StatusOK)
	var batch trashResult
	if err := json.Unmarshal(result.Body.Bytes(), &batch); err != nil || len(batch.Moved) != 2 || batch.Error != "" {
		t.Fatalf("unexpected move result: %s", result.Body)
	}
	file, folder := batch.Moved[0], batch.Moved[1]
	if file.Kind != "file" || file.Path != "Projects/notes.txt" || file.Size != 5 ||
		folder.Kind != "folder" || folder.Path != "Projects/Archive" || folder.Size != 0 {
		t.Fatalf("unexpected move records: %+v", batch.Moved)
	}
	for _, item := range batch.Moved {
		if _, err := root.Lstat("files/" + item.Path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("expected %s to be absent from Files: %v", item.Path, err)
		}
	}
	result = request(t, mux, "GET", "/api/trash", "", http.StatusOK)
	var list struct {
		Items      []trashEntry
		TotalBytes int64
	}
	if err := json.Unmarshal(result.Body.Bytes(), &list); err != nil || len(list.Items) != 2 || list.TotalBytes != 5 {
		t.Fatalf("unexpected Trash listing: %s", result.Body)
	}
	folderID := `{"id":"` + folder.ID + `"}`
	if err := root.Mkdir("files/Projects/Archive", 0700); err != nil {
		t.Fatal(err)
	}
	request(t, mux, "POST", "/api/trash/restore", folderID, http.StatusConflict)
	if err := root.Remove("files/Projects/Archive"); err != nil {
		t.Fatal(err)
	}
	request(t, mux, "POST", "/api/trash/restore", folderID, http.StatusNoContent)
	if content, err := root.ReadFile("files/Projects/Archive/photo.jpg"); err != nil || string(content) != "photo" {
		t.Fatalf("folder contents were not restored: %q, %v", content, err)
	}
	request(t, mux, "POST", "/api/trash/restore", `{"id":"`+file.ID+`"}`, http.StatusNoContent)
	if content, err := root.ReadFile("files/Projects/notes.txt"); err != nil || string(content) != "notes" {
		t.Fatalf("file contents were not restored: %q, %v", content, err)
	}
	result = request(t, mux, "POST", "/api/files/trash", `{"path":"","paths":["Projects"]}`, http.StatusOK)
	if err := json.Unmarshal(result.Body.Bytes(), &batch); err != nil || len(batch.Moved) != 1 {
		t.Fatalf("unexpected root move result: %s", result.Body)
	}
	project := batch.Moved[0]
	projectID := `{"id":"` + project.ID + `"}`
	request(t, mux, "DELETE", "/api/trash", projectID, http.StatusNoContent)
	request(t, mux, "POST", "/api/trash/restore", projectID, http.StatusNotFound)
	if content, err := root.ReadFile("files/keeper.txt"); err != nil || string(content) != "kept" {
		t.Fatalf("unselected item changed: %q, %v", content, err)
	}
	if revision := workspace.Revision(); revision != 5 {
		t.Fatalf("expected one revision per successful Trash action, got %d", revision)
	}
}

func TestTrashFilesValidatesWholeBatchBeforeMoving(t *testing.T) {
	workspace, mux := testLibrary(t)
	root := workspace.Root
	if err := root.WriteFile("files/keep.txt", []byte("keeper"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink("keep.txt", "files/link.txt"); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"path":"","paths":["keep.txt","subfolder/child.txt"]}`,
		`{"path":"","paths":["keep.txt","keep.txt"]}`,
		`{"path":"","paths":["keep.txt","."]}`,
		`{"path":"subfolder","paths":["../keep.txt"]}`,
	} {
		request(t, mux, "POST", "/api/files/trash", body, http.StatusBadRequest)
	}
	request(t, mux, "POST", "/api/files/trash", `{"path":"","paths":["keep.txt","link.txt"]}`, http.StatusNotFound)
	request(t, mux, "POST", "/api/files/trash", `{"path":"","paths":["keep.txt","missing.txt"]}`, http.StatusNotFound)
	if content, err := root.ReadFile("files/keep.txt"); err != nil || string(content) != "keeper" {
		t.Fatalf("invalid batch changed live data: %q, %v", content, err)
	}
	if revision := workspace.Revision(); revision != 0 {
		t.Fatalf("invalid batch published revision %d", revision)
	}
}

func TestReadOldTrashRecord(t *testing.T) {
	workspace, mux := testLibrary(t)
	const id = "0123456789abcdef0123456789abcdef"
	directory := trashDirectory(id)
	if err := workspace.Root.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	legacy := map[string]any{"id": id, "name": "old.txt", "path": "old.txt", "size": 6, "trashed": time.Now().UTC()}
	metadata, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.Root.WriteFile(directory+"/info.json", metadata, 0600); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Root.WriteFile(directory+"/file", []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	request(t, mux, "POST", "/api/trash/restore", `{"id":"`+id+`"}`, http.StatusNoContent)
	if content, err := workspace.Root.ReadFile("files/old.txt"); err != nil || string(content) != "legacy" {
		t.Fatalf("legacy Trash file was not restored: %q, %v", content, err)
	}
}
