// Copyright © 2026 Jaime C. Acosta

package storage

import (
	"encoding/hex"
	"strings"
)

// The SFTP client's per-library checksum index is infrastructure, including its staging files.
func IsSFTPIndexMetadata(name string) bool {
	const prefix = ".mybackup-index-v1-"
	first, _, _ := strings.Cut(name, "/")
	suffix, ok := strings.CutPrefix(first, prefix)
	if !ok || len(suffix) < 32 {
		return false
	}
	if _, err := hex.DecodeString(suffix[:32]); err != nil {
		return false
	}
	tail := suffix[32:]
	return tail == "" || tail == ".lock" || tail == ".previous" || (strings.HasPrefix(tail, "-") && strings.HasSuffix(tail, ".partial"))
}
