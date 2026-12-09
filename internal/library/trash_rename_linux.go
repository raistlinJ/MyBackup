// Copyright © 2026 Jaime C. Acosta

package library

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameTrashFolder(from *os.File, source string, to *os.File, destination string) error {
	return unix.Renameat2(int(from.Fd()), source, int(to.Fd()), destination, unix.RENAME_NOREPLACE)
}
