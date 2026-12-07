// Fixtures here write data-facet-ref attributes into markup files. Go files
// are not read for surfaces, and every @facet: tag in a fixture is split so
// this file anchors nothing.

package facet

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// paletteContract declares the scenarios the surface fixtures below refer to.
const paletteContract = `    - id: open-from-keyboard
      statement: |
        Then the palette opens from the keyboard
    - id: search-records
      statement: |
        Then records can be searched
`

// provenRecord writes an active record declaring paletteContract and a unit
// test claiming each of the named scenarios through proves.
func provenRecord(t *testing.T, root, id string, proves ...string) {
	t.Helper()
	body := "schema_version: \"0.1\"\nid: " + id + "\nlifecycle: active\ncontract:\n  scenarios:\n" + paletteContract
	if len(proves) > 0 {
		writeFile(t, filepath.Join(root, "src", "palette_test.go"), "package src\n")
		body += "verification:\n  unit_tests:\n    - id: \"src/palette_test.go::TestPalette\"\n      proves:\n"
		for _, sc := range proves {
			body += "        - " + sc + "\n"
		}
	}
	writeFile(t, filepath.Join(root, "docs", "facets", "features", filepath.FromSlash(id)+".yaml"), body)
}

type surfaceWant struct {
	registry, id string
	scenarios    []string
	line         int
}

func surfacesOf(refs []SurfaceRef) []surfaceWant {
	out := make([]surfaceWant, 0, len(refs))
	for _, r := range refs {
		out = append(out, surfaceWant{registry: r.Registry, id: r.ID, scenarios: r.Scenarios, line: r.Line})
	}
	return out
}

// Every static form a template language writes the attribute in is read, with
// the line it stands on, and the value is split by the grammar.
func TestScanSurfaceContentReadsJSXHTMLAndVue(t *testing.T) {
	cases := []struct {
		name, path, body string
		want             []surfaceWant
	}{
		{
			name: "jsx double-quoted",
			path: "src/Palette.tsx",
			body: "export function Palette() {\n  return <button data-facet-ref=\"workspace/search/palette#open-from-keyboard,search-records\">Go</button>;\n}\n",
			want: []surfaceWant{{"", "workspace/search/palette", []string{"open-from-keyboard", "search-records"}, 2}},
		},
		{
			name: "jsx string literal in braces",
			path: "src/Palette.jsx",
			body: "const a = <div\n  data-facet-ref={\"workspace/search/palette#open-from-keyboard\"}\n/>;\nconst b = <div data-facet-ref={ 'workspace/search/palette' } />;\n",
			want: []surfaceWant{
				{"", "workspace/search/palette", []string{"open-from-keyboard"}, 2},
				{"", "workspace/search/palette", []string{}, 4},
			},
		},
		{
			name: "html single-quoted with registry and spaces after commas",
			path: "public/index.html",
			body: "<html>\n<body>\n<nav data-facet-ref='web:workspace/search/palette#open-from-keyboard, search-records'></nav>\n</body>\n</html>\n",
			want: []surfaceWant{{"web", "workspace/search/palette", []string{"open-from-keyboard", "search-records"}, 3}},
		},
		{
			name: "vue template, two on one line",
			path: "src/Palette.vue",
			body: "<template>\n  <span data-facet-ref=\"workspace/search/palette#open-from-keyboard\"></span><i data-facet-ref=\"workspace/search/palette#search-records\" />\n</template>\n",
			want: []surfaceWant{
				{"", "workspace/search/palette", []string{"open-from-keyboard"}, 2},
				{"", "workspace/search/palette", []string{"search-records"}, 2},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := surfacesOf(ScanSurfaceContent(c.path, []byte(c.body)))
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestScanSurfaceContentRequiresAnOpeningTag(t *testing.T) {
	body := strings.Join([]string{
		`<p>Example: data-facet-ref="missing/feature/id"</p>`,
		`<p title='data-facet-ref="missing/feature/id"'>Example</p>`,
		`<script>const text = '<p data-facet-ref="missing/feature/id">';</script>`,
		`<nav data-facet-ref =`,
		`  "web:workspace/search/palette#open-from-keyboard">Go</nav>`,
	}, "\n")
	refs := ScanSurfaceContent("public/index.html", []byte(body))
	want := []surfaceWant{{"web", "workspace/search/palette", []string{"open-from-keyboard"}, 4}}
	if got := surfacesOf(refs); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if refs[0].Excerpt != `<nav data-facet-ref =` {
		t.Fatalf("excerpt should report the attribute line, got %q", refs[0].Excerpt)
	}
}

func TestScanSurfaceContentDistinguishesJSXFromJavaScript(t *testing.T) {
	body := strings.Join([]string{
		`const demo = '<p data-facet-ref="missing/feature/id">example</p>';`,
		"const template = `<p data-facet-ref=\"missing/feature/id\">example</p>`;",
		`const x = <Widget icon={<span data-facet-ref="ui/icons/nested" />} />;`,
		`const y = <Title><span data-facet-ref="ui/icons/title" /></Title>;`,
		`const z = <><Field valid={/[{]/.test(value)} /><span data-facet-ref="ui/icons/after-regex" /></>;`,
		`const view = <><Field onClick={() => { /* it's clicked } */ run() }} /><span data-facet-ref="ui/icons/after-comment" /></>;`,
		"const expression = `${<span data-facet-ref=\"ui/icons/interpolation\" />} `;",
		`const typed = <Select<Option<Array<string>>, (value: string) => boolean> data-facet-ref="ui/icons/typed" />;`,
		`export default <button data-facet-ref="ui/icons/default-export" />;`,
	}, "\n")
	want := []surfaceWant{
		{"", "ui/icons/nested", []string{}, 3},
		{"", "ui/icons/title", []string{}, 4},
		{"", "ui/icons/after-regex", []string{}, 5},
		{"", "ui/icons/after-comment", []string{}, 6},
		{"", "ui/icons/interpolation", []string{}, 7},
		{"", "ui/icons/typed", []string{}, 8},
		{"", "ui/icons/default-export", []string{}, 9},
	}
	if got := surfacesOf(ScanSurfaceContent("Panel.tsx", []byte(body))); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for _, ref := range want {
		line := strings.Split(body, "\n")[ref.line-1]
		if id, ok := SurfaceIDInDocument("Panel.tsx", body, ref.line-1, strings.Index(line, ref.id)); !ok || id != ref.id {
			t.Errorf("editor lookup for %q got %q, %t", ref.id, id, ok)
		}
	}
	line, _, _ := strings.Cut(body, "\n")
	if id, ok := SurfaceIDInDocument("Panel.tsx", body, 0, strings.Index(line, "missing/feature/id")); ok {
		t.Errorf("editor lookup resolved a string literal as %q", id)
	}
}

// A value written as an expression is resolved at render time; the scanner
// cannot say what it names and must neither invent a reference nor report one.
func TestScanSurfaceContentSkipsExpressions(t *testing.T) {
	body := strings.Join([]string{
		`<button data-facet-ref={ref}>`,                     // JSX expression
		"<button data-facet-ref={`workspace/a/b#${s}`}>",    // JSX template literal
		`<span :data-facet-ref="refFor(item)"></span>`,      // Vue binding
		`<span v-bind:data-facet-ref="ref"></span>`,         // Vue long binding
		`<span [attr.data-facet-ref]="ref"></span>`,         // Angular binding
		`<span data-facet-ref="{ref}"></span>`,              // Svelte interpolation
		`<span data-facet-ref="{{ ref }}"></span>`,          // mustache
		`<span data-facet-ref="<%= ref %>"></span>`,         // ERB
		`<span x-data-facet-ref="workspace/a/b"></span>`,    // another attribute
		`expect(el).toHaveAttribute('data-facet-ref', 'x')`, // a test assertion
	}, "\n")
	if got := ScanSurfaceContent("src/App.tsx", []byte(body)); len(got) != 0 {
		t.Fatalf("expressions must be skipped, got %+v", got)
	}
}

// A static value outside the grammar is kept with an empty id, so lint can
// name it instead of it vanishing.
func TestScanSurfaceContentKeepsMalformedStaticValues(t *testing.T) {
	body := "<a data-facet-ref=\"Workspace/Search\"></a>\n<a data-facet-ref=\"workspace/search/palette#\"></a>\n<a data-facet-ref=\"\"></a>\n"
	got := ScanSurfaceContent("index.html", []byte(body))
	if len(got) != 3 {
		t.Fatalf("want three malformed references, got %+v", got)
	}
	for _, r := range got {
		if !r.Malformed() {
			t.Errorf("%q must be malformed, got id %q", r.Raw, r.ID)
		}
	}
}

// Prose and opted-out files show the syntax; they never reference anything.
func TestScanSurfaceContentHonoursProseAndOptOut(t *testing.T) {
	ref := "<b data-facet-ref=\"workspace/search/palette\"></b>\n"
	if got := ScanSurfaceContent("docs/guide.md", []byte(ref)); len(got) != 0 {
		t.Errorf("prose must carry no references, got %+v", got)
	}
	optOut := "<!-- @facet-ignore" + "-file -->\n" + ref
	if got := ScanSurfaceContent("index.html", []byte(optOut)); len(got) != 0 {
		t.Errorf("an opted-out file must carry no references, got %+v", got)
	}
}

// A file carrying only the attribute and no @facet: tag passes the scan's
// prefilter, and its reference is not an anchor.
func TestScanSurfacesFindsMarkupWithoutAnchors(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "src", "Palette.tsx"),
		"export const P = () => <button data-facet-ref=\"workspace/search/palette#open-from-keyboard\" />;\n")

	anchors, surfaces, files, err := ScanWithSurfaces(root, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(anchors) != 0 {
		t.Fatalf("a surface must not become an anchor, got %+v", anchors)
	}
	if len(surfaces) != 1 || surfaces[0].ID != "workspace/search/palette" || surfaces[0].Line != 1 {
		t.Fatalf("want the one surface, got %+v", surfaces)
	}
	if len(files) != 1 || files[0].Anchored {
		t.Fatalf("a file with only a surface is not anchored, got %+v", files)
	}
	again, err := ScanSurfaces(root, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, surfaces) {
		t.Fatalf("ScanSurfaces and ScanWithSurfaces disagree: %+v vs %+v", again, surfaces)
	}
}

// The large-file path reads surfaces from the head, like anchors.
func TestScanSurfacesReadsLargeFileHead(t *testing.T) {
	old := scanWholeFileLimit
	scanWholeFileLimit = 16
	t.Cleanup(func() { scanWholeFileLimit = old })

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "index.html"),
		"<p>\n<b data-facet-ref=\"workspace/search/palette#search-records\"></b>\n</p>\n")
	got, err := ScanSurfaces(root, ScanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Line != 2 {
		t.Fatalf("want the surface on line 2, got %+v", got)
	}
}

func TestSurfaceIDAtCoversTheAttribute(t *testing.T) {
	line := `  <button data-facet-ref="web:workspace/search/palette#open-from-keyboard">`
	at := strings.Index(line, "palette")
	if id, ok := SurfaceIDAt(line, at); !ok || id != "web:workspace/search/palette" {
		t.Fatalf("got %q, %v", id, ok)
	}
	if _, ok := SurfaceIDAt(line, len(line)); ok {
		t.Fatal("a column after the attribute must not resolve")
	}
	if _, ok := SurfaceIDAt(`<b :data-facet-ref="x">`, 5); ok {
		t.Fatal("a binding must not resolve")
	}
}

// --- surface-refs lint ---

func surfaceFindings(t *testing.T, root string) []Finding {
	t.Helper()
	rep := lintProject(t, root)
	return append(findings(rep, "surface-refs"), findings(rep, CheckSurfaceRefsTested)...)
}

// A correct reference to a declared feature and its scenarios is no finding.
func TestSurfaceRefsCleanForDeclaredScenarios(t *testing.T) {
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette", "open-from-keyboard", "search-records")
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "src", "Palette.tsx"),
		"export const P = () => <button data-facet-ref=\"workspace/search/palette#open-from-keyboard,search-records\" />;\n")

	if got := surfaceFindings(t, root); len(got) != 0 {
		t.Fatalf("a correct reference must be clean, got %+v", got)
	}
}

// An unknown scenario and an unknown feature are errors naming file and line.
func TestSurfaceRefsReportsUnknownFeatureAndScenarioWithLine(t *testing.T) {
	root := project(t, "")
	scenarioRecord(t, root, "workspace/search/palette", paletteContract)
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "src", "Palette.vue"), "<template>\n  <div>\n    <button data-facet-ref=\"workspace/search/palette#open-from-mouse\" />\n    <i data-facet-ref=\"workspace/search/palete#search-records\" />\n  </div>\n</template>\n")

	got := surfaceFindings(t, root)
	if len(got) != 2 {
		t.Fatalf("want two errors, got %+v", got)
	}
	byLine := map[int]Finding{}
	for _, f := range got {
		if f.Severity != SeverityError {
			t.Errorf("must be an error, got %+v", f)
		}
		if f.Path != "src/Palette.vue" {
			t.Errorf("must name the file, got %q", f.Path)
		}
		byLine[f.Line] = f
	}
	if f := byLine[3]; !strings.Contains(f.Message, `"open-from-mouse"`) {
		t.Errorf("line 3 must name the unknown scenario, got %+v", f)
	}
	if f := byLine[4]; !strings.Contains(f.Message, `"workspace/search/palete"`) || !strings.Contains(f.Message, "no record") {
		t.Errorf("line 4 must name the unknown feature, got %+v", f)
	}
}

// A feature-level reference is allowed but warned about on an active record,
// and silent on a planned one.
func TestSurfaceRefsWarnsWithoutScenarioOnActiveRecordOnly(t *testing.T) {
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette", "search-records")
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "src", "later_test.go"), "package src\n")
	writeFile(t, filepath.Join(root, "docs", "facets", "features", "workspace", "search", "later.yaml"),
		"schema_version: \"0.1\"\nid: workspace/search/later\nlifecycle: planned\ncontract:\n  scenarios:\n    - id: later-one\n      statement: |\n        Then it works later\nverification:\n  unit_tests:\n    - id: \"src/later_test.go::TestLater\"\n      proves:\n        - later-one\n")
	writeFile(t, filepath.Join(root, "index.html"),
		"<a data-facet-ref=\"workspace/search/palette\"></a>\n<a data-facet-ref=\"workspace/search/later\"></a>\n")

	rep := lintProject(t, root)
	got := findings(rep, "surface-refs")
	if len(got) != 1 || got[0].Severity != SeverityWarning || got[0].Line != 1 || got[0].ID != "workspace/search/palette" {
		t.Fatalf("want one warning on line 1 for the active record, got %+v", got)
	}
	if rep.Failed() {
		t.Fatal("a feature-level reference must not fail the run")
	}
}

func TestSurfaceRefsReportsMalformedAndUndeclaredRegistry(t *testing.T) {
	root := project(t, "")
	scenarioRecord(t, root, "workspace/search/palette", paletteContract)
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "index.html"),
		"<a data-facet-ref=\"Workspace/Search\"></a>\n<a data-facet-ref=\"nowhere:workspace/search/palette#search-records\"></a>\n")

	got := surfaceFindings(t, root)
	if len(got) != 2 {
		t.Fatalf("want two errors, got %+v", got)
	}
	if !strings.Contains(got[0].Message, "does not follow") || got[0].Line != 1 {
		t.Errorf("line 1 must be reported as malformed, got %+v", got[0])
	}
	if !strings.Contains(got[1].Message, `registry "nowhere"`) || got[1].Line != 2 {
		t.Errorf("line 2 must name the undeclared registry, got %+v", got[1])
	}
}

// A surface is not an anchor: an active record whose only reference is a
// data-facet-ref still has no implementation in source, and one whose
// anchors lack a primary still lacks it.
func TestSurfaceDoesNotCountAsAnchor(t *testing.T) {
	root := project(t, "")
	scenarioRecord(t, root, "workspace/search/palette", paletteContract)
	writeFile(t, filepath.Join(root, "src", "Palette.tsx"),
		"export const P = () => <button data-facet-ref=\"workspace/search/palette#search-records\" />;\n")

	rep := lintProject(t, root)
	if got := findings(rep, "orphan-records"); len(got) != 1 {
		t.Fatalf("a surface must not satisfy orphan-records, got %+v", got)
	}
	if rep.Checked.Anchors != 0 {
		t.Fatalf("a surface must not be counted as an anchor, got %d", rep.Checked.Anchors)
	}

	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: related\nexport const p = 1;\n")
	if got := findings(lintProject(t, root), "anchor-roles"); len(got) != 1 {
		t.Fatalf("a surface must not stand in for a primary anchor, got %+v", got)
	}
}

// A UI element still presenting a feature whose active successor replaced it
// is the same leftover as code still implementing it.
func TestSurfaceCountsForSupersededBy(t *testing.T) {
	root := project(t, "")
	scenarioRecord(t, root, "workspace/search/palette-v2", paletteContract)
	writeFile(t, filepath.Join(root, "src", "palette2.ts"), "// @"+"facet: workspace/search/palette-v2\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "docs", "facets", "features", "workspace", "search", "palette.yaml"),
		"schema_version: \"0.1\"\nid: workspace/search/palette\nlifecycle: deprecated\nlineage:\n  superseded_by: workspace/search/palette-v2\n")
	writeFile(t, filepath.Join(root, "src", "Old.tsx"),
		"export const O = () => <b data-facet-ref=\"workspace/search/palette\" />;\n")

	got := findings(lintProject(t, root), "superseded-by")
	if len(got) != 1 || !strings.Contains(got[0].Hint, "src/Old.tsx") {
		t.Fatalf("want the surface file named as a leftover, got %+v", got)
	}
}

// The skip switch turns the check off like every other.
func TestSurfaceRefsCanBeSkipped(t *testing.T) {
	root := project(t, "")
	writeFile(t, filepath.Join(root, "index.html"), "<a data-facet-ref=\"x/y/zz\"></a>\n")
	rep, err := LintAll(root, LintOptions{Skip: map[string]bool{"schema": true, "knowledge": true, "surface-refs": true}, Today: "2026-07-27"})
	if err != nil {
		t.Fatal(err)
	}
	if got := findings(rep, "surface-refs"); len(got) != 0 {
		t.Fatalf("a skipped check must report nothing, got %+v", got)
	}
}

// HTML allows an unquoted value and any case in the attribute name; JSX
// allows a template literal. All three are static and read.
func TestScanSurfaceContentReadsUnquotedUpperCaseAndTemplateLiteral(t *testing.T) {
	html := "<b data-facet-ref=workspace/search/palette#search-records>x</b>\n<B DATA-FACET-REF=\"workspace/search/palette\"></B>\n"
	got := surfacesOf(ScanSurfaceContent("index.html", []byte(html)))
	want := []surfaceWant{
		{"", "workspace/search/palette", []string{"search-records"}, 1},
		{"", "workspace/search/palette", []string{}, 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("html: got %+v\nwant %+v", got, want)
	}
	// Only upper case: the exact-case prefilter misses, the fold search finds it.
	upper := "<DIV DATA-FACET-REF='workspace/search/palette#open-from-keyboard'></DIV>\n"
	if got := ScanSurfaceContent("page.htm", []byte(upper)); len(got) != 1 || got[0].ID != "workspace/search/palette" {
		t.Fatalf("an upper-case attribute must be read, got %+v", got)
	}
	jsx := "const a = <b data-facet-ref={`workspace/search/palette#open-from-keyboard`} />;\nconst b = <b data-facet-ref={`workspace/search/palette#${s}`} />;\n"
	got = surfacesOf(ScanSurfaceContent("src/A.tsx", []byte(jsx)))
	want = []surfaceWant{{"", "workspace/search/palette", []string{"open-from-keyboard"}, 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("jsx: got %+v\nwant %+v", got, want)
	}
}

// A CSS attribute selector names the attribute in a query; it is no element.
func TestScanSurfaceContentSkipsCSSSelectors(t *testing.T) {
	body := strings.Join([]string{
		`document.querySelector('[data-facet-ref="x#nope"]')`,
		`await page.locator('[data-facet-ref="workspace/search/palette#nope"]').click()`,
		`const s = 'button[data-facet-ref="workspace/search/palette"]'`,
		`const t = '[ data-facet-ref="workspace/search/palette" ]'`,
		`const u = '[data-facet-ref=workspace/search/palette]'`,
	}, "\n")
	if got := ScanSurfaceContent("e2e/palette.spec.ts", []byte(body)); len(got) != 0 {
		t.Fatalf("selectors must be skipped, got %+v", got)
	}
}

// Commented-out markup presents nothing: an HTML comment, also across lines
// in markup, and a JSX comment.
func TestScanSurfaceContentSkipsComments(t *testing.T) {
	html := strings.Join([]string{
		`<!-- <b data-facet-ref="workspace/search/old"></b> -->`,
		`<!--`,
		`  <b data-facet-ref="workspace/search/old"></b>`,
		`-->`,
		`<!-- note --><b data-facet-ref="workspace/search/palette"></b>`,
	}, "\n")
	got := surfacesOf(ScanSurfaceContent("index.html", []byte(html)))
	if len(got) != 1 || got[0].line != 5 {
		t.Fatalf("only the element after the comment counts, got %+v", got)
	}
	jsx := "{/* <b data-facet-ref=\"workspace/search/old\" /> */}\n<b data-facet-ref=\"workspace/search/palette\" />\n"
	got = surfacesOf(ScanSurfaceContent("src/A.jsx", []byte(jsx)))
	if len(got) != 1 || got[0].line != 2 {
		t.Fatalf("a JSX comment must be skipped, got %+v", got)
	}
	// In a script an unclosed "<!--" in a string ends with its line.
	script := "const s = '<!--';\nconst h = '<b data-facet-ref=\"workspace/search/palette\"></b>';\n"
	if got := ScanSurfaceContent("src/a.ts", []byte(script)); len(got) != 1 {
		t.Fatalf("a script must not carry a comment across lines, got %+v", got)
	}
}

// Markup and script files are read; anything else holds the attribute as
// data, not as an element.
func TestScanSurfaceContentReadsMarkupAndScriptsOnly(t *testing.T) {
	ref := []byte("x := `<b data-facet-ref=\"workspace/search/palette\"></b>`\n")
	for path, want := range map[string]int{"a.go": 0, "a.py": 0, "a.yaml": 0, "a.ts": 1, "a.mjs": 1, "a.vue": 1, "a.svelte": 1} {
		if got := ScanSurfaceContent(path, ref); len(got) != want {
			t.Errorf("%s: want %d surfaces, got %+v", path, want, got)
		}
	}
}

// The scanner hands out the attribute's own line, so no consumer rereads.
func TestScanSurfaceContentCarriesExcerpt(t *testing.T) {
	got := ScanSurfaceContent("index.html", []byte("<p>\n   <b data-facet-ref=\"workspace/search/palette\"></b>   \n"))
	if len(got) != 1 || got[0].Excerpt != `<b data-facet-ref="workspace/search/palette"></b>` || !got[0].Markup {
		t.Fatalf("got %+v", got)
	}
}

// A malformed value is an error in markup and a warning in a script, where
// it may be a string a test asserts on.
func TestSurfaceRefsMalformedSeverityFollowsFileKind(t *testing.T) {
	root := project(t, "")
	writeFile(t, filepath.Join(root, "src", "page.test.ts"), "expect(html).toContain('<b data-facet-ref=\"TODO\">')\n")
	writeFile(t, filepath.Join(root, "src", "Page.vue"), "<template><b data-facet-ref=\"TODO\"></b></template>\n")
	got := surfaceFindings(t, root)
	if len(got) != 2 {
		t.Fatalf("want two findings, got %+v", got)
	}
	sev := map[string]Severity{}
	for _, f := range got {
		sev[f.Path] = f.Severity
	}
	if sev["src/page.test.ts"] != SeverityWarning || sev["src/Page.vue"] != SeverityError {
		t.Fatalf("want a warning in the script and an error in markup, got %+v", got)
	}
}

// A deprecated or sunset target is warned about even when no successor is
// named; a planned one is not.
func TestSurfaceRefsWarnsOnRetiredTarget(t *testing.T) {
	root := project(t, "")
	writeFile(t, filepath.Join(root, "docs", "facets", "features", "workspace", "search", "old.yaml"),
		"schema_version: \"0.1\"\nid: workspace/search/old\nlifecycle: deprecated\n")
	writeFile(t, filepath.Join(root, "docs", "facets", "features", "workspace", "search", "gone.yaml"),
		"schema_version: \"0.1\"\nid: workspace/search/gone\nlifecycle: sunset\n")
	writeFile(t, filepath.Join(root, "src", "later_test.go"), "package src\n")
	writeFile(t, filepath.Join(root, "docs", "facets", "features", "workspace", "search", "later.yaml"),
		"schema_version: \"0.1\"\nid: workspace/search/later\nlifecycle: planned\ncontract:\n  scenarios:\n    - id: later-one\n      statement: |\n        Then it works later\nverification:\n  unit_tests:\n    - id: \"src/later_test.go::TestLater\"\n      proves:\n        - later-one\n")
	writeFile(t, filepath.Join(root, "index.html"),
		"<a data-facet-ref=\"workspace/search/old\"></a>\n<a data-facet-ref=\"workspace/search/gone\"></a>\n<a data-facet-ref=\"workspace/search/later\"></a>\n")

	got := surfaceFindings(t, root)
	if len(got) != 2 {
		t.Fatalf("want warnings for the deprecated and the sunset target, got %+v", got)
	}
	for i, word := range []string{"deprecated", "sunset"} {
		if got[i].Severity != SeverityWarning || got[i].Line != i+1 || !strings.Contains(got[i].Message, word) {
			t.Errorf("line %d must warn about %s, got %+v", i+1, word, got[i])
		}
	}
}

func TestSurfaceRefsWarnsOnRepeatedScenario(t *testing.T) {
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette", "search-records")
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "index.html"), "<a data-facet-ref=\"workspace/search/palette#search-records,search-records\"></a>\n")

	got := surfaceFindings(t, root)
	if len(got) != 1 || got[0].Severity != SeverityWarning || !strings.Contains(got[0].Message, "twice") {
		t.Fatalf("want one warning about the repeated id, got %+v", got)
	}
}

// In a source view the finding names the portable reference of the selected
// checkout, not a path on this machine.
func TestSurfaceRefsInSourceViewNamePortableReference(t *testing.T) {
	selected, _ := gitProject(t, map[string]string{"src/Page.vue": "<template>\n  <b data-facet-ref=\"tasks/create/nope\"></b>\n</template>\n"}, nil)
	root, _ := gitProject(t, map[string]string{quickAddRecord: driftRecord}, nil)
	writeFile(t, filepath.Join(root, ".facet", "sources.local.yaml"),
		"bindings:\n  selected:\n    repository: product\n    checkout: "+strings.ReplaceAll(selected, "\\", "/")+"\n")
	writeFile(t, filepath.Join(root, ConfigName),
		"source_views:\n  repositories:\n    product: {}\n  default_view: dev\n  views:\n    dev:\n      sources:\n        product: {binding: selected}\n")
	cfg, err := LoadConfigWithSourceView(root, "")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := LintAll(root, LintOptions{Scan: ScanOptions{View: cfg.All()[0].SourceView}, Skip: map[string]bool{"schema": true, "knowledge": true}, Today: "2026-11-03"})
	if err != nil {
		t.Fatal(err)
	}
	got := findings(rep, "surface-refs")
	if len(got) != 1 || got[0].Path != "product:src/Page.vue" || got[0].Line != 2 {
		t.Fatalf("want one finding at product:src/Page.vue:2, got %+v", got)
	}
}

// A scenario the record declares but no test claims is an error naming file,
// line, feature and scenario; a claimed one on the same element stays clean.
func TestSurfaceRefsRequireAClaimedScenario(t *testing.T) {
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette", "search-records")
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "index.html"),
		"<a data-facet-ref=\"workspace/search/palette#search-records\"></a>\n<a data-facet-ref=\"workspace/search/palette#search-records,open-from-keyboard\"></a>\n")

	got := surfaceFindings(t, root)
	if len(got) != 1 {
		t.Fatalf("want one error for the unclaimed scenario, got %+v", got)
	}
	f := got[0]
	if f.Severity != SeverityError || f.Path != "index.html" || f.Line != 2 || f.ID != "workspace/search/palette" ||
		!strings.Contains(f.Message, `"open-from-keyboard"`) || !strings.Contains(f.Message, "no test claims") {
		t.Fatalf("the error must name file, line, feature and scenario, got %+v", f)
	}
}

// A claim made through e2e_tests supports a scenario as well as one made
// through unit_tests.
func TestSurfaceRefsAcceptAnE2EClaim(t *testing.T) {
	root := project(t, "")
	scenarioRecord(t, root, "workspace/search/palette", paletteContract)
	path := filepath.Join(root, "docs", "facets", "features", "workspace", "search", "palette.yaml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(body)+"verification:\n  e2e_tests:\n    - id: \"e2e/palette.spec.ts::opens\"\n      proves:\n        - open-from-keyboard\n")
	writeFile(t, filepath.Join(root, "e2e", "palette.spec.ts"), "export {};\n")
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "index.html"), "<a data-facet-ref=\"workspace/search/palette#open-from-keyboard\"></a>\n")

	if got := surfaceFindings(t, root); len(got) != 0 {
		t.Fatalf("a scenario claimed by an e2e test must be clean, got %+v", got)
	}
}

// A reference to the feature alone needs at least one claimed scenario.
func TestSurfaceRefsFeatureOnlyNeedsAClaimedScenario(t *testing.T) {
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette")
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "index.html"), "<a data-facet-ref=\"workspace/search/palette\"></a>\n")

	var errs []Finding
	for _, f := range surfaceFindings(t, root) {
		if f.Severity == SeverityError {
			errs = append(errs, f)
		}
	}
	if len(errs) != 1 || errs[0].Line != 1 || errs[0].Path != "index.html" || !strings.Contains(errs[0].Message, "no scenario") {
		t.Fatalf("want one error for the feature-only reference, got %+v", errs)
	}

	provenRecord(t, root, "workspace/search/palette", "search-records")
	for _, f := range surfaceFindings(t, root) {
		if f.Severity == SeverityError {
			t.Fatalf("one claimed scenario must satisfy a feature-only reference, got %+v", f)
		}
	}
}

// Drift: removing the proves of a test turns a clean reference into an error.
func TestSurfaceRefsFailOnceProvesIsRemoved(t *testing.T) {
	root := project(t, "")
	provenRecord(t, root, "workspace/search/palette", "search-records")
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "index.html"), "<a data-facet-ref=\"workspace/search/palette#search-records\"></a>\n")
	if got := surfaceFindings(t, root); len(got) != 0 {
		t.Fatalf("precondition: the reference must be clean, got %+v", got)
	}

	provenRecord(t, root, "workspace/search/palette")
	got := surfaceFindings(t, root)
	if len(got) != 1 || got[0].Severity != SeverityError || got[0].Line != 1 || !strings.Contains(got[0].Message, `"search-records"`) {
		t.Fatalf("removing the proves must turn the reference into an error, got %+v", got)
	}
}
