package lockdir

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// useCacheDir replaces the user cache directory for one test.
func useCacheDir(t *testing.T, dir func() (string, error)) {
	t.Helper()
	previous := CacheDir
	CacheDir = dir
	t.Cleanup(func() { CacheDir = previous })
}

// With a user cache directory, locks live in facet/locks inside it.
func TestDirUsesTheUserCache(t *testing.T) {
	cache := t.TempDir()
	useCacheDir(t, func() (string, error) { return cache, nil })
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(cache, "facet", "locks"); dir != want {
		t.Fatalf("want %s, got %s", want, dir)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("the lock directory must exist: %v", err)
	}
}

// noCache stands for a user without a cache directory.
func noCache() (string, error) { return "", errors.New("no cache directory") }
