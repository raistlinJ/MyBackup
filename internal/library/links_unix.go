// Copyright © 2026 Jaime C. Acosta

//go:build unix

package library

import (
	"io/fs"
	"syscall"
)

func hardlinked(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink > 1
}
