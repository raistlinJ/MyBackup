// Copyright © 2026 Jaime C. Acosta

package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"mybackup/internal/library"
	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

const shareVideoGrantLifetime = 5 * time.Minute
const videoResumeHeader = "X-MyBackup-Video-Resume"

type shareVideoGrant struct {
	id, path, session string
	expires           time.Time
}

// A handoff grants only an original video download. It does not claim the
// share again or give the receiving app the browser's guest session.
type shareVideoGrants struct {
	mu     sync.Mutex
	grants map[string]shareVideoGrant
	sweep  time.Time
}

func (g *shareVideoGrants) issue(grant shareVideoGrant, now time.Time) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !now.Before(g.sweep) || len(g.grants) >= 4096 {
		for token, prior := range g.grants {
			if !now.Before(prior.expires) {
				delete(g.grants, token)
			}
		}
		g.sweep = now.Add(time.Minute)
	}
	if len(g.grants) >= 4096 || !now.Before(grant.expires) {
		return ""
	}
	if g.grants == nil {
		g.grants = make(map[string]shareVideoGrant)
	}
	var random [32]byte
	rand.Read(random[:])
	token := hex.EncodeToString(random[:])
	g.grants[token] = grant
	return token
}

func (g *shareVideoGrants) lookup(id, token string, now time.Time) (shareVideoGrant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	grant, exists := g.grants[token]
	return grant, exists && grant.id == id && now.Before(grant.expires)
}

func (app *webApp) createShareVideoGrant(w http.ResponseWriter, r *http.Request) {
	share, workspace, ok := app.guestShare(w, r)
	if !ok {
		return
	}
	var input struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	cookie, _ := r.Cookie(shareCookie)
	app.sharedVideo(w, r, share, workspace, input.Path, func() {
		now := time.Now()
		expires := now.Add(shareVideoGrantLifetime)
		if !share.SessionExpiresAt.IsZero() && share.SessionExpiresAt.Before(expires) {
			expires = share.SessionExpiresAt
		}
		token := app.shareVideoGrants.issue(shareVideoGrant{share.ID, input.Path, cookie.Value, expires}, now)
		if token == "" {
			writeError(w, http.StatusServiceUnavailable, "Could not prepare the video. Try opening it again.")
			return
		}
		writeJSON(w, http.StatusOK, struct {
			Token     string    `json:"token"`
			ExpiresAt time.Time `json:"expiresAt"`
		}{token, expires})
	})
}

func (app *webApp) downloadShareVideo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.PathValue("id")
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer {
		shareError(w, shares.ErrUnavailable)
		return
	}
	grant, isLaunch := app.shareVideoGrants.lookup(id, token, time.Now())
	resume := token
	if !isLaunch {
		path, secret, err := app.shares.OpenVideoResume(id, token)
		if err != nil {
			shareError(w, err)
			return
		}
		grant = shareVideoGrant{id: id, path: path, session: secret}
	}
	share, workspace, ok := app.shareSession(w, id, grant.session)
	if !ok {
		return
	}
	if r.Header.Get(videoResumeHeader) == "1" {
		if isLaunch {
			var err error
			resume, err = app.shares.SealVideoResume(id, grant.path, grant.session)
			if err != nil {
				shareError(w, err)
				return
			}
		}
		w.Header().Set(videoResumeHeader, resume)
	}
	app.sharedVideo(w, r, share, workspace, grant.path, nil)
}

func (app *webApp) sharedVideo(w http.ResponseWriter, r *http.Request, share shares.Share, workspace *storage.Workspace, path string, ready func()) {
	var folder *shares.Folder
	if share.Kind == "collection" {
		value, err := app.shares.Folder(share.UserID, share.FolderID)
		if err != nil {
			shareError(w, err)
			return
		}
		folder = &value
	}
	library.SharedVideo(w, r, workspace, share.Path, share.Kind, path, folder, ready)
}
