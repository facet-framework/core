//go:build unix

package lockdir

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// useTempDir replaces the temporary directory for one test and returns it.
func useTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	previous := tempDir
	tempDir = func() string { return dir }
	t.Cleanup(func() { tempDir = previous })
	return dir
}

// useUID makes the current user look like uid for one test.
func useUID(t *testing.T, uid int) {
	t.Helper()
	previous := getuid
	getuid = func() int { return uid }
	t.Cleanup(func() { getuid = previous })
}

// fallbackPath is where the directory of the current user goes without a
// user cache.
func fallbackPath(temp string) string {
	return filepath.Join(temp, "facet-locks-"+strconv.Itoa(getuid()))
}

// lockLocation is one of the two places Dir can put locks. setup prepares
// the test and returns the lock directory Dir must use.
type lockLocation struct {
	name  string
	setup func(t *testing.T) string
}

var lockLocations = []lockLocation{
	{"user cache", func(t *testing.T) string {
		cache := t.TempDir()
		useCacheDir(t, func() (string, error) { return cache, nil })
		if err := os.Mkdir(filepath.Join(cache, "facet"), 0o700); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(cache, "facet", "locks")
	}},
	{"fallback", func(t *testing.T) string {
		useCacheDir(t, noCache)
		return fallbackPath(useTempDir(t))
	}},
}

// modeOf returns the permission bits of path.
func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

// The user cache keeps locks private too: facet and facet/locks are created
// 0700, whatever the umask allows. The umask is process-wide; no test here
// runs in parallel.
func TestDirCreatesTheCacheLocksPrivate(t *testing.T) {
	cache := t.TempDir()
	useCacheDir(t, func() (string, error) { return cache, nil })
	old := syscall.Umask(0)
	dir, err := Dir()
	syscall.Umask(old)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(cache, "facet"), dir} {
		if perm := modeOf(t, path); perm != 0o700 {
			t.Fatalf("%s must be 0700, got %04o", path, perm)
		}
	}
}

// Without a user cache directory, the lock directory is a fresh directory of
// the current user in the temporary directory, 0700 and owned by that user,
// not a directory shared by all users.
func TestDirFallsBackToAPrivateTempDirectory(t *testing.T) {
	useCacheDir(t, noCache)
	temp := useTempDir(t)
	old := syscall.Umask(0)
	dir, err := Dir()
	syscall.Umask(old)
	if err != nil {
		t.Fatal(err)
	}
	if want := fallbackPath(temp); dir != want {
		t.Fatalf("want %s, got %s", want, dir)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("want a 0700 directory, got %v", info.Mode())
	}
	if uid := info.Sys().(*syscall.Stat_t).Uid; int(uid) != os.Getuid() {
		t.Fatalf("the directory must belong to user %d, got %d", os.Getuid(), uid)
	}
	// A second run reuses the directory it created.
	if again, err := Dir(); err != nil || again != dir {
		t.Fatalf("a second run must reuse %s, got %s, %v", dir, again, err)
	}
}

// An existing lock directory of the current user with a looser mode, such as
// 0755, is restricted to 0700 and used, in the user cache and in the fallback alike.
func TestDirRestrictsALooseLockDirectoryOfTheUser(t *testing.T) {
	for _, loc := range lockLocations {
		for _, mode := range []os.FileMode{0o777, 0o755, 0o770} {
			t.Run(loc.name+"/"+mode.String(), func(t *testing.T) {
				want := loc.setup(t)
				if err := os.Mkdir(want, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(want, mode); err != nil {
					t.Fatal(err)
				}
				dir, err := Dir()
				if err != nil || dir != want {
					t.Fatalf("want %s, got %q, %v", want, dir, err)
				}
				if perm := modeOf(t, dir); perm != 0o700 {
					t.Fatalf("want 0700, got %04o", perm)
				}
			})
		}
	}
}

// A lock directory that stays open to others after the attempt to restrict
// it is refused.
func TestDirRefusesALockDirectoryThatStaysOpen(t *testing.T) {
	for _, loc := range lockLocations {
		t.Run(loc.name, func(t *testing.T) {
			path := loc.setup(t)
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0o777); err != nil {
				t.Fatal(err)
			}
			previous := chmod
			chmod = func(string, os.FileMode) error { return nil }
			t.Cleanup(func() { chmod = previous })
			if dir, err := Dir(); err == nil || !strings.Contains(err.Error(), "still accessible") || !strings.Contains(err.Error(), path) {
				t.Fatalf("want an error naming %s, got %q, %v", path, dir, err)
			}
			chmod = func(string, os.FileMode) error { return errors.New("not permitted") }
			if dir, err := Dir(); err == nil || !strings.Contains(err.Error(), "cannot be restricted") || !strings.Contains(err.Error(), path) {
				t.Fatalf("want an error naming %s, got %q, %v", path, dir, err)
			}
		})
	}
}

// A lock directory that may have been planted by another user is refused
// with an error naming it, never used or repaired, in the user cache and in
// the fallback alike. A refused user cache does not fall back either.
func TestDirRefusesAnUnsafeLockDirectory(t *testing.T) {
	for _, loc := range lockLocations {
		for _, c := range []struct {
			name, message string
			plant         func(t *testing.T, path string)
		}{
			{"symlink", "symbolic link", func(t *testing.T, path string) {
				if err := os.Symlink(t.TempDir(), path); err != nil {
					t.Fatal(err)
				}
			}},
			{"regular file", "not a directory", func(t *testing.T, path string) {
				if err := os.WriteFile(path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}},
		} {
			t.Run(loc.name+"/"+c.name, func(t *testing.T) {
				path := loc.setup(t)
				c.plant(t, path)
				if dir, err := Dir(); err == nil || !strings.Contains(err.Error(), c.message) || !strings.Contains(err.Error(), path) {
					t.Fatalf("want an error naming %s and %q, got %q, %v", path, c.message, dir, err)
				}
			})
		}
	}
}

// A lock directory owned by another user is refused. The test cannot create
// a directory for another user without root, so it plays the other user: it
// creates the directory and then runs as a different user id.
func TestDirRefusesAForeignLockDirectory(t *testing.T) {
	for _, loc := range lockLocations {
		t.Run(loc.name, func(t *testing.T) {
			other := os.Getuid() + 1
			useUID(t, other)
			path := loc.setup(t)
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			if dir, err := Dir(); err == nil || !strings.Contains(err.Error(), "belongs to user") || !strings.Contains(err.Error(), path) {
				t.Fatalf("a directory of another user must be refused, got %q, %v", dir, err)
			}
		})
	}
}

// The parent of the lock directory must not let others swap the lock
// directory: writable by group or others is refused unless the sticky bit
// is set, as on /tmp.
func TestDirChecksTheParentOfTheLockDirectory(t *testing.T) {
	for _, loc := range lockLocations {
		t.Run(loc.name, func(t *testing.T) {
			parent := filepath.Dir(loc.setup(t))
			for _, mode := range []os.FileMode{0o777, 0o775, 0o757} {
				if err := os.Chmod(parent, mode); err != nil {
					t.Fatal(err)
				}
				if dir, err := Dir(); err == nil || !strings.Contains(err.Error(), "sticky bit") || !strings.Contains(err.Error(), parent) {
					t.Fatalf("mode %04o: want an error naming %s, got %q, %v", mode, parent, dir, err)
				}
			}
			if err := os.Chmod(parent, 0o777|os.ModeSticky); err != nil {
				t.Fatal(err)
			}
			if _, err := Dir(); err != nil {
				t.Fatalf("a sticky parent like /tmp must be accepted: %v", err)
			}
		})
	}
}

// The lock file is opened without following a symlink, so a symlink in its
// place is refused and its target is neither created nor opened.
func TestOpenFileRefusesASymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "elsewhere")
	path := filepath.Join(dir, "x.lock")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if file, err := OpenFile(path); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		if file != nil {
			file.Close()
		}
		t.Fatalf("want a symlink refused, got %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("the symlink target must not be created: %v", err)
	}
	file, err := OpenFile(filepath.Join(dir, "y.lock"))
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
}
