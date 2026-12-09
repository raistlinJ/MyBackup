// Copyright © 2026 Jaime C. Acosta

package library

import (
	"io/fs"
	"os"
	"syscall"
	"time"
)

func changeTime(info fs.FileInfo) int64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return stat.Ctimespec.Nano()
}

func creationTime(_ *os.File, info fs.FileInfo) *time.Time {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Birthtimespec == (syscall.Timespec{}) {
		return nil
	}
	t := time.Unix(stat.Birthtimespec.Sec, stat.Birthtimespec.Nsec).UTC()
	return &t
}
