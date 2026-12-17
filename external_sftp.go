// Copyright © 2026 Jaime C. Acosta
package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"
	"mybackup/internal/accounts"
	"mybackup/internal/storage"
)

// The operator maps each OpenSSH identity to its own filesystem view. Web guests
// only see workspace/files. Login proofs are in a private sibling directory.
type sftpBinding struct {
	Username                            string `json:"username"`
	ID                                  string `json:"id"`
	Workspace                           string `json:"workspace"`
	RemoteWorkspace                     string `json:"remoteWorkspace"`
	AllowAdmin                          bool   `json:"allowAdmin"`
	vault                               *storage.Workspace
	proofs                              *storage.Root
	openProofs                          func() (*storage.Root, error)
	delegateName, delegateID, filesRoot string
	mu                                  sync.Mutex
}
type externalSFTP struct {
	Host        string         `json:"host"`
	Port        int            `json:"port"`
	Fingerprint string         `json:"fingerprint"`
	AccountsURL string         `json:"accountsURL"`
	Users       []*sftpBinding `json:"users"`
}

func openExternalSFTP(filename string) (*externalSFTP, error) {
	if filename == "" {
		return nil, nil
	}
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var cfg externalSFTP
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err = d.Decode(&cfg); err != nil {
		return nil, err
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("unexpected data after SFTP configuration")
	}
	pin, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(cfg.Fingerprint, "SHA256:"))
	if cfg.Host == "" || cfg.Port < 1 || cfg.Port > 65535 || !strings.HasPrefix(cfg.Fingerprint, "SHA256:") || err != nil || len(pin) != 32 || len(cfg.Users) == 0 {
		return nil, errors.New("invalid SFTP host, port, fingerprint or empty user list")
	}
	if cfg.AccountsURL != "" {
		u, err := url.Parse(cfg.AccountsURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return nil, errors.New("accountsURL must be an HTTPS URL")
		}
	}
	success := false
	defer func() {
		if !success {
			cfg.close()
		}
	}()
	names, ids := map[string]bool{}, map[string]bool{}
	var paths []string
	for _, b := range cfg.Users {
		if b == nil || b.Username == "" || names[b.Username] || b.ID == "" || ids[b.ID] || !filepath.IsAbs(b.Workspace) || !path.IsAbs(b.RemoteWorkspace) || b.RemoteWorkspace != path.Clean(b.RemoteWorkspace) || (b.AllowAdmin && cfg.AccountsURL == "") {
			return nil, errors.New("invalid or duplicate SFTP mapping")
		}
		names[b.Username], ids[b.ID] = true, true
		real, err := filepath.EvalSymlinks(b.Workspace)
		if err != nil {
			return nil, err
		}
		for _, other := range paths {
			if real == other || strings.HasPrefix(real, other+"/") || strings.HasPrefix(other, real+"/") {
				return nil, errors.New("SFTP account workspaces overlap")
			}
		}
		paths = append(paths, real)
		parent, err := os.OpenRoot(filepath.Dir(real))
		if err != nil {
			return nil, err
		}
		b.vault, err = storage.OpenVault(parent, filepath.Base(real))
		parent.Close()
		if err != nil {
			return nil, fmt.Errorf("open workspace for %s: %w", b.Username, err)
		}
		info, err := b.vault.Root.Lstat(".mybackup-login")
		if err != nil || !info.IsDir() || info.Mode().Perm()&0002 != 0 {
			return nil, fmt.Errorf("missing or insecure .mybackup-login directory for %s", b.Username)
		}
		b.proofs, err = b.vault.Root.OpenRoot(".mybackup-login")
		if err != nil {
			return nil, err
		}
	}
	success = true
	return &cfg, nil
}
func directAdminGateway(remote *storage.RemoteStore, users *accounts.Store) (*externalSFTP, error) {
	return upstreamAdminBinding(remote, users, false)
}
func upstreamAdminBinding(remote *storage.RemoteStore, users *accounts.Store, resume bool) (*externalSFTP, error) {
	auth := remote.AdminLogin()
	if auth.VaultAdmin == "" {
		return nil, nil
	}
	user, ok := users.Lookup(auth.VaultAdmin)
	if !ok || user.Disabled || !user.Admin {
		return nil, errors.New("vaultAdmin must name an enabled MyBackup administrator")
	}
	state, files := remote.AdminPaths(user.ID, user.StorageFolder)
	b := &sftpBinding{Username: auth.Username, ID: user.ID, RemoteWorkspace: state, AllowAdmin: true, filesRoot: files, delegateName: user.Username, delegateID: user.ID}
	b.openProofs = func() (*storage.Root, error) {
		vault, err := users.Workspace(user.Username, user.ID)
		if err != nil {
			return nil, err
		}
		proofs, _, _, err := vault.Root.LoginDirectory()
		return proofs, err
	}
	if !resume {
		var err error
		if b.proofs, err = b.openProofs(); err != nil {
			return nil, err
		}
	}
	return &externalSFTP{Host: auth.Host, Port: auth.Port, Fingerprint: auth.Fingerprint, AccountsURL: auth.AccountsURL, Users: []*sftpBinding{b}}, nil
}

func (cfg *externalSFTP) close() {
	if cfg != nil {
		for _, b := range cfg.Users {
			if b != nil {
				if b.proofs != nil {
					b.proofs.Close()
				}
				if b.vault != nil {
					b.vault.Root.Close()
				}
			}
		}
	}
}
func (cfg *externalSFTP) binding(username string) *sftpBinding {
	if cfg != nil {
		for _, b := range cfg.Users {
			if b.Username == username {
				return b
			}
		}
	}
	return nil
}
func (b *sftpBinding) user() accounts.User {
	return accounts.User{ID: "openssh:" + b.ID, Profile: accounts.Profile{Username: b.Username}}
}
func (app *webApp) workspace(username, id string) (*storage.Workspace, error) {
	if strings.HasPrefix(id, "openssh:") {
		if b := app.external.binding(username); b != nil && b.user().ID == id {
			return b.vault, nil
		}
		return nil, accounts.ErrNotFound
	}
	return app.users.Workspace(username, id)
}

func (b *sftpBinding) consumeProof(id, secret string) bool {
	if len(id) != 32 || len(secret) != 64 {
		return false
	}
	if _, err := hex.DecodeString(id); err != nil {
		return false
	}
	if _, err := hex.DecodeString(secret); err != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.proofs == nil {
		var err error
		b.proofs, err = b.openProofs()
		if err != nil {
			return false
		}
	}
	f, err := b.proofs.OpenFile(id, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != 64 || time.Since(info.ModTime()) > 2*time.Minute || time.Until(info.ModTime()) > 2*time.Minute {
		return false
	}
	content, err := io.ReadAll(io.LimitReader(f, 65))
	sum := sha256.Sum256([]byte(secret))
	return err == nil && subtle.ConstantTimeCompare(content, []byte(hex.EncodeToString(sum[:]))) == 1 && b.proofs.Remove(id) == nil
}

// Browser credentials go only to the upstream explicitly pinned by the operator.
func (cfg *externalSFTP) authenticate(ctx context.Context, user, password string) bool {
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var dialer net.Dialer
	c, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	c.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	conn, ch, req, err := ssh.NewClientConn(c, addr, &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.Password(password)}, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if ssh.FingerprintSHA256(k) != cfg.Fingerprint {
			return errors.New("unexpected host key")
		}
		return nil
	}})
	if err != nil {
		return false
	}
	client := ssh.NewClient(conn, ch, req)
	defer client.Close()
	fs, err := sftp.NewClient(client)
	if err != nil {
		return false
	}
	fs.Close()
	return true
}
func (app *webApp) externalLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username, Password, ProofID, Secret string
		Admin                               bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !app.takeLoginAttempt(r) {
		w.Header().Set("Retry-After", "10")
		writeError(w, http.StatusTooManyRequests, "too many sign-in attempts")
		return
	}
	b := app.external.binding(in.Username)
	authenticated := false
	if b != nil {
		switch {
		case in.Password != "" && in.Secret == "" && in.ProofID == "":
			authenticated = app.external.authenticate(r.Context(), in.Username, in.Password)
		case in.Password == "":
			authenticated = b.consumeProof(in.ProofID, in.Secret)
		}
	}
	if !authenticated {
		writeError(w, 401, "SFTP sign-in failed")
		return
	}
	if in.Admin && !b.AllowAdmin {
		writeError(w, 403, "admin mode is not enabled for this OpenSSH account")
		return
	}
	u := b.user()
	if b.delegateID != "" {
		var ok bool
		u, ok = app.users.Lookup(b.delegateName)
		if !ok || u.Disabled || !u.Admin || u.ID != b.delegateID {
			writeError(w, 403, "administrative binding is unavailable")
			return
		}
	}
	app.issueSessionAs(w, r, u, in.Admin, b.Username)
	app.writeExternalSession(w, b, in.Admin)
}
func (app *webApp) writeExternalSession(w http.ResponseWriter, b *sftpBinding, admin bool) {
	data := map[string]any{"accountId": b.user().ID, "username": b.Username, "admin": false, "provider": "openssh", "sftp": sftpDetails{Host: app.external.Host, Port: app.external.Port, Fingerprint: app.external.Fingerprint}, "filesRoot": path.Join(b.RemoteWorkspace, "files")}
	data["shareLinkOptions"] = true
	data["shareSessionOptions"] = true
	if app.runtime != nil {
		data["standaloneSFTP"] = true
		data["transferUser"] = b.Username
	}
	if b.delegateID != "" {
		data["admin"] = admin
		data["accountId"] = b.delegateID
		data["remoteStorage"] = true
		data["hostManagedAdmin"] = true
		data["filesRoot"] = b.filesRoot
	}
	if admin && b.AllowAdmin && app.external.AccountsURL != "" {
		data["systemAccountsURL"] = app.external.AccountsURL
	}
	writeJSON(w, 200, data)
}
