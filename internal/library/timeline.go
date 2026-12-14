// Copyright © 2026 Jaime C. Acosta

package library

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type mediaFilter struct {
	prefix string
	kind   string
}

func (filter mediaFilter) matches(item datedMedia) bool {
	return (filter.kind == "" || filter.kind == item.Kind) && strings.HasPrefix(item.Path, filter.prefix)
}

func (h *handler) mediaSelection(w http.ResponseWriter, r *http.Request) (*mediaWorkspace, mediaFilter, bool) {
	workspace := h.workspace(r)
	if workspace == nil {
		errorJSON(w, http.StatusUnauthorized, "Sign in to access your files.")
		return nil, mediaFilter{}, false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	name, valid := relativePath(r.URL.Query().Get("path"), true)
	kind := r.URL.Query().Get("kind")
	if !valid || (kind != "" && kind != "image" && kind != "video" && kind != "audio") {
		errorJSON(w, http.StatusBadRequest, "Select a valid folder and media type.")
		return nil, mediaFilter{}, false
	}
	filter := mediaFilter{kind: kind}
	if name != "." {
		root, err := workspace.Root.OpenRoot("files")
		if err == nil {
			err = checkFolder(root, name)
			root.Close()
		}
		if err != nil {
			fileError(w, err)
			return nil, mediaFilter{}, false
		}
		filter.prefix = name + "/"
	}
	return h.mediaIndex.forWorkspace(workspace), filter, true
}

type mediaMonthSummary struct {
	Month      string `json:"month"`
	Count      int    `json:"count"`
	ImageCount int    `json:"imageCount"`
}

func (month mediaMonth) summary(filter mediaFilter) mediaMonthSummary {
	if filter == (mediaFilter{}) {
		return mediaMonthSummary{month.month, len(month.records), month.imageCount}
	}
	summary := mediaMonthSummary{Month: month.month}
	for _, record := range month.records {
		if filter.matches(record.item) {
			summary.Count++
			if record.item.Kind == "image" {
				summary.ImageCount++
			}
		}
	}
	return summary
}

func (h *handler) mediaTimeline(w http.ResponseWriter, r *http.Request) {
	state, filter, ok := h.mediaSelection(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	var snapshot *mediaSnapshot
	if query.Get("startup") == "1" {
		if versions := state.versions.Load(); versions != nil {
			snapshot = versions.current
		} else {
			items := make([]entry, 0, mediaStartupLimit)
			if startup := state.startup.Load(); startup != nil {
				for _, item := range *startup {
					if filter.matches(datedMedia{entry: item}) {
						items = append(items, item)
						if len(items) == mediaStartupLimit {
							break
						}
					}
				}
			}
			jsonResponse(w, struct {
				Starting bool    `json:"starting"`
				Items    []entry `json:"items"`
			}{true, items})
			return
		}
	} else {
		var err error
		snapshot, err = state.snapshot(r.Context(), h, query.Get("refresh") == "1")
		if err != nil {
			if r.Context().Err() == nil {
				fileError(w, err)
			}
			return
		}
	}
	type firstPage struct {
		Month string       `json:"month"`
		Items []datedMedia `json:"items"`
	}
	firstLimit, _ := strconv.Atoi(query.Get("first"))
	var first *firstPage
	months := make([]mediaMonthSummary, 0, len(snapshot.months))
	total := 0
	for _, month := range snapshot.months {
		summary := month.summary(filter)
		if summary.Count > 0 {
			if first == nil && firstLimit > 0 {
				items, _ := month.page(filter, 0, min(firstLimit, mediaStartupLimit))
				first = &firstPage{month.month, items}
			}
			months = append(months, summary)
			total += summary.Count
		}
	}
	jsonResponse(w, struct {
		Months            []mediaMonthSummary `json:"months"`
		Total             int                 `json:"total"`
		Revision          string              `json:"revision"`
		WorkspaceRevision string              `json:"workspaceRevision"`
		FirstPage         *firstPage          `json:"firstPage,omitempty"`
	}{months, total, snapshot.revision, strconv.FormatUint(snapshot.workspaceRevision, 10), first})
}

func (h *handler) mediaMonth(w http.ResponseWriter, r *http.Request) {
	month, filter, revision, ok := h.resolveMediaMonth(w, r)
	if !ok {
		return
	}
	offset, limit := pagination(r)
	items, total := month.page(filter, offset, limit)
	jsonResponse(w, struct {
		Items    []datedMedia `json:"items"`
		Total    int          `json:"total"`
		Offset   int          `json:"offset"`
		Limit    int          `json:"limit"`
		Revision string       `json:"revision"`
	}{items, total, offset, limit, revision})
}

func (h *handler) mediaMonthSelection(w http.ResponseWriter, r *http.Request) {
	month, filter, _, ok := h.resolveMediaMonth(w, r)
	if !ok {
		return
	}
	paths := make([]string, 0)
	includeKinds := r.URL.Query().Get("includeKinds") == "1"
	var kinds []string
	for _, record := range month.records {
		if r.Context().Err() != nil {
			return
		}
		if filter.matches(record.item) {
			paths = append(paths, record.item.Path)
			if includeKinds {
				kinds = append(kinds, record.item.Kind)
			}
		}
	}
	jsonResponse(w, struct {
		pathSelection
		Kinds []string `json:"kinds,omitempty"`
	}{pathSelection{Paths: paths}, kinds})
}

func (h *handler) resolveMediaMonth(w http.ResponseWriter, r *http.Request) (mediaMonth, mediaFilter, string, bool) {
	state, filter, ok := h.mediaSelection(w, r)
	if !ok {
		return mediaMonth{}, filter, "", false
	}
	month := r.URL.Query().Get("month")
	if parsed, err := time.Parse("2006-01", month); err != nil || parsed.Format("2006-01") != month {
		errorJSON(w, http.StatusBadRequest, "Select a valid month.")
		return mediaMonth{}, filter, "", false
	}
	var snapshot *mediaSnapshot
	if revision := r.URL.Query().Get("revision"); revision != "" {
		snapshot = state.versions.Load().get(revision)
		if snapshot == nil {
			errorJSON(w, http.StatusConflict, "The media timeline changed. Refresh to load more items.")
			return mediaMonth{}, filter, "", false
		}
	} else {
		var err error
		snapshot, err = state.snapshot(r.Context(), h, false)
		if err != nil {
			if r.Context().Err() == nil {
				fileError(w, err)
			}
			return mediaMonth{}, filter, "", false
		}
	}
	index := sort.Search(len(snapshot.months), func(index int) bool { return snapshot.months[index].month <= month })
	if index < len(snapshot.months) && snapshot.months[index].month == month {
		return snapshot.months[index], filter, snapshot.revision, true
	}
	return mediaMonth{}, filter, snapshot.revision, true
}

func (month mediaMonth) page(filter mediaFilter, offset, limit int) ([]datedMedia, int) {
	items := make([]datedMedia, 0, min(limit, len(month.records)))
	if filter == (mediaFilter{}) {
		total := len(month.records)
		start := min(offset, total)
		for _, record := range month.records[start : start+min(limit, total-start)] {
			items = append(items, record.item)
		}
		return items, total
	}
	total := 0
	for _, record := range month.records {
		if filter.matches(record.item) {
			if total >= offset && len(items) < limit {
				items = append(items, record.item)
			}
			total++
		}
	}
	return items, total
}
