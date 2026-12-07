// Fixtures here write data-facet-ref attributes into markup files. Go files
// are not read for surfaces, and every @facet: tag in a fixture is split so
// this file anchors nothing.

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	facet "github.com/facet-framework/core/registry"
)

const paletteRecordYAML = "schema_version: \"0.1\"\nid: workspace/search/palette\nlifecycle: active\nintent:\n  summary: |\n    Opens a command palette so a reader can jump to any record by name.\ncontract:\n  scenarios:\n    - id: open-from-keyboard\n      statement: |\n        Given a page\n        Then the palette opens from the keyboard\n    - id: search-records\n      statement: |\n        Given the palette\n        Then records can be searched\nverification:\n  unit_tests:\n    - id: \"src/palette.test.ts::opens\"\n      proves:\n        - open-from-keyboard\n        - search-records\nlineage:\n  owner:\n    team: web\n  created_at: \"2026-09-11\"\n"

// surfaceRepo is a committed repository whose palette is implemented in one
// file and presented by markup in JSX, HTML and a Vue template.
func surfaceRepo(t *testing.T, vueRef string) string {
	t.Helper()
	root := adoptedRepo(t, "workspace/search/palette")
	write(t, filepath.Join(root, "docs/facets/features/workspace/search/palette.yaml"), paletteRecordYAML)
	write(t, filepath.Join(root, "src/palette.test.ts"), "export {};\n")
	write(t, filepath.Join(root, "src/palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const open = () => 1;\n")
	write(t, filepath.Join(root, "src/Palette.tsx"),
		"export function Palette() {\n  return (\n    <button data-facet-ref={\"workspace/search/palette#open-from-keyboard\"}>Open</button>\n  );\n}\n")
	write(t, filepath.Join(root, "public/index.html"),
		"<!doctype html>\n<html>\n<body>\n  <input data-facet-ref='workspace/search/palette#search-records'>\n</body>\n</html>\n")
	write(t, filepath.Join(root, "src/Results.vue"),
		"<template>\n  <ul>\n    <li :data-facet-ref=\"refFor(item)\" v-for=\"item in items\"></li>\n    <li data-facet-ref=\""+vueRef+"\"></li>\n  </ul>\n</template>\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "palette")
	return root
}

// With the real binary: a wrong reference is an error naming file and line, a
// correct one is no finding, and a dynamic Vue binding is left alone either
// way.
func TestLintReportsSurfaceRefsWithFileAndLine(t *testing.T) {
	broken := surfaceRepo(t, "workspace/search/palette#open-from-mouse")

	out, code := runFacet(t, broken, nil, "lint")
	if code != 1 {
		t.Fatalf("a wrong reference must fail the run, exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "error: src/Results.vue:4: data-facet-ref names scenario \"open-from-mouse\"") {
		t.Fatalf("the error must name file and line:\n%s", out)
	}

	raw, code := runFacet(t, broken, nil, "lint", "--json")
	if code != 1 {
		t.Fatalf("--json must fail the same way, exit %d:\n%s", code, raw)
	}
	var rep facet.Report
	if err := json.Unmarshal([]byte(raw), &rep); err != nil {
		t.Fatalf("lint --json is not a report: %v\n%s", err, raw)
	}
	var surface []facet.Finding
	for _, f := range rep.Findings {
		if f.Check == "surface-refs" {
			surface = append(surface, f)
		}
	}
	if len(surface) != 1 || surface[0].Path != "src/Results.vue" || surface[0].Line != 4 || surface[0].Severity != facet.SeverityError {
		t.Fatalf("want one surface-refs error at src/Results.vue:4, got %+v", surface)
	}

	fixed := surfaceRepo(t, "workspace/search/palette#search-records")
	if out, code := runFacet(t, fixed, nil, "lint"); code != 0 || strings.Contains(out, "surface-refs") || strings.Contains(out, "data-facet-ref") {
		t.Fatalf("correct references must lint clean, exit %d:\n%s", code, out)
	}
}

// The snapshot carries every surface with file, line, feature and scenarios,
// apart from the anchors, and --no-excerpts drops their source lines.
func TestSnapshotCarriesSurfaces(t *testing.T) {
	root := surfaceRepo(t, "workspace/search/palette#search-records")
	path := filepath.Join(t.TempDir(), "snapshot.json")
	if out, code := runFacet(t, root, nil, "snapshot", "--out", path); code != 0 {
		t.Fatalf("facet snapshot failed, exit %d:\n%s", code, out)
	}
	var env struct {
		Corpus struct {
			Scan struct {
				Anchors  map[string][]json.RawMessage `json:"anchors"`
				Surfaces []struct {
					Path      string   `json:"path"`
					Line      int      `json:"line"`
					Feature   string   `json:"feature"`
					Scenarios []string `json:"scenarios"`
					Excerpt   string   `json:"excerpt"`
				} `json:"surfaces"`
			} `json:"scan"`
		} `json:"corpus"`
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("snapshot is not JSON: %v", err)
	}
	type got struct {
		Path, Feature string
		Line          int
		Scenarios     []string
	}
	var surfaces []got
	for _, s := range env.Corpus.Scan.Surfaces {
		surfaces = append(surfaces, got{s.Path, s.Feature, s.Line, s.Scenarios})
		if !strings.Contains(s.Excerpt, "data-facet-ref") {
			t.Errorf("excerpt must quote the attribute line, got %q", s.Excerpt)
		}
	}
	want := []got{
		{"public/index.html", "workspace/search/palette", 4, []string{"search-records"}},
		{"src/Palette.tsx", "workspace/search/palette", 3, []string{"open-from-keyboard"}},
		{"src/Results.vue", "workspace/search/palette", 4, []string{"search-records"}},
	}
	if !reflect.DeepEqual(surfaces, want) {
		t.Fatalf("surfaces:\n got %+v\nwant %+v", surfaces, want)
	}
	if n := len(env.Corpus.Scan.Anchors["workspace/search/palette"]); n != 1 {
		t.Fatalf("surfaces must not join the anchors, got %d anchors", n)
	}

	if out, code := runFacet(t, root, nil, "snapshot", "--out", path, "--no-excerpts"); code != 0 {
		t.Fatalf("facet snapshot --no-excerpts failed, exit %d:\n%s", code, out)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "<input") || strings.Contains(string(raw), "<button") {
		t.Fatalf("--no-excerpts must drop the surface lines:\n%s", raw)
	}
}

// anchor_list answers where a feature is shown as well as where it is built.
func TestAnchorListIncludesSurfaces(t *testing.T) {
	root := surfaceRepo(t, "workspace/search/palette#search-records")
	out, err := anchorList(facet.OpenSet(root), anchorListInput{ID: "workspace/search/palette"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Anchors) != 1 || out.Anchors[0].Path != "src/palette.ts" {
		t.Fatalf("anchors must stay the comment anchors, got %+v", out.Anchors)
	}
	want := []surfaceRef{
		{Path: "public/index.html", Line: 4, Scenarios: []string{"search-records"}},
		{Path: "src/Palette.tsx", Line: 3, Scenarios: []string{"open-from-keyboard"}},
		{Path: "src/Results.vue", Line: 4, Scenarios: []string{"search-records"}},
	}
	if !reflect.DeepEqual(out.Surfaces, want) {
		t.Fatalf("surfaces:\n got %+v\nwant %+v", out.Surfaces, want)
	}
}

// Hover and go-to-definition treat a data-facet-ref value like an @facet:
// tag; references stays on tags, so rename never starts from a surface it
// could not rewrite.
func TestLSPResolvesSurfaceForHoverAndDefinitionOnly(t *testing.T) {
	srv, f := lspFixture(t)
	line := `<button data-facet-ref="payments/checkout/session#created">Pay</button>`
	path := filepath.Join(f.root, "src/Pay.tsx")
	write(t, path, line+"\n")
	raw := idPosition(t, pathToURI(path), line, "payments/checkout/session")

	if hover := srv.hover(raw); hover == nil {
		t.Fatal("hover on a surface must describe the feature")
	}
	loc, ok := srv.definition(raw).(location)
	if !ok || loc.URI != pathToURI(f.recordPath) {
		t.Fatalf("definition must open the record, got %#v", srv.definition(raw))
	}
	if refs := srv.references(referenceParamsJSON(t, pathToURI(path), line, "payments/checkout/session", false)); refs != nil {
		t.Fatalf("references must not start from a surface, got %#v", refs)
	}
}

func TestLSPUsesMarkupContextForSurfaces(t *testing.T) {
	srv, f := lspFixture(t)
	path := filepath.Join(f.root, "src/Pay.html")
	write(t, path, "<button data-facet-ref=\n  \"payments/checkout/session#created\">Pay</button>\n<p>data-facet-ref=\"payments/checkout/session\"</p>")
	uri := pathToURI(path)
	if id, ok := srv.readableIDAt(uri, position{Line: 1, Character: 6}); !ok || id != "payments/checkout/session" {
		t.Fatalf("multiline value should resolve, got %q, %t", id, ok)
	}
	if id, ok := srv.readableIDAt(uri, position{Line: 2, Character: 24}); ok {
		t.Fatalf("text should not resolve to a feature, got %q", id)
	}
}

func TestOpaqueSurfaceNavigationAndSnapshot(t *testing.T) {
	const token = "fref_3q2-7w8kQYKJc9tUEdXv7A"
	const feature = "workspace/search/palette"
	root := surfaceRepo(t, token)
	path := filepath.Join(root, "docs/facets", facet.SurfaceMapName)
	write(t, path, `{"version":1,"refs":{"`+token+`":"`+feature+`#search-records"}}`)
	regs := facet.OpenSet(root)
	out, err := anchorList(regs, anchorListInput{ID: feature})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Surfaces) != 3 || !reflect.DeepEqual(out.Surfaces[2], surfaceRef{
		Path: "src/Results.vue", Line: 4, Scenarios: []string{"search-records"},
	}) {
		t.Fatalf("expected mapped surface in feature navigation, got %+v", out.Surfaces)
	}

	srv := newLSPServer(regs)
	uri := pathToURI(filepath.Join(root, "src/Results.vue"))
	line := `    <li data-facet-ref="` + token + `"></li>`
	if got, ok := srv.readableIDAt(uri, position{Line: 3, Character: strings.Index(line, token)}); !ok || got != feature {
		t.Fatalf("mapped surface should navigate to %q, got %q, %t", feature, got, ok)
	}

	assertOpaqueSnapshot := func() {
		t.Helper()
		snapshotPath := filepath.Join(t.TempDir(), "surface-snapshot.json")
		if output, code := runFacet(t, root, nil, "snapshot", "--out", snapshotPath); code != 0 {
			t.Fatalf("snapshot failed with %d: %s", code, output)
		}
		raw, err := os.ReadFile(snapshotPath)
		if err != nil {
			t.Fatal(err)
		}
		var env struct {
			Corpus struct {
				Scan struct {
					Surfaces []struct {
						Token     string
						Feature   string
						Scenarios []string
					}
				}
			}
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), facet.SurfaceMapName) {
			t.Fatalf("the snapshot must not list the private mapping among the scanned files")
		}
		surfaces := env.Corpus.Scan.Surfaces
		if len(surfaces) != 3 || surfaces[2].Token != token || surfaces[2].Feature != "" || len(surfaces[2].Scenarios) != 0 {
			t.Fatalf("snapshot should preserve the token without its private target, got %+v", surfaces)
		}
	}
	assertOpaqueSnapshot()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	assertOpaqueSnapshot()
}

// An unreadable mapping leaves tokens unresolved in anchor_list, as in the
// editor, and says so, instead of failing the whole lookup.
func TestAnchorListNotesAnInvalidSurfaceMapping(t *testing.T) {
	const token = "fref_3q2-7w8kQYKJc9tUEdXv7A"
	const feature = "workspace/search/palette"
	root := surfaceRepo(t, token)
	write(t, filepath.Join(root, "docs/facets", facet.SurfaceMapName), `{"version":2,"refs":{}}`)
	regs := facet.OpenSet(root)
	out, err := anchorList(regs, anchorListInput{ID: feature})
	if err != nil {
		t.Fatalf("an invalid mapping must not fail anchor_list: %v", err)
	}
	if len(out.Anchors) == 0 || len(out.Surfaces) != 2 {
		t.Fatalf("anchors and readable surfaces must still be listed, got %+v", out)
	}
	if len(out.Notes) != 1 || !strings.Contains(out.Notes[0], facet.SurfaceMapName) || !strings.Contains(out.Notes[0], "unresolved") {
		t.Fatalf("want one note naming the unreadable mapping, got %q", out.Notes)
	}
	srv := newLSPServer(regs)
	uri := pathToURI(filepath.Join(root, "src/Results.vue"))
	line := `    <li data-facet-ref="` + token + `"></li>`
	if got, ok := srv.readableIDAt(uri, position{Line: 3, Character: strings.Index(line, token)}); ok {
		t.Fatalf("the editor must leave the token unresolved, got %q", got)
	}
}

// Two registries share packages/shared. A qualified surface belongs to the
// registry it names; an unqualified one in shared code naming the other
// registry's feature is that registry's to judge; a malformed value is
// reported once for the project, not once per registry.
func TestSurfacesAcrossRegistries(t *testing.T) {
	root := adoptedRepo(t, "shop/cart/checkout")
	os.RemoveAll(filepath.Join(root, "docs"))
	write(t, filepath.Join(root, ".facetrc.yaml"), "registries:\n  storefront:\n    records: apps/storefront/docs/facets\n    sources: [apps/storefront, packages/shared]\n  admin:\n    records: apps/admin/docs/facets\n    sources: [apps/admin, packages/shared]\n")
	record := func(dir, id, scenario string) {
		write(t, filepath.Join(root, "src/check.test.ts"), "export {};\n")
		write(t, filepath.Join(root, dir, "docs/facets/features", id+".yaml"),
			"schema_version: \"0.1\"\nid: "+id+"\nlifecycle: active\nintent:\n  summary: |\n    A feature of this product that the fixture needs.\ncontract:\n  scenarios:\n    - id: "+scenario+"\n      statement: |\n        Then it works\nverification:\n  unit_tests:\n    - id: \"src/check.test.ts::works\"\n      proves:\n        - "+scenario+"\nlineage:\n  owner:\n    team: web\n  created_at: \"2026-09-11\"\n")
	}
	record("apps/storefront", "shop/cart/checkout", "pay")
	record("apps/admin", "ops/users/ban", "ban")
	write(t, filepath.Join(root, "apps/storefront/src/checkout.ts"), "// @"+"facet: shop/cart/checkout\n// @facet-role: primary\nexport const pay = 1;\n")
	write(t, filepath.Join(root, "apps/admin/src/ban.ts"), "// @"+"facet: ops/users/ban\n// @facet-role: primary\nexport const ban = 1;\n")
	write(t, filepath.Join(root, "packages/shared/Nav.vue"), "<template>\n"+
		"  <a data-facet-ref=\"admin:ops/users/ban#ban\"></a>\n"+
		"  <a data-facet-ref=\"ops/users/ban#ban\"></a>\n"+
		"  <a data-facet-ref=\"shop/cart/checkout#pay\"></a>\n"+
		"  <a data-facet-ref=\"TODO\"></a>\n"+
		"</template>\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "two products")

	raw, code := runFacet(t, root, nil, "lint", "--json")
	if code != 1 {
		t.Fatalf("the malformed value must fail the run, exit %d:\n%s", code, raw)
	}
	var rep facet.Report
	if err := json.Unmarshal([]byte(raw), &rep); err != nil {
		t.Fatalf("lint --json is not a report: %v\n%s", err, raw)
	}
	var surface []facet.Finding
	for _, f := range rep.Findings {
		if f.Check == "surface-refs" {
			surface = append(surface, f)
		}
	}
	if len(surface) != 1 || surface[0].Line != 5 || surface[0].Path != "packages/shared/Nav.vue" {
		t.Fatalf("want only the malformed value, once, at packages/shared/Nav.vue:5; got %+v", surface)
	}

	type entry struct {
		Line    int
		Feature string
	}
	surfacesOf := func(registry string) []entry {
		path := filepath.Join(t.TempDir(), registry+".json")
		if out, code := runFacet(t, root, nil, "snapshot", "--registry", registry, "--out", path); code != 0 {
			t.Fatalf("snapshot %s failed, exit %d:\n%s", registry, code, out)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var env struct {
			Corpus struct {
				Scan struct {
					Surfaces []entry `json:"surfaces"`
				} `json:"scan"`
			} `json:"corpus"`
		}
		if err := json.Unmarshal(data, &env); err != nil {
			t.Fatal(err)
		}
		return env.Corpus.Scan.Surfaces
	}
	if got, want := surfacesOf("storefront"), []entry{{3, "ops/users/ban"}, {4, "shop/cart/checkout"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("storefront surfaces: got %+v want %+v", got, want)
	}
	if got, want := surfacesOf("admin"), []entry{{2, "ops/users/ban"}, {3, "ops/users/ban"}, {4, "shop/cart/checkout"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("admin surfaces: got %+v want %+v", got, want)
	}
}

// With the real binary: once the proves of a scenario is gone, the element
// naming it fails lint with file, line, feature and scenario.
func TestLintFailsOnSurfaceWithoutTestClaim(t *testing.T) {
	root := surfaceRepo(t, "workspace/search/palette#search-records")
	record := filepath.Join(root, "docs/facets/features/workspace/search/palette.yaml")
	body := strings.Replace(paletteRecordYAML, "        - search-records\n", "", 1)
	if body == paletteRecordYAML {
		t.Fatal("the fixture must drop one proves entry")
	}
	write(t, record, body)

	out, code := runFacet(t, root, nil, "lint")
	if code != 1 {
		t.Fatalf("an unsupported surface must fail the run, exit %d:\n%s", code, out)
	}
	for _, want := range []string{
		`error: public/index.html:4: data-facet-ref names scenario "search-records" of "workspace/search/palette", which no test claims through proves`,
		`error: src/Results.vue:4: data-facet-ref names scenario "search-records" of "workspace/search/palette"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "src/Palette.tsx") {
		t.Fatalf("the claimed scenario must stay clean:\n%s", out)
	}
}
