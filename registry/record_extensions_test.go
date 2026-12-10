// Fixtures here contain example @facet: tags; this file demonstrates the
// syntax rather than implementing a feature.
// @facet-ignore-file

package facet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

const extensionsConfig = `schema_version: "0.1"
extensions:
  media: [media, contract.scenarios.media]
  knowledge: [knowledge]
  provenance: [authorship, metadata]
  defects: [defects]
`

// extRecord has one field for every default extension, with a comment inside
// a moved block and one outside, so the writer's byte-preservation shows.
const extRecord = `schema_version: "0.1"
# The record a customer reads first.
id: checkout/discount/apply
lifecycle: active
media: overview.webp
intent:
  summary: |
    Applies a discount code to the basket.
contract:
  scenarios:
    - id: discount-cap-applied
      statement: |
        Given a code worth more than the cap
        When it is applied
        Then the cap is used
      media: cap.mp4
    - id: discount-rejected
      statement: |
        Given an expired code
        When it is applied
        Then it is rejected
knowledge:
  # Kept with its block.
  common_pitfalls:
    question: What goes wrong?
    answer: |
      Codes stack only once.
lineage:
  owner:
    team: checkout
  created_at: "2026-09-21"
`

func extProject(t *testing.T, config string) (string, Registry) {
	t.Helper()
	root := project(t, config)
	writeFile(t, filepath.Join(root, "docs/facets/features/checkout/discount/apply.yaml"), extRecord)
	writeFile(t, filepath.Join(root, "src/apply.ts"), "// @facet: checkout/discount/apply\n// @facet-role: primary\nexport function apply() {}\n")
	return root, Open(root)
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWithoutExtensionsConfigEveryFieldStaysInTheMainRecord(t *testing.T) {
	root, reg := extProject(t, "schema_version: \"0.1\"\n")
	changes, err := ApplyExtensions(reg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Fatalf("no configuration must change nothing, got %+v", changes)
	}
	recs, err := reg.LoadFeatures()
	if err != nil || len(recs) != 1 {
		t.Fatalf("records %v, %v", recs, err)
	}
	if _, ok := recs[0].Fields["knowledge"]; !ok {
		t.Error("knowledge must load from the main record")
	}
	if got := findings(lintProject(t, root), CheckRecordExtensions); len(got) != 0 {
		t.Errorf("unexpected findings: %+v", got)
	}
}

func TestApplyMovesConfiguredFieldsIntoExtensionsAndIsIdempotent(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	mainPath := reg.PathForID("checkout/discount/apply")

	// Before the migration every configured field is misplaced.
	if got := findings(lintProject(t, root), CheckRecordExtensions); len(got) != 3 {
		t.Fatalf("want 3 misplaced-field findings (media, knowledge, scenario media), got %+v", got)
	}

	if _, err := ApplyExtensions(reg, false); err != nil {
		t.Fatal(err)
	}
	main := readText(t, mainPath)
	for _, gone := range []string{"media:", "knowledge:", "common_pitfalls"} {
		if strings.Contains(main, gone) {
			t.Errorf("main record still holds %q:\n%s", gone, main)
		}
	}
	if !strings.Contains(main, "# The record a customer reads first.\nid: checkout/discount/apply\n") {
		t.Errorf("a comment outside the moved blocks must stay:\n%s", main)
	}
	knowledge := readText(t, ExtensionPath(mainPath, "knowledge"))
	if !strings.Contains(knowledge, "extends: checkout/discount/apply\n") || !strings.Contains(knowledge, "  # Kept with its block.\n") {
		t.Errorf("knowledge extension:\n%s", knowledge)
	}
	media := readText(t, ExtensionPath(mainPath, "media"))
	want := "schema_version: \"0.1\"\nextends: checkout/discount/apply\nmedia: overview.webp\ncontract:\n  scenarios:\n    - id: discount-cap-applied\n      media: cap.mp4\n"
	if media != want {
		t.Errorf("media extension:\n%s\nwant:\n%s", media, want)
	}
	if _, err := os.Stat(ExtensionPath(mainPath, "defects")); !os.IsNotExist(err) {
		t.Error("an extension with no field must not be written")
	}

	again, err := ApplyExtensions(Open(root), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Errorf("a second run must change nothing, got %+v", again)
	}

	if got := findings(lintProject(t, root), CheckRecordExtensions); len(got) != 0 {
		t.Errorf("after the migration lint must be clean, got %+v", got)
	}

	// Internal tooling sees the full record; agent views see the main record.
	recs, err := Open(root).LoadFeatures()
	if err != nil || len(recs) != 1 {
		t.Fatalf("records %v, %v (extension files must never load as records)", recs, err)
	}
	rec := recs[0]
	if _, ok := rec.Fields["knowledge"]; !ok {
		t.Error("full record must carry knowledge")
	}
	if _, ok := rec.MainFields()["knowledge"]; ok {
		t.Error("main fields must not carry knowledge")
	}
	if _, ok := rec.View(nil)["knowledge"]; ok {
		t.Error("the default view must not carry knowledge")
	}
	if _, ok := rec.View([]string{"knowledge"})["knowledge"]; !ok {
		t.Error("include knowledge must add it")
	}
	scenario := rec.Fields["contract"].(map[string]any)["scenarios"].([]any)[0].(map[string]any)
	if scenario["media"] != "cap.mp4" {
		t.Errorf("scenario media must merge by id, got %v", scenario)
	}
	if err := Open(root).CheckInclude([]string{"*"}); err == nil {
		t.Error("a wildcard must be refused")
	}
	if err := Open(root).CheckInclude([]string{"knowledge", "media"}); err != nil {
		t.Error(err)
	}
}

func TestRemovingAFieldFromTheConfigMovesItBack(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	if _, err := ApplyExtensions(reg, false); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ConfigPath(root), "schema_version: \"0.1\"\nextensions:\n  media: [media]\n")
	if _, err := ApplyExtensions(Open(root), false); err != nil {
		t.Fatal(err)
	}
	mainPath := Open(root).PathForID("checkout/discount/apply")
	main := readText(t, mainPath)
	if !strings.Contains(main, "knowledge:\n  # Kept with its block.\n") {
		t.Errorf("knowledge must return to the main record with its comment:\n%s", main)
	}
	if !strings.Contains(main, "      media: cap.mp4\n") {
		t.Errorf("scenario media must return into its scenario:\n%s", main)
	}
	if _, err := os.Stat(ExtensionPath(mainPath, "knowledge")); !os.IsNotExist(err) {
		t.Error("the emptied knowledge extension must be deleted")
	}
	if got := findings(lintProject(t, root), CheckRecordExtensions); len(got) != 0 {
		t.Errorf("lint must be clean after moving back, got %+v", got)
	}
}

func TestLintReportsEveryExtensionMisfit(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	if _, err := ApplyExtensions(reg, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "docs/facets/features/checkout/discount")
	// A field moved back by hand into the main record.
	main := readText(t, filepath.Join(dir, "apply.yaml"))
	writeFile(t, filepath.Join(dir, "apply.yaml"), main+"knowledge:\n  common_pitfalls:\n    question: Q?\n")
	// A field its extension is not configured for, a wrong extends and an
	// unknown scenario id.
	writeFile(t, filepath.Join(dir, "apply.defects.yaml"), "schema_version: \"0.1\"\nextends: checkout/discount/other\nmetadata: {}\ncontract:\n  scenarios:\n    - id: gone\n      media: x.mp4\n")
	// An undeclared suffix and an extension without a record.
	writeFile(t, filepath.Join(dir, "apply.notes.yaml"), "schema_version: \"0.1\"\n")
	writeFile(t, filepath.Join(dir, "missing.media.yaml"), "schema_version: \"0.1\"\nextends: checkout/discount/missing\n")

	got := findings(lintProject(t, root), CheckRecordExtensions)
	var text []string
	for _, f := range got {
		if f.Severity != SeverityError {
			t.Errorf("every extension finding is an error: %+v", f)
		}
		text = append(text, f.Path+": "+f.Message+" | "+f.Hint)
	}
	all := strings.Join(text, "\n")
	for _, want := range []string{
		`apply.yaml: field "knowledge" belongs in the "knowledge" extension`,
		`docs/facets/features/checkout/discount/apply.knowledge.yaml (facet extensions apply`,
		`apply.defects.yaml: extends is "checkout/discount/other"`,
		`apply.defects.yaml: field "metadata" is not assigned to the "defects" extension`,
		`apply.defects.yaml: scenario "gone" does not exist in the main record`,
		`apply.notes.yaml: "notes" is not a declared record extension`,
		`missing.media.yaml: extension without a main record`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing finding %q in:\n%s", want, all)
		}
	}

	rep, err := LintAll(root, LintOptions{Skip: map[string]bool{"schema": true, "knowledge": true, CheckRecordExtensions: true}, Today: "2026-07-27"})
	if err != nil {
		t.Fatal(err)
	}
	if got := findings(rep, CheckRecordExtensions); len(got) != 0 {
		t.Errorf("the check must be skippable by name, got %+v", got)
	}
}

func TestInvalidExtensionsConfigIsReported(t *testing.T) {
	root, _ := extProject(t, `schema_version: "0.1"
extensions:
  Media: [media]
  a: [id, nonsense, contract.scenarios.statement, contract.business_rules]
  b: [knowledge]
  c: [knowledge]
`)
	got := findings(lintProject(t, root), CheckRecordExtensions)
	var text []string
	for _, f := range got {
		text = append(text, f.Message)
	}
	all := strings.Join(text, "\n")
	for _, want := range []string{
		`extension suffix "Media" must match`,
		`"id" is required by the record schema`,
		`"nonsense" is not a property the record schema defines`,
		`"contract.scenarios.statement" is required by the record schema`,
		`field path "contract.business_rules" must be a top-level record property or contract.scenarios.<property>`,
		`field "knowledge" is assigned to both "b" and "c"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if _, err := ApplyExtensions(Open(root), true); err == nil {
		t.Error("the migration must refuse an invalid configuration")
	}
}

func TestRegistryExtensionsReplaceTheProjectDefault(t *testing.T) {
	root := project(t, `schema_version: "0.1"
extensions:
  knowledge: [knowledge]
registries:
  shop:
    records: shop/docs/facets
    extensions:
      media: [media]
  admin:
    records: admin/docs/facets
`)
	cfg, err := LoadConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, reg := range cfg.All() {
		switch reg.Name {
		case "shop":
			if reg.Extensions.Declares("knowledge") || !reg.Extensions.Declares("media") {
				t.Errorf("shop must use only its own extensions, got %v", reg.Extensions)
			}
		case "admin":
			if !reg.Extensions.Declares("knowledge") || reg.Extensions.Declares("media") {
				t.Errorf("admin must use the project default, got %v", reg.Extensions)
			}
		}
	}
}

func TestWriteRecordFieldUsesTheConfiguredFile(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	mainPath := reg.PathForID("checkout/discount/apply")
	if err := WriteRecordField(reg, mainPath, "defects", "defects:\n  fixes:\n    - commit: \"abc1234\"\n      date: \"2026-10-01\"\n      files:\n        - src/apply.ts\n"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readText(t, mainPath), "defects:") {
		t.Error("defects must not be written into the main record")
	}
	if !strings.Contains(readText(t, ExtensionPath(mainPath, "defects")), "commit: \"abc1234\"") {
		t.Error("defects must be written to the defects extension")
	}
	rec, err := Open(root).LoadRecord(mainPath, "features")
	if err != nil {
		t.Fatal(err)
	}
	if fixes := rec.Fixes(); len(fixes) != 1 {
		t.Errorf("the full record must carry the fix, got %v", fixes)
	}
}

func TestBackfillWritesDefectsToTheConfiguredExtension(t *testing.T) {
	f := newFixture(t)
	writeFile(t, ConfigPath(f.root), extensionsConfig)
	f.reg = Open(f.root)
	commits, err := BugfixCommits(f.root, BackfillOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Backfill(f.reg, f.records(t), f.anchors(t), commits, BackfillOptions{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.recordBody(t), "defects:") {
		t.Errorf("defects must not be written into the main record:\n%s", f.recordBody(t))
	}
	ext := readText(t, filepath.Join(f.root, "docs/facets/features/app/core/thing.defects.yaml"))
	if !strings.Contains(ext, "extends: app/core/thing\n") || !strings.Contains(ext, f.fixSHA) {
		t.Errorf("thing.defects.yaml must carry the fix:\n%s", ext)
	}
	if fixes := f.records(t)[0].Fixes(); len(fixes) != 1 {
		t.Errorf("the full record must read the fix back, got %v", fixes)
	}
}

// snapshotFiles returns every file below dir with its content.
func snapshotFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		out[path] = readText(t, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertUnchanged(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	after := snapshotFiles(t, dir)
	if len(after) != len(before) {
		t.Errorf("files changed: before %d, after %d", len(before), len(after))
	}
	for path, text := range before {
		if after[path] != text {
			t.Errorf("%s was written:\n%s", path, after[path])
		}
	}
}

func TestApplyRefusesAFieldWrittenInTheMainRecordAndItsExtension(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	if _, err := ApplyExtensions(reg, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "docs/facets/features/checkout/discount")
	mainPath := filepath.Join(dir, "apply.yaml")
	writeFile(t, mainPath, readText(t, mainPath)+"knowledge:\n  not_for:\n    question: When not?\n")
	before := snapshotFiles(t, dir)

	_, err := ApplyExtensions(Open(root), false)
	if err == nil || !strings.Contains(err.Error(), "apply.yaml") || !strings.Contains(err.Error(), "apply.knowledge.yaml") {
		t.Fatalf("want an error naming both files, got %v", err)
	}
	assertUnchanged(t, dir, before)
	if err := WriteRecordField(Open(root), mainPath, "knowledge", "knowledge:\n  not_for:\n    question: Q?\n"); err == nil {
		t.Error("WriteRecordField must refuse the duplicate too")
	}
	assertUnchanged(t, dir, before)
	if _, err := Open(root).LoadFeatures(); err != nil {
		t.Errorf("the registry must still load: %v", err)
	}
}

func TestApplyRefusesAScenarioFieldWrittenInBothFiles(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	if _, err := ApplyExtensions(reg, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "docs/facets/features/checkout/discount")
	mainPath := filepath.Join(dir, "apply.yaml")
	main := strings.Replace(readText(t, mainPath), "        Then the cap is used\n", "        Then the cap is used\n      media: other.mp4\n", 1)
	writeFile(t, mainPath, main)
	before := snapshotFiles(t, dir)

	_, err := ApplyExtensions(Open(root), false)
	if err == nil || !strings.Contains(err.Error(), `scenario "discount-cap-applied" field "media"`) || !strings.Contains(err.Error(), "apply.media.yaml") {
		t.Fatalf("want an error naming the scenario field and both files, got %v", err)
	}
	assertUnchanged(t, dir, before)
}

func TestMovingBackRefusesAScenarioTheMainRecordNoLongerHas(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	if _, err := ApplyExtensions(reg, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "docs/facets/features/checkout/discount")
	mainPath := filepath.Join(dir, "apply.yaml")
	// The scenario the media entry belongs to was renamed in the main record.
	writeFile(t, mainPath, strings.Replace(readText(t, mainPath), "- id: discount-cap-applied", "- id: discount-capped", 1))
	writeFile(t, ConfigPath(root), "schema_version: \"0.1\"\nextensions:\n  knowledge: [knowledge]\n")
	before := snapshotFiles(t, dir)

	_, err := ApplyExtensions(Open(root), false)
	if err == nil || !strings.Contains(err.Error(), `scenario "discount-cap-applied" field "media"`) {
		t.Fatalf("want an error naming the orphaned entry, got %v", err)
	}
	assertUnchanged(t, dir, before)
}

func TestReturnToMainRefusesAMainRecordThatDoesNotParse(t *testing.T) {
	_, reg := extProject(t, extensionsConfig)
	rf := &recordFiles{reg: reg, mainPath: reg.PathForID("checkout/discount/apply")}
	_, err := rf.returnToMain([]string{"id: [unclosed\n"}, nil, map[string][]textBlock{"s": {{key: "media", lines: []string{"media: x\n"}, from: "media"}}})
	if err == nil || !strings.Contains(err.Error(), "nothing was written") {
		t.Errorf("want a refusal, got %v", err)
	}
}

func TestApplySkipsARecordWhoseScenarioStartsWithAMovedFieldAndGoesOn(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	writeFile(t, filepath.Join(root, "docs/facets/features/checkout/discount/first.yaml"), `schema_version: "0.1"
id: checkout/discount/first
lifecycle: active
intent:
  summary: x
contract:
  scenarios:
    - media: a.mp4
      id: s
      statement: |
        Given a
        When b
        Then c
lineage:
  owner:
    team: checkout
  created_at: "2026-09-21"
`)
	before := readText(t, filepath.Join(root, "docs/facets/features/checkout/discount/first.yaml"))
	changes, err := ApplyExtensions(reg, false)
	if err == nil || !strings.Contains(err.Error(), "first.yaml") || !strings.Contains(err.Error(), "skipped") {
		t.Fatalf("want the record reported as skipped, got %v", err)
	}
	if readText(t, filepath.Join(root, "docs/facets/features/checkout/discount/first.yaml")) != before {
		t.Error("the skipped record must stay as it was")
	}
	if len(changes) == 0 {
		t.Error("the other records must still be migrated")
	}
	if _, err := os.Stat(filepath.Join(root, "docs/facets/features/checkout/discount/apply.knowledge.yaml")); err != nil {
		t.Error("the other record's extension must be written")
	}
}

func TestMovingBackRefusesAFlowStyleScenarioByName(t *testing.T) {
	root, reg := extProject(t, extensionsConfig)
	if _, err := ApplyExtensions(reg, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "docs/facets/features/checkout/discount")
	mainPath := filepath.Join(dir, "apply.yaml")
	main := readText(t, mainPath)
	start := strings.Index(main, "    - id: discount-cap-applied\n")
	end := strings.Index(main, "    - id: discount-rejected\n")
	if start < 0 || end < 0 {
		t.Fatalf("unexpected main record:\n%s", main)
	}
	main = main[:start] + "    - {id: discount-cap-applied, statement: \"Given a code When applied Then capped\"}\n" + main[end:]
	writeFile(t, mainPath, main)
	writeFile(t, ConfigPath(root), "schema_version: \"0.1\"\nextensions:\n  knowledge: [knowledge]\n")
	before := snapshotFiles(t, dir)

	_, err := ApplyExtensions(Open(root), false)
	if err == nil || !strings.Contains(err.Error(), `scenario "discount-cap-applied" is written in flow style`) {
		t.Fatalf("want the flow-style scenario named, got %v", err)
	}
	if strings.Contains(err.Error(), "no matching scenario") {
		t.Errorf("a flow-style scenario exists and must not be reported as missing: %v", err)
	}
	assertUnchanged(t, dir, before)
}

func TestExtensionConfigDecodeKeepsValidEntriesAndCollectsTheRest(t *testing.T) {
	data := []byte("extensions:\n  media: media\n  knowledge: [knowledge]\n  nums: [1]\n  ok: [ok, contract.scenarios.x]\n")
	var cfg struct {
		Extensions ExtensionConfig `yaml:"extensions"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("a malformed entry must not fail decoding: %v", err)
	}
	if got := cfg.Extensions.Suffixes(); strings.Join(got, ",") != "knowledge,ok" {
		t.Fatalf("valid entries = %v", got)
	}
	problems := extensionProblems(data)[""]
	if len(problems) != 2 {
		t.Fatalf("problems = %v", problems)
	}
	for i, name := range []string{`"media"`, `"nums"`} {
		if !strings.Contains(problems[i], name) {
			t.Errorf("problem %d = %q, want it to name %s", i, problems[i], name)
		}
	}
}

func TestExtensionConfigDecodeToleratesANonMappingSection(t *testing.T) {
	var cfg struct {
		Extensions ExtensionConfig `yaml:"extensions"`
	}
	if err := yaml.Unmarshal([]byte("extensions: [a, b]\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Extensions) != 0 || len(extensionProblems([]byte("extensions: [a, b]\n"))[""]) != 1 {
		t.Fatalf("cfg = %v", cfg.Extensions)
	}
}

func TestRegistryOwnMalformedExtensionsAreReportedForThatRegistryOnly(t *testing.T) {
	problems := extensionProblems([]byte("extensions:\n  a: [x]\nregistries:\n  one:\n    extensions:\n      m: m\n  two: {}\n"))
	if len(problems[""]) != 0 || len(problems["one"]) != 1 || len(problems["two"]) != 0 {
		t.Fatalf("problems = %v", problems)
	}
}
