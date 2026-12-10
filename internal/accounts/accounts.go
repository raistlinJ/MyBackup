// Copyright © 2026 Jaime C. Acosta

package accounts

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ssh"

	"mybackup/internal/storage"
)

var (
	ErrNotFound  = errors.New("user was not found")
	ErrConflict  = errors.New("user already exists")
	ErrChanged   = errors.New("account changed, please sign in again")
	ErrForbidden = errors.New("administrator access is required")
	usernameRE   = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
)

type ValidationError string

func (e ValidationError) Error() string { return string(e) }

type Profile struct {
	StorageFolder string    `json:"storageFolder,omitempty"`
	Username      string    `json:"username"`
	Admin         bool      `json:"admin"`
	Disabled      bool      `json:"disabled"`
	SSHKeys       []string  `json:"sshKeys"`
	CreatedAt     time.Time `json:"createdAt"`
}

type User struct {
	Profile
	ID               string `json:"id"`
	PasswordHash     []byte `json:"passwordHash"`
	Revision         uint64 `json:"revision"`
	VaultProvisioned bool   `json:"vaultProvisioned"`
}

type Change struct {
	Password *string   `json:"password"`
	Admin    *bool     `json:"admin"`
	Disabled *bool     `json:"disabled"`
	SSHKeys  *[]string `json:"sshKeys"`
}

type Store struct {
	mu            sync.Mutex
	directory     string
	vaults        *os.Root
	uploadCatalog *storage.Catalog
	remote        *storage.RemoteStore
	users         map[string]User
	workspaces    map[string]*storage.Workspace
	dummyHash     []byte
	passwords     chan struct{}
}

func Open(directory, vaultDirectory, adminUsername, adminPassword string) (*Store, error) {
	return OpenWithRemote(directory, vaultDirectory, adminUsername, adminPassword, nil)
}

func OpenWithRemote(directory, vaultDirectory, adminUsername, adminPassword string, remote *storage.RemoteStore) (*Store, error) {
	return openStore(directory, vaultDirectory, adminUsername, adminPassword, remote, false)
}

// Resume a verified remote vault even when its storage host is temporarily offline.
func ResumeRemote(directory string, remote *storage.RemoteStore) (*Store, error) {
	return openStore(directory, "", "", "", remote, true)
}

func openStore(directory, vaultDirectory, adminUsername, adminPassword string, remote *storage.RemoteStore, resume bool) (*Store, error) {
	var vaults *os.Root
	var err error
	if remote == nil {
		if err = os.MkdirAll(vaultDirectory, 0700); err != nil {
			return nil, fmt.Errorf("prepare vault base: %w", err)
		}
		vaults, err = os.OpenRoot(vaultDirectory)
		if err != nil {
			return nil, fmt.Errorf("open vault base: %w", err)
		}
	}
	store := &Store{
		directory:  directory,
		vaults:     vaults,
		remote:     remote,
		users:      make(map[string]User),
		workspaces: make(map[string]*storage.Workspace),
		passwords:  make(chan struct{}, 8),
	}
	store.dummyHash, err = bcrypt.GenerateFromPassword([]byte("invalid credentials"), bcrypt.DefaultCost)
	if err == nil {
		err = store.load(adminUsername, adminPassword, resume)
	}
	if err != nil {
		if vaults != nil {
			vaults.Close()
		}
		return nil, err
	}
	// The checksum catalog is optional. A problem with derived data must not
	// prevent the vault from opening or uploading originals.
	if remote == nil {
		store.uploadCatalog, _ = storage.OpenCatalog(filepath.Join(directory, "upload-checksums"))
	}
	return store, nil
}

func (s *Store) load(adminUsername, adminPassword string, resume bool) error {
	data, err := os.ReadFile(s.databasePath())
	switch {
	case err == nil:
		var users []User
		if err := json.Unmarshal(data, &users); err != nil {
			return fmt.Errorf("read account database: %w", err)
		}
		ids := make(map[string]bool, len(users))
		for _, user := range users {
			if !usernameRE.MatchString(user.Username) || user.ID == "" || filepath.Base(user.ID) != user.ID || user.ID == "." || user.ID == ".." {
				return fmt.Errorf("invalid entry in account database for %q", user.Username)
			}
			if _, exists := s.users[user.Username]; exists || ids[user.ID] {
				return fmt.Errorf("duplicate entry in account database for %q", user.Username)
			}
			s.users[user.Username] = user
			ids[user.ID] = true
		}
		if !hasAdmin(s.users) {
			return errors.New("account database needs an enabled administrator")
		}
		if resume {
			return nil
		}
		return s.prepareVaults()
	case errors.Is(err, fs.ErrNotExist):
		if adminPassword == "" {
			return errors.New("set MYBACKUP_ADMIN_PASSWORD to create the first administrator (at least 12 characters)")
		}
		if _, err := s.create(nil, adminUsername, adminPassword, true, nil, ""); err != nil {
			return fmt.Errorf("create first administrator: %w", err)
		}
		return nil
	default:
		return err
	}
}

func (s *Store) databasePath() string {
	return filepath.Join(s.directory, "accounts.json")
}

func (s *Store) prepareVaults() error {
	if s.remote != nil {
		for _, user := range s.users {
			// Existing accounts must already have their assigned upstream folder.
			if _, err := s.remote.Open(user.ID, user.StorageFolder); err != nil {
				return fmt.Errorf("open SFTP library for %q (map account ID %s to its existing folder): %w", user.Username, user.ID, err)
			}
		}
		return nil
	}

	var missing []User
	upgraded := false
	for username, user := range s.users {
		needsVault, err := s.checkVault(user)
		if err != nil {
			return fmt.Errorf("vault for %q in %s: %w", username, s.vaults.Name(), err)
		}
		if needsVault {
			missing = append(missing, user)
		}
		if !user.VaultProvisioned {
			user.VaultProvisioned = true
			s.users[username] = user
			upgraded = true
		}
	}
	for _, user := range missing {
		workspace, err := storage.CreateVault(s.vaults, user.ID)
		if err != nil {
			return fmt.Errorf("provision existing account %q: %w", user.Username, err)
		}
		workspace.Root.Close()
	}
	if upgraded {
		return s.writeUsers(s.users)
	}
	return nil
}

func (s *Store) checkVault(user User) (bool, error) {
	workspace, err := storage.OpenVault(s.vaults, user.ID)
	if err == nil {
		workspace.Root.Close()
		return false, nil
	}
	if user.VaultProvisioned || !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if _, statErr := s.vaults.Lstat(user.ID); !errors.Is(statErr, fs.ErrNotExist) {
		return false, err
	}
	// An older account may have never used storage. Only initialize it if the old default has no vault.
	previous := filepath.Join(s.directory, "vaults", user.ID)
	if _, err := os.Lstat(previous); err == nil {
		return false, fmt.Errorf("copy the existing vault from %s before switching storage directories", previous)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	return true, nil
}

func (s *Store) Lookup(username string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, exists := s.users[username]
	return user, exists
}

func (s *Store) Authenticate(username, password string) (User, bool) {
	user, exists := s.Lookup(username)
	hash := s.dummyHash
	if exists && !user.Disabled {
		hash = user.PasswordHash
	}
	if len(password) > 72 || !s.comparePassword(hash, password) || !exists || user.Disabled {
		return User{}, false
	}
	current, exists := s.Lookup(username)
	return current, exists && !current.Disabled && current.ID == user.ID && current.Revision == user.Revision
}

func (s *Store) comparePassword(hash []byte, password string) bool {
	s.passwords <- struct{}{}
	defer func() { <-s.passwords }()
	return bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
}

func (s *Store) AllowsKey(username string, key ssh.PublicKey) bool {
	user, exists := s.Lookup(username)
	if !exists || user.Disabled {
		return false
	}
	for _, entry := range user.SSHKeys {
		allowed, _, _, _, err := ssh.ParseAuthorizedKey([]byte(entry))
		if err == nil && bytes.Equal(allowed.Marshal(), key.Marshal()) {
			return true
		}
	}
	return false
}

func (s *Store) List() []Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	profiles := make([]Profile, 0, len(s.users))
	for _, user := range s.users {
		profiles = append(profiles, user.Profile)
	}
	slices.SortFunc(profiles, func(a, b Profile) int { return cmp.Compare(a.Username, b.Username) })
	return profiles
}

func (s *Store) Create(actor User, username, password string, admin bool, keys []string) (User, error) {
	return s.create(&actor, username, password, admin, keys, "")
}

func (s *Store) CreateWithFolder(actor User, username, password string, admin bool, keys []string, folder string) (User, error) {
	return s.create(&actor, username, password, admin, keys, folder)
}
func (s *Store) RemoteStorage() bool { return s.remote != nil }

func (s *Store) create(actor *User, username, password string, admin bool, keys []string, folder string) (User, error) {
	if folder != "" && (s.remote == nil || !storage.ValidMemberFolder(folder)) {
		return User{}, ValidationError("choose a single folder name under the configured SFTP members directory")
	}
	if !usernameRE.MatchString(username) {
		return User{}, ValidationError("use up to 32 lowercase letters, digits, underscores, or hyphens, starting with a letter")
	}
	hash, err := passwordHash(password)
	if err != nil {
		return User{}, err
	}
	keys, err = normalizeKeys(keys)
	if err != nil {
		return User{}, err
	}
	var id [12]byte
	if _, err := rand.Read(id[:]); err != nil {
		return User{}, err
	}
	user := User{
		Profile:          Profile{StorageFolder: folder, Username: username, Admin: admin, SSHKeys: keys, CreatedAt: time.Now().UTC()},
		ID:               username + "--" + hex.EncodeToString(id[:]),
		PasswordHash:     hash,
		Revision:         1,
		VaultProvisioned: true,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if actor != nil {
		if err := s.authorizeLocked(*actor, true); err != nil {
			return User{}, err
		}
	}
	if _, exists := s.users[username]; exists {
		return User{}, ErrConflict
	}
	if folder != "" {
		for _, u := range s.users {
			if storage.SameMemberFolder(u.StorageFolder, folder) {
				return User{}, ValidationError("that folder is already assigned")
			}
		}
	}
	var workspace *storage.Workspace
	if s.remote != nil {
		workspace, err = s.remote.Create(user.ID, user.StorageFolder)
	} else {
		workspace, err = storage.CreateVault(s.vaults, user.ID)
	}
	if err != nil {
		return User{}, fmt.Errorf("provision vault for %q: %w", username, err)
	}
	workspace.Root.Close()
	if err := s.saveLocked(username, &user); err != nil {
		if s.remote != nil {
			return User{}, errors.Join(err, s.remote.RemoveEmpty(user.ID, user.StorageFolder))
		}
		return User{}, errors.Join(err, storage.RemoveEmptyVault(s.vaults, user.ID))
	}
	return user, nil
}

func (s *Store) Update(actor User, username string, change Change, asAdmin bool) (User, error) {
	var hash []byte
	var keys []string
	var err error
	if change.Password != nil {
		hash, err = passwordHash(*change.Password)
		if err != nil {
			return User{}, err
		}
	}
	if change.SSHKeys != nil {
		keys, err = normalizeKeys(*change.SSHKeys)
		if err != nil {
			return User{}, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.authorizeLocked(actor, asAdmin); err != nil {
		return User{}, err
	}
	if !asAdmin && (username != actor.Username || change.Admin != nil || change.Disabled != nil) {
		return User{}, ErrForbidden
	}
	user, exists := s.users[username]
	if !exists {
		return User{}, ErrNotFound
	}
	if change.Password != nil || (change.Disabled != nil && *change.Disabled != user.Disabled) {
		user.Revision++
	}
	if change.Password != nil {
		user.PasswordHash = hash
	}
	if change.Admin != nil {
		user.Admin = *change.Admin
	}
	if change.Disabled != nil {
		user.Disabled = *change.Disabled
	}
	if change.SSHKeys != nil {
		user.SSHKeys = keys
	}
	if err := s.saveLocked(username, &user); err != nil {
		return User{}, err
	}
	return user, nil
}

func (s *Store) Delete(actor User, username string) error {
	s.mu.Lock()
	if err := s.authorizeLocked(actor, true); err != nil {
		s.mu.Unlock()
		return err
	}
	user, exists := s.users[username]
	if !exists {
		s.mu.Unlock()
		return ErrNotFound
	}
	if err := s.saveLocked(username, nil); err != nil {
		s.mu.Unlock()
		return err
	}
	workspace := s.workspaces[user.ID]
	delete(s.workspaces, user.ID)
	s.mu.Unlock()
	if workspace != nil {
		workspace.Mu.Lock()
		workspace.Root.Close()
		workspace.Mu.Unlock()
	}
	return nil
}

func (s *Store) authorizeLocked(actor User, requireAdmin bool) error {
	current, exists := s.users[actor.Username]
	if !exists || current.Disabled || current.ID != actor.ID || current.Revision != actor.Revision {
		return ErrChanged
	}
	if requireAdmin && !current.Admin {
		return ErrForbidden
	}
	return nil
}

func hasAdmin(users map[string]User) bool {
	for _, user := range users {
		if user.Admin && !user.Disabled {
			return true
		}
	}
	return false
}

func (s *Store) saveLocked(username string, replacement *User) error {
	updated := maps.Clone(s.users)
	if replacement == nil {
		delete(updated, username)
	} else {
		updated[username] = *replacement
	}
	if !hasAdmin(updated) {
		return ValidationError("keep at least one enabled administrator")
	}
	if err := s.writeUsers(updated); err != nil {
		return err
	}
	s.users = updated
	return nil
}

func (s *Store) writeUsers(records map[string]User) error {
	users := slices.Collect(maps.Values(records))
	slices.SortFunc(users, func(a, b User) int { return cmp.Compare(a.Username, b.Username) })
	file, err := os.CreateTemp(s.directory, ".accounts-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(users); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), s.databasePath())
}

func (s *Store) Workspace(username, expectedID string) (*storage.Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, exists := s.users[username]
	if !exists || user.Disabled || (expectedID != "" && expectedID != user.ID) {
		return nil, ErrNotFound
	}
	workspace := s.workspaces[user.ID]
	if workspace != nil {
		return workspace, nil
	}
	var err error
	if s.remote != nil {
		workspace, err = s.remote.Open(user.ID, user.StorageFolder)
	} else {
		workspace, err = storage.OpenVault(s.vaults, user.ID)
	}
	if err != nil {
		return nil, err
	}
	workspace.SetUploadCatalog(s.uploadCatalog, user.ID)
	s.workspaces[user.ID] = workspace
	return workspace, nil
}

func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, workspace := range s.workspaces {
		workspace.Root.Close()
	}
	if s.vaults != nil {
		s.vaults.Close()
	}
	if s.uploadCatalog != nil {
		s.uploadCatalog.Close()
	}
}

func passwordHash(password string) ([]byte, error) {
	if utf8.RuneCountInString(password) < 12 || len(password) > 72 {
		return nil, ValidationError("use a password of at least 12 characters and at most 72 bytes")
	}
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}

func normalizeKeys(entries []string) ([]string, error) {
	if len(entries) > 16 {
		return nil, ValidationError("use up to 16 SSH public keys per user")
	}
	keys := make([]string, 0, len(entries))
	seen := make(map[string]bool)
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		key, comment, options, rest, err := ssh.ParseAuthorizedKey([]byte(entry))
		if err != nil || len(options) > 0 || len(rest) > 0 || len(entry) > 4096 || strings.ContainsAny(entry, "\r\n") {
			return nil, ValidationError("enter one OpenSSH public key per line, without key options")
		}
		if _, certificate := key.(*ssh.Certificate); certificate {
			return nil, ValidationError("enter SSH public keys without certificates")
		}
		canonical := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		if comment != "" {
			canonical += " " + comment
		}
		keys = append(keys, canonical)
	}
	return keys, nil
}
