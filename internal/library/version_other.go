//go:build !linux && !darwin

package library

import "io/fs"

func changeTime(fs.FileInfo) int64 {
	return 0
}
