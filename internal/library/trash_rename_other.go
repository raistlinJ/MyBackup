// Copyright © 2026 Jaime C. Acosta

//go:build !darwin && !linux

package library

import (
	"errors"
	"os"
)

func renameTrashFolder(*os.File, string, *os.File, string) error {
	return errors.ErrUnsupported
}
