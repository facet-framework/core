package facet

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func writeZip(t *testing.T, entries map[string][]byte, modes map[string]os.FileMode) string {
	t.Helper()
	zipPath := filepath.Join(t.TempDir(), "pkg.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, body := range entries {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if m, ok := modes[name]; ok {
			h.SetMode(m)
		} else {
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return zipPath
}

func TestStageZipEntriesRefusesEscapingNamesBeforeWriting(t *testing.T) {
	for _, name := range []string{"../evil.txt", "a/../../evil.txt", "/abs/evil.txt", "dir/../../../evil.txt"} {
		zipPath := writeZip(t, map[string][]byte{"plugin.json": []byte("{}"), name: []byte("x")}, nil)
		parent := t.TempDir()
		work := filepath.Join(parent, "work")
		if err := os.Mkdir(work, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := stageZipEntries(zipPath, work); err == nil {
			t.Fatalf("%q was accepted", name)
		}
		if _, err := os.Stat(filepath.Join(parent, "evil.txt")); err == nil {
			t.Fatalf("%q wrote outside the staging directory", name)
		}
	}
}

func TestSafeJoinStaysInsideTheDestination(t *testing.T) {
	dest := t.TempDir()
	for _, name := range []string{"..", "../x", "a/../../x", "/x", ""} {
		if _, err := safeJoin(dest, name); err == nil {
			t.Fatalf("%q was accepted", name)
		}
	}
	got, err := safeJoin(dest, "a/b.txt")
	if err != nil || got != filepath.Join(dest, "a", "b.txt") {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestSymlinkZipEntryIsRefusedWhenStaged(t *testing.T) {
	zipPath := writeZip(t, map[string][]byte{"plugin.json": []byte("{}"), "link": []byte("/etc/passwd")},
		map[string]os.FileMode{"link": os.ModeSymlink | 0o777})
	work := t.TempDir()
	if err := stageZipEntries(zipPath, work); err == nil {
		t.Fatal("a symlink entry was staged")
	}
	if _, err := os.Lstat(filepath.Join(work, "link")); err == nil {
		t.Fatal("a symlink entry was written")
	}
}

// A bad name anywhere in the archive must be refused up front: nothing is
// staged, not even the valid entries that precede it.
func TestStageZipEntriesStagesNothingWhenALaterEntryEscapes(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "pkg.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, name := range []string{"plugin.json", "plugin.js", "../evil.txt"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	work := t.TempDir()
	if err := stageZipEntries(zipPath, work); err == nil {
		t.Fatal("an archive with an escaping entry was staged")
	}
	left, err := os.ReadDir(work)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("valid entries were staged before the escaping one was refused: %d left", len(left))
	}
}
