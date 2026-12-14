// Copyright © 2026 Jaime C. Acosta

package library

import (
	"container/list"
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"mybackup/internal/mediainfo"
	"mybackup/internal/storage"
)

const (
	mediaIndexTTL        = 15 * time.Second
	mediaIndexWorkspaces = 32
	mediaIndexWorkers    = 4
	mediaStartupLimit    = 24
)

type datedMedia struct {
	entry
	Date time.Time `json:"date"`
}

type mediaRecord struct {
	checksum atomic.Pointer[string]
	item     datedMedia
	month    string
	info     fs.FileInfo
}

type mediaMonth struct {
	month      string
	records    []*mediaRecord
	imageCount int
}

// A published snapshot and its records are immutable, so a month can be read
// while a new snapshot is being built.
type mediaSnapshot struct {
	inventoryChanged  bool
	revision          string
	workspaceRevision uint64
	checked           time.Time
	records           map[string]*mediaRecord
	months            []mediaMonth
}

// Keep one previous snapshot for paging from a preview opened before a refresh.
type mediaVersions struct {
	current  *mediaSnapshot
	previous *mediaSnapshot
}

func (versions *mediaVersions) get(revision string) *mediaSnapshot {
	if versions != nil {
		if versions.current.revision == revision {
			return versions.current
		}
		if versions.previous != nil && versions.previous.revision == revision {
			return versions.previous
		}
	}
	return nil
}

type mediaWorkspace struct {
	workspace *storage.Workspace
	refresh   chan struct{}
	versions  atomic.Pointer[mediaVersions]
	startup   atomic.Pointer[[]entry]
}

type mediaIndex struct {
	mu         sync.Mutex
	workspaces map[*storage.Workspace]*list.Element
	recent     list.List
	probes     chan struct{}
	revision   atomic.Uint64
}

func newMediaIndex() *mediaIndex {
	return &mediaIndex{
		workspaces: make(map[*storage.Workspace]*list.Element),
		probes:     make(chan struct{}, mediaIndexWorkers),
	}
}

func (index *mediaIndex) forWorkspace(workspace *storage.Workspace) *mediaWorkspace {
	index.mu.Lock()
	defer index.mu.Unlock()
	if existing := index.workspaces[workspace]; existing != nil {
		index.recent.MoveToFront(existing)
		return existing.Value.(*mediaWorkspace)
	}
	if index.recent.Len() == mediaIndexWorkspaces {
		old := index.recent.Remove(index.recent.Back()).(*mediaWorkspace)
		delete(index.workspaces, old.workspace)
	}
	state := &mediaWorkspace{workspace: workspace, refresh: make(chan struct{}, 1)}
	index.workspaces[workspace] = index.recent.PushFront(state)
	return state
}

func (state *mediaWorkspace) snapshot(ctx context.Context, h *handler, force bool) (*mediaSnapshot, error) {
	initial := state.versions.Load()
	if !force && initial != nil && initial.current.fresh(state.workspace.Revision()) {
		return initial.current, nil
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case state.refresh <- struct{}{}:
	}
	defer func() { <-state.refresh }()

	versions := state.versions.Load()
	var current *mediaSnapshot
	if versions != nil {
		current = versions.current
	}
	sourceRevision := state.workspace.Revision()
	if (!force || versions != initial) && current != nil && current.fresh(sourceRevision) {
		return current, nil
	}
	root, err := state.workspace.Root.OpenRoot("files")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if force && root.IsRemote() {
		if err := root.ResetCatalog(); err != nil {
			return nil, err
		}
	}
	var publishStartup func([]entry)
	if current == nil {
		publishStartup = func(items []entry) {
			copy := slices.Clone(items)
			state.startup.Store(&copy)
		}
		defer state.startup.Store(nil)
	}
	snapshot, err := h.scanMedia(ctx, root, current, force, publishStartup)
	if err != nil {
		return nil, err
	}
	if snapshot.inventoryChanged && state.workspace.Revision() == sourceRevision {
		state.workspace.MarkChanged()
		sourceRevision = state.workspace.Revision()
	}
	snapshot.workspaceRevision = sourceRevision
	snapshot.checked = time.Now()
	previous := current
	if versions != nil && current.revision == snapshot.revision {
		previous = versions.previous
	}
	state.versions.Store(&mediaVersions{current: snapshot, previous: previous})
	return snapshot, nil
}

func (snapshot *mediaSnapshot) fresh(revision uint64) bool {
	return snapshot.workspaceRevision == revision && time.Since(snapshot.checked) < mediaIndexTTL
}

type pendingMedia struct {
	name   string
	info   fs.FileInfo
	record *mediaRecord
}

func (h *handler) scanMedia(ctx context.Context, root *storage.Root, previous *mediaSnapshot, force bool, publishStartup func([]entry)) (*mediaSnapshot, error) {
	catalog, id := root.Catalog()
	generation := root.Generation()
	var disk, mapNow map[string]storage.CatalogEntry
	if catalog != nil {
		var err error
		disk, err = catalog.Entries(ctx, id)
		if err != nil {
			return nil, err
		}
		mapNow = make(map[string]storage.CatalogEntry, len(disk))
	}
	var known map[string]*mediaRecord
	if previous != nil {
		known = previous.records
	}
	records := make(map[string]*mediaRecord, len(known))
	var pending []pendingMedia
	var startup []entry
	startupCounts := make(map[string]int)
	err := walkFiles(ctx, root, ".", func(name string, file fs.DirEntry) error {
		if catalog == nil && mediaFor(name).kind == "" {
			return nil
		}
		info, err := file.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		kind := mediaFor(name).kind
		if publishStartup != nil && kind != "" && startupCounts[kind] < mediaStartupLimit {
			startup = append(startup, h.entry(name, info))
			startupCounts[kind]++
			if startupCounts[kind] == 1 || startupCounts[kind]%6 == 0 {
				publishStartup(startup)
			}
		}
		if catalog != nil {
			item := storage.CatalogEntry{Size: info.Size(), Modified: info.ModTime().UnixNano(), Kind: kind}
			mapNow[name] = item
			if kind == "" {
				return nil
			}
			if cached, ok := disk[name]; ok && cached.Matches(info) && !force {
				if date, err := time.Parse(time.RFC3339Nano, cached.Date); err == nil {
					records[name] = &mediaRecord{item: datedMedia{h.entry(name, info), date}, month: date.Format("2006-01"), info: info}
					mapNow[name] = cached
					return nil
				}
			}
		}
		if record := known[name]; catalog == nil && record != nil && sameVersion(record.info, info) {
			records[name] = record
		} else {
			pending = append(pending, pendingMedia{name: name, info: info})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(startup) > 0 {
		publishStartup(startup)
	}
	if previous != nil && len(pending) == 0 && len(records) == len(known) && (catalog == nil || maps.Equal(disk, mapNow)) {
		return &mediaSnapshot{revision: previous.revision, records: previous.records, months: previous.months}, nil
	}

	workers := min(len(pending), mediaIndexWorkers)
	var wait sync.WaitGroup
	for worker := range workers {
		wait.Go(func() {
			for pos := worker; pos < len(pending) && ctx.Err() == nil; pos += workers {
				job := &pending[pos]
				job.record = h.readMediaRecord(ctx, root, job.name, job.info)
			}
		})
	}
	wait.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, job := range pending {
		if job.record != nil {
			records[job.name] = job.record
			if catalog != nil {
				row := mapNow[job.name]
				row.Date = job.record.item.Date.Format(time.RFC3339Nano)
				mapNow[job.name] = row
			}
		}
	}
	changed := catalog != nil && !maps.Equal(disk, mapNow)
	if changed {
		if err := root.CacheIfCurrent(generation, func() error { return catalog.Reconcile(ctx, id, disk, mapNow) }); err != nil {
			return nil, err
		}
	}
	return &mediaSnapshot{
		inventoryChanged: changed,
		revision:         strconv.FormatUint(h.mediaIndex.revision.Add(1), 10),
		records:          records,
		months:           groupMedia(records),
	}, nil
}

func (h *handler) readMediaRecord(ctx context.Context, root *storage.Root, name string, info fs.FileInfo) *mediaRecord {
	select {
	case <-ctx.Done():
		return nil
	case h.mediaIndex.probes <- struct{}{}:
	}
	defer func() { <-h.mediaIndex.probes }()

	file, opened, err := openRegular(root, name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !sameVersion(info, opened)) {
		if file != nil {
			file.Close()
		}
		return nil
	}
	var date time.Time
	if err == nil {
		defer file.Close()
		date = mediainfo.Taken(ctx, file, name)
		current, err := file.Stat()
		if err != nil || !sameVersion(info, current) {
			return nil
		}
	}
	if date.IsZero() {
		date = mediainfo.Uploaded(file, info).UTC()
	}
	return &mediaRecord{item: datedMedia{h.entry(name, info), date}, month: date.Format("2006-01"), info: info}
}

func groupMedia(records map[string]*mediaRecord) []mediaMonth {
	ordered := make([]*mediaRecord, 0, len(records))
	for _, record := range records {
		ordered = append(ordered, record)
	}
	sort.Slice(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left.month != right.month {
			return left.month > right.month
		}
		if left.item.Date.Equal(right.item.Date) {
			return left.item.Path < right.item.Path
		}
		return left.item.Date.After(right.item.Date)
	})
	var months []mediaMonth
	for start := 0; start < len(ordered); {
		month := ordered[start].month
		end, imageCount := start, 0
		for end < len(ordered) && ordered[end].month == month {
			if ordered[end].item.Kind == "image" {
				imageCount++
			}
			end++
		}
		months = append(months, mediaMonth{month, ordered[start:end], imageCount})
		start = end
	}
	return months
}
