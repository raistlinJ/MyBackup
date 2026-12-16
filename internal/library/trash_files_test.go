// Copyright © 2026 Jaime C. Acosta

package library

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDuplicateTrashReportsPathLimit(t *testing.T) {
	_, mux := testLibrary(t)
	copies := make([]string, duplicateTrashPathLimit)
	for index := range copies {
		copies[index] = fmt.Sprintf("copy-%d.txt", index)
	}
	group := removalGroup{
		Hash:   strings.Repeat("0", 64),
		Keep:   "keeper.txt",
		Remove: copies[:len(copies)-1],
	}
	if problem := duplicateRemovalProblem([]removalGroup{group}, duplicateTrashPathLimit); problem != "" {
		t.Fatalf("a group at the limit should be valid: %s", problem)
	}
	group.Remove = copies
	body, err := json.Marshal(map[string][]removalGroup{"groups": {group}})
	if err != nil {
		t.Fatal(err)
	}
	response := request(t, mux, "POST", "/api/duplicates/trash", string(body), http.StatusBadRequest)
	if !strings.Contains(response.Body.String(), "including the files to keep") {
		t.Fatalf("expected a path limit error: %s", response.Body)
	}
}

func TestDuplicateTrashPermissionErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory write permissions must be tested as an unprivileged user")
	}
	workspace, mux := testLibrary(t)
	root := workspace.Root
	if err := root.Mkdir("files/Imported", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"keeper.txt", "writable.txt", "Imported/blocked.txt"} {
		if err := root.WriteFile("files/"+name, []byte("same content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	chmod := func(name string, mode fs.FileMode) {
		t.Helper()
		if err := root.Chmod(name, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		chmod("trash", 0700)
		chmod("files/Imported", 0700)
	})
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("same content")))
	move := func(wantStatus int, paths ...string) string {
		t.Helper()
		body, err := json.Marshal(map[string][]removalGroup{"groups": {{Hash: digest, Keep: "keeper.txt", Remove: paths}}})
		if err != nil {
			t.Fatal(err)
		}
		return request(t, mux, "POST", "/api/duplicates/trash", string(body), wantStatus).Body.String()
	}

	chmod("trash", 0500)
	if result := move(http.StatusForbidden, "writable.txt"); !strings.Contains(result, "write access to the account's Trash directory") {
		t.Fatalf("expected a Trash permission error: %s", result)
	}
	chmod("trash", 0700)
	chmod("files/Imported", 0500)
	request(t, mux, "GET", "/api/duplicates", "", http.StatusOK)
	if result := move(http.StatusForbidden, "Imported/blocked.txt"); !strings.Contains(result, "Imported/blocked.txt") {
		t.Fatalf("expected the blocked source path in the error: %s", result)
	}
	directories, err := fs.ReadDir(root.FS(), "trash")
	if err != nil || len(directories) != 0 || workspace.Revision() != 0 {
		t.Fatalf("failed moves should leave Trash empty: %v (%v)", directories, err)
	}

	body := move(http.StatusOK, "writable.txt", "Imported/blocked.txt")
	var partial trashResult
	if err := json.Unmarshal([]byte(body), &partial); err != nil || len(partial.Moved) != 1 ||
		partial.Moved[0].Path != "writable.txt" || !strings.Contains(partial.Error, "Imported/blocked.txt") {
		t.Fatalf("expected one moved file and a source permission error: %s", body)
	}
	if _, err := readTrashRecord(root, partial.Moved[0].ID); err != nil {
		t.Fatalf("moved item must be recoverable: %v", err)
	}
	for _, name := range []string{"keeper.txt", "Imported/blocked.txt"} {
		content, err := root.ReadFile("files/" + name)
		if err != nil || string(content) != "same content" {
			t.Fatalf("expected %s to stay in Files: %q (%v)", name, content, err)
		}
	}
	chmod("files/Imported", 0700)
	move(http.StatusOK, "Imported/blocked.txt")
}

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

func TestTrashListingWithUnreadableRecords(t *testing.T) {
	workspace, mux := testLibrary(t)
	root := workspace.Root
	for _, name := range []string{"good.txt", "damaged.txt", "missing-metadata.txt"} {
		if err := root.WriteFile("files/"+name, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	response := request(t, mux, "POST", "/api/files/trash", `{"paths":["good.txt","damaged.txt","missing-metadata.txt"]}`, http.StatusOK)
	var result trashResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || len(result.Moved) != 3 {
		t.Fatalf("unexpected Trash result: %s (%v)", response.Body, err)
	}
	good, damaged, missing := result.Moved[0], result.Moved[1], result.Moved[2]
	if err := root.WriteFile(trashDirectory(damaged.ID)+"/info.json", []byte(`{"path":`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.Remove(trashDirectory(missing.ID) + "/info.json"); err != nil {
		t.Fatal(err)
	}

	response = request(t, mux, "GET", "/api/trash?q=&regex=0&sort=trashed&order=desc", "", http.StatusOK)
	var listing struct {
		Items            []trashEntry
		TotalBytes       int64
		UnavailableItems int
	}
	if err := json.Unmarshal(response.Body.Bytes(), &listing); err != nil || len(listing.Items) != 1 ||
		listing.Items[0].ID != good.ID || listing.TotalBytes != good.Size || listing.UnavailableItems != 2 {
		t.Fatalf("unexpected Trash listing: %s (%v)", response.Body, err)
	}
	request(t, mux, "POST", "/api/trash/restore", fmt.Sprintf(`{"id":%q}`, good.ID), http.StatusNoContent)
	for _, item := range []trashEntry{damaged, missing} {
		if contents, err := fs.ReadFile(root.FS(), trashDirectory(item.ID)+"/file"); err != nil || string(contents) != item.Name {
			t.Fatalf("expected original in Trash: %q (%v)", contents, err)
		}
	}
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
