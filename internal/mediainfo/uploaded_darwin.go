// Copyright © 2026 Jaime C. Acosta

package mediainfo

import (
	"io/fs"
	"os"
	"syscall"
	"time"
)

func storedAt(_ *os.File, info fs.FileInfo) time.Time {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		if birth := stat.Birthtimespec; birth.Sec != 0 || birth.Nsec != 0 {
			created := time.Unix(birth.Sec, birth.Nsec)
			changed := time.Unix(stat.Ctimespec.Sec, stat.Ctimespec.Nsec)
			// APFS can move birth time back to a preserved modification time.
			if created.Equal(info.ModTime()) && changed.Sub(created) > time.Second {
				return changed
			}
			return created
		}
		if change := stat.Ctimespec; change.Sec != 0 || change.Nsec != 0 {
			return time.Unix(change.Sec, change.Nsec)
		}
	}
	return time.Time{}
}
