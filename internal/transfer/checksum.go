// Copyright © 2026 Jaime C. Acosta

package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"mybackup/internal/storage"
)

// An optional SSH request on the authenticated SFTP connection. An empty
// payload queries support. A path request returns the raw whole-file digest.
const checksumRequest = "sha256-v1@mybackup"
const checksumBatchRequest = "sha256-batch-v1@mybackup"

type checksumFile struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
}

type checksumBatch struct {
	Fresh bool           `json:"fresh"`
	Files []checksumFile `json:"files"`
}

func (s *Server) serveChecksumRequests(ctx context.Context, requests <-chan *ssh.Request, files *filesystem, username string) {
	for req := range requests {
		if req.Type == indexJobRequest && req.WantReply {
			s.handleIndexJob(req, indexOwner{username, files.workspace})
			continue
		}
		if (req.Type != checksumRequest && req.Type != checksumBatchRequest) || !req.WantReply {
			req.Reply(false, nil)
			continue
		}
		if len(req.Payload) == 0 {
			req.Reply(true, nil)
			continue
		}
		if req.Type == checksumBatchRequest {
			var batch checksumBatch
			if len(req.Payload) > 64<<10 || json.Unmarshal(req.Payload, &batch) != nil || len(batch.Files) > 128 {
				req.Reply(false, nil)
				continue
			}
			sums := files.batchChecksums(ctx, batch)
			payload, err := json.Marshal(sums)
			req.Reply(err == nil, payload)
			continue
		}
		var file struct{ Path string }
		if len(req.Payload) > 64<<10 || ssh.Unmarshal(req.Payload, &file) != nil || !strings.HasPrefix(file.Path, "/") {
			req.Reply(false, nil)
			continue
		}
		digest, err := files.checksum(ctx, file.Path)
		req.Reply(err == nil, digest)
	}
}

func (f *filesystem) checksum(ctx context.Context, name string) ([]byte, error) {
	handle, err := f.open(sftp.NewRequest("Get", name), 0, 0, false)
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	return hashFile(ctx, handle, make([]byte, 128<<10))
}

func (f *filesystem) batchChecksums(ctx context.Context, batch checksumBatch) []string {
	sums := make([]string, len(batch.Files))
	buffer := make([]byte, 128<<10)
	for i, file := range batch.Files {
		if ctx.Err() != nil {
			break
		}
		relative, valid := strings.CutPrefix(file.Path, "/")
		if !valid || !fs.ValidPath(relative) || relative == "." || strings.ContainsRune(relative, 0) {
			continue
		}
		sums[i] = f.indexChecksum(ctx, file, relative, batch.Fresh, buffer)
	}
	return sums
}

func (f *filesystem) indexChecksum(ctx context.Context, file checksumFile, relative string, fresh bool, buffer []byte) string {
	name, err := localName(relative)
	if err != nil {
		return ""
	}
	// Reject symlink ancestors, matching ordinary SFTP library traversal.
	for dir := path.Dir(relative); dir != "."; dir = path.Dir(dir) {
		local, err := localName(dir)
		if err != nil {
			return ""
		}
		info, err := f.stat(local)
		if err != nil || !info.IsDir() {
			return ""
		}
	}
	before, err := f.stat(name)
	if err != nil || !before.Mode().IsRegular() || before.Size() != file.Size || before.ModTime().Unix() != file.Modified {
		return ""
	}
	if !fresh {
		if sum := f.workspace.UploadHash(ctx, relative, before); sum != "" {
			return sum
		}
	}
	handle, err := f.open(sftp.NewRequest("Get", file.Path), 0, 0, false)
	if err != nil {
		return ""
	}
	defer handle.Close()
	opened, err := handle.Stat()
	if err != nil || !storage.SameContentVersion(before, opened) {
		return ""
	}
	digest, err := hashFile(ctx, handle, buffer)
	if err != nil {
		return ""
	}
	after, err := f.stat(name)
	if err != nil || !storage.SameContentVersion(opened, after) {
		return ""
	}
	return hex.EncodeToString(digest)
}

func hashFile(ctx context.Context, file io.Reader, buf []byte) ([]byte, error) {
	h := sha256.New()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := file.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			return h.Sum(nil), nil
		}
		if err != nil {
			return nil, err
		}
	}
}
