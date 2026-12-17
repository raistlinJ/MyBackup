// Copyright © 2026 Jaime C. Acosta

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"mybackup/internal/accounts"
	"mybackup/internal/library"
	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

const (
	sessionCookie    = "mybackup_session"
	sessionLifetime  = 12 * time.Hour
	loginBurst       = 12
	loginRefill      = 10 * time.Second
	loginLimitExpiry = 5 * time.Minute
)

type sftpDetails struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Fingerprint string `json:"fingerprint"`
}

type browserSession struct {
	hostAdmin   bool
	hostBinding string
	username    string
	id          string
	revision    uint64
	expires     time.Time
}

type loginLimit struct {
	tokens float64
	at     time.Time
}

type webApp struct {
	runtime           *vaultRuntime
	external          *externalSFTP
	users             *accounts.Store
	shares            *shares.Store
	disconnect        func(string)
	secure            bool
	trustProxyHeaders bool
	sftp              sftpDetails

	sessionMu sync.Mutex
	sessions  map[string]browserSession

	loginMu     sync.Mutex
	loginSweep  time.Time
	loginLimits map[string]loginLimit

	chunkUploads       library.ChunkUploads
	shareDownloads     library.ShareDownloads
	shareVideoGrants   shareVideoGrants
	stopDuplicateMoves func()
}

type requestUser struct{}
type requestWorkspace struct{}

func (app *webApp) handler(webRoot fs.FS) http.Handler {
	api := http.NewServeMux()
	if app.runtime != nil {
		api.Handle("GET "+upstreamPath, requireAdmin(http.HandlerFunc(app.runtime.settings)))
	}
	api.HandleFunc("GET /api/session", app.session)
	api.HandleFunc("POST /api/logout", app.logout)
	api.HandleFunc("PATCH /api/account", app.updateAccount)
	api.Handle("GET /api/users", requireAdmin(http.HandlerFunc(app.listUsers)))
	api.Handle("POST /api/users", requireAdmin(http.HandlerFunc(app.createUser)))
	api.Handle("PATCH /api/users/{username}", requireAdmin(http.HandlerFunc(app.updateUser)))
	api.Handle("DELETE /api/users/{username}", requireAdmin(http.HandlerFunc(app.deleteUser)))
	api.Handle("PUT /api/file", app.vaultWrite(library.UploadFile))
	api.Handle("PATCH /api/file", app.vaultWrite(library.UploadFile))
	api.Handle("PUT /api/folder", app.vaultWrite(library.CreateFolder))
	api.Handle("PUT /api/media", app.vaultWrite(library.UploadMedia))
	api.Handle("PATCH /api/media", app.vaultWrite(library.UploadMedia))
	api.Handle("DELETE /api/chunk-uploads/{id}", app.vaultWrite(app.chunkUploads.Cancel))

	files := http.NewServeMux()
	var indexes library.BackgroundIndexes
	if app.users != nil {
		visitMembers := func(ctx context.Context, index func(*storage.Workspace)) {
			for _, user := range app.users.List() {
				if ctx.Err() != nil {
					return
				}
				if !user.Disabled {
					w, err := app.users.Workspace(user.Username, "")
					if err == nil {
						index(w)
					} else if !errors.Is(err, accounts.ErrNotFound) {
						log.Printf("open SFTP library for indexing: %v", err)
					}
				}
			}
		}
		if app.users.RemoteStorage() {
			indexes.VisitSFTP = visitMembers
		}
		if app.runtime != nil {
			indexes.DataDir = app.runtime.data
			indexes.VisitDescriptions = func(ctx context.Context, index func(*storage.Workspace)) {
				visitMembers(ctx, index)
				if app.external != nil {
					for _, binding := range app.external.Users {
						if ctx.Err() == nil && binding.vault != nil {
							index(binding.vault)
						}
					}
				}
			}
		}
	}
	stopLibrary := library.RegisterWithIndexes(files, func(r *http.Request) *storage.Workspace {
		workspace, _ := r.Context().Value(requestWorkspace{}).(*storage.Workspace)
		return workspace
	}, func(r *http.Request) func() bool {
		owner := currentUser(r)
		return func() bool {
			_, err := app.workspace(owner.Username, owner.ID)
			return err == nil
		}
	}, indexes)
	app.stopDuplicateMoves = func() {
		app.chunkUploads.Close()
		stopLibrary()
	}
	api.Handle("/api/", app.withWorkspace(files))

	root := http.NewServeMux()
	root.HandleFunc("POST /api/login", app.login)
	if app.external != nil {
		root.HandleFunc("POST /api/sftp/login", app.externalLogin)
		root.HandleFunc("GET /api/sftp/service", func(w http.ResponseWriter, r *http.Request) {
			response := map[string]any{"host": app.external.Host, "port": app.external.Port, "fingerprint": app.external.Fingerprint}
			if name := r.URL.Query().Get("username"); name != "" {
				binding := app.external.binding(name)
				if binding == nil {
					writeError(w, 404, "no vault is configured for this SFTP user")
					return
				}
				response["remoteWorkspace"] = binding.RemoteWorkspace
			}
			writeJSON(w, 200, response)
		})
	}
	root.Handle("/api/", app.requireSession(api))
	static := http.FileServerFS(webRoot)
	root.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
	app.registerShares(root, api, webRoot)

	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusForbidden, "cross-origin requests are blocked")
	}))
	protected := csrf.Handler(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		protected.ServeHTTP(w, r)
	})
}

func (app *webApp) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := app.signedInUser(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "sign in to continue")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestUser{}, user)))
	})
}

func (app *webApp) signedInUser(r *http.Request) (accounts.User, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return accounts.User{}, false
	}
	app.sessionMu.Lock()
	session, exists := app.sessions[cookie.Value]
	app.sessionMu.Unlock()
	if !exists || !time.Now().Before(session.expires) {
		return accounts.User{}, false
	}
	if strings.HasPrefix(session.id, "openssh:") {
		b := app.external.binding(session.username)
		if b == nil || b.user().ID != session.id {
			return accounts.User{}, false
		}
		return b.user(), true
	}
	user, exists := app.users.Lookup(session.username)
	if !exists || user.Disabled || user.ID != session.id || user.Revision != session.revision {
		return accounts.User{}, false
	}
	if session.hostBinding != "" {
		b := app.external.binding(session.hostBinding)
		if b == nil || b.delegateID != user.ID || !user.Admin {
			return accounts.User{}, false
		}
		user.Admin = session.hostAdmin
	} else if app.hostManaged() {
		user.Admin = false
	}
	return user, true
}

func (app *webApp) vaultWrite(write func(http.ResponseWriter, *http.Request, *storage.Workspace, func() bool)) http.Handler {
	return app.withWorkspace(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workspace := r.Context().Value(requestWorkspace{}).(*storage.Workspace)
		expected := currentUser(r)
		if r.Method == http.MethodPatch {
			r = r.WithContext(app.chunkUploads.Context(r.Context()))
		}
		write(w, r, workspace, func() bool {
			user, ok := app.signedInUser(r)
			return ok && user.ID == expected.ID
		})
	}))
}

func (app *webApp) withWorkspace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := currentUser(r)
		workspace, err := app.workspace(user.Username, user.ID)
		if err != nil {
			accountError(w, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestWorkspace{}, workspace)))
	})
}

func currentUser(r *http.Request) accounts.User {
	return r.Context().Value(requestUser{}).(accounts.User)
}

func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).Admin {
			writeError(w, http.StatusForbidden, "administrator access is required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (app *webApp) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !app.takeLoginAttempt(r) {
		w.Header().Set("Retry-After", "10")
		writeError(w, http.StatusTooManyRequests, "too many sign-in attempts, try again shortly")
		return
	}
	user, ok := app.users.Authenticate(strings.TrimSpace(input.Username), input.Password)
	if !ok {
		writeError(w, http.StatusUnauthorized, "incorrect username or password")
		return
	}
	app.newSession(w, r, user)
	app.writeSession(w, r, user)
}

func (app *webApp) session(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if session := app.requestSession(r); session.hostBinding != "" {
		app.writeExternalSession(w, app.external.binding(session.hostBinding), session.hostAdmin)
		return
	}
	app.writeSession(w, r, user)
}

// In OS-admin mode, ordinary vault passwords can only start member sessions.
func (app *webApp) hostManaged() bool {
	return app.external != nil && len(app.external.Users) == 1 && app.external.Users[0].delegateID != ""
}

func (app *webApp) requestSession(r *http.Request) browserSession {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return browserSession{}
	}
	app.sessionMu.Lock()
	defer app.sessionMu.Unlock()
	return app.sessions[cookie.Value]
}

func (app *webApp) writeSession(w http.ResponseWriter, r *http.Request, user accounts.User) {
	if app.hostManaged() {
		user.Admin = false
	}
	details := app.sftp
	if details.Host == "" {
		details.Host = r.Host
		if host, _, err := net.SplitHostPort(r.Host); err == nil {
			details.Host = host
		}
		details.Host = strings.Trim(details.Host, "[]")
	}
	type directEndpoint struct {
		sftpDetails
		clientLogin
	}
	var direct *directEndpoint
	if app.runtime != nil {
		cfg := app.runtime.saved
		if login, ok := cfg.Clients[user.ID]; ok {
			direct = &directEndpoint{sftpDetails{Host: cfg.Host, Port: cfg.Port, Fingerprint: cfg.Fingerprint}, login}
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Direct                *directEndpoint `json:"directSFTP,omitempty"`
		RemoteStorage         bool            `json:"remoteStorage,omitempty"`
		AccountID             string          `json:"accountId"`
		Username              string          `json:"username"`
		Admin                 bool            `json:"admin"`
		SSHKeys               []string        `json:"sshKeys"`
		SFTP                  sftpDetails     `json:"sftp"`
		ShareLinkOptions      bool            `json:"shareLinkOptions"`
		ShareSessionOptions   bool            `json:"shareSessionOptions"`
		ShareUploadOptions    bool            `json:"shareUploadOptions"`
		ShareTotalUploadLimit bool            `json:"shareTotalUploadLimit"`
	}{direct, app.users.RemoteStorage(), user.ID, user.Username, user.Admin, user.SSHKeys, details, true, true, true, true})
}

func (app *webApp) newSession(w http.ResponseWriter, r *http.Request, user accounts.User) {
	app.issueSession(w, r, user, false)
}
func (app *webApp) issueSession(w http.ResponseWriter, r *http.Request, user accounts.User, hostAdmin bool) {
	app.issueSessionAs(w, r, user, hostAdmin, "")
}
func (app *webApp) issueSessionAs(w http.ResponseWriter, r *http.Request, user accounts.User, hostAdmin bool, binding string) {
	var token [32]byte
	rand.Read(token[:])
	value := hex.EncodeToString(token[:])
	now := time.Now()
	app.sessionMu.Lock()
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		delete(app.sessions, cookie.Value)
	}
	for key, session := range app.sessions {
		if !now.Before(session.expires) {
			delete(app.sessions, key)
		}
	}
	app.sessions[value] = browserSession{username: user.Username, id: user.ID, revision: user.Revision, expires: now.Add(sessionLifetime), hostAdmin: hostAdmin, hostBinding: binding}
	app.sessionMu.Unlock()
	app.setCookie(w, value, int(sessionLifetime.Seconds()))
}

func (app *webApp) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		app.sessionMu.Lock()
		delete(app.sessions, cookie.Value)
		app.sessionMu.Unlock()
	}
	app.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: app.secure, SameSite: http.SameSiteStrictMode,
	})
}

func (app *webApp) loginClient(r *http.Request) string {
	if app.trustProxyHeaders {
		values := r.Header.Values("X-Real-IP")
		if len(values) == 1 {
			if ip, err := netip.ParseAddr(values[0]); err == nil && ip.Zone() == "" {
				return ip.Unmap().String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.WithZone("").Unmap().String()
	}
	return host
}

func (app *webApp) takeLoginAttempt(r *http.Request) bool {
	host := app.loginClient(r)
	now := time.Now()
	app.loginMu.Lock()
	defer app.loginMu.Unlock()
	if now.Sub(app.loginSweep) >= time.Minute {
		for key, limit := range app.loginLimits {
			if now.Sub(limit.at) >= loginLimitExpiry {
				delete(app.loginLimits, key)
			}
		}
		app.loginSweep = now
	}
	limit, exists := app.loginLimits[host]
	if !exists {
		if len(app.loginLimits) >= 4096 {
			return false
		}
		limit = loginLimit{loginBurst, now}
	}
	limit.tokens = min(loginBurst, limit.tokens+float64(now.Sub(limit.at))/float64(loginRefill))
	if limit.tokens < 1 {
		return false
	}
	app.loginLimits[host] = loginLimit{limit.tokens - 1, now}
	return true
}

func (app *webApp) updateAccount(w http.ResponseWriter, r *http.Request) {
	if app.requestSession(r).hostBinding != "" || strings.HasPrefix(currentUser(r).ID, "openssh:") {
		writeError(w, 403, "this account is managed by the OpenSSH host")
		return
	}
	var input struct {
		CurrentPassword string    `json:"currentPassword"`
		Password        *string   `json:"password"`
		SSHKeys         *[]string `json:"sshKeys"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	user := currentUser(r)
	if input.Password == nil && input.SSHKeys == nil {
		writeError(w, http.StatusBadRequest, "choose what to change")
		return
	}
	if !app.takeLoginAttempt(r) {
		w.Header().Set("Retry-After", "10")
		writeError(w, http.StatusTooManyRequests, "too many password checks, try again shortly")
		return
	}
	verified, ok := app.users.Authenticate(user.Username, input.CurrentPassword)
	if !ok || verified.ID != user.ID || verified.Revision != user.Revision {
		writeError(w, http.StatusForbidden, "incorrect current password")
		return
	}
	updated, err := app.users.Update(user, user.Username, accounts.Change{Password: input.Password, SSHKeys: input.SSHKeys}, false)
	if err != nil {
		accountError(w, err)
		return
	}
	app.disconnect(user.Username)
	if input.Password != nil {
		app.newSession(w, r, updated)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) listUsers(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Users []accounts.Profile `json:"users"`
	}{app.users.List()})
}

func (app *webApp) createUser(w http.ResponseWriter, r *http.Request) {
	var input struct {
		StorageFolder string   `json:"storageFolder"`
		Username      string   `json:"username"`
		Password      string   `json:"password"`
		Admin         bool     `json:"admin"`
		SSHKeys       []string `json:"sshKeys"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if app.hostManaged() && input.Admin {
		writeError(w, 400, "administrator access uses the configured OpenSSH account")
		return
	}
	user, err := app.users.CreateWithFolder(currentUser(r), strings.TrimSpace(input.Username), input.Password, input.Admin, input.SSHKeys, input.StorageFolder)
	if err != nil {
		accountError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, user.Profile)
}

func (app *webApp) updateUser(w http.ResponseWriter, r *http.Request) {
	var change accounts.Change
	if !readJSON(w, r, &change) {
		return
	}
	username := r.PathValue("username")
	actor := currentUser(r)
	if app.hostManaged() && username == app.external.Users[0].delegateName && change.Disabled != nil && *change.Disabled {
		writeError(w, 400, "change the configured vaultAdmin before disabling this account")
		return
	}
	if app.hostManaged() && change.Admin != nil {
		target, ok := app.users.Lookup(username)
		if ok && target.Admin != *change.Admin {
			writeError(w, 400, "administrator access uses the configured OpenSSH account")
			return
		}
	}
	updated, err := app.users.Update(actor, username, change, true)
	if err != nil {
		accountError(w, err)
		return
	}
	if change.Password != nil || change.Disabled != nil || change.SSHKeys != nil {
		app.disconnect(username)
	}
	if change.Password != nil && updated.ID == actor.ID && !updated.Disabled {
		app.newSession(w, r, updated)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (app *webApp) deleteUser(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	if app.hostManaged() && username == app.external.Users[0].delegateName {
		writeError(w, 400, "change the configured vaultAdmin before removing this account")
		return
	}
	if err := app.users.Delete(currentUser(r), username); err != nil {
		accountError(w, err)
		return
	}
	app.disconnect(username)
	w.WriteHeader(http.StatusNoContent)
}

func readJSON(w http.ResponseWriter, r *http.Request, output any) bool {
	return readJSONLimit(w, r, output, 64<<10)
}

func readJSONLimit(w http.ResponseWriter, r *http.Request, output any, byteLimit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, byteLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

func accountError(w http.ResponseWriter, err error) {
	var invalid accounts.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, accounts.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, accounts.ErrForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, accounts.ErrConflict), errors.Is(err, accounts.ErrChanged):
		writeError(w, http.StatusConflict, err.Error())
	default:
		log.Printf("Account operation failed: %v", err)
		writeError(w, http.StatusInternalServerError, "account operation failed")
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
