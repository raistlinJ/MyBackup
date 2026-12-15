// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestSharedFolderLegacyUploadReferences(t *testing.T) {
	const owner = "owner-id"
	directory := t.TempDir()
	registry := filepath.Join(directory, "shared-folders.json")
	createdAt := time.Date(2026, time.December, 8, 0, 0, 0, 0, time.UTC)
	type legacyFolderRecord struct {
		folderRecord
		UploadDestination string `json:"uploadDestination"`
	}
	legacy := []legacyFolderRecord{
		{
			folderRecord: folderRecord{OwnerID: owner, Folder: Folder{
				ID: "00000000000000000000000000000001", Name: "Album", CreatedAt: createdAt,
				Items: []Reference{{
					Path: "Photos/December-2026/Album--00000000000000000000000000000001/photo.jpg",
					Kind: "file", Alias: "guest photo.jpg",
				}},
			}},
			UploadDestination: "photos",
		},
		{
			folderRecord: folderRecord{OwnerID: owner, Folder: Folder{
				ID: "00000000000000000000000000000002", Name: "Inbox", CreatedAt: createdAt,
				Items: []Reference{{
					Path: "Shared uploads/2026-12/00000000000000000000000000000002/notes.txt",
					Kind: "file", Alias: "notes.txt",
				}},
			}},
			UploadDestination: "shared",
		},
	}
	legacyData, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registry, legacyData, 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *Store {
		t.Helper()
		store, err := Open(directory)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	checkReferences := func(store *Store) {
		t.Helper()
		for _, record := range legacy {
			folder, err := store.Folder(owner, record.ID)
			if err != nil || !slices.Equal(folder.Items, record.Items) {
				t.Fatalf("legacy upload references changed: %+v, %v", folder, err)
			}
		}
	}

	store := open()
	checkReferences(store)
	album := legacy[0]
	upload := Reference{Path: "Shared uploads/Album--" + album.ID + "/new.txt", Kind: "file", Alias: "new.txt"}
	if _, err := store.AddFolderItems(owner, album.ID, []Reference{upload}); err != nil {
		t.Fatal(err)
	}
	legacy[0].Items = append(album.Items, upload)
	saved, err := os.ReadFile(registry)
	if err != nil || bytes.Contains(saved, []byte(`"uploadDestination"`)) {
		t.Fatalf("rewritten registry retained the obsolete preference: %s, %v", saved, err)
	}
	checkReferences(open())
}

func TestSharedFolderReferencesAndLinksSurviveRestart(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	const owner = "owner-id"
	references := []Reference{
		{Path: "Camera/frame.jpg", Kind: "file", Alias: "ignored"},
		{Path: "Trips/frame.jpg", Kind: "file"},
		{Path: "Pictures/Albums", Kind: "folder"},
		{Path: "Camera/frame.jpg", Kind: "file"},
	}
	folder, err := store.CreateFolder(owner, "  Summer  ", references)
	if err != nil || folder.Name != "Summer" || len(folder.Items) != 3 ||
		folder.Items[0].Alias != "frame.jpg" || folder.Items[1].Alias != "frame (2).jpg" || folder.Items[2].Alias != "Albums" {
		t.Fatalf("unexpected folder: %+v, %v", folder, err)
	}
	folder.Items[0].Path = "unrelated.txt"
	if stored, _ := store.Folder(owner, folder.ID); stored.Items[0].Path != references[0].Path {
		t.Fatalf("modifying a returned folder mutated the registry: %+v", stored)
	}
	if info, err := os.Stat(store.folderPath); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected shared folder registry permissions: %v", err)
	}
	if _, err := store.Folder("other-id", folder.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("another user read the private folder: %v", err)
	}
	if _, err := store.AddFolderItems("other-id", folder.ID, references[:1]); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("another user added a reference: %v", err)
	}
	if _, _, err := store.CreateFolderLink("other", "other-id", folder.ID, "read", LinkOptions{Lifetime: time.Hour, MaxUses: 1}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("another user created a link: %v", err)
	}
	if _, err := store.AddFolderItems(owner, folder.ID, []Reference{{Path: "Camera/../notes.txt", Kind: "file"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid path accepted: %v", err)
	}

	link, token, err := store.CreateFolderLink("owner", owner, folder.ID, "write", LinkOptions{Lifetime: 2 * time.Hour, MaxUses: 1})
	if err != nil || link.Kind != "collection" || link.FolderID != folder.ID || link.Path != "" {
		t.Fatalf("unexpected shared folder link: %+v, %v", link, err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	claimed, secret, _, err := store.Claim(token, nil)
	if err != nil || claimed.FolderID != folder.ID {
		t.Fatalf("could not claim reopened shared folder link: %+v, %v", claimed, err)
	}

	const uploads = 8
	var jobs sync.WaitGroup
	for index := range uploads {
		jobs.Go(func() {
			ref := Reference{Path: fmt.Sprintf("Shared uploads/2026-12/%d/frame.jpg", index), Kind: "file"}
			if _, err := store.AddFolderItems(owner, folder.ID, []Reference{ref}); err != nil {
				t.Errorf("add reference: %v", err)
			}
		})
	}
	jobs.Wait()

	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := store.Folder(owner, folder.ID)
	if err != nil || len(stored.Items) != 3+uploads {
		t.Fatalf("updates did not survive the restart: %+v, %v", stored, err)
	}
	aliases := make(map[string]bool)
	for _, item := range stored.Items {
		if aliases[item.Alias] {
			t.Fatalf("duplicate virtual name %q", item.Alias)
		}
		aliases[item.Alias] = true
	}
	if folders := store.Folders(owner); len(folders) != 1 || folders[0].ID != folder.ID || len(store.Folders("other-id")) != 0 {
		t.Fatalf("unexpected owned folders: %+v", folders)
	}
	if _, err := store.Session(link.ID, secret); err != nil {
		t.Fatalf("guest session did not survive restart: %v", err)
	}
	if _, _, _, err := store.Claim(token, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("collection link unexpectedly reopened: %v", err)
	}
	if err := store.Revoke(owner, link.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Session(link.ID, secret); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("revoked collection link remained active: %v", err)
	}
	if _, err := store.Folder(owner, folder.ID); err != nil {
		t.Fatalf("revoking a link removed the shared folder: %v", err)
	}
}

func TestSharedFolderAppendWriteFailure(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder, err := store.CreateFolder("owner-id", "Drop box", nil)
	if err != nil || folder.Items == nil || len(folder.Items) != 0 {
		t.Fatalf("could not create an empty shared folder: %+v, %v", folder, err)
	}
	_, token, err := store.CreateFolderLink("owner", "owner-id", folder.ID, "read", LinkOptions{Lifetime: time.Hour, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	saved := store.folderPath + ".original"
	if err := os.Rename(store.folderPath, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(store.folderPath, 0700); err != nil {
		t.Fatal(err)
	}
	item := Reference{Path: "Shared uploads/2026-12/report.txt", Kind: "file"}
	if updated, err := store.AddFolderItems("owner-id", folder.ID, []Reference{item}); err == nil || updated.ID != "" {
		t.Fatalf("appending to an unwritable registry should not publish the reference: %+v, %v", updated, err)
	}
	if removed, err := store.RemoveFolder("owner-id", folder.ID); err == nil || removed.ID != "" {
		t.Fatalf("removing through an unwritable registry should not publish the removal: %+v, %v", removed, err)
	}
	if _, _, _, err := store.Claim(token, nil); err != nil {
		t.Fatalf("failed removal revoked the active link: %v", err)
	}
	if stored, err := store.Folder("owner-id", folder.ID); err != nil || len(stored.Items) != 0 {
		t.Fatalf("failed append changed the folder: %+v, %v", stored, err)
	}
	if err := os.Remove(store.folderPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(saved, store.folderPath); err != nil {
		t.Fatal(err)
	}
	if stored, err := store.AddFolderItems("owner-id", folder.ID, []Reference{item}); err != nil || len(stored.Items) != 1 {
		t.Fatalf("retry did not publish a reference: %+v, %v", stored, err)
	}
}

func TestSharedFolderPermanentRemovalRevokesLinks(t *testing.T) {
	const owner = "owner-id"
	directory := t.TempDir()
	now := time.Date(2026, time.December, 8, 21, 15, 0, 0, time.UTC)
	open := func() *Store {
		t.Helper()
		store, err := Open(directory)
		if err != nil {
			t.Fatal(err)
		}
		store.now = func() time.Time { return now }
		return store
	}
	store := open()
	references := []Reference{{Path: "Camera/frame.jpg", Kind: "file"}}
	folder, err := store.CreateFolder(owner, "Summer", references)
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateFolder(owner, "Other folder", nil)
	if err != nil {
		t.Fatal(err)
	}
	newLink := func(folderID, mode string) (Share, string) {
		t.Helper()
		link, token, err := store.CreateFolderLink("owner", owner, folderID, mode, LinkOptions{Lifetime: time.Hour, MaxUses: 1})
		if err != nil {
			t.Fatal(err)
		}
		return link, token
	}
	claim := func(token string) string {
		t.Helper()
		_, secret, _, err := store.Claim(token, nil)
		if err != nil {
			t.Fatal(err)
		}
		return secret
	}
	activeWrite, writeToken := newLink(folder.ID, "write")
	writeSecret := claim(writeToken)
	unopened, unopenedToken := newLink(folder.ID, "read")
	readonly, readonlyToken := newLink(folder.ID, "read")
	readonlySecret := claim(readonlyToken)
	unrelated, unrelatedToken := newLink(other.ID, "read")
	unrelatedSecret := claim(unrelatedToken)
	direct, directToken, err := store.Create("owner", owner, references[0].Path, "file", "read", LinkOptions{Lifetime: time.Hour, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	directSecret := claim(directToken)

	upload := Reference{Path: "Shared uploads/2026-12/guest.jpg", Kind: "file"}
	if _, err := store.AddFolderUploadFromLink(readonly.ID, readonlySecret, upload, upload.Path, 13); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("read-only guest appended an item: %v", err)
	}
	if _, err := store.AddFolderUploadFromLink(activeWrite.ID, writeSecret, upload, upload.Path, 13); err != nil {
		t.Fatalf("writable guest could not append an item: %v", err)
	}
	if _, err := store.RemoveFolder("stranger", folder.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("non-owner removed folder: %v", err)
	}

	removed, err := store.RemoveFolder(owner, folder.ID)
	if err != nil || removed.ID != folder.ID || len(removed.Items) != 2 {
		t.Fatalf("could not remove shared folder: %+v, %v", removed, err)
	}
	if again, err := store.RemoveFolder(owner, folder.ID); again.ID != "" || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("repeat removal found a deleted folder: %+v, %v", again, err)
	}
	if _, err := store.Folder(owner, folder.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("removed folder is publicly accessible: %v", err)
	}
	if _, err := store.AddFolderItems(owner, folder.ID, references); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("owner appended items while the folder was removed: %v", err)
	}
	if _, _, err := store.CreateFolderLink("owner", owner, folder.ID, "read", LinkOptions{Lifetime: time.Hour, MaxUses: 1}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("owner created link to removed folder: %v", err)
	}

	assertRevoked := func() {
		t.Helper()
		if _, _, _, err := store.Claim(unopenedToken, nil); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("an unopened link was available: %v", err)
		}
		if _, err := store.Session(activeWrite.ID, writeSecret); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("claimed link session was available: %v", err)
		}
		if _, err := store.AddFolderUploadFromLink(activeWrite.ID, writeSecret, upload, upload.Path, 13); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("a revoked upload could append its references: %v", err)
		}
		for _, link := range store.List(owner) {
			if link.FolderID == folder.ID {
				t.Fatalf("revoked link %s appeared in the link list", link.ID)
			}
		}
	}
	assertRevoked()
	store = open()
	active, archived := store.FolderLists(owner)
	if len(active) != 1 || active[0].ID != other.ID || len(archived) != 0 {
		t.Fatalf("removal did not survive restart: active %+v, removed %+v", active, archived)
	}
	if _, exists := store.folders[folder.ID]; exists {
		t.Fatal("deleted folder was still in the persisted registry")
	}
	for _, deleted := range []Share{activeWrite, readonly, unopened} {
		if _, exists := store.records[deleted.ID]; exists {
			t.Fatalf("deleted folder link %s was still in the persisted registry", deleted.ID)
		}
	}
	if active, archived := store.FolderLists("stranger"); len(active) != 0 || len(archived) != 0 {
		t.Fatalf("another owner can list the folders: active %+v, removed %+v", active, archived)
	}
	if _, err := store.RestoreFolder(owner, folder.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("permanently deleted folder could be restored: %v", err)
	}
	assertRevoked()
	for _, session := range []struct {
		id     string
		secret string
	}{{direct.ID, directSecret}, {unrelated.ID, unrelatedSecret}} {
		if _, err := store.Session(session.id, session.secret); err != nil {
			t.Fatalf("removal revoked an unrelated session: %v", err)
		}
	}

	replacement, err := store.CreateFolder(owner, folder.Name, references)
	if err != nil || replacement.ID == folder.ID {
		t.Fatalf("could not create a separate folder with the same name: %+v, %v", replacement, err)
	}
	fresh, freshToken := newLink(replacement.ID, "write")
	freshSecret := claim(freshToken)
	if _, err := store.AddFolderUploadFromLink(fresh.ID, freshSecret, upload, upload.Path, 13); err != nil {
		t.Fatalf("new write link for a separate folder cannot upload: %v", err)
	}
	assertRevoked()
}

func TestCollectionUploadBudgetIsAtomicAndSurvivesRestart(t *testing.T) {
	const owner = "owner-id"
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := store.CreateFolder(owner, "Quota checks", nil)
	if err != nil {
		t.Fatal(err)
	}
	link, token, err := store.CreateFolderLink("owner", owner, folder.ID, "write", LinkOptions{MaxTotalUploadMB: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _, err := store.Claim(token, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, name := range []string{"first.jpg", "second.jpg"} {
		wg.Go(func() {
			_, err := store.AddFolderUploadFromLink(link.ID, secret, Reference{Path: name, Kind: "file"}, name, 600_000)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
			continue
		}
		var limit *UploadLimitError
		if !errors.As(err, &limit) || !limit.Total {
			t.Fatalf("unexpected upload rejection: %v", err)
		}
	}
	if accepted != 1 || len(store.Inbox(owner)) != 1 {
		t.Fatalf("expected one successful contribution, got %d", accepted)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if session, err := store.Session(link.ID, secret); err != nil || session.Limits.RemainingBytes != 400_000 {
		t.Fatalf("upload budget was lost on restart: %+v, %v", session.Limits, err)
	}
}

func TestGuestInboxPreservesReviewsAcrossRestart(t *testing.T) {
	const owner = "owner-id"
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := store.CreateFolder(owner, "Album", nil)
	if err != nil {
		t.Fatal(err)
	}
	link, token, err := store.CreateFolderLink("owner", owner, folder.ID, "write", LinkOptions{MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _, err := store.Claim(token, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := "Shared uploads/Album/photo.jpg"
	reference := Reference{Path: path, Kind: "file"}
	if updated, err := store.AddFolderUploadFromLink(link.ID, secret, reference, path, 13); err != nil || updated.NewGuestUploads != 1 {
		t.Fatalf("guest upload is missing its unread count: %+v, %v", updated, err)
	}
	first := store.Inbox(owner)[0]
	if _, err := store.ReviewGuestUpload(owner, folder.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if saved := store.Inbox(owner); len(saved) != 1 || saved[0].ID != first.ID || !saved[0].Reviewed {
		t.Fatalf("review state was lost after restart: %+v", saved)
	}
	if _, err := store.AddFolderUploadFromLink(link.ID, secret, reference, path, 13); err != nil {
		t.Fatal(err)
	}
	if arrivals := store.Inbox(owner); len(arrivals) != 1 || arrivals[0].ID == first.ID || arrivals[0].Reviewed {
		t.Fatalf("a new upload at the same path did not get a fresh inbox entry: %+v", arrivals)
	}
	if _, err := store.ReviewGuestUpload(owner, folder.ID, first.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("a stale review cleared a newer contribution: %v", err)
	}
}

func TestLegacyArchivedFolderRestoreAndDelete(t *testing.T) {
	const owner = "owner-id"
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	archived, err := store.CreateFolder(owner, "Album", []Reference{{Path: "Camera/frame.jpg", Kind: "file"}})
	if err != nil {
		t.Fatal(err)
	}
	archivedToDelete, err := store.CreateFolder(owner, "Inbox", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := store.CreateFolderLink("owner", owner, archived.ID, "read", LinkOptions{Lifetime: time.Hour, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	legacyLink, _, err := store.CreateFolderLink("owner", owner, archivedToDelete.ID, "read", LinkOptions{Lifetime: time.Hour, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate archived folders written by the previous shared-folder implementation.
	removedAt := store.now().UTC()
	for _, id := range []string{archived.ID, archivedToDelete.ID} {
		record := store.folders[id]
		record.RemovedAt = &removedAt
		record.LinkGeneration++
		if _, err := store.saveFolder(record); err != nil {
			t.Fatal(err)
		}
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if active, removed := store.FolderLists(owner); len(active) != 0 || len(removed) != 2 {
		t.Fatalf("legacy archives were unavailable: active %+v, removed %+v", active, removed)
	}
	if _, err := store.RestoreFolder("stranger", archived.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("another owner restored a legacy archive: %v", err)
	}
	restored, err := store.RestoreFolder(owner, archived.ID)
	if err != nil || restored.RemovedAt != nil || !slices.Equal(restored.Items, archived.Items) {
		t.Fatalf("legacy archive lost its references after restore: %+v, %v", restored, err)
	}
	if _, _, _, err := store.Claim(token, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("restoring the legacy archive reenabled its old link: %v", err)
	}
	deleted, err := store.RemoveFolder(owner, archivedToDelete.ID)
	if err != nil || deleted.ID != archivedToDelete.ID || deleted.RemovedAt == nil {
		t.Fatalf("owner could not permanently remove a legacy archive: %+v, %v", deleted, err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if active, removed := store.FolderLists(owner); len(active) != 1 || active[0].ID != archived.ID || len(removed) != 0 {
		t.Fatalf("unexpected stored legacy folders: active %+v, removed %+v", active, removed)
	}
	if _, exists := store.records[legacyLink.ID]; exists {
		t.Fatal("deleted legacy folder's link was still persisted")
	}
}

func TestSharedFolderRemovalRevokesLinksWhenCleanupFails(t *testing.T) {
	const owner = "owner-id"
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := store.CreateFolder(owner, "Drop box", nil)
	if err != nil {
		t.Fatal(err)
	}
	link, token, err := store.CreateFolderLink("owner", owner, folder.ID, "write", LinkOptions{Lifetime: time.Hour, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _, err := store.Claim(token, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved := store.path + ".original"
	if err := os.Rename(store.path, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(store.path, 0700); err != nil {
		t.Fatal(err)
	}
	if deleted, err := store.RemoveFolder(owner, folder.ID); err == nil || deleted.ID != folder.ID {
		t.Fatalf("link cleanup failure masked the committed deletion: %+v, %v", deleted, err)
	}
	if _, err := store.Session(link.ID, secret); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("session survived the deletion after cleanup failed: %v", err)
	}
	if err := os.Remove(store.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(saved, store.path); err != nil {
		t.Fatal(err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Session(link.ID, secret); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("stale session record was usable after restart: %v", err)
	}
	if _, _, err := store.Create("owner", owner, "private.txt", "file", "read", LinkOptions{Lifetime: time.Hour, MaxUses: 1}); err != nil {
		t.Fatal(err)
	}
	if _, exists := store.records[link.ID]; exists {
		t.Fatal("the next link registry write did not prune the stale session")
	}
}
