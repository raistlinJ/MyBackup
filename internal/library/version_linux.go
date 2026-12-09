// Copyright © 2026 Jaime C. Acosta

package library

import (
	"io/fs"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func changeTime(info fs.FileInfo) int64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return stat.Ctim.Nano()
}

func creationTime(file *os.File, _ fs.FileInfo) *time.Time {
	if file==nil{return nil}
var stat unix.Statx_t
	if err := unix.Statx(int(file.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_BTIME, &stat); err != nil || stat.Mask&unix.STATX_BTIME == 0 {
		return nil
	}
	t := time.Unix(stat.Btime.Sec, int64(stat.Btime.Nsec)).UTC()
	return &t
}
