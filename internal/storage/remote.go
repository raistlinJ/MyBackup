// Copyright © 2026 Jaime C. Acosta
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type RemoteConfig struct {
	VaultAdmin  string            `json:"vaultAdmin"`
	AccountsURL string            `json:"accountsURL"`
	Host        string            `json:"host"`
	Port        int               `json:"port"`
	Username    string            `json:"username"`
	Fingerprint string            `json:"fingerprint"`
	MembersRoot string            `json:"membersRoot"`
	StateRoot   string            `json:"stateRoot"`
	Libraries   map[string]string `json:"libraries"`
}

type RemoteStore struct {
	// Guard checked path operations against concurrent gateway directory moves.
	namespaceMu sync.RWMutex
	catalog     *Catalog
	roots       []string
	config      RemoteConfig
	signer      ssh.Signer
	mu          sync.Mutex
	active      *sftp.Client
	transport   *ssh.Client
	closed      bool
}

func validAbsolute(p string) bool {
	return path.IsAbs(p) && p == path.Clean(p) && !strings.ContainsAny(p, "\x00\\")
}
func within(root, p string) bool {
	return p == root || strings.HasPrefix(p, strings.TrimSuffix(root, "/")+"/")
}
func canonicalPath(s string) string     { return norm.NFC.String(cases.Fold().String(s)) }
func SameMemberFolder(a, b string) bool { return canonicalPath(a) == canonicalPath(b) }
func overlap(a, b string) bool {
	a, b = canonicalPath(a), canonicalPath(b)
	return within(a, b) || within(b, a)
}

func OpenRemoteStore(filename, cacheDir string) (*RemoteStore, error) {
	if filename == "" {
		return nil, nil
	}
	cfg, key, err := ReadRemoteConfig(filename)
	if err != nil {
		return nil, err
	}
	return ConnectRemote(cfg, key, cacheDir)
}

// ReadRemoteConfig imports an operator-supplied configuration from disk.
// The HTTP settings API accepts the key contents, never a server-side path.
func ReadRemoteConfig(filename string) (RemoteConfig, []byte, error) {
	var cfg struct {
		RemoteConfig
		PrivateKeyFile string `json:"privateKeyFile"`
	}
	f, err := os.Open(filename)
	if err != nil {
		return RemoteConfig{}, nil, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err = d.Decode(&cfg); err != nil {
		return RemoteConfig{}, nil, err
	}
	if d.Decode(new(any)) != io.EOF {
		return RemoteConfig{}, nil, errors.New("unexpected data after storage configuration")
	}
	key, err := os.ReadFile(cfg.PrivateKeyFile)
	return cfg.RemoteConfig, key, err
}

func ConnectRemote(cfg RemoteConfig, key []byte, cacheDir string) (*RemoteStore, error) {
	store, err := ResumeRemote(cfg, key, cacheDir)
	if err == nil {
		if _, err = store.client(); err != nil {
			store.Close()
			return nil, err
		}
	}
	return store, err
}

// ResumeRemote opens the local catalog for a previously verified configuration.
// The next operation reconnects and verifies the pinned host and storage roots.
func ResumeRemote(cfg RemoteConfig, key []byte, cacheDir string) (*RemoteStore, error) {
	if cfg.Port == 0 {
		cfg.Port = 22
	}
	pin, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(cfg.Fingerprint, "SHA256:"))
	if cfg.Host == "" || cfg.Username == "" || cfg.Port < 1 || cfg.Port > 65535 || !strings.HasPrefix(cfg.Fingerprint, "SHA256:") || err != nil || len(pin) != 32 {
		return nil, errors.New("invalid SFTP storage endpoint or host key")
	}
	if !validAbsolute(cfg.StateRoot) || !validAbsolute(cfg.MembersRoot) || overlap(cfg.StateRoot, cfg.MembersRoot) {
		return nil, errors.New("specify separate absolute stateRoot and membersRoot directories")
	}
	if cfg.AccountsURL != "" {
		u, err := url.Parse(cfg.AccountsURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return nil, errors.New("accountsURL must be HTTPS")
		}
	}
	roots := []string{cfg.StateRoot, cfg.MembersRoot}
	for id, dir := range cfg.Libraries {
		if !validAbsolute(dir) || !fs.ValidPath(id) || id == "." || strings.Contains(id, "/") {
			return nil, errors.New("invalid library mapping")
		}
		for i, other := range roots {
			if i == 1 && path.Dir(dir) == cfg.MembersRoot && (ValidMemberFolder(path.Base(dir)) || path.Base(dir) == id) {
				continue
			}
			if overlap(dir, other) {
				return nil, fmt.Errorf("library %q overlaps another storage root", id)
			}
		}
		roots = append(roots, dir)
	}
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("read storage private key: %w", err)
	}
	store := &RemoteStore{config: cfg, signer: signer, roots: roots}
	store.catalog, err = openCatalog(cacheDir)
	if err != nil {
		store.Close()
		return nil, err
	}
	return store, nil
}

type deadlineConn struct{ net.Conn }

func (c deadlineConn) Read(buf []byte) (int, error) {
	c.SetReadDeadline(time.Now().Add(2 * time.Minute))
	return c.Conn.Read(buf)
}
func (c deadlineConn) Write(buf []byte) (int, error) {
	c.SetWriteDeadline(time.Now().Add(2 * time.Minute))
	return c.Conn.Write(buf)
}
func (s *RemoteStore) client() (*sftp.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, fs.ErrClosed
	}
	if s.active != nil {
		return s.active, nil
	}
	addr := net.JoinHostPort(s.config.Host, strconv.Itoa(s.config.Port))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var dial net.Dialer
	raw, err := dial.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	sshConn, ch, requests, err := ssh.NewClientConn(deadlineConn{raw}, addr, &ssh.ClientConfig{User: s.config.Username, Auth: []ssh.AuthMethod{ssh.PublicKeys(s.signer)}, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if ssh.FingerprintSHA256(k) != s.config.Fingerprint {
			return errors.New("SFTP storage host key mismatch")
		}
		return nil
	}})
	if err != nil {
		raw.Close()
		return nil, err
	}
	transport := ssh.NewClient(sshConn, ch, requests)
	c, err := sftp.NewClient(transport)
	if err != nil {
		transport.Close()
		return nil, err
	}
	for _, p := range s.roots {
		info, err := safePath(c, p, false)
		if err != nil || !info.IsDir() {
			transport.Close()
			return nil, fmt.Errorf("SFTP directory %s is unavailable", p)
		}
		if (p == s.config.StateRoot && info.Mode().Perm()&0077 != 0) || (p == s.config.MembersRoot && info.Mode().Perm()&0002 != 0) {
			transport.Close()
			return nil, fmt.Errorf("SFTP stateRoot must be private and membersRoot must not be world-writable: %s", p)
		}
	}
	s.active, s.transport = c, transport
	go func() {
		c.Wait()
		transport.Close()
		s.mu.Lock()
		if s.active == c {
			s.active, s.transport = nil, nil
		}
		s.mu.Unlock()
	}()
	return c, nil
}
func (s *RemoteStore) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.catalog != nil {
		s.catalog.db.Close()
	}
	if s.transport != nil {
		s.transport.Close()
	}
}
func (s *RemoteStore) library(id string) string {
	if p := s.config.Libraries[id]; p != "" {
		return p
	}
	return path.Join(s.config.MembersRoot, id)
}

func (s *RemoteStore) AdminPaths(id, folder string) (string, string) {
	library := s.library(id)
	if folder != "" {
		library = path.Join(s.config.MembersRoot, folder)
	}
	return path.Join(s.config.StateRoot, id), library
}

var reservedMember = regexp.MustCompile(`--[a-f0-9]{24}$`)

func ValidMemberFolder(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "/\\\x00") && !reservedMember.MatchString(strings.ToLower(name))
}
func (s *RemoteStore) mappedWorkspace(id, folder string, create bool) (*Workspace, error) {
	if !fs.ValidPath(id) || id == "." || strings.ContainsAny(id, "/\x00") {
		return nil, fs.ErrInvalid
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	library := s.library(id)
	if folder != "" {
		if !ValidMemberFolder(folder) || s.config.Libraries[id] != "" {
			return nil, fs.ErrInvalid
		}
		library = path.Join(s.config.MembersRoot, folder)
	}
	for owner, p := range s.config.Libraries {
		if owner != id && overlap(p, library) {
			return nil, errors.New("library is assigned to another account")
		}
	}
	state := path.Join(s.config.StateRoot, id)
	var created []string
	ready := false
	defer func() {
		if !ready {
			for i := len(created) - 1; i >= 0; i-- {
				_ = c.RemoveDirectory(created[i])
			}
		}
	}()
	info, err := safePath(c, library, create)
	if err != nil {
		return nil, err
	}
	if info == nil {
		if err = mkdirPrivate(c, library); err != nil {
			return nil, err
		}
		created = append(created, library)
	} else if !info.IsDir() {
		return nil, fs.ErrInvalid
	} else if create && folder == "" && s.config.Libraries[id] == "" {
		return nil, fs.ErrExist
	}
	for _, dir := range []string{state, path.Join(state, "trash")} {
		stat, err := safePath(c, dir, true)
		if err != nil {
			return nil, err
		}
		if stat == nil {
			if err = mkdirPrivate(c, dir); err != nil {
				return nil, err
			}
			created = append(created, dir)
		} else if !stat.IsDir() {
			return nil, fs.ErrInvalid
		}
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{s.config.Host, strconv.Itoa(s.config.Port), s.config.Fingerprint, s.config.Username, id, library}, "\x00")))
	mapping := &remoteWorkspace{store: s, library: library, state: state, identity: hex.EncodeToString(sum[:])}
	ready = true
	return &Workspace{Root: &Root{remote: mapping, prefix: "."}}, nil
}
func (s *RemoteStore) Open(id, folder string) (*Workspace, error) {
	return s.mappedWorkspace(id, folder, false)
}
func (s *RemoteStore) Create(id, folder string) (*Workspace, error) {
	return s.mappedWorkspace(id, folder, true)
}

// Roll back only empty directories for a newly allocated account ID.
func (s *RemoteStore) RemoveEmpty(id, folder string) error {
	c, err := s.client()
	if err != nil {
		return err
	}
	state := path.Join(s.config.StateRoot, id)
	var result error
	dirs := []string{path.Join(state, "trash"), state}
	if folder == "" && s.config.Libraries[id] == "" {
		dirs = append(dirs, s.library(id))
	}
	for _, p := range dirs {
		if err = c.RemoveDirectory(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			result = errors.Join(result, err)
		}
	}
	return result
}

// AdminLogin describes the upstream login that an operator explicitly binds
// to a MyBackup administrator. The private key is never exposed to callers.
type AdminLogin struct {
	Host, Username, Fingerprint, VaultAdmin, AccountsURL string
	Port                                                 int
}

func (s *RemoteStore) AdminLogin() AdminLogin {
	if s == nil {
		return AdminLogin{}
	}
	return AdminLogin{s.config.Host, s.config.Username, s.config.Fingerprint, s.config.VaultAdmin, s.config.AccountsURL, s.config.Port}
}
func (r *Root) LoginDirectory() (*Root, string, string, error) {
	state := r.remote.state
	dir := path.Join(state, ".mybackup-login")
	c, err := r.remote.store.client()
	if err != nil {
		return nil, "", "", err
	}
	info, err := safePath(c, dir, true)
	if err != nil {
		return nil, "", "", err
	}
	if info == nil {
		if err = mkdirPrivate(c, dir); err != nil {
			return nil, "", "", err
		}
	} else if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, "", "", errors.New("storage login directory must be private")
	}
	proof := &remoteWorkspace{store: r.remote.store, library: dir, state: state, identity: r.remote.identity + "-login"}
	return &Root{remote: proof, prefix: "files"}, state, r.remote.library, nil
}
