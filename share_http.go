// Copyright © 2026 Jaime C. Acosta

package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"

	"mybackup/internal/library"
	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

const shareCookie = "mybackup_share"

func (app *webApp) registerShares(root, api *http.ServeMux, webRoot fs.FS) {
	api.HandleFunc("POST /api/shares", app.createShare)
	api.HandleFunc("GET /api/shares", app.listShares)
	api.HandleFunc("GET /api/shares/{id}/url", app.shareLinkURL)
	api.HandleFunc("PATCH /api/shares/{id}", app.updateShare)
	api.HandleFunc("DELETE /api/shares/{id}", app.revokeShare)
	app.registerSharedFolders(api)

	root.HandleFunc("GET /share", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		http.ServeFileFS(w, r, webRoot, "share.html")
	})
	root.HandleFunc("POST /api/public/shares/claim", app.claimShare)
	root.HandleFunc("POST /api/public/shares/resolve", app.resolveShare)
	root.HandleFunc("POST /api/public/shares/{id}/claim", app.claimShare)
	root.HandleFunc("GET /api/public/shares/{id}", app.browseShare)
	root.HandleFunc("GET /api/public/shares/{id}/file", app.trackedShareDownload(app.downloadShare))
	root.HandleFunc("POST /api/public/shares/{id}/video-handoff", app.createShareVideoGrant)
	root.HandleFunc("GET /api/public/shares/{id}/video-handoff", app.downloadShareVideo)
	root.HandleFunc("POST /api/public/shares/{id}/archive", app.trackedShareDownload(app.downloadShareArchive))
	root.HandleFunc("GET /api/public/shares/{id}/downloads/{transfer}", app.shareDownloadStatus)
	root.HandleFunc("PUT /api/public/shares/{id}/file", app.uploadShare)
}

type shareLinkSettings struct {
	ExpiresInHours   int    `json:"expiresInHours"`
	NeverExpires     bool   `json:"neverExpires"`
	SessionHours     *int   `json:"sessionHours"`
	MaxUses          *int64 `json:"maxUses"`
	AllowUpload      *bool  `json:"allowUpload"`
	MaxUploadMB      *int64 `json:"maxUploadMB"`
	MaxTotalUploadMB *int64 `json:"maxTotalUploadMB"`
}

func (input shareLinkSettings) update() (shares.LinkUpdate, error) {
	if input.NeverExpires && input.ExpiresInHours != 0 {
		return shares.LinkUpdate{}, errors.New("choose one expiration setting for this link")
	}
	if input.ExpiresInHours < 0 || input.ExpiresInHours > 168 {
		return shares.LinkUpdate{}, errors.New("choose a lifetime between one hour and seven days, or Never expires")
	}
	if input.SessionHours != nil && (*input.SessionHours < 0 || *input.SessionHours > shares.MaxSessionHours) {
		return shares.LinkUpdate{}, errors.New("choose a browser session between one hour and seven days, or Never expires")
	}
	if input.MaxUses != nil && (*input.MaxUses < 0 || *input.MaxUses > shares.MaxLinkUses) {
		return shares.LinkUpdate{}, errors.New("choose a valid number of uses or Public")
	}
	if input.MaxUploadMB != nil && (*input.MaxUploadMB < 0 || *input.MaxUploadMB > shares.MaxUploadMB) {
		return shares.LinkUpdate{}, errors.New("choose a valid upload limit in MB or No limit")
	}
	if input.MaxTotalUploadMB != nil && (*input.MaxTotalUploadMB < 0 || *input.MaxTotalUploadMB > shares.MaxUploadMB) {
		return shares.LinkUpdate{}, errors.New("choose a valid total upload limit in MB or No limit")
	}
	update := shares.LinkUpdate{SessionHours: input.SessionHours, MaxUses: input.MaxUses, AllowUpload: input.AllowUpload,
		MaxUploadMB: input.MaxUploadMB, MaxTotalUploadMB: input.MaxTotalUploadMB}
	if input.NeverExpires || input.ExpiresInHours != 0 {
		lifetime := time.Duration(input.ExpiresInHours) * time.Hour
		update.Lifetime = &lifetime
	}
	return update, nil
}

func (app *webApp) createShare(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Path     string `json:"path"`
		FolderID string `json:"folderId"`
		Mode     string `json:"mode"`
		shareLinkSettings
	}
	if !readJSON(w, r, &input) {
		return
	}
	update, err := input.update()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	options := shares.LinkOptions{Lifetime: 24 * time.Hour, SessionHours: update.SessionHours, MaxUses: 1}
	if update.Lifetime != nil {
		options.Lifetime = *update.Lifetime
	}
	if update.MaxUses != nil {
		options.MaxUses = *update.MaxUses
	}
	if update.MaxUploadMB != nil {
		options.MaxUploadMB = *update.MaxUploadMB
	}
	if update.MaxTotalUploadMB != nil {
		options.MaxTotalUploadMB = *update.MaxTotalUploadMB
	}
	if update.AllowUpload != nil {
		input.Mode = "read"
		if *update.AllowUpload {
			input.Mode = "write"
		}
	}
	if input.Mode != "read" && input.Mode != "write" {
		writeError(w, http.StatusBadRequest, "choose a valid link permission")
		return
	}
	user := currentUser(r)
	if input.FolderID != "" {
		if input.Path != "" {
			writeError(w, http.StatusBadRequest, "choose a shared folder or an individual vault path")
			return
		}
		share, token, err := app.shares.CreateFolderLink(user.Username, user.ID, input.FolderID, input.Mode, options)
		if err != nil {
			sharedFolderError(w, err)
			return
		}
		writeShareLink(w, http.StatusCreated, share, token)
		return
	}
	workspace, err := app.workspace(user.Username, user.ID)
	if err != nil {
		accountError(w, err)
		return
	}
	kind, err := library.ShareKind(workspace, input.Path)
	if err != nil {
		shareError(w, err)
		return
	}
	if kind == "file" && update.AllowUpload != nil {
		writeError(w, http.StatusBadRequest, "upload permission applies to folder links")
		return
	}
	share, token, err := app.shares.Create(user.Username, user.ID, input.Path, kind, input.Mode, options)
	if err != nil {
		shareError(w, err)
		return
	}
	writeShareLink(w, http.StatusCreated, share, token)
}

func writeShareLink(w http.ResponseWriter, status int, share shares.Share, token string) {
	var url string
	if token != "" {
		url = "/share#" + token
	}
	writeJSON(w, status, struct {
		shares.Share
		URL string `json:"url,omitempty"`
	}{share, url})
}

func (app *webApp) listShares(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Shares []shares.Share `json:"shares"`
	}{app.shares.List(currentUser(r).ID)})
}

func (app *webApp) shareLinkURL(w http.ResponseWriter, r *http.Request) {
	share, token, err := app.shares.CopyLink(currentUser(r).ID, r.PathValue("id"))
	if err != nil {
		shareError(w, err)
		return
	}
	if r.URL.Query().Get("format") == "qr" {
		writeShareQRCode(w, r.URL.Query().Get("origin"), token)
		return
	}
	writeShareLink(w, http.StatusOK, share, token)
}

func writeShareQRCode(w http.ResponseWriter, rawOrigin, token string) {
	origin, err := url.Parse(rawOrigin)
	if err != nil || len(rawOrigin) > 512 || (origin.Scheme != "https" && origin.Scheme != "http") ||
		origin.Hostname() == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" ||
		origin.ForceQuery || strings.Contains(rawOrigin, "#") {
		writeError(w, http.StatusBadRequest, "choose a valid web origin for the share link")
		return
	}
	shareURL := origin.ResolveReference(&url.URL{Path: "/share", Fragment: token})
	png, err := qrcode.Encode(shareURL.String(), qrcode.Medium, -8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create a QR code for this link")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	_, _ = w.Write(png)
}

func (app *webApp) updateShare(w http.ResponseWriter, r *http.Request) {
	var input shareLinkSettings
	if !readJSON(w, r, &input) {
		return
	}
	update, err := input.update()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if update.Empty() {
		writeError(w, http.StatusBadRequest, "choose a link setting to change")
		return
	}
	share, token, err := app.shares.Update(currentUser(r).ID, r.PathValue("id"), update)
	if err != nil {
		shareError(w, err)
		return
	}
	writeShareLink(w, http.StatusOK, share, token)
}

func (app *webApp) revokeShare(w http.ResponseWriter, r *http.Request) {
	if err := app.shares.Revoke(currentUser(r).ID, r.PathValue("id")); err != nil {
		shareError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type shareClaim struct {
	Token string `json:"token"`
}

func (app *webApp) resolveShare(w http.ResponseWriter, r *http.Request) {
	var input shareClaim
	if !readJSON(w, r, &input) {
		return
	}
	id, err := app.shares.ResolveLink(input.Token)
	if err != nil {
		shareError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (app *webApp) claimShare(w http.ResponseWriter, r *http.Request) {
	var input shareClaim
	if !readJSON(w, r, &input) {
		return
	}
	var share shares.Share
	var secret string
	var expiresAt time.Time
	var err error
	if id := r.PathValue("id"); id != "" {
		if cookie, cookieErr := r.Cookie(shareCookie); cookieErr == nil {
			secret = cookie.Value
		}
		share, secret, expiresAt, err = app.shares.ClaimWithSession(input.Token, id, secret, app.shareOwnerAvailable)
	} else {
		share, secret, expiresAt, err = app.shares.Claim(input.Token, app.shareOwnerAvailable)
	}
	if err != nil {
		shareError(w, err)
		return
	}
	app.setShareCookie(w, share.ID, secret, expiresAt)
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, struct {
		ID string `json:"id"`
	}{share.ID})
}

func (app *webApp) setShareCookie(w http.ResponseWriter, id, secret string, expiresAt time.Time) {
	if expiresAt.IsZero() {
		// Give unbounded sessions a persistent cookie and renew it on share visits.
		expiresAt = time.Now().AddDate(1, 0, 0)
	}
	http.SetCookie(w, &http.Cookie{
		Name: shareCookie, Value: secret, Path: "/api/public/shares/" + id,
		Expires: expiresAt, HttpOnly: true, Secure: app.secure, SameSite: http.SameSiteStrictMode,
	})
}

func (app *webApp) shareOwnerAvailable(share shares.Share) bool {
	if strings.HasPrefix(share.UserID, "openssh:") {
		_, err := app.workspace(share.Username, share.UserID)
		return err == nil
	}
	owner, exists := app.users.Lookup(share.Username)
	return exists && !owner.Disabled && owner.ID == share.UserID
}

func (app *webApp) guestShare(w http.ResponseWriter, r *http.Request) (shares.Share, *storage.Workspace, bool) {
	cookie, err := r.Cookie(shareCookie)
	if err != nil {
		shareError(w, shares.ErrUnavailable)
		return shares.Share{}, nil, false
	}
	return app.shareSession(w, r.PathValue("id"), cookie.Value)
}

func (app *webApp) shareSession(w http.ResponseWriter, id, secret string) (shares.Share, *storage.Workspace, bool) {
	share, err := app.shares.Session(id, secret)
	if err != nil {
		shareError(w, err)
		return shares.Share{}, nil, false
	}
	workspace, err := app.workspace(share.Username, share.UserID)
	if err != nil {
		shareError(w, shares.ErrUnavailable)
		return shares.Share{}, nil, false
	}
	return share, workspace, true
}

func (app *webApp) browseShare(w http.ResponseWriter, r *http.Request) {
	if share, workspace, ok := app.guestShare(w, r); ok {
		if share.SessionExpiresAt.IsZero() {
			cookie, _ := r.Cookie(shareCookie)
			app.setShareCookie(w, share.ID, cookie.Value, share.SessionExpiresAt)
		}
		if share.Kind != "collection" {
			library.ListShare(w, r, workspace, share)
			return
		}
		folder, err := app.shares.Folder(share.UserID, share.FolderID)
		if err != nil {
			shareError(w, err)
			return
		}
		library.ListSharedFolder(w, r, workspace, folder, share)
	}
}

func shareDownloadSession(r *http.Request, share shares.Share) string {
	cookie, _ := r.Cookie(shareCookie) // guestShare has already validated this cookie.
	return share.ID + ":" + cookie.Value
}

func (app *webApp) shareDownloadStatus(w http.ResponseWriter, r *http.Request) {
	if share, _, ok := app.guestShare(w, r); ok {
		app.shareDownloads.Status(w, r, shareDownloadSession(r, share))
	}
}

func (app *webApp) trackedShareDownload(download func(http.ResponseWriter, *http.Request, shares.Share, *storage.Workspace)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		share, workspace, ok := app.guestShare(w, r)
		if !ok {
			return
		}
		app.shareDownloads.Track(w, r, shareDownloadSession(r, share), func(w http.ResponseWriter, r *http.Request) {
			download(w, r, share, workspace)
		})
	}
}

func (app *webApp) downloadShare(w http.ResponseWriter, r *http.Request, share shares.Share, workspace *storage.Workspace) {
	if share.Kind != "collection" {
		library.DownloadShare(w, r, workspace, share.Path, share.Kind)
		return
	}
	folder, err := app.shares.Folder(share.UserID, share.FolderID)
	if err != nil {
		shareError(w, err)
		return
	}
	library.DownloadSharedFolder(w, r, workspace, folder)
}

func (app *webApp) downloadShareArchive(w http.ResponseWriter, r *http.Request, share shares.Share, workspace *storage.Workspace) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	if err := r.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "select fewer items for each ZIP download")
		} else {
			writeError(w, http.StatusBadRequest, "invalid ZIP download selection")
		}
		return
	}
	var paths []string
	if err := json.Unmarshal([]byte(r.PostForm.Get("paths")), &paths); err != nil || len(paths) == 0 {
		writeError(w, http.StatusBadRequest, "select valid files or folders to download")
		return
	}
	var folder shares.Folder
	if share.Kind == "collection" {
		var err error
		folder, err = app.shares.Folder(share.UserID, share.FolderID)
		if err != nil {
			shareError(w, err)
			return
		}
	}
	library.DownloadShareArchive(w, r, workspace, share, folder, paths)
}

func (app *webApp) uploadShare(w http.ResponseWriter, r *http.Request) {
	share, workspace, ok := app.guestShare(w, r)
	if !ok {
		return
	}
	if share.Mode != "write" {
		writeError(w, http.StatusForbidden, "this share is read-only")
		return
	}
	cookie, _ := r.Cookie(shareCookie)
	stillAllowed := func() bool {
		activeShare, err := app.shares.Session(share.ID, cookie.Value)
		return err == nil && activeShare.Mode == "write" && activeShare.MaxUploadMB == share.MaxUploadMB && app.shareOwnerAvailable(activeShare)
	}
	policy := library.ShareUploadPolicy{Limits: share.Limits}
	if share.Kind != "file" {
		policy.CheckSize = func(size int64) error {
			return app.shares.CheckUploadSize(share.ID, cookie.Value, size)
		}
	}
	if share.Kind == "collection" {
		app.uploadToSharedFolder(w, r, workspace, share.UserID, share.FolderID, policy, stillAllowed, func(reference shares.Reference, uploadedPath string, size int64) (shares.Folder, error) {
			return app.shares.AddFolderUploadFromLink(share.ID, cookie.Value, reference, uploadedPath, size)
		})
		return
	}
	var afterPublish func(int64) error
	if share.Kind == "folder" {
		afterPublish = func(size int64) error {
			committed, err := app.shares.RecordFolderLinkUpload(share.ID, cookie.Value, size)
			if committed && err != nil {
				log.Printf("Upload quota for share %s committed with a storage error: %v", share.ID, err)
				return nil
			}
			return err
		}
	}
	library.UploadShare(w, r, workspace, share.Path, share.Kind, policy, stillAllowed, afterPublish)
}

func shareError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, shares.ErrUnavailable):
		writeError(w, http.StatusNotFound, "this share is unavailable, expired, or has reached its use limit")
	case errors.Is(err, shares.ErrInvalid), errors.Is(err, library.ErrInvalidSharePath), errors.Is(err, fs.ErrInvalid):
		writeError(w, http.StatusBadRequest, "select a valid file or folder to share")
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, "the file or folder is unavailable")
	case errors.Is(err, fs.ErrPermission):
		writeError(w, http.StatusForbidden, "the file or folder is unavailable")
	default:
		log.Printf("Share operation failed: %v", err)
		writeError(w, http.StatusInternalServerError, "the share operation failed")
	}
}
