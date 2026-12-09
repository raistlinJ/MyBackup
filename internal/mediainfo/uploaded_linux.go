// Copyright © 2026 Jaime C. Acosta

package mediainfo

import (
	"io/fs"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func storedAt(file *os.File, info fs.FileInfo) time.Time {
	var statx unix.Statx_t
	if file != nil {
		err := unix.Statx(int(file.Fd()), "", unix.AT_EMPTY_PATH|unix.AT_STATX_DONT_SYNC, unix.STATX_BTIME, &statx)
		if err == nil && statx.Mask&unix.STATX_BTIME != 0 {
			return time.Unix(statx.Btime.Sec, int64(statx.Btime.Nsec))
		}
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(int64(stat.Ctim.Sec), int64(stat.Ctim.Nsec))
	}
	return time.Time{}
}
