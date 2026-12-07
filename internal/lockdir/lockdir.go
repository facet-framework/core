// @facet: registry/layout/surface-reference-tokens
// @facet-role: related

// Package lockdir places FACET's advisory lock files in a directory only the
// current user can write, so another local user can neither block a run by
// holding its lock file nor make the directory unusable for it.
package lockdir

import (
	"fmt"
	"os"
	"path/filepath"
)

// CacheDir is os.UserCacheDir. Tests in this module replace it to keep lock
// files out of the real user cache on every platform; XDG_CACHE_HOME alone
// redirects it only on Linux and the BSDs.
var CacheDir = os.UserCacheDir

// Dir returns the directory for lock files and creates it when absent:
// facet/locks in the user cache directory, else, on Unix, facet-locks-<uid>
// in the temporary directory. Either is checked by privateDir; a directory
// that fails the check is an error, not a reason to fall back, so a planted
// directory is reported instead of silently bypassed.
func Dir() (string, error) {
	cache, cacheErr := CacheDir()
	if cacheErr == nil {
		parent := filepath.Join(cache, "facet")
		if cacheErr = os.MkdirAll(parent, 0o700); cacheErr == nil {
			return privateDir(filepath.Join(parent, "locks"))
		}
	}
	dir, err := fallbackDir()
	if err != nil {
		return "", fmt.Errorf("no directory for lock files: no usable user cache directory (%v), and %w", cacheErr, err)
	}
	return privateDir(dir)
}
