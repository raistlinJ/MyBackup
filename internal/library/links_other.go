// Copyright © 2026 Jaime C. Acosta

//go:build !unix

package library

import "io/fs"

func hardlinked(fs.FileInfo) bool {
	return false
}
