package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

// devPluginFolder writes an unpacked plugin working folder declaring tools.
func devPluginFolder(t *testing.T, id string, tools []string) string {
	t.Helper()
	src := t.TempDir()
	raw, err := json.Marshal(map[string]any{
		"id": id, "name": "Test Plugin", "version": "1.0.0",
		"api": 0, "entry": "plugin.js", "tools": tools,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plugin.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plugin.js"), []byte("export default function(){}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return src
}

// `plugin add --dev` keeps the user's grant beside the link, never inside the
// working folder, where whoever changes the folder could rewrite it.
func TestDevAddKeepsTheGrantOutOfTheWorkingFolder(t *testing.T) {
	work := devPluginFolder(t, "acme-notes", []string{"notes.read"})

	dir, _, err := runPluginAddCLI(t, "", work, "--dev", "--grant", "tools=notes.read")
	if err != nil {
		t.Fatalf("dev add failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "grants.json")); !os.IsNotExist(err) {
		t.Fatalf("the grant was written into the working folder: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "acme-notes.host-grants.json"))
	if err != nil {
		t.Fatalf("no grant beside the link: %v", err)
	}
	var g facet.Grant
	if err := json.Unmarshal(raw, &g); err != nil || len(g.Tools) != 1 || g.Tools[0] != "notes.read" {
		t.Fatalf("grant beside the link = %s (%v)", raw, err)
	}
	if err := facet.NewPluginBroker(dir).Allowed("acme-notes", "notes.read"); err != nil {
		t.Fatalf("the broker does not see the grant beside the link: %v", err)
	}

	// A grants.json the folder later carries itself grants nothing more.
	if err := os.WriteFile(filepath.Join(work, "grants.json"), []byte(`{"tools":["notes.read","notes.write"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	g, err = facet.NewPluginBroker(dir).Granted("acme-notes")
	if err != nil || len(g.Tools) != 1 {
		t.Fatalf("the working folder's grants.json was read: %v %v", g.Tools, err)
	}
}

// Replacing a --dev install with unchanged rights keeps the grant held beside
// the link.
func TestDevReplaceKeepsTheHostHeldGrant(t *testing.T) {
	work := devPluginFolder(t, "acme-notes", []string{"notes.read"})
	dir, _, err := runPluginAddCLI(t, "", work, "--dev", "--grant", "tools=notes.read")
	if err != nil {
		t.Fatal(err)
	}
	cmd := newPluginAddCmd()
	cmd.SetOut(&strings.Builder{})
	cmd.SetIn(strings.NewReader(""))
	cmd.SetArgs([]string{work, "--dev", "--replace"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("dev replace failed: %v", err)
	}
	if err := facet.NewPluginBroker(dir).Allowed("acme-notes", "notes.read"); err != nil {
		t.Fatalf("the grant did not survive a dev replace: %v", err)
	}
}

func runPluginCmd(t *testing.T, cmdName string, args ...string) error {
	t.Helper()
	var c = newPluginRemoveCmd()
	if cmdName == "update" {
		c = newPluginUpdateCmd()
	}
	c.SetOut(&strings.Builder{})
	c.SetErr(&strings.Builder{})
	c.SetArgs(args)
	return c.Execute()
}

// `plugin remove` and `plugin update` take only a plugin id. "." and ".."
// must never reach the store or its parent.
func TestRemoveAndUpdateRefuseDotSegments(t *testing.T) {
	parent := t.TempDir()
	store := filepath.Join(parent, "plugins")
	if err := os.MkdirAll(filepath.Join(store, "acme-notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FACET_PLUGINS_DIR", store)
	for _, id := range []string{".", ".."} {
		if err := runPluginCmd(t, "remove", id); err == nil {
			t.Fatalf("remove %q was accepted", id)
		}
		if err := runPluginCmd(t, "update", id); err == nil {
			t.Fatalf("update %q was accepted", id)
		}
	}
	if _, err := os.Stat(filepath.Join(store, "acme-notes")); err != nil {
		t.Fatalf("a refused remove deleted the store: %v", err)
	}
	if err := runPluginCmd(t, "remove", "acme-notes"); err != nil {
		t.Fatalf("removing an installed plugin failed: %v", err)
	}
	if err := runPluginCmd(t, "remove", "acme-notes"); err == nil || !strings.Contains(err.Error(), "is not installed") {
		t.Fatalf("removing a missing plugin did not say so: %v", err)
	}
}
