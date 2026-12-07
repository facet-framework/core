package cli

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

// The Claude status line (bin/facet-statusline) and the Codex provider
// (statuslineLabel) must count the same records: an extension file belongs to
// its record and is no record.
func TestTheStatuslineScriptCountsWhatTheProviderCounts(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nextensions:\n  knowledge: [knowledge]\n")
	active := strings.Replace(statusRecord, "lifecycle: planned", "lifecycle: active", 1)
	write(t, filepath.Join(root, "docs/facets/features/demo/thing/widget.yaml"), active)
	write(t, filepath.Join(root, "docs/facets/features/demo/thing/gadget.yaml"),
		strings.NewReplacer("demo/thing/widget", "demo/thing/gadget").Replace(statusRecord))
	for _, id := range []string{"widget", "gadget"} {
		write(t, filepath.Join(root, "docs/facets/features/demo/thing/"+id+".knowledge.yaml"),
			"schema_version: \"0.1\"\nextends: demo/thing/"+id+"\nknowledge:\n  common_pitfalls:\n    question: What should readers know?\n    answer: Nothing.\n")
	}

	label := statuslineLabel(t.Context(), facet.OpenSet(root))
	if label == nil {
		t.Fatal("the provider reported no registry")
	}
	if want := "FACET 2 records · 1 active"; *label != want {
		t.Fatalf("provider = %q, want %q (fixture is wrong)", *label, want)
	}

	script := exec.Command("sh", filepath.Join(cliModuleRoot(t), "bin", "facet-statusline"))
	script.Stdin = strings.NewReader(`{"workspace":{"current_dir":"` + root + `"}}`)
	out, err := script.Output()
	if err != nil {
		t.Fatalf("bin/facet-statusline: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != *label {
		t.Fatalf("bin/facet-statusline = %q, provider = %q", got, *label)
	}
}
