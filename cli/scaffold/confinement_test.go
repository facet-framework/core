package scaffold

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// victimTree is a directory outside the project that a committed link in the
// project points at; init must leave it as it was.
func victimTree(t *testing.T) (string, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workflows", "facet-lint.yml"), []byte("victim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, snapshot(t, dir)
}

func TestInitRefusesToWriteThroughALinkedScaffoldDirectory(t *testing.T) {
	for _, tc := range []struct {
		name, link string
		force      bool
	}{
		{"records parent", "docs", false},
		{"workflow parent", ".github", false},
		{"workflow parent with force", ".github", true},
		{"lint suite", "tools", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := emptyProject(t)
			victim, before := victimTree(t)
			if err := os.Symlink(victim, filepath.Join(dir, tc.link)); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			var out bytes.Buffer
			_, err := Run(Options{Root: dir, Force: tc.force, Out: &out})
			if err == nil || !strings.Contains(err.Error(), "symbolic link") {
				t.Fatalf("init wrote through the linked %s: %v\n%s", tc.link, err, out.String())
			}
			if got := snapshot(t, dir); len(got) != 4 {
				t.Fatalf("init wrote into the project before refusing: %v", keys(got))
			}
			if after := snapshot(t, victim); !equalTrees(before, after) {
				t.Fatalf("the linked tree changed:\nbefore %v\nafter  %v", keys(before), keys(after))
			}
		})
	}
}

func TestInitStillWritesIntoAProjectWithoutLinks(t *testing.T) {
	dir := emptyProject(t)
	res, _ := run(t, Options{Root: dir})
	if res.Written == 0 {
		t.Fatal("nothing written")
	}
	res, _ = run(t, Options{Root: dir, Force: true})
	if res.Written == 0 {
		t.Fatal("a forced run replaced nothing")
	}
}

func equalTrees(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
