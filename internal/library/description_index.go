// Copyright © 2026 Jaime C. Acosta

package library

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"mybackup/internal/description"
	"mybackup/internal/storage"
)

type descriptionModel interface {
	Ready(context.Context) error
	Image(context.Context, []byte) ([]float32, error)
	Text(context.Context, string) ([]float32, error)
	Close()
}

type descriptionIndex struct {
	db    *sql.DB
	model descriptionModel
	wake  chan struct{}
	mu    sync.Mutex
	jobs  map[string]*descriptionJob
}

type descriptionJob struct {
	cancel context.CancelFunc
	status descriptionStatus
}

type descriptionSettings struct {
	enabled    bool
	indexing   bool
	generation int64
	finished   string
}

type descriptionStatus struct {
	Enabled    bool   `json:"enabled"`
	Indexing   bool   `json:"indexing"`
	Phase      string `json:"phase"`
	Total      int    `json:"total"`
	Indexed    int    `json:"indexed"`
	Skipped    int    `json:"skipped"`
	IndexBytes int64  `json:"indexBytes"`
	ETASeconds int64  `json:"etaSeconds,omitempty"`
	Current    string `json:"current,omitempty"`
	LastSkip   string `json:"lastSkip,omitempty"`
	Started    string `json:"started,omitempty"`
	Finished   string `json:"finished,omitempty"`
	Error      string `json:"error,omitempty"`
	Generation int64  `json:"generation"`
}

type descriptionRecord struct {
	version     string
	vectorBytes int64
}

func openDescriptionIndex(ctx context.Context, dir string) (*descriptionIndex, error) {
	dir = filepath.Join(dir, "description-search")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, "index.sqlite")
	private, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := private.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, `PRAGMA journal_mode=WAL;
		CREATE TABLE IF NOT EXISTS settings (library TEXT PRIMARY KEY, enabled INTEGER NOT NULL, generation INTEGER NOT NULL, finished TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS photos (library TEXT NOT NULL, path TEXT NOT NULL, version TEXT NOT NULL, vector BLOB,
			PRIMARY KEY (library, path));`)
	if err == nil {
		err = migrateDescriptionSettings(ctx, db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &descriptionIndex{db: db, model: description.NewWorker(ctx, dir), wake: make(chan struct{}, 1), jobs: make(map[string]*descriptionJob)}, nil
}

func migrateDescriptionSettings(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version == 0 {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE settings ADD COLUMN indexing INTEGER NOT NULL DEFAULT 0;
			UPDATE settings SET indexing=enabled;
			PRAGMA user_version=1;`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *descriptionIndex) settings(ctx context.Context, key string) (descriptionSettings, error) {
	var settings descriptionSettings
	err := d.db.QueryRowContext(ctx, `SELECT enabled, indexing, generation, finished FROM settings WHERE library=?`, key).
		Scan(&settings.enabled, &settings.indexing, &settings.generation, &settings.finished)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return settings, err
}

func (d *descriptionIndex) status(ctx context.Context, key string) (descriptionStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	settings, err := d.settings(ctx, key)
	status := descriptionStatus{Enabled: settings.enabled, Indexing: settings.indexing, Phase: "off",
		Finished: settings.finished, Generation: settings.generation}
	if err != nil || settings.generation == 0 {
		return status, err
	}
	if job := d.jobs[key]; job != nil {
		status = job.status
		status.Enabled = settings.enabled
		return status, nil
	}
	status.Phase = "stopped"
	if settings.indexing {
		status.Phase = "queued"
		if settings.finished != "" {
			status.Phase = "ready"
		}
	}
	err = d.db.QueryRowContext(ctx, `SELECT count(vector), count(*) - count(vector), coalesce(sum(length(vector)), 0) FROM photos WHERE library=?`, key).
		Scan(&status.Indexed, &status.Skipped, &status.IndexBytes)
	status.Total = status.Indexed + status.Skipped
	return status, err
}

type descriptionAction int

const (
	descriptionEnable descriptionAction = iota
	descriptionDisable
	descriptionStart
	descriptionStop
	descriptionDelete
	descriptionRebuild
)

func (d *descriptionIndex) configure(ctx context.Context, key string, action descriptionAction) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	previous, err := d.settings(ctx, key)
	if err != nil {
		return err
	}
	settings := previous
	clearIndex := action == descriptionDelete || action == descriptionRebuild
	switch action {
	case descriptionEnable:
		settings.enabled = true
		if previous.generation == 0 {
			settings.indexing = true
		}
	case descriptionDisable:
		settings.enabled = false
	case descriptionStart, descriptionRebuild:
		settings.indexing = true
	case descriptionStop, descriptionDelete:
		settings.indexing = false
	}
	if !clearIndex && settings == previous {
		return nil
	}
	changeJob := clearIndex || settings.indexing != previous.indexing
	if changeJob {
		settings.generation++
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if clearIndex {
		if _, err = tx.ExecContext(ctx, `DELETE FROM photos WHERE library=?`, key); err != nil {
			return err
		}
		settings.finished = ""
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings (library, enabled, indexing, generation, finished) VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(library) DO UPDATE SET enabled=excluded.enabled, indexing=excluded.indexing,
		generation=excluded.generation, finished=excluded.finished`,
		key, settings.enabled, settings.indexing, settings.generation, settings.finished); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if changeJob {
		if job := d.jobs[key]; job != nil && job.cancel != nil {
			job.cancel()
		}
		delete(d.jobs, key)
		if settings.indexing {
			select {
			case d.wake <- struct{}{}:
			default:
			}
		}
	}
	return nil
}

func (d *descriptionIndex) run(ctx context.Context, h *handler, visit func(context.Context, func(*storage.Workspace))) {
	defer d.db.Close()
	defer d.model.Close()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		var indexing bool
		if err := d.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM settings WHERE indexing=1)`).Scan(&indexing); err == nil && indexing {
			visit(ctx, func(workspace *storage.Workspace) {
				if ctx.Err() == nil {
					d.indexWorkspace(ctx, h, workspace)
				}
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-d.wake:
		}
	}
}

func (d *descriptionIndex) indexWorkspace(parent context.Context, h *handler, workspace *storage.Workspace) {
	key := workspace.Root.Name()
	d.mu.Lock()
	settings, err := d.settings(parent, key)
	if err != nil || !settings.indexing {
		d.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	status := descriptionStatus{Enabled: settings.enabled, Indexing: true, Phase: "scanning", Generation: settings.generation,
		Started: time.Now().UTC().Format(time.RFC3339), Finished: settings.finished}
	if previous := d.jobs[key]; previous != nil {
		status.Total, status.Indexed, status.Skipped = previous.status.Total, previous.status.Indexed, previous.status.Skipped
		status.IndexBytes = previous.status.IndexBytes
		if previous.status.Phase == "ready" {
			status.Phase = "ready"
		}
	}
	job := &descriptionJob{cancel: cancel, status: status}
	d.jobs[key] = job
	d.mu.Unlock()

	if err = d.indexPhotos(ctx, h, workspace, key, job, &status); err != nil {
		if ctx.Err() != nil {
			return
		}
		log.Printf("description index: %v", err)
		status.Phase, status.Error = "error", "The photo index could not be updated. MyBackup will retry in the background."
		var setup *descriptionSetupError
		if errors.As(err, &setup) {
			status.Error = setup.Error()
		}
	}
	status.ETASeconds = 0
	status.Current = ""
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.jobs[key] == job {
		job.status, job.cancel = status, nil
	}
}

type descriptionSetupError struct{ error }

func (d *descriptionIndex) indexPhotos(ctx context.Context, h *handler, workspace *storage.Workspace, key string, job *descriptionJob, status *descriptionStatus) error {
	snapshot, err := h.mediaIndex.forWorkspace(workspace).snapshot(ctx, h, false)
	if err != nil {
		return err
	}
	existing, err := d.photoRecords(ctx, key)
	if err != nil {
		return err
	}
	// Identify changes from the same versioned inventory used to serve the gallery.
	var pending []*mediaRecord
	var stale []string
	status.Total, status.Indexed, status.Skipped, status.IndexBytes = 0, 0, 0, 0
	for _, month := range snapshot.months {
		for _, record := range month.records {
			if record.item.Kind != "image" {
				continue
			}
			status.Total++
			old := existing[record.item.Path]
			if old.version != descriptionVersion(record.item.Version) {
				pending = append(pending, record)
				continue
			}
			if old.vectorBytes == 0 {
				status.Skipped++
				status.LastSkip = record.item.Path
			} else {
				status.Indexed++
				status.IndexBytes += old.vectorBytes
			}
		}
	}
	for path := range existing {
		if record := snapshot.records[path]; record == nil || record.item.Kind != "image" {
			stale = append(stale, path)
		}
	}
	if err = d.removePhotos(ctx, key, status.Generation, stale); err != nil {
		return err
	}
	if len(pending) > 0 {
		status.Phase = "preparing"
		d.publish(key, job, *status)
		setupContext, cancel := context.WithTimeout(ctx, 25*time.Minute)
		err = d.model.Ready(setupContext)
		cancel()
		if err != nil {
			return &descriptionSetupError{err}
		}
		root, err := workspace.Root.OpenRoot("files")
		if err != nil {
			return err
		}
		defer root.Close()
		status.Phase = "indexing"
		started := time.Now()
		alreadyProcessed := status.Indexed + status.Skipped
		for _, record := range pending {
			if err := ctx.Err(); err != nil {
				return err
			}
			status.Current = record.item.Path
			d.publish(key, job, *status)
			vector, stable, err := d.indexPhoto(ctx, h, root, record)
			if err != nil {
				return err
			}
			if !stable {
				continue
			}
			if err := d.savePhoto(ctx, key, status.Generation, record, vector); err != nil {
				return err
			}
			if vector == nil {
				status.Skipped++
				status.LastSkip = record.item.Path
			} else {
				status.Indexed++
				status.IndexBytes += int64(len(vector)) * 4
			}
			processed := status.Indexed + status.Skipped
			status.ETASeconds = descriptionETA(time.Since(started), processed-alreadyProcessed, status.Total-processed)
		}
	}
	if status.Indexed+status.Skipped != status.Total {
		status.Phase = "queued"
		return nil
	}
	if status.Finished == "" || len(pending)+len(stale) > 0 {
		status.Finished = time.Now().UTC().Format(time.RFC3339)
		if _, err := d.db.ExecContext(ctx, `UPDATE settings SET finished=? WHERE library=? AND indexing=1 AND generation=?`, status.Finished, key, status.Generation); err != nil {
			return err
		}
	}
	status.Phase = "ready"
	return nil
}

func descriptionETA(elapsed time.Duration, processed, remaining int) int64 {
	if processed < 5 || remaining <= 0 {
		return 0
	}
	return int64(math.Ceil(elapsed.Seconds() * float64(remaining) / float64(processed)))
}

func (d *descriptionIndex) publish(key string, job *descriptionJob, status descriptionStatus) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.jobs[key] == job {
		job.status = status
	}
}

func descriptionVersion(fileVersion string) string { return description.Model + "/" + fileVersion }

func (d *descriptionIndex) photoRecords(ctx context.Context, key string) (map[string]descriptionRecord, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT path, version, coalesce(length(vector), 0) FROM photos WHERE library=?`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := make(map[string]descriptionRecord)
	for rows.Next() {
		var path string
		var record descriptionRecord
		if err = rows.Scan(&path, &record.version, &record.vectorBytes); err != nil {
			return nil, err
		}
		records[path] = record
	}
	return records, rows.Err()
}

func (d *descriptionIndex) removePhotos(ctx context.Context, key string, generation int64, stale []string) error {
	if len(stale) == 0 {
		return nil
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, path := range stale {
		if _, err = tx.ExecContext(ctx, `DELETE FROM photos WHERE library=? AND path=?
			AND EXISTS(SELECT 1 FROM settings WHERE library=? AND indexing=1 AND generation=?)`, key, path, key, generation); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *descriptionIndex) indexPhoto(ctx context.Context, h *handler, root *storage.Root, record *mediaRecord) ([]float32, bool, error) {
	file, before, err := openRegular(root, record.item.Path)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, false, nil
		case errors.Is(err, fs.ErrPermission):
			return nil, true, nil
		default:
			return nil, false, err
		}
	}
	defer file.Close()
	if !sameVersion(before, record.info) {
		return nil, false, nil
	}
	catalog, _ := root.Catalog()
	// Background decoding uses its own single worker so thumbnail requests keep both of their slots.
	renderContext, cancel := context.WithTimeout(ctx, 30*time.Second)
	jpeg := h.renderJPEG(renderContext, file, mediaFor(record.item.Path), 480, catalog)
	cancel()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	after, err := file.Stat()
	if err != nil || !sameVersion(before, after) {
		return nil, false, nil
	}
	if len(jpeg) == 0 {
		return nil, true, nil
	}
	vector, err := d.model.Image(ctx, jpeg)
	return vector, true, err
}

func (d *descriptionIndex) savePhoto(ctx context.Context, key string, generation int64, record *mediaRecord, vector []float32) error {
	var encoded []byte
	if vector != nil {
		if len(vector) != description.Dimensions {
			return fmt.Errorf("unexpected description vector length %d", len(vector))
		}
		encoded = make([]byte, 0, len(vector)*4)
		for _, value := range vector {
			encoded = binary.LittleEndian.AppendUint32(encoded, math.Float32bits(value))
		}
	}
	_, err := d.db.ExecContext(ctx, `INSERT INTO photos (library, path, version, vector)
		SELECT library, ?, ?, ? FROM settings WHERE library=? AND indexing=1 AND generation=?
		ON CONFLICT(library, path) DO UPDATE SET version=excluded.version, vector=excluded.vector`,
		record.item.Path, descriptionVersion(record.item.Version), encoded, key, generation)
	return err
}

func (d *descriptionIndex) rank(ctx context.Context, key string, snapshot *mediaSnapshot, filter mediaFilter, dates descriptionDates, query []float32) ([]datedMedia, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT path, version, vector FROM photos WHERE library=? AND vector IS NOT NULL`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type match struct {
		item  datedMedia
		score float32
	}
	var matches []match
	for rows.Next() {
		var path, version string
		var data []byte
		if err := rows.Scan(&path, &version, &data); err != nil {
			return nil, err
		}
		record := snapshot.records[path]
		if record == nil || version != descriptionVersion(record.item.Version) || !filter.matches(record.item) ||
			!dates.matches(record.item.Date) || len(data) != 4*len(query) {
			continue
		}
		var score float32
		for i, value := range query {
			score += value * math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:]))
		}
		if score >= 0.16 {
			matches = append(matches, match{record.item, score})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score == matches[j].score {
			return matches[i].item.Path < matches[j].item.Path
		}
		return matches[i].score > matches[j].score
	})
	items := make([]datedMedia, 0, min(len(matches), 60))
	for _, match := range matches[:cap(items)] {
		items = append(items, match.item)
	}
	return items, nil
}
