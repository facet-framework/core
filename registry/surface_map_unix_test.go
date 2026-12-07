//go:build !windows

package facet

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A new mapping is 0644 whatever the umask, and a rewrite keeps the mode the
// owner gave the file. The umask is process-wide; no test here runs in parallel.
func TestAddSurfaceRefKeepsTheFileMode(t *testing.T) {
	reg := surfaceRefRegistry(t)
	old := syscall.Umask(0o077)
	_, err := reg.AddSurfaceRef("workspace/search/palette#search-records", nil)
	syscall.Umask(old)
	if err != nil {
		t.Fatal(err)
	}
	modeOf := func() os.FileMode {
		t.Helper()
		info, err := os.Stat(reg.SurfaceMapPath())
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	if got := modeOf(); got != 0o644 {
		t.Fatalf("a new mapping must be 0644 like other registry files, got %o", got)
	}
	if err := os.Chmod(reg.SurfaceMapPath(), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.AddSurfaceRef("workspace/search/palette#search-records", nil); err != nil {
		t.Fatal(err)
	}
	if got := modeOf(); got != 0o640 {
		t.Fatalf("a rewrite must keep the existing mode 0640, got %o", got)
	}
}

// The lock follows the directory, not the spelling of its path: after the
// records directory is renamed, the mapping in it still takes the same lock.
// A path-based key would differ, and on a case-insensitive file system such
// as APFS so would docs/Facets and docs/facets.
func TestSurfaceMapLockFollowsTheDirectoryNotItsPath(t *testing.T) {
	isolateLockCache(t)
	root := t.TempDir()
	before := filepath.Join(root, "facets")
	if err := os.Mkdir(before, 0o755); err != nil {
		t.Fatal(err)
	}
	first, err := surfaceMapLockPath(filepath.Join(before, SurfaceMapName))
	if err != nil {
		t.Fatal(err)
	}
	after := filepath.Join(root, "renamed")
	if err := os.Rename(before, after); err != nil {
		t.Fatal(err)
	}
	second, err := surfaceMapLockPath(filepath.Join(after, SurfaceMapName))
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("one directory must take one lock, got %s and %s", first, second)
	}
	// A different directory still takes a different lock.
	other := filepath.Join(root, "other")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	third, err := surfaceMapLockPath(filepath.Join(other, SurfaceMapName))
	if err != nil {
		t.Fatal(err)
	}
	if third == first {
		t.Fatalf("two directories must not share a lock: %s", third)
	}
}

// A symlink planted where the lock file goes is refused, not followed: the
// addition fails, writes no mapping and creates no file at the target.
func TestAddSurfaceRefRefusesASymlinkedLockFile(t *testing.T) {
	reg := surfaceRefRegistry(t)
	lock, err := surfaceMapLockPath(reg.SurfaceMapPath())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(target, lock); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.AddSurfaceRef("workspace/search/palette#search-records", nil); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("want the symlinked lock file refused, got %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("the symlink target must not be created: %v", err)
	}
	if _, err := os.Lstat(reg.SurfaceMapPath()); !os.IsNotExist(err) {
		t.Fatalf("no mapping may be written: %v", err)
	}
}
