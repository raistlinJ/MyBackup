// Copyright © 2026 Jaime C. Acosta

package transfer

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"mybackup/internal/storage"
)

const indexJobRequest = "index-job-v1@mybackup"
const maxIndexJobs = 4

var jobIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type indexOwner struct {
	username  string
	workspace *storage.Workspace
}
type indexCommand struct {
	Action string `json:"action"`
	ID     string `json:"id"`
	Fresh  bool   `json:"fresh"`
}
type indexJobStatus struct {
	State      string `json:"state"`
	Found      int64  `json:"found"`
	Done       int64  `json:"done"`
	Bytes      int64  `json:"bytes"`
	TotalBytes int64  `json:"totalBytes"`
	File       string `json:"file"`
	Size       int64  `json:"size"`
	Message    string `json:"message,omitempty"`
}
type indexJob struct {
	id              string
	status          indexJobStatus
	cancel          context.CancelFunc
	updated         time.Time
	cancelledByUser bool
}

func (s *Server) handleIndexJob(req *ssh.Request, owner indexOwner) {
	if len(req.Payload) == 0 {
		req.Reply(true, nil)
		return
	}
	var command indexCommand
	if len(req.Payload) > 256 || json.Unmarshal(req.Payload, &command) != nil || !jobIDPattern.MatchString(command.ID) {
		req.Reply(false, nil)
		return
	}
	var status indexJobStatus
	if command.Action == "start" {
		// An accepted SSH session can overlap a password reset or account removal.
		active, err := s.workspace(owner.username)
		if err != nil || active != owner.workspace {
			status = indexJobStatus{State: "failed", Message: "Sign in again to start indexing."}
		}
	}
	if status.State == "" {
		status = s.indexCommand(owner, command)
	}
	data, err := json.Marshal(status)
	req.Reply(err == nil, data)
}

func (s *Server) indexCommand(owner indexOwner, command indexCommand) indexJobStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return indexJobStatus{State: "stopped", Message: "MyBackup Server is shutting down."}
	}
	current := s.indexJobs[owner]
	switch command.Action {
	case "status":
		if current != nil && current.id == command.ID {
			return current.status
		}
		return indexJobStatus{State: "missing"}
	case "cancel":
		if current != nil && current.id == command.ID {
			if current.cancel != nil {
				current.cancelledByUser = true
				current.cancel()
			}
			return current.status
		}
		return indexJobStatus{State: "missing"}
	case "start":
		if current != nil && current.id == command.ID && current.status.State != "stopped" {
			return current.status
		}
		if s.indexRunning >= maxIndexJobs || current != nil && current.cancel != nil {
			return indexJobStatus{State: "busy", Message: "An index rebuild is already running. Try again when it finishes."}
		}
	default:
		return indexJobStatus{State: "failed", Message: "Unknown index request."}
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	for key, job := range s.indexJobs {
		if job.cancel == nil && job.updated.Before(cutoff) {
			delete(s.indexJobs, key)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &indexJob{id: command.ID, status: indexJobStatus{State: "discovering"}, cancel: cancel}
	s.indexRunning++
	s.indexJobs[owner] = job
	s.done.Add(1)
	go func() {
		defer s.done.Done()
		update := func(status indexJobStatus) {
			s.mu.Lock()
			job.status = status
			s.mu.Unlock()
		}
		result, err := buildServerIndex(ctx, owner, command.Fresh, update)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.indexRunning--
		job.cancel = nil
		job.updated = time.Now()
		result.State = "complete"
		if err != nil && ctx.Err() != nil {
			result.State = "stopped"
			if job.cancelledByUser {
				result.State = "cancelled"
			}
		} else if err != nil {
			result.State = "failed"
			// The storage error can contain a host filesystem path.
			result.Message = "MyBackup Server could not finish indexing. Try again from Advanced."
		}
		job.status = result
		cancel()
	}()
	return job.status
}

// Write the same checksummed journal that standalone clients use. Keep
// the original index available until the completed scan is ready to publish.
func buildServerIndex(ctx context.Context, owner indexOwner, fresh bool, update func(indexJobStatus)) (indexJobStatus, error) {
	status := indexJobStatus{State: "discovering"}
	root, err := owner.workspace.Root.OpenRoot("files")
	if err != nil {
		return status, err
	}
	defer root.Close()
	user := sha256.Sum256([]byte(owner.username))
	index := fmt.Sprintf(".mybackup-index-v1-%x", user[:16])
	before, err := existingIndex(root, index)
	if err != nil {
		return status, err
	}
	var files []checksumFile
	tree := root.FS()
	err = fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if !fs.ValidPath(name) || storage.IsSFTPIndexMetadata(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || strings.HasPrefix(entry.Name(), ".mybackup-") && strings.HasSuffix(entry.Name(), ".partial") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files = append(files, checksumFile{"/" + name, info.Size(), info.ModTime().Unix()})
		status.Found++
		status.TotalBytes += info.Size()
		update(status)
		return nil
	})
	if err != nil {
		return status, err
	}
	temp := index + "-" + rand.Text() + ".partial"
	out, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return status, err
	}
	defer root.Remove(temp)
	defer out.Close()
	journal := bufio.NewWriter(out)
	buffer := make([]byte, 128<<10)
	source := filesystem{root: root, workspace: owner.workspace, handles: make(chan struct{}, 1)}
	status.State = "indexing"
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return status, err
		}
		name := strings.TrimPrefix(file.Path, "/")
		status.File, status.Size = path.Base(name), file.Size
		update(status)
		sum := source.indexChecksum(ctx, file, name, fresh, buffer)
		if sum == "" {
			if err = ctx.Err(); err != nil {
				return status, err
			}
			return status, errors.New("file unavailable during indexing")
		}
		record, err := json.Marshal(struct {
			Path     string `json:"path"`
			Size     int64  `json:"size"`
			Modified int64  `json:"modified"`
			SHA      string `json:"sha256"`
			FullScan bool   `json:"fullScan,omitempty"`
		}{name, file.Size, file.Modified, sum, i == 0})
		if err != nil {
			return status, err
		}
		if _, err = fmt.Fprintf(journal, "%x %s\n", sha256.Sum256(record), record); err != nil {
			return status, err
		}
		status.Done++
		status.Bytes += file.Size
	}
	status.State, status.File = "saving", ""
	update(status)
	if err = journal.Flush(); err != nil {
		return status, err
	}
	if info, err := out.Stat(); err != nil || info.Size() > 128<<20 {
		return status, errors.New("index exceeds supported size or cannot be read")
	}
	if err = out.Close(); err != nil {
		return status, err
	}
	return status, publishIndex(ctx, root, index, temp, before)
}

func existingIndex(root *storage.Root, name string) (fs.FileInfo, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	return info, err
}

func publishIndex(ctx context.Context, root *storage.Root, name, temp string, before fs.FileInfo) error {
	lock := name + ".lock"
	if err := acquireIndexLock(ctx, root, lock); err != nil {
		return err
	}
	defer root.Remove(lock)
	if err := ctx.Err(); err != nil {
		return err
	}
	current, err := existingIndex(root, name)
	if err != nil {
		return err
	}
	if (before == nil) != (current == nil) || before != nil && !storage.SameContentVersion(before, current) {
		return errors.New("index changed during rebuild")
	}
	if !root.IsRemote() || current == nil {
		return root.Rename(temp, name)
	}
	err = root.RemoteRename(temp, name, true)
	var status *sftp.StatusError
	if err == nil || !(errors.As(err, &status) && status.FxCode() == sftp.ErrSSHFxOpUnsupported || errors.Is(err, sftp.ErrSSHFxOpUnsupported)) {
		return err
	}
	previous := name + ".previous"
	if err = root.Remove(previous); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err = root.Rename(name, previous); err != nil {
		return err
	}
	if err = root.Rename(temp, name); err != nil {
		return errors.Join(err, root.Rename(previous, name))
	}
	_ = root.Remove(previous)
	return nil
}

func acquireIndexLock(ctx context.Context, root *storage.Root, name string) error {
	for attempt := 0; attempt < 12; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := root.Mkdir(name, 0700)
		if err == nil {
			return nil
		}
		info, statErr := root.Lstat(name)
		if statErr != nil || !info.IsDir() {
			return err
		}
		if attempt == 0 && info.ModTime().Before(time.Now().Add(-10*time.Minute)) {
			if err := root.Remove(name); err != nil {
				return err
			}
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return errors.New("index is busy")
}
