// Copyright © 2026 Jaime C. Acosta

package storage

import (
	"fmt"
	"io/fs"
	"syscall"
)

func fileChangeIdentity(info fs.FileInfo) string {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d:%d", stat.Dev, stat.Ino, stat.Ctimespec.Nano())
	}
	return ""
}
