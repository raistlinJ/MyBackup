// Copyright © 2026 Jaime C. Acosta

//go:build !linux && !darwin

package storage

import "io/fs"

func fileChangeIdentity(fs.FileInfo) string { return "" }
