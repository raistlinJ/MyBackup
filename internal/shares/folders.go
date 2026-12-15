// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxFolderItems        = 10000
	MaxReferencePathBytes = 4096
	maxFolderNameLength   = 128
)

// Reference points to a vault item under a stable name in a shared folder.
type Reference struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	Alias string `json:"alias"`
}

type Folder struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Items           []Reference `json:"items"`
	CreatedAt       time.Time   `json:"createdAt"`
	RemovedAt       *time.Time  `json:"removedAt,omitempty"`
	NewGuestUploads int         `json:"newGuestUploads,omitempty"`
}

type folderRecord struct {
	Folder
	OwnerID             string              `json:"ownerId"`
	LinkGeneration      uint64              `json:"linkGeneration,omitempty"`
	GuestUploads        []guestUploadRecord `json:"guestUploads,omitempty"`
	UploadedBytesByLink map[string]int64    `json:"uploadedBytesByLink,omitempty"`
}

func (r folderRecord) snapshot() Folder {
	folder := r.Folder
	folder.Items = slices.Clone(folder.Items)
	folder.NewGuestUploads = 0
	for _, upload := range r.GuestUploads {
		if !upload.Reviewed {
			folder.NewGuestUploads++
		}
	}
	if folder.RemovedAt != nil {
		removedAt := *folder.RemovedAt
		folder.RemovedAt = &removedAt
	}
	return folder
}

func (s *Store) CreateFolder(userID, name string, items []Reference) (Folder, error) {
	name = strings.TrimSpace(name)
	if userID == "" || !validFolderName(name) {
		return Folder{}, fmt.Errorf("%w: use a shared folder name between 1 and %d characters", ErrInvalid, maxFolderNameLength)
	}
	references, err := mergeReferences(nil, items)
	if err != nil {
		return Folder{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := randomHex(idBytes)
	if _, exists := s.folders[id]; exists {
		return Folder{}, errors.New("could not generate a unique shared folder")
	}
	entry := folderRecord{
		Folder:  Folder{ID: id, Name: name, Items: references, CreatedAt: s.now().UTC()},
		OwnerID: userID,
	}
	return s.saveFolder(entry)
}

func (s *Store) Folders(userID string) []Folder {
	active, _ := s.FolderLists(userID)
	return active
}

func (s *Store) FolderLists(userID string) (active, removed []Folder) {
	s.mu.Lock()
	defer s.mu.Unlock()
	active = make([]Folder, 0)
	removed = make([]Folder, 0)
	for _, entry := range s.folders {
		if entry.OwnerID == userID {
			if entry.RemovedAt == nil {
				active = append(active, entry.snapshot())
			} else {
				removed = append(removed, entry.snapshot())
			}
		}
	}
	newestFirst := func(left, right Folder) int {
		if order := right.CreatedAt.Compare(left.CreatedAt); order != 0 {
			return order
		}
		return cmp.Compare(left.ID, right.ID)
	}
	slices.SortFunc(active, newestFirst)
	slices.SortFunc(removed, func(left, right Folder) int {
		if order := right.RemovedAt.Compare(*left.RemovedAt); order != 0 {
			return order
		}
		return newestFirst(left, right)
	})
	return active, removed
}

func (s *Store) Folder(userID, id string) (Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.folders[id]
	if !exists || entry.OwnerID != userID || entry.RemovedAt != nil {
		return Folder{}, ErrUnavailable
	}
	return entry.snapshot(), nil
}

// RemoveFolder permanently deletes an owned collection from the registry.
// Once the folder deletion has committed, its links are unusable even if
// writing the cleaned-up link registry fails.
func (s *Store) RemoveFolder(userID, id string) (Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.folders[id]
	if !exists || entry.OwnerID != userID {
		return Folder{}, ErrUnavailable
	}
	updated := maps.Clone(s.folders)
	delete(updated, id)
	published, err := s.saveFolders(updated)
	if !published {
		return Folder{}, err
	}
	records := s.activeRecords(s.now())
	if len(records) != len(s.records) {
		if saveErr := s.save(records); saveErr != nil {
			err = errors.Join(err, fmt.Errorf("clean up removed shared folder links: %w", saveErr))
		}
	}
	return entry.snapshot(), err
}

// RestoreFolder makes an owned shared folder active with its current link generation.
func (s *Store) RestoreFolder(userID, id string) (Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.folders[id]
	if !exists || entry.OwnerID != userID {
		return Folder{}, ErrUnavailable
	}
	if entry.RemovedAt == nil {
		return entry.snapshot(), nil
	}
	entry.RemovedAt = nil
	return s.saveFolder(entry)
}

// AddFolderItems appends new references without changing existing aliases.
// A returned folder with a nonempty ID has been published, even if syncing the
// registry directory then fails and returns an error.
func (s *Store) AddFolderItems(userID, id string, items []Reference) (Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.folders[id]
	if !exists || entry.OwnerID != userID || entry.RemovedAt != nil {
		return Folder{}, ErrUnavailable
	}
	return s.addFolderItems(entry, items)
}

// RemoveFolderItem unlinks one vault path from an owned collection.
func (s *Store) RemoveFolderItem(userID, id, name string) (Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.folders[id]
	if !exists || entry.OwnerID != userID || entry.RemovedAt != nil {
		return Folder{}, ErrUnavailable
	}
	if !validReferencePath(name) {
		return Folder{}, ErrInvalid
	}
	index := slices.IndexFunc(entry.Items, func(item Reference) bool { return item.Path == name })
	if index < 0 {
		return entry.snapshot(), nil
	}
	entry.Items = slices.Delete(slices.Clone(entry.Items), index, index+1)
	entry.GuestUploads = slices.DeleteFunc(slices.Clone(entry.GuestUploads), func(upload guestUploadRecord) bool {
		return upload.ReferencePath == name
	})
	return s.saveFolder(entry)
}

// AddFolderUploadFromLink commits the reference and inbox entry together under
// the writable session, so a revoked guest cannot publish into a restored folder.
func (s *Store) AddFolderUploadFromLink(id, secret string, reference Reference, uploadedPath string, size int64) (Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, _, ok := s.sessionRecord(id, secret)
	if !ok || entry.Kind != "collection" || entry.Mode != "write" {
		return Folder{}, ErrUnavailable
	}
	if err := s.checkUploadSize(entry, size); err != nil {
		return Folder{}, err
	}
	if !validReferencePath(uploadedPath) || (reference.Kind == "file" && uploadedPath != reference.Path) ||
		(reference.Kind == "folder" && !strings.HasPrefix(uploadedPath, reference.Path+"/")) {
		return Folder{}, ErrInvalid
	}
	folder := s.folders[entry.FolderID]
	references, err := mergeReferences(folder.Items, []Reference{reference})
	if err != nil {
		return Folder{}, err
	}
	folder.Items = references
	// A path deleted from the vault and uploaded again represents a new arrival.
	uploads := slices.DeleteFunc(slices.Clone(folder.GuestUploads), func(upload guestUploadRecord) bool {
		return upload.Path == uploadedPath
	})
	folder.GuestUploads = append(uploads, guestUploadRecord{
		GuestUpload:   GuestUpload{ID: randomHex(idBytes), Path: uploadedPath, UploadedAt: s.now().UTC()},
		ReferencePath: reference.Path,
	})
	folder.UploadedBytesByLink = recordCollectionUpload(folder, id, size)
	return s.saveFolder(folder)
}

func (s *Store) addFolderItems(entry folderRecord, items []Reference) (Folder, error) {
	references, err := mergeReferences(entry.Items, items)
	if err != nil {
		return Folder{}, err
	}
	if slices.Equal(references, entry.Items) {
		return entry.snapshot(), nil
	}
	entry.Items = references
	return s.saveFolder(entry)
}

func (s *Store) saveFolder(entry folderRecord) (Folder, error) {
	updated := maps.Clone(s.folders)
	updated[entry.ID] = entry
	published, err := s.saveFolders(updated)
	if !published {
		return Folder{}, err
	}
	return entry.snapshot(), err
}

func (s *Store) saveFolders(updated map[string]folderRecord) (bool, error) {
	saved := slices.Collect(maps.Values(updated))
	slices.SortFunc(saved, func(left, right folderRecord) int { return cmp.Compare(left.ID, right.ID) })
	published, err := writeRegistry(s.folderPath, ".shared-folders-*", saved)
	if published {
		s.folders = updated
	}
	return published, err
}

func mergeReferences(existing, incoming []Reference) ([]Reference, error) {
	if len(incoming) > MaxFolderItems {
		return nil, fmt.Errorf("%w: a shared folder can contain up to %d references", ErrInvalid, MaxFolderItems)
	}
	capacity := min(len(existing)+len(incoming), MaxFolderItems)
	items := append(make([]Reference, 0, capacity), existing...)
	positions := make(map[string]int, capacity)
	aliases := make(map[string]bool, capacity)
	for index, item := range items {
		positions[item.Path] = index
		aliases[item.Alias] = true
	}
	nextSuffix := make(map[string]int)
	for _, item := range incoming {
		if !validReference(item) {
			return nil, fmt.Errorf("%w: choose a file or folder from the vault", ErrInvalid)
		}
		if index, exists := positions[item.Path]; exists {
			items[index].Kind = item.Kind
			continue
		}
		if len(items) >= MaxFolderItems {
			return nil, fmt.Errorf("%w: a shared folder can contain up to %d references", ErrInvalid, MaxFolderItems)
		}
		item.Alias = referenceAlias(item, aliases, nextSuffix)
		aliases[item.Alias] = true
		positions[item.Path] = len(items)
		items = append(items, item)
	}
	return items, nil
}

func referenceAlias(item Reference, used map[string]bool, nextSuffix map[string]int) string {
	name := path.Base(item.Path)
	if !used[name] {
		return name
	}
	extension := ""
	if item.Kind == "file" {
		extension = path.Ext(name)
		if extension == name {
			extension = ""
		}
	}
	base := strings.TrimSuffix(name, extension)
	key := base + "\x00" + extension
	for suffix := max(2, nextSuffix[key]); ; suffix++ {
		alias := base + " (" + strconv.Itoa(suffix) + ")" + extension
		if !used[alias] {
			nextSuffix[key] = suffix + 1
			return alias
		}
	}
}

func readFolders(filename string) (map[string]folderRecord, error) {
	folders := make(map[string]folderRecord)
	data, err := os.ReadFile(filename)
	if errors.Is(err, fs.ErrNotExist) {
		return folders, nil
	}
	if err != nil {
		return nil, err
	}
	var saved []folderRecord
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("read shared folders: %w", err)
	}
	for _, entry := range saved {
		if _, exists := folders[entry.ID]; exists || !validFolderRecord(entry) {
			return nil, errors.New("invalid entry in shared folder registry")
		}
		if entry.Items == nil {
			entry.Items = []Reference{}
		}
		folders[entry.ID] = entry
	}
	return folders, nil
}

func validFolderRecord(entry folderRecord) bool {
	if !validHex(entry.ID, idBytes) || entry.OwnerID == "" || !validFolderName(entry.Name) ||
		entry.Name != strings.TrimSpace(entry.Name) || entry.CreatedAt.IsZero() || len(entry.Items) > MaxFolderItems {
		return false
	}
	if entry.RemovedAt != nil && (entry.RemovedAt.IsZero() || entry.LinkGeneration == 0) {
		return false
	}
	paths := make(map[string]bool, len(entry.Items))
	aliases := make(map[string]bool, len(entry.Items))
	for _, item := range entry.Items {
		if !validReference(item) || item.Alias == "." || !fs.ValidPath(item.Alias) || strings.ContainsAny(item.Alias, "/\x00") ||
			paths[item.Path] || aliases[item.Alias] {
			return false
		}
		paths[item.Path] = true
		aliases[item.Alias] = true
	}
	for id, size := range entry.UploadedBytesByLink {
		if !validHex(id, idBytes) || size < 0 {
			return false
		}
	}
	return validGuestUploads(entry.GuestUploads, paths)
}

func validFolderName(name string) bool {
	return name != "" && name != "." && name != ".." && utf8.ValidString(name) &&
		utf8.RuneCountInString(name) <= maxFolderNameLength && strings.IndexFunc(name, unicode.IsControl) == -1
}

func validReference(item Reference) bool {
	return (item.Kind == "file" || item.Kind == "folder") && validReferencePath(item.Path)
}

func validReferencePath(name string) bool {
	return name != "." && len(name) <= MaxReferencePathBytes && fs.ValidPath(name) && !strings.ContainsRune(name, 0)
}
