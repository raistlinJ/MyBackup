// Copyright © 2026 Jaime C. Acosta

//go:build !darwin && !linux

package mediainfo

import (
	"io/fs"
	"os"
	"time"
)

func storedAt(*os.File, fs.FileInfo) time.Time {
	return time.Time{}
}
