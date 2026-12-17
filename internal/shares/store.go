// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"cmp"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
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
	BytesPerMB      = 1_000_000
	MaxUploadMB     = math.MaxInt64 / BytesPerMB
	MaxLinkUses     = 1<<53 - 1 // Largest integer both JSON clients can represent exactly.
	MaxSessionHours = 7 * 24
)

type LinkOptions struct {
	Lifetime         time.Duration // Zero leaves the link open until revoked or used up.
	SessionHours     *int          // Nil uses one hour. Zero has no session deadline.
	MaxUses          int64         // Zero allows unlimited claims.
	MaxUploadMB      int64         // Zero allows files of any size.
	MaxTotalUploadMB int64         // Zero allows any total guest upload size.
}

type LinkUpdate struct {
	Lifetime         *time.Duration
	SessionHours     *int
	MaxUses          *int64
	AllowUpload      *bool
	MaxUploadMB      *int64
	MaxTotalUploadMB *int64
}

func (u LinkUpdate) Empty() bool {
	return u.Lifetime == nil && u.SessionHours == nil && u.MaxUses == nil && u.AllowUpload == nil && u.MaxUploadMB == nil && u.MaxTotalUploadMB == nil
}

type Share struct {
	ID               string       `json:"id"`
	Username         string       `json:"-"`
	UserID           string       `json:"-"`
	Path             string       `json:"path"`
	Kind             string       `json:"kind"`
	FolderID         string       `json:"folderId,omitempty"`
	Mode             string       `json:"mode"`
	MaxUploadMB      int64        `json:"maxUploadMB,omitempty"`
	MaxTotalUploadMB int64        `json:"maxTotalUploadMB,omitempty"`
	Limits           UploadLimits `json:"-"`
	CreatedAt        time.Time    `json:"createdAt"`
	ExpiresAt        time.Time    `json:"expiresAt"`
	NeverExpires     bool         `json:"neverExpires,omitempty"`
	SessionHours     *int         `json:"sessionHours,omitempty"`
	MaxUses          *int64       `json:"maxUses,omitempty"`
	Uses             int64        `json:"uses"`
	CanCopyURL       bool         `json:"canCopyURL,omitempty"`
	NeedsNewURL      bool         `json:"needsNewURL,omitempty"`
	ClaimedAt        *time.Time   `json:"claimedAt,omitempty"`
	SessionExpiresAt time.Time    `json:"-"`
}

type record struct {
	Share
	OwnerUsername    string               `json:"ownerUsername"`
	OwnerID          string               `json:"ownerId"`
	FolderGeneration uint64               `json:"folderGeneration,omitempty"`
	LinkDigest       string               `json:"linkDigest,omitempty"`
	UploadedBytes    int64                `json:"uploadedBytes,omitempty"`
	Sessions         map[string]time.Time `json:"sessions,omitempty"`
	SessionDigest    string               `json:"sessionDigest,omitempty"` // Legacy registry only.
	SessionExpires   time.Time            `json:"sessionExpires,omitzero"` // Legacy registry only.
}

func (r record) snapshot() Share {
	share := r.Share
	share.Username = r.OwnerUsername
	share.UserID = r.OwnerID
	share.CanCopyURL = r.LinkDigest != ""
	share.NeedsNewURL = r.LinkDigest == ""
	share.NeverExpires = share.ExpiresAt.IsZero()
	if share.NeverExpires {
		// Older clients require a date even for links that have no deadline.
		share.ExpiresAt = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	}
	limit := *r.MaxUses
	share.MaxUses = &limit
	if r.SessionHours != nil {
		hours := *r.SessionHours
		share.SessionHours = &hours
	}
	if share.ClaimedAt != nil {
		claimedAt := *share.ClaimedAt
		share.ClaimedAt = &claimedAt
	}
	return share
}

func (r record) active(now time.Time) bool {
	return r.ExpiresAt.IsZero() || now.Before(r.ExpiresAt)
}

func (r record) acceptsClaims() bool {
	return *r.MaxUses == 0 || r.Uses < *r.MaxUses
}

type Store struct {
	mu         sync.Mutex
	path       string
	folderPath string
	linkKey    []byte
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
			if !entry.migrateLegacy() {
				return nil, errors.New("invalid legacy entry in share registry")
			}
			if _, exists := records[entry.ID]; exists || !validRecord(entry) || seenLinks[entry.LinkDigest] {
				return nil, errors.New("invalid entry in share registry")
			}
			if entry.LinkDigest != "" {
				seenLinks[entry.LinkDigest] = true
			}
			records[entry.ID] = entry
		}
	}
	store.linkKey, err = loadLinkKey(filepath.Join(dataDir, "share-link-key.json"))
	if err != nil {
		return nil, fmt.Errorf("load share link key: %w", err)
	}
	store.install(records)
	return store, nil
}

func loadLinkKey(name string) ([]byte, error) {
	data, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		key := make([]byte, secretBytes)
		rand.Read(key)
		_, err := writeRegistry(name, ".share-link-key-*", key)
		return key, err
	}
	if err != nil {
		return nil, err
	}
	var key []byte
	if err := json.Unmarshal(data, &key); err != nil || len(key) != secretBytes {
		return nil, errors.New("invalid share link key")
	}
	return key, nil
}

func (s *Store) Create(username, userID, path, kind, mode string, options LinkOptions) (Share, string, error) {
	if kind != "file" && kind != "folder" {
		return Share{}, "", ErrInvalid
	}
	return s.create(username, userID, path, kind, "", mode, options)
}

func (s *Store) CreateFolderLink(username, userID, folderID, mode string, options LinkOptions) (Share, string, error) {
	if !validHex(folderID, idBytes) {
		return Share{}, "", ErrInvalid
	}
	return s.create(username, userID, "", "collection", folderID, mode, options)
}

func (s *Store) create(username, userID, path, kind, folderID, mode string, options LinkOptions) (Share, string, error) {
	if username == "" || userID == "" || !validMode(mode) || options.Lifetime < 0 || options.MaxUses < 0 || options.MaxUses > MaxLinkUses ||
		!validSessionHours(options.SessionHours) || !validUploadLimit(kind, options.MaxUploadMB) || !validUploadLimit(kind, options.MaxTotalUploadMB) {
		return Share{}, "", ErrInvalid
	}
	id := randomHex(idBytes)
	token := s.linkToken(id)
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
	var expires time.Time
	if options.Lifetime > 0 {
		expires = now.Add(options.Lifetime)
	}
	if options.SessionHours != nil {
		hours := *options.SessionHours
		options.SessionHours = &hours
	}
	entry := record{
		Share: Share{ID: id, Path: path, Kind: kind, FolderID: folderID, Mode: mode,
			MaxUploadMB: options.MaxUploadMB, MaxTotalUploadMB: options.MaxTotalUploadMB, CreatedAt: now,
			ExpiresAt: expires, SessionHours: options.SessionHours, MaxUses: &options.MaxUses},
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
		if entry.OwnerID == userID && entry.active(now) && s.folderAvailable(entry) {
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

// CopyLink returns the share token for its owner without redeeming a use.
func (s *Store) CopyLink(userID, id string) (Share, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.records[id]
	if !exists || entry.OwnerID != userID || !entry.active(s.now()) || !s.folderAvailable(entry) {
		return Share{}, "", ErrUnavailable
	}
	token := s.linkToken(id)
	if s.links[digest(token)] != id {
		return Share{}, "", ErrUnavailable
	}
	return entry.snapshot(), token, nil
}

// Update keeps the same link and its redemption history. Older exhausted links
// whose digest was discarded need a replacement token before accepting new claims.
func (s *Store) Update(userID, id string, update LinkUpdate) (Share, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.records[id]
	now := s.now().UTC()
	if !exists || entry.OwnerID != userID || !entry.active(now) || !s.folderAvailable(entry) {
		return Share{}, "", ErrUnavailable
	}
	if update.Empty() {
		return Share{}, "", ErrInvalid
	}
	if update.AllowUpload != nil {
		if entry.Kind == "file" {
			return Share{}, "", ErrInvalid
		}
		entry.Mode = "read"
		if *update.AllowUpload {
			entry.Mode = "write"
		}
	}
	if update.MaxUploadMB != nil {
		if !validUploadLimit(entry.Kind, *update.MaxUploadMB) {
			return Share{}, "", ErrInvalid
		}
		entry.MaxUploadMB = *update.MaxUploadMB
	}
	if update.MaxTotalUploadMB != nil {
		if !validUploadLimit(entry.Kind, *update.MaxTotalUploadMB) {
			return Share{}, "", ErrInvalid
		}
		entry.MaxTotalUploadMB = *update.MaxTotalUploadMB
	}
	if update.MaxUses != nil {
		limit := *update.MaxUses
		if limit < 0 || limit > MaxLinkUses {
			return Share{}, "", ErrInvalid
		}
		entry.MaxUses = &limit
	}
	var sessionCap time.Time
	if update.Lifetime != nil {
		if *update.Lifetime < 0 {
			return Share{}, "", ErrInvalid
		}
		entry.ExpiresAt = time.Time{}
		if *update.Lifetime > 0 {
			entry.ExpiresAt = now.Add(*update.Lifetime)
		}
		sessionCap = entry.ExpiresAt
	}
	if update.SessionHours != nil {
		if !validSessionHours(update.SessionHours) {
			return Share{}, "", ErrInvalid
		}
		hours := *update.SessionHours
		entry.SessionHours = &hours
		sessionCap = earlierDeadline(sessionCap, sessionDeadline(now, &hours))
	}
	if !sessionCap.IsZero() {
		entry.Sessions = maps.Clone(entry.Sessions)
		for digest, expires := range entry.Sessions {
			entry.Sessions[digest] = earlierDeadline(expires, sessionCap)
		}
	}
	var token string
	if entry.LinkDigest == "" && entry.acceptsClaims() {
		token = s.linkToken(id)
		entry.LinkDigest = digest(token)
		if s.links[entry.LinkDigest] != "" {
			return Share{}, "", errors.New("could not generate a unique share")
		}
	}
	updated := s.activeRecords(now)
	updated[id] = entry
	if err := s.save(updated); err != nil {
		return Share{}, "", err
	}
	return entry.snapshot(), token, nil
}

func (s *Store) Revoke(userID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.records[id]
	now := s.now()
	if !exists || entry.OwnerID != userID || !entry.active(now) || !s.folderAvailable(entry) {
		return ErrUnavailable
	}
	updated := s.activeRecords(now)
	delete(updated, id)
	return s.save(updated)
}

func (s *Store) Claim(token string, ownerActive func(Share) bool) (Share, string, time.Time, error) {
	return s.claim(token, "", "", ownerActive)
}

// ResolveLink gives the browser the path where its guest cookie is scoped.
func (s *Store) ResolveLink(token string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.linkRecord(token, s.now())
	if !ok {
		return "", ErrUnavailable
	}
	return entry.ID, nil
}

func (s *Store) ClaimWithSession(token, id, secret string, ownerActive func(Share) bool) (Share, string, time.Time, error) {
	if id == "" {
		return Share{}, "", time.Time{}, ErrUnavailable
	}
	return s.claim(token, id, secret, ownerActive)
}

func (s *Store) linkRecord(token string, now time.Time) (record, bool) {
	if len(token) != hex.EncodedLen(secretBytes) {
		return record{}, false
	}
	id, valid := s.links[digest(token)]
	entry := s.records[id]
	return entry, valid && entry.active(now) && s.folderAvailable(entry)
}

func (s *Store) claim(token, id, secret string, ownerActive func(Share) bool) (Share, string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	entry, valid := s.linkRecord(token, now)
	if !valid || (id != "" && id != entry.ID) || (ownerActive != nil && !ownerActive(entry.snapshot())) {
		return Share{}, "", time.Time{}, ErrUnavailable
	}
	if _, expires, valid := s.sessionRecord(entry.ID, secret); valid {
		share := entry.snapshot()
		share.SessionExpiresAt = expires
		return share, secret, expires, nil
	}
	if !entry.acceptsClaims() {
		return Share{}, "", time.Time{}, ErrUnavailable
	}
	secret = randomHex(secretBytes)
	entry.ClaimedAt = &now
	entry.Uses++
	expires := earlierDeadline(sessionDeadline(now, entry.SessionHours), entry.ExpiresAt)
	sessions := make(map[string]time.Time, len(entry.Sessions)+1)
	for digest, until := range entry.Sessions {
		if until.IsZero() || now.Before(until) {
			sessions[digest] = until
		}
	}
	sessions[digest(secret)] = expires
	entry.Sessions = sessions
	updated := s.activeRecords(now)
	updated[entry.ID] = entry
	if err := s.save(updated); err != nil {
		return Share{}, "", time.Time{}, err
	}
	share := entry.snapshot()
	share.SessionExpiresAt = expires
	return share, secret, expires, nil
}

func (s *Store) Session(id, secret string) (Share, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, expires, ok := s.sessionRecord(id, secret)
	if !ok {
		return Share{}, ErrUnavailable
	}
	share := entry.snapshot()
	share.Limits = s.uploadLimits(entry)
	share.SessionExpiresAt = expires
	return share, nil
}

func (s *Store) sessionRecord(id, secret string) (record, time.Time, bool) {
	if len(id) != hex.EncodedLen(idBytes) || len(secret) != hex.EncodedLen(secretBytes) {
		return record{}, time.Time{}, false
	}
	entry, exists := s.records[id]
	expires, found := entry.Sessions[digest(secret)]
	now := s.now()
	if !exists || !found || !entry.active(now) || (!expires.IsZero() && !now.Before(expires)) || !s.folderAvailable(entry) {
		return record{}, time.Time{}, false
	}
	return entry, expires, true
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
		if entry.active(now) && s.folderAvailable(entry) {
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
	for id, entry := range records {
		if entry.LinkDigest != "" {
			// Older random URLs stay valid alongside the owner's recoverable URL.
			linkDigest := digest(s.linkToken(id))
			if _, exists := links[linkDigest]; !exists {
				links[linkDigest] = id
			}
		}
	}
	s.records = records
	s.links = links
}

func (s *Store) linkToken(id string) string {
	mac := hmac.New(sha256.New, s.linkKey)
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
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

func (r *record) migrateLegacy() bool {
	if r.MaxUses != nil {
		return r.SessionDigest == "" && r.SessionExpires.IsZero()
	}
	limit := int64(1)
	r.MaxUses = &limit
	if r.ExpiresAt.IsZero() || r.Uses != 0 || len(r.Sessions) != 0 {
		return false
	}
	if r.ClaimedAt == nil {
		return r.SessionDigest == "" && r.SessionExpires.IsZero()
	}
	if !validHex(r.SessionDigest, sha256.Size) || !r.ClaimedAt.Before(r.SessionExpires) {
		return false
	}
	r.Uses = 1
	r.Sessions = map[string]time.Time{r.SessionDigest: r.SessionExpires}
	r.SessionDigest = ""
	r.SessionExpires = time.Time{}
	return true
}

func validUploadLimit(kind string, limit int64) bool {
	return limit == 0 || (kind != "file" && limit > 0 && limit <= MaxUploadMB)
}

func validSessionHours(hours *int) bool {
	return hours == nil || (*hours >= 0 && *hours <= MaxSessionHours)
}

func sessionDeadline(now time.Time, hours *int) time.Time {
	if hours == nil {
		return now.Add(sessionLifetime)
	}
	if *hours == 0 {
		return time.Time{}
	}
	return now.Add(time.Duration(*hours) * time.Hour)
}

// A zero deadline is unbounded and always yields to a finite deadline.
func earlierDeadline(first, second time.Time) time.Time {
	if !second.IsZero() && (first.IsZero() || second.Before(first)) {
		return second
	}
	return first
}

func validRecord(entry record) bool {
	if !validSessionHours(entry.SessionHours) || !validUploadLimit(entry.Kind, entry.MaxUploadMB) || !validUploadLimit(entry.Kind, entry.MaxTotalUploadMB) ||
		entry.UploadedBytes < 0 || (entry.Kind != "folder" && entry.UploadedBytes != 0) {
		return false
	}
	if !validHex(entry.ID, idBytes) || entry.OwnerUsername == "" || entry.OwnerID == "" || !validMode(entry.Mode) || entry.CreatedAt.IsZero() || !entry.active(entry.CreatedAt) {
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
	limit := *entry.MaxUses
	if limit < 0 || limit > MaxLinkUses || entry.Uses < 0 || int64(len(entry.Sessions)) > entry.Uses {
		return false
	}
	if entry.LinkDigest == "" && entry.acceptsClaims() || entry.LinkDigest != "" && !validHex(entry.LinkDigest, sha256.Size) {
		return false
	}
	if entry.Uses == 0 {
		return entry.ClaimedAt == nil
	}
	if entry.ClaimedAt == nil || entry.ClaimedAt.Before(entry.CreatedAt) || !entry.active(*entry.ClaimedAt) {
		return false
	}
	for digest, expires := range entry.Sessions {
		if !validHex(digest, sha256.Size) || (!expires.IsZero() && !entry.CreatedAt.Before(expires)) ||
			(!entry.ExpiresAt.IsZero() && (expires.IsZero() || expires.After(entry.ExpiresAt))) {
			return false
		}
	}
	return true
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
