// @facet-ignore-file
package corpus

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	facet "github.com/facet-framework/core/registry"
)

func TestScopedCorpusUsesVerifiedConfigAndRootedReads(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "workspace")
	record := filepath.Join(path, "docs/facets/features/ops/jobs/process.yaml")
	fixture := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixture(record, "id: ops/jobs/process\n")
	source := filepath.Join(path, "job.go")
	fixture(source, "package job\n// @facet: ops/jobs/process\n")
	fixture(filepath.Join(path, ".facetignore"), ".venv/\n")
	fixture(filepath.Join(path, ".venv", "ignored.go"), "// @facet: ops/jobs/process\n")
	verified := []byte("records: docs/facets\n")
	fixture(facet.ConfigPath(path), "records: changed\n")
	outside := filepath.Join(parent, "outside.go")
	fixture(outside, "// @facet: ops/jobs/process\n// EXTERNAL_MARKER\n")
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	var config facet.Config
	if err := config.LoadScopedConfig(root, verified, "0.1.0"); err != nil {
		t.Fatal(err)
	}
	reg, err := config.Select("")
	if err != nil {
		t.Fatal(err)
	}
	swapped := false
	corpus, err := Build(reg, func(status Status) {
		if status.Phase != "enumerate" || status.Done == 0 || status.File != "" || swapped {
			return
		}
		swapped = true
		if err := os.Remove(source); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, source); err != nil {
			t.Skipf("symlink fixture unavailable: %v", err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !swapped || corpus.Facetrc != string(verified) || len(corpus.Records) != 1 {
		t.Fatalf("snapshot did not use the verified configuration: %+v", corpus)
	}
	encoded, err := json.Marshal(corpus)
	if err != nil || strings.Contains(string(encoded), "\"drift\":") {
		t.Fatalf("unmeasured drift must be omitted: %s (%v)", encoded, err)
	}
	if len(corpus.Scan.Anchors["ops/jobs/process"]) != 0 {
		t.Fatal("scan accepted an anchor from a replaced source or ignored directory")
	}
	for _, file := range corpus.Scan.UnanchoredFiles {
		if strings.Contains(file.Path, ".venv") || file.Path == "job.go" {
			t.Fatalf("ignored or replaced source was read: %+v", file)
		}
	}
}

func TestScopedCorpusRefusesReplacedRecord(t *testing.T) {
	rootPath := t.TempDir()
	features := filepath.Join(rootPath, "docs/facets/features")
	if err := os.MkdirAll(features, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	if err := os.WriteFile(outside, []byte("id: ops/jobs/process\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(features, "process.yaml")); err != nil {
		t.Skipf("symlink fixture unavailable: %v", err)
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	var cfg facet.Config
	if err := cfg.LoadScopedConfig(root, []byte("records: docs/facets\n"), "0.1.0"); err != nil {
		t.Fatal(err)
	}
	reg, err := cfg.Select("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(reg, nil); err == nil {
		t.Fatal("corpus loaded a record outside the workspace")
	}
	if _, err := reg.LoadFeatures(); err == nil {
		t.Fatal("record index path loaded a record outside the workspace")
	}
}

func TestScopedCorpusEnforcesReadBudgets(t *testing.T) {
	dir := t.TempDir()
	features := filepath.Join(dir, "docs/facets/features")
	if err := os.MkdirAll(features, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(features, "process.yaml"), []byte("id: ops/jobs/process\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "source.go"), []byte(strings.Repeat("x", 8192)), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var cfg facet.Config
	if err := cfg.LoadScopedConfig(root, []byte("records: docs/facets\n"), ""); err != nil {
		t.Fatal(err)
	}
	reg, err := cfg.Select("")
	if err != nil {
		t.Fatal(err)
	}
	for _, bound := range []facet.Registry{
		reg.ScopedBudget(t.Context(), 1024, 100)(reg),
		reg.ScopedBudget(t.Context(), 64<<10, 1)(reg),
	} {
		if _, err := Build(bound, nil); !errors.Is(err, facet.ErrScopedReadBudget) {
			t.Fatalf("expected budget error, got %v", err)
		}
	}
	bound := reg.ScopedBudget(t.Context(), 10<<10, 100)(reg)
	if _, err := Build(bound, nil); err != nil {
		t.Fatal(err)
	}
	if used := bound.ScopedReadUsage(); used < 8192 || used > 8300 {
		t.Fatalf("unexpected read total: %d", used)
	}
}
