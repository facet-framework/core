//go:build unix

package facet

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// surfaceMapLockKey identifies the mapping by the device and inode of its
// directory rather than by a path. Every route to that directory then takes
// the same lock: a symlink, a bind mount, and a case variant such as
// docs/Facets for docs/facets on a case-insensitive file system like APFS,
// where EvalSymlinks keeps the spelling it was given.
func surfaceMapLockKey(abs string) (string, error) {
	info, err := os.Stat(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return surfaceMapPathKey(abs), nil
	}
	return fmt.Sprintf("device %d inode %d file %s", st.Dev, st.Ino, filepath.Base(abs)), nil
}
