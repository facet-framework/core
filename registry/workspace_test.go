package facet

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceReadsMemberConfiguration(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ConfigName), "workspace:\n  product: {path: checkout, registry: web}\n  local: {path: .}\n")
	record(t, root, "docs/facets", "demo/run/start", "planned")
	writeFile(t, filepath.Join(root, "checkout", ConfigName), "registries:\n  web: {records: custom, sources: [src]}\n")
	record(t, root, "checkout/custom", "demo/run/start", "active")
	cfg, err := LoadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := cfg.WorkspaceRegistries()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Product != "local" || got[1].Registry.Name != "web" || got[1].Registry.RecordsDir != filepath.Join(root, "checkout", "custom") || got[1].Registry.Sources[0] != "src" {
		t.Fatalf("%+v", got)
	}
	cfg.Workspace["broken"] = WorkspaceMember{Path: "missing"}
	if _, err := cfg.WorkspaceRegistries(); err == nil || !strings.Contains(err.Error(), "broken (missing)") {
		t.Fatalf("unexpected error %v", err)
	}
}
