package safepath

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestLocalRel(t *testing.T) {
	for p, want := range map[string]bool{
		"docs/facets": true, ".": true, "./src/": true, "a/../b": false, `a\b`: false, "x..y": true,
		"": false, "..": false, "../x": false, "a/../../x": false, "/etc": false,
		`..\x`: false, `C:\x`: false, "c:/x": false, "x\x00": false,
	} {
		if got := LocalRel(p); got != want {
			t.Errorf("LocalRel(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestReadFileFollowsOnlyLinksThatStayInside(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "in.yaml"), []byte("in"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "out.yaml"), []byte("out"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "in.yaml"), filepath.Join(dir, "abs-in.yaml")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "out.yaml"), filepath.Join(dir, "abs-out.yaml")); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadFile(dir, filepath.Join(dir, "abs-in.yaml"), 10); err != nil || string(data) != "in" {
		t.Fatalf("link inside: %q, %v", data, err)
	}
	if _, err := ReadFile(dir, filepath.Join(dir, "abs-out.yaml"), 10); !errors.Is(err, ErrOutside) {
		t.Fatalf("link outside: %v", err)
	}
	if _, err := ReadFile(dir, filepath.Join(outside, "out.yaml"), 10); !errors.Is(err, ErrOutside) {
		t.Fatalf("path outside: %v", err)
	}
	if _, err := ReadFile(dir, filepath.Join(dir, "in.yaml"), 1); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("limit: %v", err)
	}
	if _, err := ReadFile(dir, dir, 10); err == nil {
		t.Fatal("the directory itself was read")
	}
	if _, err := ReadFile(dir, filepath.Join(dir, "missing.yaml"), 10); !os.IsNotExist(err) {
		t.Fatalf("missing file: %v", err)
	}
}

func TestNoSymlinksRefusesALinkInAnyComponent(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(dir, "a", "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := NoSymlinks(root, "a/real/missing/file.yaml"); err != nil {
		t.Fatalf("plain path refused: %v", err)
	}
	if err := NoSymlinks(root, "a/link/file.yaml"); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("linked component accepted: %v", err)
	}
	if err := NoSymlinks(root, "../x"); !errors.Is(err, ErrOutside) {
		t.Fatalf("parent path accepted: %v", err)
	}
}

// The runtime rule and the repositoryDir schema definition refuse the same
// values; the schema additionally refuses a leading or trailing slash.
func TestLocalRelAgreesWithTheSchema(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "schema", "facetrc.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs map[string]struct {
			Pattern string `json:"pattern"`
			Not     struct {
				Pattern string `json:"pattern"`
			} `json:"not"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	def := doc.Defs["repositoryDir"]
	allowed, refused := regexp.MustCompile(def.Pattern), regexp.MustCompile(def.Not.Pattern)
	for _, p := range []string{
		"docs/facets", "src", "a/b/c", "./src", "x..y", "a/..b", "..a/b",
		"..", "../x", "a/..", "a/../b", "src/../../x", `a\b`, `..\x`, "C:/x", "c:x",
	} {
		schema := allowed.MatchString(p) && !refused.MatchString(p)
		if got := LocalRel(p); got != schema {
			t.Errorf("%q: runtime %v, schema %v", p, got, schema)
		}
	}
}
