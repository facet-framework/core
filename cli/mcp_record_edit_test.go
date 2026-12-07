// Fixtures below contain example record ids; this file tests the record
// editing tools rather than implementing a feature.
// @facet-ignore-file

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/facet-framework/core/registry"
)

const editFixtureRecord = `# Kept by the billing team.
schema_version: "0.1"
id: billing/invoice/dunning
lifecycle: planned
intent:
  summary: Chases an unpaid invoice on a schedule, and stops when it is paid.
contract:
  scenarios:
    # The first reminder is the one customers notice.
    - id: first-reminder-after-due-date
      statement: |
        Given an invoice unpaid one day after its due date
        When the dunning run starts
        Then the customer receives the first reminder
      source: owner
    - id: stop-when-paid
      statement: |
        Given an invoice in dunning
        When it is paid
        Then no further reminder is sent
  # Business rules live in the rules model.
verification:
  unit_tests:
    - id: tests/test_dunning.py::test_first_reminder
      proves:
        - first-reminder-after-due-date
lineage:
  owner:
    team: billing
  created_at: "2026-01-01"
`

// editProject writes one feature record with comments into a project that
// carries the real feature schema, so validation runs as it does for a user.
func editProject(t *testing.T) (facet.RegistrySet, string) {
	t.Helper()
	root := t.TempDir()
	schema, err := os.ReadFile(filepath.Join(cliModuleRoot(t), "schema", "facet.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "docs/facets/schema/facet.schema.json"), string(schema))
	path := filepath.Join(root, "docs/facets/features/billing/invoice/dunning.yaml")
	write(t, path, editFixtureRecord)
	write(t, filepath.Join(root, "tests/test_dunning.py"), "def test_first_reminder():\n    pass\n")
	return facet.OpenSet(root), path
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type editedScenario struct {
	ID        string `yaml:"id"`
	Statement string `yaml:"statement"`
	Source    string `yaml:"source"`
	Examples  []struct {
		Name    string   `yaml:"name"`
		Columns []string `yaml:"columns"`
		Rows    [][]any  `yaml:"rows"`
	} `yaml:"examples"`
}

type editedRecord struct {
	Contract struct {
		Scenarios []editedScenario `yaml:"scenarios"`
	} `yaml:"contract"`
	Verification map[string][]struct {
		ID     string   `yaml:"id"`
		Proves []string `yaml:"proves"`
	} `yaml:"verification"`
}

func parseEdited(t *testing.T, path string) editedRecord {
	t.Helper()
	var rec editedRecord
	if err := yaml.Unmarshal([]byte(readText(t, path)), &rec); err != nil {
		t.Fatalf("edited record is not valid YAML: %v\n%s", err, readText(t, path))
	}
	return rec
}

// assertValid runs the same single-record validation the write hook runs on
// the file as it is now on disk.
func assertValid(t *testing.T, set facet.RegistrySet, path string) {
	t.Helper()
	rep, err := facet.ValidateRecord(set.Primary(), path)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rep.Findings {
		if f.Severity == facet.SeverityError {
			t.Errorf("edited record has an error: %s", f.Message)
		}
	}
}

func TestScenarioUpsertAddsAScenarioAndKeepsEveryOtherLine(t *testing.T) {
	set, path := editProject(t)

	out, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID:        "pause-on-dispute",
		Statement: "Given an invoice in dunning\nWhen the customer disputes it\nThen reminders pause until the dispute is settled",
		Examples: &[]scenarioExamplesInput{{
			Name: "Dispute channels", Columns: []string{"channel"}, Rows: [][]any{{"email"}, {"phone"}},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Action != "added" || out.Path != "docs/facets/features/billing/invoice/dunning.yaml" {
		t.Fatalf("output = %+v", out)
	}
	got := readText(t, path)
	rec := parseEdited(t, path)
	if n := len(rec.Contract.Scenarios); n != 3 {
		t.Fatalf("scenarios = %d, want 3\n%s", n, got)
	}
	added := rec.Contract.Scenarios[2]
	if added.ID != "pause-on-dispute" || !strings.HasPrefix(added.Statement, "Given an invoice in dunning\nWhen") {
		t.Fatalf("added scenario = %+v", added)
	}
	if len(added.Examples) != 1 || added.Examples[0].Columns[0] != "channel" || len(added.Examples[0].Rows) != 2 {
		t.Fatalf("examples = %+v", added.Examples)
	}
	// Everything outside the new block is the original text, comments
	// included, and the new block sits before the comment that opens the next
	// part of the contract.
	want := strings.Replace(editFixtureRecord, "  # Business rules live", strings.Join([]string{
		"    - id: pause-on-dispute",
		"      statement: |",
		"        Given an invoice in dunning",
		"        When the customer disputes it",
		"        Then reminders pause until the dispute is settled",
		"      examples:",
		"        - name: Dispute channels",
		"          columns: [channel]",
		"          rows:",
		"            - [email]",
		"            - [phone]",
		"  # Business rules live",
	}, "\n"), 1)
	if got != want {
		t.Fatalf("file after add:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(out.Diff, "+    - id: pause-on-dispute") || !strings.Contains(out.Diff, "@@ -") {
		t.Errorf("diff = %s", out.Diff)
	}
	assertValid(t, set, path)
}

func TestScenarioUpsertReplacesTheScenarioWithTheSameID(t *testing.T) {
	set, path := editProject(t)

	out, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID:        "first-reminder-after-due-date",
		Statement: "Given an invoice unpaid three days after its due date\nWhen the dunning run starts\nThen the customer receives the first reminder\n",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Action != "replaced" {
		t.Fatalf("action = %q", out.Action)
	}
	rec := parseEdited(t, path)
	if n := len(rec.Contract.Scenarios); n != 2 {
		t.Fatalf("scenarios = %d, want 2", n)
	}
	first := rec.Contract.Scenarios[0]
	if !strings.Contains(first.Statement, "three days") || first.Source != "owner" {
		t.Fatalf("replaced scenario = %+v, want the new statement and its kept source", first)
	}
	got := readText(t, path)
	if !strings.Contains(got, "    # The first reminder is the one customers notice.\n    - id: first-reminder-after-due-date\n") {
		t.Errorf("the comment above the replaced scenario moved or doubled:\n%s", got)
	}
	if strings.Count(got, "The first reminder is the one customers notice") != 1 {
		t.Errorf("comment duplicated:\n%s", got)
	}
	if !strings.Contains(out.Diff, "-        Given an invoice unpaid one day after its due date") ||
		!strings.Contains(out.Diff, "+        Given an invoice unpaid three days after its due date") {
		t.Errorf("diff = %s", out.Diff)
	}
	assertValid(t, set, path)
}

func TestScenarioUpsertWritesNothingWhenTheResultBreaksTheSchema(t *testing.T) {
	set, path := editProject(t)

	_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID:        "Pause_On_Dispute",
		Statement: "Given an invoice in dunning\nWhen the customer disputes it\nThen reminders pause",
	}})
	if err == nil {
		t.Fatal("a scenario id that is not kebab-case must be refused")
	}
	if !strings.Contains(err.Error(), "was not changed") || !strings.Contains(err.Error(), "pattern") {
		t.Errorf("error = %v, want the schema finding", err)
	}
	if got := readText(t, path); got != editFixtureRecord {
		t.Fatalf("file changed despite the error:\n%s", got)
	}
}

func TestScenarioUpsertRejectsAnUnknownRecord(t *testing.T) {
	set, _ := editProject(t)

	_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/refunds", Scenario: scenarioInput{
		ID: "refund-once", Statement: "Given a paid invoice\nWhen it is refunded twice\nThen the second refund is refused",
	}})
	if err == nil || !strings.Contains(err.Error(), "unknown feature id") || !strings.Contains(err.Error(), "feature_find") {
		t.Fatalf("error = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(set.Primary().RecordsDir, "features/billing/invoice/refunds.yaml")); !os.IsNotExist(statErr) {
		t.Fatal("an unknown id must not create a record")
	}
}

func TestVerificationAddRefusesAnUnknownScenario(t *testing.T) {
	set, path := editProject(t)

	_, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_dunning.py::test_pause", Proves: []string{"stop-when-paid", "pause-on-dispute"},
	})
	if err == nil || !strings.Contains(err.Error(), "no scenario pause-on-dispute") || !strings.Contains(err.Error(), "first-reminder-after-due-date, stop-when-paid") {
		t.Fatalf("error = %v", err)
	}
	if got := readText(t, path); got != editFixtureRecord {
		t.Fatalf("file changed despite the error:\n%s", got)
	}
}

func TestVerificationAddRefusesAMissingTestFile(t *testing.T) {
	set, path := editProject(t)

	_, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_missing.py::test_pause", Proves: []string{"stop-when-paid"},
	})
	if err == nil || !strings.Contains(err.Error(), "tests/test_missing.py does not exist") {
		t.Fatalf("error = %v", err)
	}
	if got := readText(t, path); got != editFixtureRecord {
		t.Fatalf("file changed despite the error:\n%s", got)
	}
}

func TestVerificationAddMergesIntoTheTestsExistingEntry(t *testing.T) {
	set, path := editProject(t)

	out, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_dunning.py::test_first_reminder", Proves: []string{"first-reminder-after-due-date", "stop-when-paid"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Action != "merged" {
		t.Fatalf("action = %q", out.Action)
	}
	rec := parseEdited(t, path)
	entries := rec.Verification["unit_tests"]
	if len(entries) != 1 || strings.Join(entries[0].Proves, ",") != "first-reminder-after-due-date,stop-when-paid" {
		t.Fatalf("unit_tests = %+v", entries)
	}
	assertValid(t, set, path)

	again, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_dunning.py::test_first_reminder", Proves: []string{"stop-when-paid"},
	})
	if err != nil || again.Action != "unchanged" || again.Diff != "" {
		t.Fatalf("repeating the merge = %+v, %v; want unchanged without a diff", again, err)
	}
}

func TestVerificationAddCreatesAMissingKindAndKeepsComments(t *testing.T) {
	set, path := editProject(t)
	write(t, filepath.Join(filepath.Dir(path), "../../../../../tests/integration/test_run.py"), "def test_run():\n    pass\n")

	out, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "integration_tests",
		Test: "tests/integration/test_run.py::test_run", Proves: []string{"stop-when-paid"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Action != "added" {
		t.Fatalf("action = %q", out.Action)
	}
	got := readText(t, path)
	want := strings.Replace(editFixtureRecord, "lineage:\n", "  integration_tests:\n    - id: \"tests/integration/test_run.py::test_run\"\n      proves:\n        - stop-when-paid\nlineage:\n", 1)
	if got != want {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
	assertValid(t, set, path)
}

func TestVerificationAddCreatesTheVerificationSection(t *testing.T) {
	set, path := editProject(t)
	start := strings.Index(editFixtureRecord, "verification:")
	end := strings.Index(editFixtureRecord, "lineage:")
	original := editFixtureRecord[:start] + editFixtureRecord[end:]
	write(t, path, original)

	if _, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_dunning.py::test_first_reminder", Proves: []string{"first-reminder-after-due-date"},
	}); err != nil {
		t.Fatal(err)
	}
	got := readText(t, path)
	want := strings.Replace(original, "lineage:\n", "verification:\n  unit_tests:\n    - id: \"tests/test_dunning.py::test_first_reminder\"\n      proves:\n        - first-reminder-after-due-date\nlineage:\n", 1)
	if got != want {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
	assertValid(t, set, path)
}

// An error the record already had is not the edit's doing: the edit goes
// through, and the tool does not hide the old error by fixing it silently.
func TestScenarioUpsertIgnoresErrorsTheRecordAlreadyHad(t *testing.T) {
	set, path := editProject(t)
	broken := strings.Replace(editFixtureRecord, "tests/test_dunning.py::test_first_reminder", "tests/gone.py::test_first_reminder", 1)
	write(t, path, broken)

	out, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "stop-when-paid", Statement: "Given an invoice in dunning\nWhen it is paid in full\nThen no further reminder is sent",
	}})
	if err != nil {
		t.Fatalf("a pre-existing error must not block the edit: %v", err)
	}
	if out.Action != "replaced" || !strings.Contains(readText(t, path), "tests/gone.py") {
		t.Fatalf("output = %+v", out)
	}
}

func TestUnifiedDiffNamesTheChangedLines(t *testing.T) {
	before := "a\nb\nc\nd\ne\nf\ng\nh\n"
	after := "a\nb\nc\nd\nX\nf\ng\nh\n"
	got := unifiedDiff("r.yaml", []byte(before), []byte(after))
	want := "--- a/r.yaml\n+++ b/r.yaml\n@@ -2,7 +2,7 @@\n b\n c\n d\n-e\n+X\n f\n g\n h\n"
	if got != want {
		t.Fatalf("diff:\n%s\nwant:\n%s", got, want)
	}
}

// Through a real MCP session: the arguments an agent sends, examples with
// numeric cells included, reach the tools, and a refused edit comes back as a
// tool error the agent reads rather than a transport failure.
func TestRecordEditToolsOverMCP(t *testing.T) {
	set, path := editProject(t)
	server := buildMCPServer(set)

	added := callTool(t, server, "scenario_upsert", json.RawMessage(`{"id":"billing/invoice/dunning","scenario":{"id":"cap-reminders","statement":"Given an invoice with <sent> reminders\nWhen the dunning run starts\nThen <outcome>","examples":[{"columns":["sent","outcome"],"rows":[[3,"no reminder is sent"],["2","a reminder is sent"]]}]}}`))
	if added.IsError {
		t.Fatalf("scenario_upsert failed: %s", firstText(added))
	}
	if !strings.Contains(firstText(added), `"action":"added"`) || !strings.Contains(readText(t, path), "- [3, no reminder is sent]") {
		t.Fatalf("result %s\nfile:\n%s", firstText(added), readText(t, path))
	}

	// Leaving examples out of the JSON keeps the table; the tool tells an
	// absent field from an empty list.
	reworded := callTool(t, server, "scenario_upsert", json.RawMessage(`{"id":"billing/invoice/dunning","scenario":{"id":"cap-reminders","statement":"Given an invoice that already had <sent> reminders\nWhen the dunning run starts\nThen <outcome>"}}`))
	if reworded.IsError || !strings.Contains(readText(t, path), "- [3, no reminder is sent]") {
		t.Fatalf("rewording without examples dropped the table: %s\n%s", firstText(reworded), readText(t, path))
	}

	proved := callTool(t, server, "verification_add", json.RawMessage(`{"id":"billing/invoice/dunning","kind":"unit_tests","test":"tests/test_dunning.py::test_first_reminder","proves":["cap-reminders"]}`))
	if proved.IsError || !strings.Contains(firstText(proved), `"action":"merged"`) {
		t.Fatalf("verification_add = %s", firstText(proved))
	}

	before := readText(t, path)
	refused := callTool(t, server, "verification_add", json.RawMessage(`{"id":"billing/invoice/dunning","kind":"smoke_tests","test":"tests/test_dunning.py","proves":["cap-reminders"]}`))
	if !refused.IsError || !strings.Contains(firstText(refused), "unit_tests, property_tests, integration_tests, e2e_tests") {
		t.Fatalf("an unknown kind must be a tool error naming the kinds, got %s", firstText(refused))
	}
	if readText(t, path) != before {
		t.Fatal("a refused call changed the file")
	}
	assertValid(t, set, path)
}

// A new entry looks like the entries above it: a record that writes its ids
// plain and its proves lists inline gets one more such line, not a second
// style beside the first.
func TestVerificationAddWritesANewEntryLikeItsSiblings(t *testing.T) {
	set, path := editProject(t)
	inline := strings.Replace(editFixtureRecord, "      proves:\n        - first-reminder-after-due-date\n", "      proves: [first-reminder-after-due-date]\n", 1)
	write(t, path, inline)

	if _, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_dunning.py::test_stop", Proves: []string{"stop-when-paid"},
	}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(inline, "      proves: [first-reminder-after-due-date]\n", "      proves: [first-reminder-after-due-date]\n    - id: tests/test_dunning.py::test_stop\n      proves: [stop-when-paid]\n", 1)
	if got := readText(t, path); got != want {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
	assertValid(t, set, path)
}

func scenarioExamples(blocks ...scenarioExamplesInput) *[]scenarioExamplesInput {
	return &blocks
}

// outlineFixture turns stop-when-paid into an outline with a two-row table.
var outlineFixture = strings.Replace(editFixtureRecord, "        Then no further reminder is sent\n",
	"        Then no further <channel> reminder is sent\n      examples:\n        - columns: [channel]\n          rows:\n            - [email]\n            - [sms]\n", 1)

// Rewording an outline without repeating its table keeps the table; only an
// explicit empty list removes it, and a statement that still names a
// placeholder cannot lose the table that fills it.
func TestScenarioUpsertKeepsTheTableUnlessExamplesIsAnEmptyList(t *testing.T) {
	set, path := editProject(t)
	write(t, path, outlineFixture)

	if _, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "stop-when-paid", Statement: "Given an invoice in dunning\nWhen it is paid in full\nThen no further <channel> reminder is sent",
	}}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(outlineFixture, "When it is paid\n", "When it is paid in full\n", 1)
	if got := readText(t, path); got != want {
		t.Fatalf("leaving examples out must keep the table:\n%s\nwant:\n%s", got, want)
	}
	assertValid(t, set, path)

	_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "stop-when-paid", Statement: "Given an invoice in dunning\nWhen it is paid in full\nThen no further <channel> reminder is sent",
		Examples: scenarioExamples(),
	}})
	if err == nil || !strings.Contains(err.Error(), "<channel>") || !strings.Contains(err.Error(), "no examples table") {
		t.Fatalf("removing the table under a placeholder must be refused, got %v", err)
	}
	if got := readText(t, path); got != want {
		t.Fatalf("a refused edit changed the file:\n%s", got)
	}

	if _, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "stop-when-paid", Statement: "Given an invoice in dunning\nWhen it is paid in full\nThen no further reminder is sent",
		Examples: scenarioExamples(),
	}}); err != nil {
		t.Fatal(err)
	}
	if got, want := readText(t, path), strings.Replace(editFixtureRecord, "When it is paid\n", "When it is paid in full\n", 1); got != want {
		t.Fatalf("examples: [] must remove the table:\n%s\nwant:\n%s", got, want)
	}
	assertValid(t, set, path)
}

func TestScenarioUpsertRefusesANewOutlineWithoutATable(t *testing.T) {
	set, path := editProject(t)

	_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "remind-by-channel", Statement: "Given an invoice in dunning\nWhen the run starts\nThen a <channel> reminder is sent",
	}})
	if err == nil || !strings.Contains(err.Error(), "<channel>") {
		t.Fatalf("a placeholder without a table must be refused, got %v", err)
	}
	if got := readText(t, path); got != editFixtureRecord {
		t.Fatalf("a refused edit changed the file:\n%s", got)
	}
}

// The MCP server runs tool calls concurrently. Every edit must land: eight
// parallel upserts leave eight new scenarios, not the one written last.
func TestRecordEditsInParallelKeepEveryWrite(t *testing.T) {
	set, path := editProject(t)

	const n = 8
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
				ID: fmt.Sprintf("parallel-%d", i), Statement: "Given a parallel edit\nWhen it is written\nThen it is kept",
			}})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("parallel upsert: %v", err)
		}
	}
	rec := parseEdited(t, path)
	ids := map[string]bool{}
	for _, s := range rec.Contract.Scenarios {
		ids[s.ID] = true
	}
	for i := 0; i < n; i++ {
		if !ids[fmt.Sprintf("parallel-%d", i)] {
			t.Errorf("parallel-%d was lost:\n%s", i, readText(t, path))
		}
	}
	assertValid(t, set, path)
}

// A file another process wrote after the edit read it is not overwritten.
func TestCommitRecordEditRefusesAFileChangedMeanwhile(t *testing.T) {
	set, path := editProject(t)
	reg := set.Primary()
	rec, err := loadRecordText(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := []byte(strings.Replace(string(rec.text), "When it is paid\n", "When it is paid in full\n", 1))
	meanwhile := strings.Replace(editFixtureRecord, "team: billing", "team: collections", 1)
	write(t, path, meanwhile)

	_, err = commitRecordEdit(reg, path, rec, edited, "replaced")
	if !errors.Is(err, errRecordChanged) || !strings.Contains(err.Error(), "retry") {
		t.Fatalf("error = %v, want the record-changed error", err)
	}
	if got := readText(t, path); got != meanwhile {
		t.Fatalf("the other writer's change was overwritten:\n%s", got)
	}
}

func TestRecordEditRefusesIDsOutsideTheFeaturesDirectory(t *testing.T) {
	set, path := editProject(t)
	root := set.Primary().Root
	outside := filepath.Join(root, "outside/thing.yaml")
	policy := filepath.Join(root, "docs/facets/policies/p.yaml")
	write(t, outside, editFixtureRecord)
	write(t, policy, editFixtureRecord)
	if err := os.Symlink(outside, filepath.Join(filepath.Dir(path), "linked.yaml")); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{
		"../../../outside/thing",
		"../policies/p",
		"billing/../billing/invoice/dunning",
		"/billing/invoice/dunning",
		"billing//invoice/dunning",
		"billing/invoice/linked",
	} {
		t.Run(id, func(t *testing.T) {
			_, err := scenarioUpsert(set, scenarioUpsertInput{ID: id, Scenario: scenarioInput{ID: "zz-new", Statement: "Given a\nWhen b\nThen c"}})
			if err == nil {
				t.Fatal("the id must be refused")
			}
			_, err = verificationAdd(set, verificationAddInput{ID: id, Kind: "unit_tests", Test: "tests/test_dunning.py::test_first_reminder", Proves: []string{"stop-when-paid"}})
			if err == nil {
				t.Fatal("the id must be refused by verification_add too")
			}
		})
	}
	for _, p := range []string{outside, policy} {
		if got := readText(t, p); got != editFixtureRecord {
			t.Errorf("%s was changed:\n%s", p, got)
		}
	}
	if got := readText(t, path); got != editFixtureRecord {
		t.Errorf("the record was changed through a non-canonical id:\n%s", got)
	}
}

// A keep-chomped statement (|+) at the end of the list owns the blank lines
// after it; appending below them would change its value. The decoded record
// before and after the edit must differ only where the edit was asked to
// change it, so this edit is refused instead of written.
func TestScenarioUpsertRefusesAnEditThatWouldChangeAnotherValue(t *testing.T) {
	set, path := editProject(t)
	keep := strings.Replace(editFixtureRecord, "      statement: |\n        Given an invoice in dunning\n        When it is paid\n        Then no further reminder is sent\n",
		"      statement: |+\n        Given an invoice in dunning\n        When it is paid\n        Then no further reminder is sent\n\n\n", 1)
	write(t, path, keep)

	_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "pause-on-dispute", Statement: "Given an invoice in dunning\nWhen the customer disputes it\nThen reminders pause",
	}})
	if err == nil || !strings.Contains(err.Error(), "not asked to change") || !strings.Contains(err.Error(), "contract") {
		t.Fatalf("error = %v, want the refusal naming contract", err)
	}
	if got := readText(t, path); got != keep {
		t.Fatalf("a refused edit changed the file:\n%s", got)
	}
}

// A record whose contract ends the file without a final newline takes an
// added and a replaced scenario; the file gains the newline and says so.
func TestScenarioUpsertEditsARecordWithoutAFinalNewline(t *testing.T) {
	set, path := editProject(t)
	contractStart := strings.Index(editFixtureRecord, "contract:")
	verificationStart := strings.Index(editFixtureRecord, "verification:")
	lineageStart := strings.Index(editFixtureRecord, "lineage:")
	contract := strings.Replace(editFixtureRecord[contractStart:verificationStart], "  # Business rules live in the rules model.\n", "", 1)
	original := editFixtureRecord[:contractStart] + editFixtureRecord[lineageStart:] + strings.TrimSuffix(contract, "\n")
	write(t, path, original)

	out, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "pause-on-dispute", Statement: "Given an invoice in dunning\nWhen the customer disputes it\nThen reminders pause",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Note, "no final newline") {
		t.Errorf("note = %q, want the added newline named", out.Note)
	}
	want := original + "\n    - id: pause-on-dispute\n      statement: |\n        Given an invoice in dunning\n        When the customer disputes it\n        Then reminders pause\n"
	if got := readText(t, path); got != want {
		t.Fatalf("file after add:\n%q\nwant:\n%q", got, want)
	}
	assertValid(t, set, path)

	write(t, path, original)
	if _, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "stop-when-paid", Statement: "Given an invoice in dunning\nWhen it is paid in full\nThen no further reminder is sent",
	}}); err != nil {
		t.Fatal(err)
	}
	if got, want := readText(t, path), strings.Replace(original, "When it is paid\n", "When it is paid in full\n", 1)+"\n"; got != want {
		t.Fatalf("file after replace:\n%q\nwant:\n%q", got, want)
	}
	assertValid(t, set, path)
}

// A CRLF record stays CRLF: the new lines end like the lines around them.
func TestRecordEditKeepsCRLFLineEndings(t *testing.T) {
	set, path := editProject(t)
	write(t, path, strings.ReplaceAll(editFixtureRecord, "\n", "\r\n"))

	if _, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "pause-on-dispute", Statement: "Given an invoice in dunning\nWhen the customer disputes it\nThen reminders pause",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_dunning.py::test_first_reminder", Proves: []string{"pause-on-dispute"},
	}); err != nil {
		t.Fatal(err)
	}
	got := readText(t, path)
	if lf, crlf := strings.Count(got, "\n"), strings.Count(got, "\r\n"); lf != crlf {
		t.Fatalf("%d of %d line breaks are CRLF:\n%q", crlf, lf, got)
	}
	want := strings.ReplaceAll(strings.Replace(strings.Replace(editFixtureRecord,
		"  # Business rules live", "    - id: pause-on-dispute\n      statement: |\n        Given an invoice in dunning\n        When the customer disputes it\n        Then reminders pause\n  # Business rules live", 1),
		"        - first-reminder-after-due-date\n", "        - first-reminder-after-due-date\n        - pause-on-dispute\n", 1), "\n", "\r\n")
	if got != want {
		t.Fatalf("file:\n%q\nwant:\n%q", got, want)
	}
	assertValid(t, set, path)
}

// Layouts the line splice cannot edit safely are refused with a message that
// says what to change, and nothing is written.
func TestScenarioUpsertRefusesLayoutsItCannotEdit(t *testing.T) {
	for _, tc := range []struct {
		name, record, id, want string
	}{
		{
			name: "inline scenario",
			record: strings.Replace(editFixtureRecord, "    - id: stop-when-paid\n      statement: |\n        Given an invoice in dunning\n        When it is paid\n        Then no further reminder is sent\n",
				"    - {id: stop-when-paid, statement: \"Given x\\nWhen y\\nThen z\\n\"}\n", 1),
			id: "stop-when-paid", want: "written inline",
		},
		{
			name: "anchor and alias",
			record: strings.Replace(strings.Replace(editFixtureRecord, "      statement: |\n        Given an invoice unpaid", "      statement: &first |\n        Given an invoice unpaid", 1),
				"      source: owner\n", "      source: owner\n      notes: *first\n", 1),
			id: "first-reminder-after-due-date", want: "anchors or aliases",
		},
		{
			name:   "duplicate scenario id",
			record: strings.Replace(editFixtureRecord, "    - id: stop-when-paid", "    - id: first-reminder-after-due-date", 1),
			id:     "first-reminder-after-due-date", want: "2 times",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set, path := editProject(t)
			write(t, path, tc.record)
			_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{ID: tc.id, Statement: "Given a\nWhen b\nThen c"}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if got := readText(t, path); got != tc.record {
				t.Fatalf("a refused edit changed the file:\n%s", got)
			}
		})
	}
}

func TestVerificationAddFillsAnEmptyInlineList(t *testing.T) {
	set, path := editProject(t)
	empty := strings.Replace(editFixtureRecord, "  unit_tests:\n    - id: tests/test_dunning.py::test_first_reminder\n      proves:\n        - first-reminder-after-due-date\n", "  unit_tests: []\n", 1)
	write(t, path, empty)

	out, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_dunning.py::test_first_reminder", Proves: []string{"stop-when-paid"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Action != "added" {
		t.Fatalf("action = %q", out.Action)
	}
	want := strings.Replace(empty, "  unit_tests: []\n", "  unit_tests:\n    - id: \"tests/test_dunning.py::test_first_reminder\"\n      proves:\n        - stop-when-paid\n", 1)
	if got := readText(t, path); got != want {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
	assertValid(t, set, path)
}

// linkedRecord turns the fixture record into a relative symbolic link to a
// target elsewhere inside the features directory, with the given mode.
func linkedRecord(t *testing.T, path string, mode os.FileMode) string {
	t.Helper()
	features := filepath.Dir(filepath.Dir(filepath.Dir(path)))
	target := filepath.Join(features, "shared", "dunning-target.yaml")
	write(t, target, editFixtureRecord)
	if err := os.Chmod(target, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Dir(path), target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, path); err != nil {
		t.Fatal(err)
	}
	return target
}

func TestRecordEditKeepsASymlinkedRecordALink(t *testing.T) {
	set, path := editProject(t)
	target := linkedRecord(t, path, 0o640)

	_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID: "zz-linked", Statement: "Given a linked record\nWhen it is edited\nThen the target changes",
	}})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the record link was replaced by a regular file (mode %v)", info.Mode())
	}
	if !strings.Contains(readText(t, target), "id: zz-linked") {
		t.Fatalf("the link target was not updated:\n%s", readText(t, target))
	}
	targetInfo, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if got := targetInfo.Mode().Perm(); got != 0o640 {
		t.Fatalf("target mode = %v, want 0640", got)
	}
	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(target), ".dunning-target.yaml.*"))
	if err != nil || len(leftovers) > 0 {
		t.Fatalf("temporary files left beside the target: %v, %v", leftovers, err)
	}
	assertValid(t, set, path)
}

// The write itself refuses a link that resolves outside the features
// directory, even when the link was swapped after editableRecord checked it.
func TestWriteFileAtomicallyRefusesALinkResolvingOutsideTheFeaturesDirectory(t *testing.T) {
	set, path := editProject(t)
	reg := set.Primary()
	outside := filepath.Join(reg.Root, "outside", "thing.yaml")
	write(t, outside, editFixtureRecord)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}

	err := writeFileAtomically(reg.CategoryDir("features"), path, []byte(editFixtureRecord), []byte("changed: true\n"))
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("error = %v, want the link to be refused", err)
	}
	if got := readText(t, outside); got != editFixtureRecord {
		t.Fatalf("the file outside the features directory was changed:\n%s", got)
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v, %v", info, err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(outside), ".thing.yaml.*"))
	if len(leftovers) > 0 {
		t.Fatalf("temporary files were created outside: %v", leftovers)
	}
}

func TestWriteFileAtomicallyKeepsTheFileMode(t *testing.T) {
	set, path := editProject(t)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomically(set.Primary().CategoryDir("features"), path, []byte(editFixtureRecord), []byte(editFixtureRecord+"# edited\n")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %v, want 0600", got)
	}
}
