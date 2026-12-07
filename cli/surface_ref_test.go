package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/internal/lockdir"
	"github.com/facet-framework/core/registry"
)

// surfaceRefNew runs 'facet surface-ref new' in process and returns stdout,
// stderr and the error.
func surfaceRefNew(t *testing.T, root string, args ...string) (string, string, error) {
	t.Helper()
	// The lock of the mapping lives in the user cache; keep it in the test on
	// every platform.
	cache := t.TempDir()
	previous := lockdir.CacheDir
	lockdir.CacheDir = func() (string, error) { return cache, nil }
	t.Cleanup(func() { lockdir.CacheDir = previous })
	cmd := NewCommand(Options{})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"surface-ref", "new", "--root", root}, args...))
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

// The token the command prints is the one lint resolves through the mapping
// it wrote: placed on an element, it checks clean with the real binary.
func TestSurfaceRefNewIssuesATokenLintResolves(t *testing.T) {
	root := surfaceRepo(t, "workspace/search/palette#open-from-keyboard")
	stdout, stderr, err := surfaceRefNew(t, root, "workspace/search/palette#search-records")
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(stdout)
	if !facet.IsSurfaceToken(token) || !strings.Contains(stderr, "docs/facets/"+facet.SurfaceMapName) {
		t.Fatalf("want a token on stdout and the mapping on stderr, got %q / %q", stdout, stderr)
	}
	write(t, filepath.Join(root, "src/Results.vue"), "<template>\n  <ul>\n    <li data-facet-ref=\""+token+"\"></li>\n  </ul>\n</template>\n")
	if out, code := runFacet(t, root, nil, "lint"); code != 0 || strings.Contains(out, token) {
		t.Fatalf("a token issued for a claimed scenario must lint clean, exit %d:\n%s", code, out)
	}

	raw, _, err := surfaceRefNew(t, root, "workspace/search/palette#search-records", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var entry facet.SurfaceRefEntry
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		t.Fatalf("--json is not an entry: %v\n%s", err, raw)
	}
	if entry.Token == token || !facet.IsSurfaceToken(entry.Token) || entry.Target != "workspace/search/palette#search-records" {
		t.Fatalf("a second call must issue a new token for the same target, got %+v", entry)
	}
	mapping, err := facet.OpenSet(root).Primary().LoadSurfaceMap()
	if err != nil || len(mapping) != 2 {
		t.Fatalf("want both tokens in the mapping, got %v, %v", mapping, err)
	}
}

func TestSurfaceRefNewRejectsAnUnknownTarget(t *testing.T) {
	root := surfaceRepo(t, "workspace/search/palette#open-from-keyboard")
	for _, target := range []string{"workspace/search/palette#open-from-mouse", "workspace/search/nothing"} {
		if stdout, _, err := surfaceRefNew(t, root, target); err == nil || stdout != "" {
			t.Fatalf("%q must be rejected without a token, got %q, %v", target, stdout, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "docs/facets", facet.SurfaceMapName)); !os.IsNotExist(err) {
		t.Fatalf("a rejected target must not create the mapping: %v", err)
	}
}

// With several registries the mapping goes to the registry the flag, the
// prefix or the unique feature id names, and a contradiction is refused.
func TestSurfaceRefNewSelectsTheRegistry(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".facetrc.yaml"), "registries:\n  storefront:\n    records: apps/storefront/docs/facets\n    sources: [apps/storefront]\n  admin:\n    records: apps/admin/docs/facets\n    sources: [apps/admin]\n")
	record := func(dir, id string) {
		write(t, filepath.Join(root, dir, "docs/facets/features", id+".yaml"),
			"schema_version: \"0.1\"\nid: "+id+"\nlifecycle: active\ncontract:\n  scenarios:\n    - id: works\n      statement: |\n        Then it works\n")
	}
	record("apps/storefront", "shop/cart/checkout")
	record("apps/admin", "ops/users/ban")
	record("apps/admin", "shop/cart/checkout")

	mappingOf := func(dir string) map[string]string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, dir, "docs/facets", facet.SurfaceMapName))
		if err != nil {
			return nil
		}
		var doc struct{ Refs map[string]string }
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Refs
	}

	if _, _, err := surfaceRefNew(t, root, "ops/users/ban#works"); err != nil {
		t.Fatalf("a feature only one registry has selects it: %v", err)
	}
	if len(mappingOf("apps/admin")) != 1 || mappingOf("apps/storefront") != nil {
		t.Fatalf("the token must go to admin only: %v / %v", mappingOf("apps/admin"), mappingOf("apps/storefront"))
	}
	if _, _, err := surfaceRefNew(t, root, "shop/cart/checkout#works"); err == nil || !strings.Contains(err.Error(), "--registry") {
		t.Fatalf("a feature in two registries must ask for --registry, got %v", err)
	}
	if _, _, err := surfaceRefNew(t, root, "storefront:shop/cart/checkout#works"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := surfaceRefNew(t, root, "shop/cart/checkout#works", "--registry", "storefront"); err != nil {
		t.Fatal(err)
	}
	if refs := mappingOf("apps/storefront"); len(refs) != 2 {
		t.Fatalf("prefix and flag must both select storefront: %v", refs)
	}
	if _, _, err := surfaceRefNew(t, root, "admin:shop/cart/checkout#works", "--registry", "storefront"); err == nil || !strings.Contains(err.Error(), "disagree") {
		t.Fatalf("a prefix contradicting --registry must be refused, got %v", err)
	}
}

// After 'surface-ref new' and a commit, the records directory holds nothing
// the commit gate cannot compare, so a staged lint of the next change passes.
func TestSurfaceRefNewKeepsStagedLintClean(t *testing.T) {
	root := surfaceRepo(t, "workspace/search/palette#open-from-keyboard")
	stdout, _, err := surfaceRefNew(t, root, "  workspace/search/palette#search-records  ")
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(stdout)
	write(t, filepath.Join(root, "src/Results.vue"), "<template>\n  <ul>\n    <li data-facet-ref=\""+token+"\"></li>\n  </ul>\n</template>\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "opaque surface")
	entries, err := os.ReadDir(filepath.Join(root, "docs/facets"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "features" && e.Name() != facet.SurfaceMapName {
			t.Fatalf("surface-ref new left %s in the records directory", e.Name())
		}
	}
	if status := git(t, root, "status", "--porcelain", "--ignored"); strings.TrimSpace(status) != "" {
		t.Fatalf("the work tree must be clean after the commit, got:\n%s", status)
	}
	write(t, filepath.Join(root, "src/palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const open = () => 2;\n")
	git(t, root, "add", "src/palette.ts")
	if out, code := runFacet(t, root, nil, "lint", "--staged"); code != 0 {
		t.Fatalf("staged lint after surface-ref new must pass, exit %d:\n%s", code, out)
	}
}
