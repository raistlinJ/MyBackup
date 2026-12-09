// Copyright © 2026 Jaime C. Acosta

package library

import (
	"io/fs"
	"syscall"
)

func changeTime(info fs.FileInfo) int64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return stat.Ctimespec.Nano()
}
