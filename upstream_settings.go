// Copyright © 2026 Jaime C. Acosta
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"mybackup/internal/accounts"
	"mybackup/internal/shares"
	"mybackup/internal/storage"
	"mybackup/internal/transfer"
)

type clientLogin struct {
	Username string `json:"username"`
	Folder   string `json:"folder"` // The library root as seen by this SSH account inside its chroot.
}
type upstreamFields struct {
	storage.RemoteConfig
	Clients map[string]clientLogin `json:"clients,omitempty"`
}
type upstreamInput struct {
	upstreamFields
	PrivateKey string `json:"privateKey,omitempty"`
}
type savedUpstream struct {
	upstreamInput
	ShareScope string `json:"shareScope,omitempty"`
}

type vaultRuntime struct {
	mu                            sync.RWMutex
	data, vaultDir, mountedConfig string
	assets                        fs.FS
	secure, proxy                 bool
	app                           *webApp
	handler                       http.Handler
	remote                        *storage.RemoteStore
	saved                         savedUpstream
	memberEndpoint                sftpDetails
	transfers                     *transfer.Server
}

func (v *vaultRuntime) configFile() string { return filepath.Join(v.data, "upstream-sftp.json") }

func (v *vaultRuntime) start(legacy, admin, password string) error {
	data, err := os.ReadFile(v.configFile())
	var saved savedUpstream
	switch {
	case err == nil:
		if err = json.Unmarshal(data, &saved); err != nil {
			return err
		}
		if saved.Host == "" {
			return errors.New("invalid saved upstream configuration")
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	case legacy != "":
		cfg, key, err := storage.ReadRemoteConfig(legacy)
		if err != nil {
			return err
		}
		saved.RemoteConfig, saved.PrivateKey = cfg, string(key)
	}
	return v.activate(saved, admin, password, false, data != nil)
}

// All requests from the previous generation have completed before activation.
// Workers and sessions belong to their generation, including guest downloads.
func (v *vaultRuntime) activate(saved savedUpstream, admin, password string, persist, resume bool) error {
	var remote *storage.RemoteStore
	var err error
	if saved.Host != "" {
		if saved.Port == 0 {
			saved.Port = 22
		}
		open := storage.ConnectRemote
		if resume {
			open = storage.ResumeRemote
		}
		remote, err = open(saved.RemoteConfig, []byte(saved.PrivateKey), filepath.Join(v.data, "sftp-cache"))
		if err != nil {
			return err
		}
	}
	ready := false
	defer func() {
		if !ready {
			remote.Close()
		}
	}()
	if persist {
		// Assignments are keyed by account identity so a recycled username cannot inherit them.
		known := map[string]accounts.User{}
		for _, p := range v.app.users.List() {
			u, _ := v.app.users.Lookup(p.Username)
			known[u.ID] = u
		}
		for id, client := range saved.Clients {
			if _, ok := known[id]; !ok || strings.TrimSpace(client.Username) == "" || client.Username == saved.Username || !path.IsAbs(client.Folder) || path.Clean(client.Folder) != client.Folder || strings.ContainsAny(client.Folder, "\x00\\") {
				return errors.New("each direct transfer login needs a member account, its own SSH username, and an absolute folder")
			}
		}
		for id := range saved.Libraries {
			if _, ok := known[id]; !ok {
				return errors.New("unknown library account")
			}
		}
		for id, u := range known {
			_, err := remote.Open(id, u.StorageFolder)
			if errors.Is(err, fs.ErrNotExist) && saved.Libraries[id] == "" && u.StorageFolder == "" {
				_, err = remote.Create(id, "")
			}
			if err != nil {
				return fmt.Errorf("library for %s: %w", u.Username, err)
			}
		}
	}
	var users *accounts.Store
	if resume {
		users, err = accounts.ResumeRemote(v.data, remote)
	} else {
		users, err = accounts.OpenWithRemote(v.data, v.vaultDir, admin, password, remote)
	}
	if err != nil {
		return err
	}
	defer func() {
		if !ready {
			users.Close()
		}
	}()
	var external *externalSFTP
	if saved.VaultAdmin != "" {
		if v.mountedConfig != "" {
			return errors.New("a mounted OpenSSH sign-in configuration is already configured")
		}
		external, err = upstreamAdminBinding(remote, users, resume)
	} else {
		external, err = openExternalSFTP(v.mountedConfig)
	}
	if err != nil {
		return err
	}
	defer func() {
		if !ready {
			external.close()
		}
	}()
	shareDir := v.data
	if saved.ShareScope != "" {
		if len(saved.ShareScope) != 64 || strings.Trim(saved.ShareScope, "0123456789abcdef") != "" {
			return errors.New("invalid share directory")
		}
		shareDir = filepath.Join(v.data, "sftp-shares", saved.ShareScope)
		if err = os.MkdirAll(shareDir, 0700); err != nil {
			return err
		}
	}
	shareStore, err := shares.Open(shareDir)
	if err != nil {
		return err
	}
	transfers, err := transfer.New(v.data, func(username, password string) bool {
		_, ok := users.Authenticate(username, password)
		return ok
	}, users.AllowsKey, func(username string) (*storage.Workspace, error) { return users.Workspace(username, "") })
	if err != nil {
		return err
	}
	defer func() {
		if !ready {
			transfers.Close()
		}
	}()
	if persist {
		if err = saveUpstream(v.configFile(), saved); err != nil {
			return err
		}
	}
	v.close()
	v.saved, v.remote, v.transfers = saved, remote, transfers
	endpoint := v.memberEndpoint
	endpoint.Fingerprint = transfers.Fingerprint()
	v.app = &webApp{users: users, shares: shareStore, external: external, secure: v.secure, trustProxyHeaders: v.proxy,
		runtime: v, disconnect: transfers.Disconnect, sessions: map[string]browserSession{}, loginLimits: map[string]loginLimit{},
		sftp: endpoint}
	v.handler = v.app.handler(v.assets)
	ready = true
	return nil
}
func (v *vaultRuntime) close() {
	if v.app != nil {
		v.transfers.Close()
		v.app.stopDuplicateMoves()
		v.app.external.close()
		v.app.users.Close()
		v.remote.Close()
		v.app = nil
	}
}

// Keep the listener and its advertised port across live storage changes. Each
// accepted connection belongs to one generation and closes before its roots do.
func (v *vaultRuntime) serveMembers(listener net.Listener) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		v.mu.RLock()
		if v.app != nil {
			v.transfers.Accept(conn)
		} else {
			conn.Close()
		}
		v.mu.RUnlock()
	}
}

func saveUpstream(filename string, saved savedUpstream) error {
	f, err := os.CreateTemp(filepath.Dir(filename), ".upstream-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(saved)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filename)
}

const upstreamPath = "/api/admin/upstream"

func (v *vaultRuntime) settings(w http.ResponseWriter, r *http.Request) {
	type member struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Folder   string `json:"folder"`
	}
	members := []member{}
	for _, p := range v.app.users.List() {
		u, _ := v.app.users.Lookup(p.Username)
		members = append(members, member{u.ID, u.Username, u.StorageFolder})
	}
	writeJSON(w, 200, map[string]any{"settings": v.saved.upstreamFields, "hasKey": v.saved.PrivateKey != "", "members": members})
}
func (v *vaultRuntime) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "PUT" && r.URL.Path == upstreamPath {
		http.NewCrossOriginProtection().Handler(http.HandlerFunc(v.apply)).ServeHTTP(w, r)
		return
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	v.handler.ServeHTTP(w, r)
}
func (v *vaultRuntime) authorized(w http.ResponseWriter, r *http.Request) bool {
	u, ok := v.app.signedInUser(r)
	if !ok {
		writeError(w, 401, "sign in to continue")
		return false
	}
	if !u.Admin {
		writeError(w, 403, "administrator access is required")
		return false
	}
	return true
}
func (v *vaultRuntime) apply(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	v.mu.RLock()
	ok := v.authorized(w, r)
	v.mu.RUnlock()
	if !ok {
		return
	}
	var in upstreamInput
	if !readJSONLimit(w, r, &in, 512<<10) {
		return
	}
	if strings.TrimSpace(in.Host) == "" {
		writeError(w, 400, "enter the SFTP hostname")
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.authorized(w, r) {
		return
	}
	if in.PrivateKey == "" {
		in.PrivateKey = v.saved.PrivateKey
	}
	if in.Port == 0 {
		in.Port = 22
	}
	// A pathname-based share must never resolve into a different backend's originals.
	cfg := in.RemoteConfig
	cfg.VaultAdmin, cfg.AccountsURL = "", ""
	old := v.saved.RemoteConfig
	old.VaultAdmin, old.AccountsURL = "", ""
	if len(cfg.Libraries) == 0 {
		cfg.Libraries = nil
	}
	if len(old.Libraries) == 0 {
		old.Libraries = nil
	}
	scope := v.saved.ShareScope
	if !reflect.DeepEqual(old, cfg) {
		data, _ := json.Marshal(cfg)
		scope = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	if err := v.activate(savedUpstream{in, scope}, "", "", true, false); err != nil {
		writeError(w, 400, fmt.Sprintf("Could not apply upstream storage: %v", err))
		return
	}
	writeJSON(w, 200, map[string]bool{"applied": true})
}
