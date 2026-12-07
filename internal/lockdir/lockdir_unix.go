//go:build unix

package lockdir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// tempDir, getuid and chmod are seams for tests: a temporary directory per
// test, a user id other than the owner of a directory the test created, and
// a chmod that has no effect.
var (
	tempDir = os.TempDir
	getuid  = os.Getuid
	chmod   = os.Chmod
)

// fallbackDir is facet-locks-<uid> in the temporary directory.
func fallbackDir() (string, error) {
	return filepath.Join(tempDir(), "facet-locks-"+strconv.Itoa(getuid())), nil
}

// privateDir creates dir with mode 0700 when absent and makes sure only the
// current user can write it:
//   - its parent must not be writable by group or others unless it has the
//     sticky bit, as /tmp has; otherwise another user could swap dir after
//     the check;
//   - dir must be a real directory, not a symlink, owned by the current user;
//     anything else may have been planted by another user and is refused;
//   - a directory of the current user with a looser mode, such as 0755, is
//     restricted to 0700 and checked again.
func privateDir(dir string) (string, error) {
	parent := filepath.Dir(dir)
	info, err := os.Stat(parent)
	if err != nil {
		return "", fmt.Errorf("cannot inspect %s: %w", parent, err)
	}
	if info.Mode().Perm()&0o022 != 0 && info.Mode()&fs.ModeSticky == 0 {
		return "", fmt.Errorf("%s, the parent of the lock directory, is writable by other users and has no sticky bit (mode %04o); remove their write access", parent, info.Mode().Perm())
	}
	// Mkdir, not MkdirAll: Mkdir does not follow a symlink planted at dir
	// but fails with ErrExist, and the check below catches it.
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("cannot create the lock directory %s: %w", dir, err)
	}
	for tightened := false; ; tightened = true {
		perm, err := checkOwned(dir)
		if err != nil {
			return "", err
		}
		if perm&0o077 == 0 {
			return dir, nil
		}
		if tightened {
			return "", fmt.Errorf("the lock directory %s is still accessible to other users (mode %04o) after restricting it to 0700", dir, perm)
		}
		if err := chmod(dir, 0o700); err != nil {
			return "", fmt.Errorf("the lock directory %s is accessible to other users (mode %04o) and cannot be restricted to 0700: %w", dir, perm, err)
		}
	}
}

// checkOwned returns the permission bits of dir if it is a directory, not a
// symlink, owned by the current user.
func checkOwned(dir string) (fs.FileMode, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return 0, fmt.Errorf("cannot inspect the lock directory %s: %w", dir, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return 0, fmt.Errorf("the lock directory %s is a symbolic link; remove it", dir)
	}
	if !info.IsDir() {
		return 0, fmt.Errorf("the lock directory %s is not a directory; remove it", dir)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("cannot read the owner of the lock directory %s", dir)
	}
	if uid := getuid(); int(st.Uid) != uid {
		return 0, fmt.Errorf("the lock directory %s belongs to user %d, not to the current user %d; remove it", dir, st.Uid, uid)
	}
	return info.Mode().Perm(), nil
}

// OpenFile opens or creates the lock file at path. O_NOFOLLOW refuses a
// symlink in its place, so a lock never opens or creates a file elsewhere.
func OpenFile(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if errors.Is(err, syscall.ELOOP) {
		return nil, fmt.Errorf("the lock file %s is a symbolic link; remove it", path)
	}
	return file, err
}
