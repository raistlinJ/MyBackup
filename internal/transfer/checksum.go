// Copyright © 2026 Jaime C. Acosta

package transfer

import (
	"context"
	"crypto/sha256"
	"io"
	"strings"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// An optional SSH request on the authenticated SFTP connection. An empty
// payload queries support. A path request returns the raw whole-file digest.
const checksumRequest = "sha256-v1@mybackup"

func serveChecksumRequests(ctx context.Context, requests <-chan *ssh.Request, files *filesystem) {
	for req := range requests {
		if req.Type != checksumRequest || !req.WantReply {
			req.Reply(false, nil)
			continue
		}
		if len(req.Payload) == 0 {
			req.Reply(true, nil)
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
	h := sha256.New()
	buf := make([]byte, 128<<10)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := handle.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			return h.Sum(nil), nil
		}
		if err != nil {
			return nil, err
		}
	}
}
