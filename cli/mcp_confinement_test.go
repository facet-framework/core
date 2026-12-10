// Fixtures below carry example @facet: tags.
// @facet-ignore-file

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

const confinedFeature = "schema_version: \"0.1\"\nid: app/main/ok\nlifecycle: active\nintent:\n  summary: A record.\n"

// confinedProject is a repository with one record and, beside it, a YAML file
// and a source file outside the repository that no tool may read.
func confinedProject(t *testing.T) (root, outside string) {
	t.Helper()
	root = t.TempDir()
	outside = t.TempDir()
	write(t, filepath.Join(root, "docs/facets/features/app/main/ok.yaml"), confinedFeature)
	write(t, filepath.Join(root, "notes.yaml"), "secret: in-repo-but-no-record\n")
	write(t, filepath.Join(outside, "loot.yaml"), "secret: outside-bytes\n")
	write(t, filepath.Join(outside, "loot.go"), "// @facet: leak/outside/file\npackage loot\n")
	return root, outside
}

func TestFeatureToolsRefuseIDsThatAreNotFeatureIDs(t *testing.T) {
	root, outside := confinedProject(t)
	set := facet.OpenSet(root)
	rel, err := filepath.Rel(filepath.Join(root, "docs/facets/features"), filepath.Join(outside, "loot"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"../../../notes", filepath.ToSlash(rel), "app/main/../../../../notes"} {
		if out, err := featureGet(set, getInput{ID: id, Full: true}); err == nil || !strings.Contains(err.Error(), "not a feature id") {
			t.Errorf("feature_get(%q) = %+v, %v; want a refusal", id, out, err)
		}
		if out, err := readFacet(set, readFacetInput{ID: id, Sections: []string{"secret"}}); err == nil || strings.Contains(out.Text, "secret") {
			t.Errorf("read_facet(%q) = %q, %v; want a refusal", id, out.Text, err)
		}
		if _, err := anchorList(set, anchorListInput{ID: id}); err == nil {
			t.Errorf("anchor_list(%q) answered", id)
		}
	}
	if out, err := featureGet(set, getInput{ID: "app/main/ok"}); err != nil || len(out.Records) != 1 {
		t.Fatalf("a canonical id stopped resolving: %+v, %v", out, err)
	}
}

func TestReadFacetRefusesARecordLinkedOutOfTheRepository(t *testing.T) {
	root, outside := confinedProject(t)
	link := filepath.Join(root, "docs/facets/features/app/main/leak.yaml")
	if err := os.Symlink(filepath.Join(outside, "loot.yaml"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	out, err := readFacet(facet.OpenSet(root), readFacetInput{ID: "app/main/leak", Sections: []string{"secret"}})
	if err == nil || strings.Contains(out.Text, "outside-bytes") {
		t.Fatalf("read_facet returned a file outside the repository: %q, %v", out.Text, err)
	}
}

func TestAnchorResolveReadsOnlyRegularFilesInsideTheRepository(t *testing.T) {
	root, outside := confinedProject(t)
	write(t, filepath.Join(root, "src/main.go"), "// @facet: app/main/ok\npackage main\n")
	set := facet.OpenSet(root)
	ctx := context.Background()

	if out, err := anchorResolve(ctx, set, resolveInput{Path: "src/main.go"}); err != nil || len(out.Features) != 1 {
		t.Fatalf("a source file inside the repository: %+v, %v", out, err)
	}
	if out, err := anchorResolve(ctx, set, resolveInput{Path: filepath.Join(root, "src", "main.go")}); err != nil || len(out.Features) != 1 {
		t.Fatalf("an absolute path inside the repository: %+v, %v", out, err)
	}
	rel, err := filepath.Rel(root, filepath.Join(outside, "loot.go"))
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{
		filepath.Join(outside, "loot.go"),
		filepath.ToSlash(rel),
		"",
		"src\\..\\..\\loot.go",
		"src",
	}
	if err := os.Symlink(filepath.Join(outside, "loot.go"), filepath.Join(root, "src", "linked.go")); err == nil {
		paths = append(paths, "src/linked.go")
	}
	for _, p := range paths {
		out, err := anchorResolve(ctx, set, resolveInput{Path: p})
		if err == nil {
			t.Errorf("anchor_resolve(%q) = %+v; want a refusal", p, out)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := anchorResolve(cancelled, set, resolveInput{Path: "src/main.go"}); err == nil {
		t.Error("anchor_resolve read a file for a cancelled call")
	}
}
