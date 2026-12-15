// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"fmt"
	"maps"
	"math"
)

type UploadLimits struct {
	PerFileMB      int64
	TotalMB        int64
	RemainingBytes int64
}

type UploadLimitError struct {
	LimitMB int64
	Total   bool
}

func (e *UploadLimitError) Error() string {
	if e.Total {
		return fmt.Sprintf("This upload would exceed the link’s %d MB total upload limit.", e.LimitMB)
	}
	return fmt.Sprintf("Uploads through this link are limited to %d MB per file.", e.LimitMB)
}

// Bound returns the tightest byte limit and the error to report when exceeded.
func (l UploadLimits) Bound() (int64, *UploadLimitError) {
	if l.TotalMB > 0 && (l.PerFileMB == 0 || l.RemainingBytes < l.PerFileMB*BytesPerMB) {
		return l.RemainingBytes, &UploadLimitError{LimitMB: l.TotalMB, Total: true}
	}
	if l.PerFileMB > 0 {
		return l.PerFileMB * BytesPerMB, &UploadLimitError{LimitMB: l.PerFileMB}
	}
	return math.MaxInt64, nil
}

func (s *Store) uploadLimits(entry record) UploadLimits {
	limits := UploadLimits{PerFileMB: entry.MaxUploadMB, TotalMB: entry.MaxTotalUploadMB}
	if limits.TotalMB > 0 {
		used := entry.UploadedBytes
		if entry.Kind == "collection" {
			used = s.folders[entry.FolderID].UploadedBytesByLink[entry.ID]
		}
		limits.RemainingBytes = max(0, limits.TotalMB*BytesPerMB-used)
	}
	return limits
}

func (s *Store) checkUploadSize(entry record, size int64) error {
	if size < 0 {
		return ErrInvalid
	}
	if bound, limitErr := s.uploadLimits(entry).Bound(); size > bound {
		return limitErr
	}
	return nil
}

func (s *Store) CheckUploadSize(id, secret string, size int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, _, ok := s.sessionRecord(id, secret)
	if !ok || entry.Mode != "write" {
		return ErrUnavailable
	}
	return s.checkUploadSize(entry, size)
}

// RecordFolderLinkUpload records the bytes of a successful direct-folder upload.
// Named shared folders record the bytes in the same write as their inbox entry.
func (s *Store) RecordFolderLinkUpload(id, secret string, size int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, _, ok := s.sessionRecord(id, secret)
	if !ok || entry.Kind != "folder" || entry.Mode != "write" {
		return false, ErrUnavailable
	}
	if err := s.checkUploadSize(entry, size); err != nil {
		return false, err
	}
	used := addUploadBytes(entry.UploadedBytes, size)
	if used == entry.UploadedBytes {
		return true, nil
	}
	entry.UploadedBytes = used
	updated := s.activeRecords(s.now())
	updated[id] = entry
	err := s.save(updated)
	return s.records[id].UploadedBytes == used, err
}

func addUploadBytes(previous, size int64) int64 {
	return previous + min(size, math.MaxInt64-previous)
}

func recordCollectionUpload(folder folderRecord, id string, size int64) map[string]int64 {
	bytesByLink := maps.Clone(folder.UploadedBytesByLink)
	if bytesByLink == nil {
		bytesByLink = make(map[string]int64)
	}
	bytesByLink[id] = addUploadBytes(bytesByLink[id], size)
	return bytesByLink
}
