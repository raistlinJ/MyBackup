// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/hex"
	"net/http"
	"strings"
)

// Media matches are scoped to the authenticated Files library. Badge and backup
// callers need up to two paths. Media can ask for every alias to group its tiles.
func (h *handler) mediaMatches(w http.ResponseWriter, r *http.Request) {
	state, _, ok := h.mediaSelection(w, r)
	if !ok {
		return
	}
	var request struct {
		Originals []struct {
			SHA256 string
			Size   *int64
		}
	}
	if !decodeJSONLimit(w, r, &request, 128<<10) {
		return
	}
	if len(request.Originals) > 512 {
		errorJSON(w, http.StatusBadRequest, "Choose up to 512 originals.")
		return
	}
	sizes := make(map[int64]bool)
	anySize := false
	wanted := make(map[string]bool)
	for _, original := range request.Originals {
		if _, err := hex.DecodeString(original.SHA256); err != nil || len(original.SHA256) != 64 || original.Size != nil && *original.Size < 0 {
			errorJSON(w, http.StatusBadRequest, "Invalid original fingerprint.")
			return
		}
		wanted[strings.ToLower(original.SHA256)] = true
		if original.Size == nil {
			anySize = true
		} else {
			sizes[*original.Size] = true
		}
	}
	matches := make(map[string][]string)
	allCopies := r.URL.Query().Get("copies") == "all"
	if len(wanted) == 0 {
		jsonResponse(w, matches)
		return
	}
	ctx := r.Context()
	select {
	case <-ctx.Done():
		return
	case h.scans <- struct{}{}:
	}
	defer func() { <-h.scans }()
	snapshot, err := state.snapshot(ctx, h, false)
	if err != nil {
		fileError(w, err)
		return
	}
	root, ok := h.withFiles(w, r)
	if !ok {
		return
	}
	defer root.Close()
	buffer := make([]byte, 256<<10)
	for name, record := range snapshot.records {
		if ctx.Err() != nil {
			return
		}
		if !anySize && !sizes[record.info.Size()] {
			continue
		}
		info, err := statPath(root, name)
		if err != nil || !sameVersion(info, record.info) {
			continue
		}
		// An upstream SFTP client can change bytes while preserving size and mtime.
		// Only reuse hashes when the local filesystem also supplies change identity.
		var cached *string
		if !root.IsRemote() {
			cached = record.checksum.Load()
		}
		if cached == nil {
			digest, info, err := digestFile(ctx, root, name, buffer, nil)
			if err != nil || !sameVersion(info, record.info) {
				continue
			}
			cached = &digest
			if !root.IsRemote() {
				record.checksum.Store(cached)
			}
		}
		if wanted[*cached] && (allCopies || len(matches[*cached]) < 2) {
			matches[*cached] = append(matches[*cached], name)
		}
	}
	jsonResponse(w, matches)
}
