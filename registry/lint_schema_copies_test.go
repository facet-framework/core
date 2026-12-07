package facet

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// schemaProject builds a project whose schema directory holds the shipped
// schemas, with the named files replaced by stale content.
func schemaProject(t *testing.T, config string, stale map[string]string) (root, schemaDir string) {
	t.Helper()
	root = project(t, config)
	schemaDir = filepath.Join(root, "docs", "facets", "schema")
	shipped, err := shippedSchemas()
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range shipped {
		writeFile(t, filepath.Join(schemaDir, name), string(data))
	}
	for name, content := range stale {
		writeFile(t, filepath.Join(schemaDir, name), content)
	}
	return root, schemaDir
}

func TestSchemaCopiesAreSilentWhenEveryCopyMatches(t *testing.T) {
	root, _ := schemaProject(t, "", nil)
	if got := findings(lintProject(t, root), CheckSchemaCopies); len(got) != 0 {
		t.Fatalf("matching copies must not be reported, got %+v", got)
	}
}

func TestSchemaCopiesIgnoreFormatting(t *testing.T) {
	root, schemaDir := schemaProject(t, "", nil)
	data, err := os.ReadFile(filepath.Join(schemaDir, "facetrc.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	compact, _ := json.Marshal(doc)
	other, err := os.ReadFile(filepath.Join(schemaDir, "facet.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	crlf := bytes.ReplaceAll(other, []byte("\n"), []byte("\r\n"))
	for name, content := range map[string][]byte{"facetrc.schema.json": compact, "facet.schema.json": crlf} {
		if err := os.WriteFile(filepath.Join(schemaDir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := findings(lintProject(t, root), CheckSchemaCopies); len(got) != 0 {
		t.Fatalf("a reformatted copy is not drift, got %+v", got)
	}
}

func TestSchemaCopiesReportEachDifferingFileOnce(t *testing.T) {
	CoreVersion = "9.9.9"
	t.Cleanup(func() { CoreVersion = "" })
	root, _ := schemaProject(t, "", map[string]string{
		"facetrc.schema.json": `{"title": "rc.1"}`,
		"facet.schema.json":   "not json at all",
	})
	got := findings(lintProject(t, root), CheckSchemaCopies)
	if len(got) != 2 {
		t.Fatalf("want one finding per differing file, got %+v", got)
	}
	for _, f := range got {
		if f.Severity != SeverityWarning {
			t.Errorf("default severity must be warning, got %+v", f)
		}
		if !strings.Contains(f.Message, "9.9.9") || !strings.Contains(f.Hint, "facet init --schemas") {
			t.Errorf("finding must name the version and the refresh command, got %+v", f)
		}
	}
	if !strings.HasSuffix(got[0].Path, "facet.schema.json") && !strings.HasSuffix(got[1].Path, "facet.schema.json") {
		t.Errorf("finding must name the file, got %+v", got)
	}
}

func TestSchemaCopiesIgnoreFilesTheBinaryDoesNotShipAndMissingCopies(t *testing.T) {
	root, schemaDir := schemaProject(t, "", nil)
	writeFile(t, filepath.Join(schemaDir, "product.schema.json"), `{"title": "mine"}`)
	for _, name := range []string{"spec.schema.json", "spec-lock.schema.json"} {
		if err := os.Remove(filepath.Join(schemaDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if got := findings(lintProject(t, root), CheckSchemaCopies); len(got) != 0 {
		t.Fatalf("an unknown or missing file must not be reported, got %+v", got)
	}
}

func TestSchemaCopiesAreSilentWithoutASchemaDirectory(t *testing.T) {
	root := project(t, "")
	if got := findings(lintProject(t, root), CheckSchemaCopies); len(got) != 0 {
		t.Fatalf("no schema directory is the schema check's business, got %+v", got)
	}
}

func TestSchemaCopiesFollowTheLintRule(t *testing.T) {
	stale := map[string]string{"facetrc.schema.json": `{"title": "rc.1"}`}
	cases := []struct {
		rule string
		want Severity
		n    int
	}{
		{"off", "", 0},
		{"error", SeverityError, 1},
		{"warning", SeverityWarning, 1},
	}
	for _, tc := range cases {
		t.Run(tc.rule, func(t *testing.T) {
			root, _ := schemaProject(t, rulesConfig("    "+CheckSchemaCopies+": "+tc.rule+"\n"), stale)
			rep := lintProject(t, root)
			if got := findings(rep, "config"); len(got) != 0 {
				t.Fatalf("schema-copies must be a valid rule name, got %+v", got)
			}
			got := findings(rep, CheckSchemaCopies)
			if len(got) != tc.n || (tc.n == 1 && got[0].Severity != tc.want) {
				t.Fatalf("rule %s: got %+v", tc.rule, got)
			}
		})
	}
}

func TestSchemaCopiesCanBeSkippedForOneRun(t *testing.T) {
	root, _ := schemaProject(t, "", map[string]string{"facetrc.schema.json": `{"title": "rc.1"}`})
	rep, err := LintAll(root, LintOptions{Skip: map[string]bool{"schema": true, "knowledge": true, CheckSchemaCopies: true}, Today: "2026-07-27"})
	if err != nil {
		t.Fatal(err)
	}
	if got := findings(rep, CheckSchemaCopies); len(got) != 0 {
		t.Fatalf("--skip must switch the check off, got %+v", got)
	}
}

func TestRefreshSchemaCopiesChangesOnlyDifferingSchemaFilesAndIsIdempotent(t *testing.T) {
	_, schemaDir := schemaProject(t, "", map[string]string{"facetrc.schema.json": `{"title": "rc.1"}`})
	writeFile(t, filepath.Join(schemaDir, "product.schema.json"), `{"title": "mine"}`)
	writeFile(t, filepath.Join(schemaDir, "NOTES.md"), "keep")
	sibling := filepath.Join(filepath.Dir(schemaDir), "taxonomy.yaml")
	writeFile(t, sibling, "keep")
	if err := os.Remove(filepath.Join(schemaDir, "policy.schema.json")); err != nil {
		t.Fatal(err)
	}

	dry, _, err := RefreshSchemaCopies(schemaDir, true)
	if err != nil || !reflect.DeepEqual(dry, []string{"facetrc.schema.json"}) {
		t.Fatalf("dry run: %v, %v", dry, err)
	}
	if data, _ := os.ReadFile(filepath.Join(schemaDir, "facetrc.schema.json")); string(data) != `{"title": "rc.1"}` {
		t.Fatal("a dry run must write nothing")
	}

	changed, _, err := RefreshSchemaCopies(schemaDir, false)
	if err != nil || !reflect.DeepEqual(changed, []string{"facetrc.schema.json"}) {
		t.Fatalf("refresh: %v, %v", changed, err)
	}
	shipped, _ := shippedSchemas()
	if data, _ := os.ReadFile(filepath.Join(schemaDir, "facetrc.schema.json")); !bytes.Equal(data, shipped["facetrc.schema.json"]) {
		t.Fatal("the copy must hold the shipped bytes")
	}
	for path, want := range map[string]string{
		filepath.Join(schemaDir, "product.schema.json"): `{"title": "mine"}`,
		filepath.Join(schemaDir, "NOTES.md"):            "keep",
		sibling:                                         "keep",
	} {
		if data, _ := os.ReadFile(path); string(data) != want {
			t.Errorf("%s must stay untouched, now %q", path, data)
		}
	}
	if _, err := os.Stat(filepath.Join(schemaDir, "policy.schema.json")); !os.IsNotExist(err) {
		t.Error("a missing copy must not be created")
	}
	if again, _, err := RefreshSchemaCopies(schemaDir, false); err != nil || len(again) != 0 {
		t.Fatalf("a second refresh must change nothing, got %v, %v", again, err)
	}
}

func TestRefreshKeepsTheFileModeAndSkipsSymlinkedCopies(t *testing.T) {
	_, schemaDir := schemaProject(t, "", map[string]string{
		"facetrc.schema.json":  `{"title": "rc.1"}`,
		"glossary.schema.json": `{"title": "rc.1"}`,
	})
	if err := os.Chmod(filepath.Join(schemaDir, "facetrc.schema.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "shared-glossary.json")
	if err := os.WriteFile(target, []byte(`{"title": "shared"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(schemaDir, "glossary.schema.json")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}

	changed, skipped, err := RefreshSchemaCopies(schemaDir, false)
	if err != nil || !reflect.DeepEqual(changed, []string{"facetrc.schema.json"}) || !reflect.DeepEqual(skipped, []string{"glossary.schema.json"}) {
		t.Fatalf("changed %v, skipped %v, err %v", changed, skipped, err)
	}
	if info, _ := os.Stat(filepath.Join(schemaDir, "facetrc.schema.json")); info.Mode().Perm() != 0o600 {
		t.Errorf("the file mode must be kept, got %v", info.Mode().Perm())
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlinked copy must stay a link")
	}
	if data, _ := os.ReadFile(target); string(data) != `{"title": "shared"}` {
		t.Error("the link target must not be written")
	}
}

// coreLayoutProject is the framework's own layout: canonical schemas at the
// root and no vendored copy under the records directory.
func coreLayoutProject(t *testing.T) (root string) {
	t.Helper()
	root = project(t, "")
	shipped, err := shippedSchemas()
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range shipped {
		writeFile(t, filepath.Join(root, "schema", name), string(data))
	}
	writeFile(t, filepath.Join(root, "schema", "facetrc.schema.json"), `{"title": "uncommitted edit"}`)
	return root
}

func TestCanonicalRootSchemasAreNeverJudgedAsCopies(t *testing.T) {
	root := coreLayoutProject(t)
	reg := Open(root)
	if !reg.CanonicalSchemas {
		t.Fatalf("the root schema directory must be recognised as canonical, SchemaDir %s", reg.SchemaDir)
	}
	if got := findings(lintProject(t, root), CheckSchemaCopies); len(got) != 0 {
		t.Fatalf("canonical schemas are not a copy, got %+v", got)
	}
}

func TestAVendoredSchemaDirectoryIsNotCanonical(t *testing.T) {
	root, _ := schemaProject(t, "", nil)
	writeFile(t, filepath.Join(root, "schema", "facet.schema.json"), "{}")
	if reg := Open(root); reg.CanonicalSchemas {
		t.Fatal("records/schema wins over the root schema directory and is a copy")
	}
}
