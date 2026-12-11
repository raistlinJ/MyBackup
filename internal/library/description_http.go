// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const descriptionAPI = "/api/media/description"

func (h *handler) descriptionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+descriptionAPI+"/status", h.descriptionStatus)
	mux.HandleFunc("PUT "+descriptionAPI+"/settings", h.descriptionSettings)
	mux.HandleFunc("POST "+descriptionAPI+"/reindex", h.descriptionReindex)
	mux.HandleFunc("POST "+descriptionAPI+"/search", h.descriptionSearch)
}

func (h *handler) descriptionKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h.descriptionIndex == nil {
		errorJSON(w, http.StatusServiceUnavailable, "Description search storage is unavailable.")
		return "", false
	}
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return "", false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return workspace.Root.Name(), true
}

func (h *handler) descriptionStatus(w http.ResponseWriter, r *http.Request) {
	key, ok := h.descriptionKey(w, r)
	if !ok {
		return
	}
	status, err := h.descriptionIndex.status(r.Context(), key)
	if err != nil {
		fileError(w, err)
		return
	}
	jsonResponse(w, status)
}

func (h *handler) descriptionSettings(w http.ResponseWriter, r *http.Request) {
	key, ok := h.descriptionKey(w, r)
	if !ok {
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !readDescriptionRequest(w, r, &input) {
		return
	}
	if input.Enabled == nil {
		errorJSON(w, http.StatusBadRequest, "Choose whether to enable description search.")
		return
	}
	h.configureDescription(w, r, key, *input.Enabled, false)
}

func (h *handler) descriptionReindex(w http.ResponseWriter, r *http.Request) {
	key, ok := h.descriptionKey(w, r)
	if !ok {
		return
	}
	h.configureDescription(w, r, key, true, true)
}

func (h *handler) configureDescription(w http.ResponseWriter, r *http.Request, key string, enabled, rebuild bool) {
	err := h.descriptionIndex.configure(r.Context(), key, enabled, rebuild)
	if errors.Is(err, errDescriptionBusy) || errors.Is(err, errDescriptionDisabled) {
		errorJSON(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		fileError(w, err)
		return
	}
	h.descriptionStatus(w, r)
}

func (h *handler) descriptionSearch(w http.ResponseWriter, r *http.Request) {
	key, ok := h.descriptionKey(w, r)
	if !ok {
		return
	}
	var input struct {
		Query   string `json:"query"`
		From    string `json:"from"`
		Through string `json:"through"`
	}
	if !readDescriptionRequest(w, r, &input) {
		return
	}
	query := strings.TrimSpace(input.Query)
	if query == "" || utf8.RuneCountInString(query) > 200 {
		errorJSON(w, http.StatusBadRequest, "Enter a description up to 200 characters long.")
		return
	}
	dates := descriptionDates{input.From, input.Through}
	if !dates.valid() {
		errorJSON(w, http.StatusBadRequest, "Choose a valid capture date range.")
		return
	}
	ctx := r.Context()
	d := h.descriptionIndex
	status, err := d.status(ctx, key)
	if err != nil {
		fileError(w, err)
		return
	}
	if !status.Enabled {
		errorJSON(w, http.StatusConflict, errDescriptionDisabled.Error())
		return
	}
	state, filter, ok := h.mediaSelection(w, r)
	if !ok {
		return
	}
	result := struct {
		Items []datedMedia `json:"items"`
	}{Items: []datedMedia{}}
	if status.Indexed > 0 {
		snapshot, err := state.snapshot(ctx, h, false)
		if err != nil {
			fileError(w, err)
			return
		}
		vector, err := d.model.Text(ctx, query)
		if err != nil {
			errorJSON(w, http.StatusServiceUnavailable, "Description search is temporarily unavailable. Check the indexing status and try again.")
			return
		}
		result.Items, err = d.rank(ctx, key, snapshot, filter, dates, vector)
		if err != nil {
			fileError(w, err)
			return
		}
		current, err := d.settings(ctx, key)
		if err != nil {
			fileError(w, err)
			return
		}
		if current.generation != status.Generation {
			errorJSON(w, http.StatusConflict, "The description index changed. Try your search again.")
			return
		}
	}
	jsonResponse(w, result)
}

type descriptionDates struct{ from, through string }

func (dates descriptionDates) valid() bool {
	for _, value := range []string{dates.from, dates.through} {
		if value != "" {
			if _, err := time.Parse(time.DateOnly, value); err != nil {
				return false
			}
		}
	}
	return dates.from == "" || dates.through == "" || dates.from <= dates.through
}

func (dates descriptionDates) matches(date time.Time) bool {
	if dates.from == "" && dates.through == "" {
		return true
	}
	day := date.UTC().Format(time.DateOnly)
	return (dates.from == "" || day >= dates.from) && (dates.through == "" || day <= dates.through)
}

func readDescriptionRequest(w http.ResponseWriter, r *http.Request, input any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil || decoder.Decode(new(any)) != io.EOF {
		errorJSON(w, http.StatusBadRequest, "The description search request is invalid.")
		return false
	}
	return true
}
