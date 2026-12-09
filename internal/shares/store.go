// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

var (
	ErrUnavailable = errors.New("share is unavailable")
	ErrInvalid     = errors.New("invalid share settings")
)

const (
	idBytes         = 16
	secretBytes     = 32
	sessionLifetime = time.Hour
)

type Share struct {
	ID               string     `json:"id"`
	Username         string     `json:"-"`
	UserID           string     `json:"-"`
	Path             string     `json:"path"`
	Kind             string     `json:"kind"`
	FolderID         string     `json:"folderId,omitempty"`
	Mode             string     `json:"mode"`
	CreatedAt        time.Time  `json:"createdAt"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	ClaimedAt        *time.Time `json:"claimedAt,omitempty"`
	SessionExpiresAt time.Time  `json:"-"`
}

type record struct {
	Share
	OwnerUsername    string    `json:"ownerUsername"`
	OwnerID          string    `json:"ownerId"`
	FolderGeneration uint64    `json:"folderGeneration,omitempty"`
	LinkDigest       string    `json:"linkDigest,omitempty"`
	SessionDigest    string    `json:"sessionDigest,omitempty"`
	SessionExpires   time.Time `json:"sessionExpires,omitempty"`
}

func (r record) snapshot() Share {
	share := r.Share
	share.Username = r.OwnerUsername
	share.UserID = r.OwnerID
	share.SessionExpiresAt = r.SessionExpires
	if share.ClaimedAt != nil {
		claimedAt := *share.ClaimedAt
		share.ClaimedAt = &claimedAt
	}
	return share
}

type Store struct {
	mu         sync.Mutex
	path       string
	folderPath string
	now        func() time.Time
	records    map[string]record
	links      map[string]string
	folders    map[string]folderRecord
}

func Open(dataDir string) (*Store, error) {
	store := &Store{
		path:       filepath.Join(dataDir, "shares.json"),
		folderPath: filepath.Join(dataDir, "shared-folders.json"),
		now:        time.Now,
	}
	folders, err := readFolders(store.folderPath)
	if err != nil {
		return nil, err
	}
	store.folders = folders
	data, err := os.ReadFile(store.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	records := make(map[string]record)
	if err == nil {
		var saved []record
		if err := json.Unmarshal(data, &saved); err != nil {
			return nil, fmt.Errorf("read shares: %w", err)
		}
		seenLinks := make(map[string]bool)
		for _, entry := range saved {
			if _, exists := records[entry.ID]; exists || !validRecord(entry) || seenLinks[entry.LinkDigest] {
				return nil, errors.New("invalid entry in share registry")
			}
			if entry.LinkDigest != "" {
				seenLinks[entry.LinkDigest] = true
			}
			records[entry.ID] = entry
		}
	}
	store.install(records)
	return store, nil
}

func (s *Store) Create(username, userID, path, kind, mode string, ttl time.Duration) (Share, string, error) {
	if kind != "file" && kind != "folder" {
		return Share{}, "", ErrInvalid
	}
	return s.create(username, userID, path, kind, "", mode, ttl)
}

func (s *Store) CreateFolderLink(username, userID, folderID, mode string, ttl time.Duration) (Share, string, error) {
	if !validHex(folderID, idBytes) {
		return Share{}, "", ErrInvalid
	}
	return s.create(username, userID, "", "collection", folderID, mode, ttl)
}

func (s *Store) create(username, userID, path, kind, folderID, mode string, ttl time.Duration) (Share, string, error) {
	if username == "" || userID == "" || !validMode(mode) || ttl <= 0 {
		return Share{}, "", ErrInvalid
	}
	id := randomHex(idBytes)
	token := randomHex(secretBytes)
	linkDigest := digest(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	folder := s.folders[folderID]
	if folderID != "" && (folder.OwnerID != userID || folder.RemovedAt != nil) {
		return Share{}, "", ErrUnavailable
	}
	if _, duplicateID := s.records[id]; duplicateID || s.links[linkDigest] != "" {
		return Share{}, "", errors.New("could not generate a unique share")
	}
	now := s.now().UTC()
	entry := record{
		Share:            Share{ID: id, Path: path, Kind: kind, FolderID: folderID, Mode: mode, CreatedAt: now, ExpiresAt: now.Add(ttl)},
		OwnerUsername:    username,
		OwnerID:          userID,
		FolderGeneration: folder.LinkGeneration,
		LinkDigest:       linkDigest,
	}
	updated := s.activeRecords(now)
	updated[id] = entry
	if err := s.save(updated); err != nil {
		return Share{}, "", err
	}
	return entry.snapshot(), token, nil
}

func (s *Store) List(userID string) []Share {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	shares := make([]Share, 0)
	for _, entry := range s.records {
		if entry.OwnerID == userID && now.Before(entry.ExpiresAt) && s.folderAvailable(entry) {
			shares = append(shares, entry.snapshot())
		}
	}
	slices.SortFunc(shares, func(left, right Share) int {
		if order := right.CreatedAt.Compare(left.CreatedAt); order != 0 {
			return order
		}
		return cmp.Compare(left.ID, right.ID)
	})
	return shares
}

func (s *Store) Revoke(userID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.records[id]
	now := s.now()
	if !exists || entry.OwnerID != userID || !now.Before(entry.ExpiresAt) || !s.folderAvailable(entry) {
		return ErrUnavailable
	}
	updated := s.activeRecords(now)
	delete(updated, id)
	return s.save(updated)
}

func (s *Store) Claim(token string, ownerActive func(Share) bool) (Share, string, time.Time, error) {
	if len(token) != hex.EncodedLen(secretBytes) {
		return Share{}, "", time.Time{}, ErrUnavailable
	}
	linkDigest := digest(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	id, exists := s.links[linkDigest]
	entry := s.records[id]
	now := s.now().UTC()
	if !exists || !now.Before(entry.ExpiresAt) || !s.folderAvailable(entry) || ownerActive != nil && !ownerActive(entry.snapshot()) {
		return Share{}, "", time.Time{}, ErrUnavailable
	}
	secret := randomHex(secretBytes)
	entry.ClaimedAt = &now
	entry.LinkDigest = ""
	entry.SessionDigest = digest(secret)
	entry.SessionExpires = now.Add(sessionLifetime)
	if entry.ExpiresAt.Before(entry.SessionExpires) {
		entry.SessionExpires = entry.ExpiresAt
	}
	updated := s.activeRecords(now)
	updated[id] = entry
	if err := s.save(updated); err != nil {
		return Share{}, "", time.Time{}, err
	}
	return entry.snapshot(), secret, entry.SessionExpires, nil
}

func (s *Store) Session(id, secret string) (Share, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.sessionRecord(id, secret)
	if !ok {
		return Share{}, ErrUnavailable
	}
	return entry.snapshot(), nil
}

func (s *Store) sessionRecord(id, secret string) (record, bool) {
	if len(id) != hex.EncodedLen(idBytes) || len(secret) != hex.EncodedLen(secretBytes) {
		return record{}, false
	}
	sessionDigest := digest(secret)
	entry, exists := s.records[id]
	if !exists || !s.now().Before(entry.SessionExpires) || !s.folderAvailable(entry) || subtle.ConstantTimeCompare([]byte(entry.SessionDigest), []byte(sessionDigest)) != 1 {
		return record{}, false
	}
	return entry, true
}

func (s *Store) folderAvailable(entry record) bool {
	if entry.FolderID == "" {
		return true
	}
	folder, exists := s.folders[entry.FolderID]
	return exists && folder.OwnerID == entry.OwnerID && folder.RemovedAt == nil && folder.LinkGeneration == entry.FolderGeneration
}

func (s *Store) activeRecords(now time.Time) map[string]record {
	result := make(map[string]record, len(s.records))
	for id, entry := range s.records {
		if now.Before(entry.ExpiresAt) && s.folderAvailable(entry) {
			result[id] = entry
		}
	}
	return result
}

func (s *Store) install(records map[string]record) {
	links := make(map[string]string)
	for id, entry := range records {
		if entry.LinkDigest != "" {
			links[entry.LinkDigest] = id
		}
	}
	s.records = records
	s.links = links
}

func (s *Store) save(records map[string]record) error {
	saved := slices.Collect(maps.Values(records))
	slices.SortFunc(saved, func(left, right record) int { return cmp.Compare(left.ID, right.ID) })
	published, err := writeRegistry(s.path, ".shares-*", saved)
	if published {
		s.install(records)
	}
	return err
}

func writeRegistry(name, tempPattern string, entries any) (bool, error) {
	directory := filepath.Dir(name)
	dir, err := os.Open(directory)
	if err != nil {
		return false, err
	}
	defer dir.Close()
	file, err := os.CreateTemp(directory, tempPattern)
	if err != nil {
		return false, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := json.NewEncoder(file).Encode(entries); err != nil {
		return false, err
	}
	if err := file.Sync(); err != nil {
		return false, err
	}
	if err := file.Close(); err != nil {
		return false, err
	}
	if err := os.Rename(file.Name(), name); err != nil {
		return false, err
	}
	return true, dir.Sync()
}

func validRecord(entry record) bool {
	if !validHex(entry.ID, idBytes) || entry.OwnerUsername == "" || entry.OwnerID == "" || !validMode(entry.Mode) || entry.CreatedAt.IsZero() || !entry.CreatedAt.Before(entry.ExpiresAt) {
		return false
	}
	switch entry.Kind {
	case "file", "folder":
		if entry.FolderID != "" || entry.FolderGeneration != 0 {
			return false
		}
	case "collection":
		if entry.Path != "" || !validHex(entry.FolderID, idBytes) {
			return false
		}
	default:
		return false
	}
	if entry.ClaimedAt == nil {
		return validHex(entry.LinkDigest, sha256.Size) && entry.SessionDigest == "" && entry.SessionExpires.IsZero()
	}
	return entry.LinkDigest == "" && validHex(entry.SessionDigest, sha256.Size) && !entry.ClaimedAt.IsZero() && entry.ClaimedAt.Before(entry.SessionExpires) && !entry.SessionExpires.After(entry.ExpiresAt)
}

func validMode(mode string) bool {
	return mode == "read" || mode == "write"
}

func validHex(value string, size int) bool {
	if len(value) != hex.EncodedLen(size) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func digest(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}

func randomHex(size int) string {
	data := make([]byte, size)
	rand.Read(data)
	return hex.EncodeToString(data)
}
