//go:build !unix

package lockdir

import (
	"errors"
	"os"
)

// fallbackDir refuses: without user ids there is no owner to check, and the
// temporary directory of a service account can be shared, so a run without a
// user cache directory (on Windows, %LocalAppData%) fails instead.
func fallbackDir() (string, error) {
	return "", errors.New("this platform has no private fallback in the temporary directory; set the user cache directory (on Windows, %LocalAppData%)")
}

// privateDir creates dir in the user cache, which belongs to the user.
func privateDir(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// OpenFile opens or creates the lock file at path.
func OpenFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
}
