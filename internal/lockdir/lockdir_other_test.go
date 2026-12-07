//go:build !unix

package lockdir

import (
	"strings"
	"testing"
)

// Without user ids there is no owner to check, so a missing user cache
// directory is an error naming what to set.
func TestDirFailsWithoutAUserCache(t *testing.T) {
	useCacheDir(t, noCache)
	if dir, err := Dir(); err == nil || !strings.Contains(err.Error(), "user cache directory") {
		t.Fatalf("want an error naming the user cache directory, got %q, %v", dir, err)
	}
}
