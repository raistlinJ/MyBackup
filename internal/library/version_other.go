// Copyright © 2026 Jaime C. Acosta

//go:build !linux && !darwin

package library

import (
	"io/fs"
	"os"
	"time"
)

func changeTime(fs.FileInfo) int64 {
	return 0
}

func creationTime(*os.File, fs.FileInfo) *time.Time { return nil }
