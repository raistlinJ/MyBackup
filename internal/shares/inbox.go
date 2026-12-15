// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

type GuestUpload struct {
	ID         string    `json:"id"`
	Path       string    `json:"path"`
	UploadedAt time.Time `json:"uploadedAt"`
	Reviewed   bool      `json:"reviewed,omitempty"`
}

type guestUploadRecord struct {
	GuestUpload
	ReferencePath string `json:"referencePath"`
}

type InboxItem struct {
	GuestUpload
	FolderID   string `json:"folderId"`
	FolderName string `json:"folderName"`
}

func (s *Store) Inbox(userID string) []InboxItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]InboxItem, 0)
	for _, folder := range s.folders {
		if folder.OwnerID != userID || folder.RemovedAt != nil {
			continue
		}
		for _, upload := range folder.GuestUploads {
			items = append(items, InboxItem{upload.GuestUpload, folder.ID, folder.Name})
		}
	}
	slices.SortFunc(items, func(left, right InboxItem) int {
		if order := right.UploadedAt.Compare(left.UploadedAt); order != 0 {
			return order
		}
		return cmp.Compare(left.ID, right.ID)
	})
	return items
}

func (s *Store) ReviewGuestUpload(userID, folderID, uploadID string) (Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	folder, exists := s.folders[folderID]
	if !exists || folder.OwnerID != userID || folder.RemovedAt != nil {
		return Folder{}, ErrUnavailable
	}
	index := slices.IndexFunc(folder.GuestUploads, func(upload guestUploadRecord) bool {
		return upload.ID == uploadID
	})
	if index < 0 {
		return Folder{}, ErrUnavailable
	}
	if folder.GuestUploads[index].Reviewed {
		return folder.snapshot(), nil
	}
	folder.GuestUploads = slices.Clone(folder.GuestUploads)
	folder.GuestUploads[index].Reviewed = true
	return s.saveFolder(folder)
}

func validGuestUploads(uploads []guestUploadRecord, references map[string]bool) bool {
	ids := make(map[string]bool, len(uploads))
	paths := make(map[string]bool, len(uploads))
	for _, upload := range uploads {
		if !validHex(upload.ID, idBytes) || ids[upload.ID] || paths[upload.Path] || upload.UploadedAt.IsZero() ||
			!validReferencePath(upload.Path) || !references[upload.ReferencePath] ||
			(upload.Path != upload.ReferencePath && !strings.HasPrefix(upload.Path, upload.ReferencePath+"/")) {
			return false
		}
		ids[upload.ID] = true
		paths[upload.Path] = true
	}
	return true
}
