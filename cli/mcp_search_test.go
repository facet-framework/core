// Fixtures below contain example @facet: tags; this file demonstrates the
// syntax rather than implementing a feature.
// @facet-ignore-file

package cli

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

// searchRegistry is a small registry whose records each hold one distinctive
// word in a single field, so a test can tell which field a search reached.
func searchRegistry(t *testing.T) facet.RegistrySet {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "docs/facets/features/expression-printing/publishing/printing--export-latex.yaml"), `schema_version: "0.1"
id: expression-printing/publishing/printing--export-latex
lifecycle: active
intent:
  summary: >-
    Produce LaTeX source from expressions for typeset documents.
  decision_records:
    - docs/adr/0001-latex.md
contract:
  scenarios:
    - id: select-math-mode
      statement: |
        Given the expression x + y
        When latex is called with mode='inline'
        Then it returns $x + y$
      examples:
        - name: math mode wrappers
          columns: [call, output]
          rows:
            - ['latex(x + y)', 'x + y']
    - id: reject-unknown-math-mode
      statement: |
        Given the expression x + y
        When latex is called with mode='foo'
        Then it raises ValueError
verification:
  unit_tests:
    - id: sympy/printing/tests/test_latex.py::test_mode
      proves: [select-math-mode, reject-unknown-math-mode]
knowledge:
  not_for:
    question: When is this the wrong tool for the job?
    answer: Use the pretty printer for output on a terminal.
`)
	write(t, filepath.Join(root, "docs/facets/features/expression-printing/publishing/printing--pretty.yaml"), `schema_version: "0.1"
id: expression-printing/publishing/printing--pretty
lifecycle: active
intent:
  summary: Render expressions as two-dimensional text.
`)
	write(t, filepath.Join(root, "docs/facets/features/algebra/quaternions/quaternion-rotation.yaml"), `schema_version: "0.1"
id: algebra/quaternions/quaternion-rotation
lifecycle: planned
intent:
  summary: Rotate vectors with unit quaternions.
contract:
  scenarios:
    - id: avoid-axis-singularity
      statement: |
        Given a rotation through ninety degrees about two axes
        When it is composed
        Then no gimbal lock occurs
verification:
  unit_tests:
    - id: sympy/algebra/tests/test_quaternion.py::test_from_axis_angle
      proves: [avoid-axis-singularity]
`)
	write(t, filepath.Join(root, "docs/facets/features/core/arithmetic/modulo.yaml"), `schema_version: "0.1"
id: core/arithmetic/modulo
lifecycle: active
intent:
  summary: Remainder of integer division.
contract:
  scenarios:
    - id: remainder-of-integers
      statement: Given two integers When the remainder is taken Then it has the sign of the divisor
      examples:
        - name: animals
          columns: [a, b]
          rows:
            - [zebra, 3]
knowledge:
  common_pitfalls:
    question: What mistakes do users make?
    answer: Mod(x, 2) stays unevaluated for a symbolic x.
`)
	write(t, filepath.Join(root, "src/quat/rotate.py"),
		"# @facet: algebra/quaternions/quaternion-rotation\ndef rotate(): pass\n")
	return facet.OpenSet(root)
}

func findIDs(out findOutput) []string {
	ids := make([]string, 0, len(out.Matches))
	for _, m := range out.Matches {
		ids = append(ids, m.ID)
	}
	return ids
}

// Words are matched one by one, in any order; the whole query need not occur
// anywhere as written.
func TestFeatureFindMatchesAMultiWordQuery(t *testing.T) {
	out, err := featureFind(searchRegistry(t), findInput{Query: "Printing LaTeX pretty"})
	if err != nil {
		t.Fatal(err)
	}
	ids := findIDs(out)
	want := []string{
		"expression-printing/publishing/printing--export-latex",
		"expression-printing/publishing/printing--pretty",
	}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("matches = %v, want %v", ids, want)
	}
	if out.Total != 2 {
		t.Errorf("total = %d, want 2", out.Total)
	}
}

// A record holding every word ranks above one holding fewer, even when the
// partial match sits in the heavier id field.
func TestFeatureFindRanksAllWordsAbovePartialMatches(t *testing.T) {
	out, err := featureFind(searchRegistry(t), findInput{Query: "pretty latex"})
	if err != nil {
		t.Fatal(err)
	}
	ids := findIDs(out)
	if len(ids) != 2 || ids[0] != "expression-printing/publishing/printing--export-latex" {
		t.Fatalf("matches = %v, want the record holding both words first", ids)
	}
	// A single word matching an id outranks the same word in a knowledge answer.
	single, err := featureFind(searchRegistry(t), findInput{Query: "pretty"})
	if err != nil {
		t.Fatal(err)
	}
	if got := findIDs(single); len(got) != 2 || got[0] != "expression-printing/publishing/printing--pretty" {
		t.Fatalf("matches = %v, want the record named pretty first", got)
	}
}

// A word that appears only in a scenario statement finds the record, and the
// hit names the scenario to read.
func TestFeatureFindReachesAScenarioStatementAndNamesTheScenario(t *testing.T) {
	out, err := featureFind(searchRegistry(t), findInput{Query: "gimbal"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Matches) != 1 || out.Matches[0].ID != "algebra/quaternions/quaternion-rotation" {
		t.Fatalf("matches = %v", findIDs(out))
	}
	hits := out.Matches[0].Hits
	if len(hits) == 0 || hits[0].Field != "scenario" || hits[0].Ref != "avoid-axis-singularity" {
		t.Fatalf("hits = %+v, want the scenario avoid-axis-singularity", hits)
	}
	if !strings.Contains(hits[0].Snippet, "gimbal lock") {
		t.Errorf("snippet = %q, want the text around the match", hits[0].Snippet)
	}
}

// A test path in verification finds its record, written as a test runner
// prints it; the "file::test" form is not taken for a registry prefix.
func TestFeatureFindReachesAVerificationTestPath(t *testing.T) {
	out, err := featureFind(searchRegistry(t), findInput{Query: "test_quaternion.py::test_from_axis_angle"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Matches) == 0 || out.Matches[0].ID != "algebra/quaternions/quaternion-rotation" {
		t.Fatalf("matches = %v, want the quaternion record first", findIDs(out))
	}
	hit := out.Matches[0].Hits[0]
	if hit.Field != "verification" || hit.Ref != "sympy/algebra/tests/test_quaternion.py::test_from_axis_angle" {
		t.Fatalf("hit = %+v, want the verification entry", hit)
	}
}

// Example cells, knowledge answers and anchor paths are searched too, each
// reported under its own field.
func TestFeatureFindReachesExamplesKnowledgeAndAnchors(t *testing.T) {
	cases := []struct {
		query, id, field, ref string
	}{
		{"zebra", "core/arithmetic/modulo", "example", "remainder-of-integers"},
		{"unevaluated", "core/arithmetic/modulo", "knowledge", "common_pitfalls"},
		{"src/quat", "algebra/quaternions/quaternion-rotation", "anchor", "src/quat/rotate.py"},
	}
	set := searchRegistry(t)
	for _, c := range cases {
		out, err := featureFind(set, findInput{Query: c.query})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Matches) != 1 || out.Matches[0].ID != c.id {
			t.Errorf("%q: matches = %v, want %s", c.query, findIDs(out), c.id)
			continue
		}
		hit := out.Matches[0].Hits[0]
		if hit.Field != c.field || hit.Ref != c.ref {
			t.Errorf("%q: hit = %+v, want field %s ref %s", c.query, hit, c.field, c.ref)
		}
	}
}

// Hits are capped and their snippets stay short whatever the field's length.
func TestFeatureFindCapsHitsAndSnippets(t *testing.T) {
	out, err := featureFind(searchRegistry(t), findInput{Query: "latex"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Matches) != 1 {
		t.Fatalf("matches = %v", findIDs(out))
	}
	hits := out.Matches[0].Hits
	if len(hits) == 0 || len(hits) > maxHits {
		t.Fatalf("hits = %d, want 1..%d", len(hits), maxHits)
	}
	for _, h := range hits {
		if h.Field == "id" || h.Field == "intent" {
			t.Errorf("hit %+v repeats what the result already carries", h)
		}
	}
	for _, h := range hits {
		if n := len([]rune(h.Snippet)); n > snippetWidth {
			t.Errorf("snippet of %d runes exceeds %d: %q", n, snippetWidth, h.Snippet)
		}
	}
	long := strings.Repeat("word ", 100) + "needle " + strings.Repeat("tail ", 100)
	snip := snippetAround(long, strings.Index(long, "needle"))
	if n := len([]rune(snip)); n > snippetWidth || !strings.Contains(snip, "needle") {
		t.Errorf("snippet %q (%d runes) must hold the match within %d runes", snip, n, snippetWidth)
	}
}

// The filtering modes and the registry prefix keep registry order and carry
// no hits.
func TestFeatureFindModesAndRegistryPrefix(t *testing.T) {
	set := searchRegistry(t)
	out, err := featureFind(set, findInput{Query: "planned", Mode: "by_lifecycle"})
	if err != nil {
		t.Fatal(err)
	}
	if ids := findIDs(out); !reflect.DeepEqual(ids, []string{"algebra/quaternions/quaternion-rotation"}) {
		t.Fatalf("by_lifecycle = %v", ids)
	}
	if out.Matches[0].Hits != nil {
		t.Errorf("a filter must not report hits, got %+v", out.Matches[0].Hits)
	}
	byPath, err := featureFind(set, findInput{Query: "src/quat", Mode: "by_anchor_path"})
	if err != nil {
		t.Fatal(err)
	}
	if ids := findIDs(byPath); !reflect.DeepEqual(ids, []string{"algebra/quaternions/quaternion-rotation"}) {
		t.Fatalf("by_anchor_path = %v", ids)
	}

	mono := monorepo(t)
	admin, err := featureFind(mono, findInput{Query: "admin:staff sign-in"})
	if err != nil {
		t.Fatal(err)
	}
	if ids := findIDs(admin); !reflect.DeepEqual(ids, []string{"admin:auth/login/password"}) {
		t.Fatalf("admin:staff = %v", ids)
	}
	none, err := featureFind(mono, findInput{Query: "storefront:staff"})
	if err != nil {
		t.Fatal(err)
	}
	if none.Total != 0 {
		t.Fatalf("storefront:staff = %v, want nothing", findIDs(none))
	}
}

// Mutation: take any word before ':' for a registry. The queries
// below then scope to a registry nobody declared and find nothing.
func TestFeatureFindSearchesAPrefixThatNamesNoRegistryAsText(t *testing.T) {
	set := searchRegistry(t)
	for _, q := range []string{
		"latex: pretty",
		"tests::test_mode",
		"sympy/printing/tests/test_latex.py::test_mode",
	} {
		out, err := featureFind(set, findInput{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		if ids := findIDs(out); len(ids) == 0 || ids[0] != "expression-printing/publishing/printing--export-latex" {
			t.Errorf("%q = %v, want the latex record first", q, ids)
		}
	}

	mono := monorepo(t)
	unknown, err := featureFind(mono, findInput{Query: "billing:password"})
	if err != nil {
		t.Fatal(err)
	}
	if unknown.Total != 2 {
		t.Fatalf("an undeclared registry prefix must be searched as text in every registry, got %v", findIDs(unknown))
	}
	// '::' is text even after a declared registry's name.
	if wanted, text := splitQueryRegistry(mono, "admin::password"); wanted != "" || text != "admin::password" {
		t.Fatalf("admin::password split into %q and %q, want no registry", wanted, text)
	}
}

// Mutation: count a short word as matched wherever it occurs. The record that
// holds "x" only inside "expressions" then joins the all-words group and,
// by its heavier intent, outranks the record holding "x" as a word.
func TestRecordScoreCountsAShortWordOnlyWhole(t *testing.T) {
	text := func(s string) []searchText {
		return []searchText{{field: "intent", weight: weightIntent, text: s, lower: strings.ToLower(s)}}
	}
	tokens := queryTokens("rotate x")
	whole, _, _ := recordScore(text("rotate x about an axis"), tokens)
	fragment, score, _ := recordScore(text("rotate expressions"), tokens)
	if whole != 2 || fragment != 1 || score == 0 {
		t.Fatalf("matched whole=%d fragment=%d (score %v), want 2 and 1 with a fragment still scored", whole, fragment, score)
	}
	long, _, _ := recordScore(text("rotated matrices"), queryTokens("rotate matrix"))
	if long != 1 {
		t.Fatalf("a word of three or more characters still matches inside a longer word: got %d, want 1", long)
	}
}

// By default feature_get answers with the compact view: no parsed record,
// but every scenario, test and section an agent needs to choose what to read.
func TestFeatureGetReturnsACompactViewByDefault(t *testing.T) {
	out, err := featureGet(searchRegistry(t), getInput{ID: "expression-printing/publishing/printing--export-latex"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Records) != 1 {
		t.Fatalf("records = %d", len(out.Records))
	}
	v := out.Records[0]
	if v.Record != nil {
		t.Fatalf("the compact view must not carry the parsed record, got %v", v.Record)
	}
	if v.Summary != "Produce LaTeX source from expressions for typeset documents." {
		t.Errorf("summary = %q", v.Summary)
	}
	wantScenarios := []scenarioLine{
		{ID: "select-math-mode", Statement: "Given the expression x + y"},
		{ID: "reject-unknown-math-mode", Statement: "Given the expression x + y"},
	}
	if !reflect.DeepEqual(v.Scenarios, wantScenarios) {
		t.Errorf("scenarios = %+v", v.Scenarios)
	}
	wantVerification := []verificationLine{{Kind: "unit_tests", ID: "sympy/printing/tests/test_latex.py::test_mode",
		Proves: []string{"select-math-mode", "reject-unknown-math-mode"}}}
	if !reflect.DeepEqual(v.Verification, wantVerification) {
		t.Errorf("verification = %+v", v.Verification)
	}
	if !reflect.DeepEqual(v.DecisionRecords, []string{"docs/adr/0001-latex.md"}) {
		t.Errorf("decision_records = %v", v.DecisionRecords)
	}
	sections := map[string]int{}
	for _, s := range v.Sections {
		sections[s.Name] = s.Bytes
	}
	for _, name := range []string{"intent", "contract", "contract.scenarios", "verification", "knowledge"} {
		if sections[name] == 0 {
			t.Errorf("section %s missing or empty in %+v", name, v.Sections)
		}
	}

	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "latex(x + y)") || strings.Contains(string(raw), "terminal") {
		t.Errorf("the compact view must leave examples and knowledge answers out: %s", raw)
	}
}

// full: true returns the whole parsed record and nothing of the compact view.
func TestFeatureGetFullReturnsTheWholeRecord(t *testing.T) {
	set := searchRegistry(t)
	id := "expression-printing/publishing/printing--export-latex"
	out, err := featureGet(set, getInput{ID: id, Full: true})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := facet.LoadRecord(set.Primary().PathForID(id), "features")
	if err != nil {
		t.Fatal(err)
	}
	v := out.Records[0]
	if !reflect.DeepEqual(v.Record, rec.Fields) {
		t.Fatalf("record = %v, want the parsed file %v", v.Record, rec.Fields)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"summary", "scenarios", "verification", "decision_records", "sections"} {
		if _, ok := keys[k]; ok {
			t.Errorf("the full view must not carry %q", k)
		}
	}

	// A facet filter reads parsed fields by name, so it narrows the full record.
	narrowed, err := featureGet(set, getInput{ID: id, Facets: []string{"intent"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := narrowed.Records[0].Record; len(got) != 1 || got["intent"] == nil {
		t.Fatalf("facets [intent] = %v", got)
	}
}

// A word typed with capitals, such as a class name, counts more where the
// text spells it the same way as a whole word than inside a longer word.
func TestRecordScorePrefersAWholeWordSpeltAsTyped(t *testing.T) {
	text := func(s string) []searchText {
		return []searchText{{field: "scenario", weight: weightScenario, text: s, lower: strings.ToLower(s)}}
	}
	tokens := queryTokens("Mod")
	_, exact, _ := recordScore(text("evaluate Mod(x, 2)"), tokens)
	_, folded, _ := recordScore(text("evaluate mod(x, 2)"), tokens)
	_, fragment, _ := recordScore(text("evaluate the model"), tokens)
	if !(exact > folded && folded > fragment && fragment > 0) {
		t.Fatalf("scores exact=%v folded=%v fragment=%v, want exact > folded > fragment > 0", exact, folded, fragment)
	}
}

// A word search defaults to ten results; total still counts every match.
func TestFeatureFindWordSearchDefaultsToTenResults(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 12; i++ {
		id := "billing/invoice/send-" + string(rune('a'+i))
		write(t, filepath.Join(root, "docs/facets/features/"+id+".yaml"),
			"schema_version: \"0.1\"\nid: "+id+"\nlifecycle: active\nintent:\n  summary: Sends an invoice.\n")
	}
	set := facet.OpenSet(root)
	out, err := featureFind(set, findInput{Query: "invoice"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Matches) != 10 || out.Total != 12 {
		t.Fatalf("matches = %d, total = %d, want 10 of 12", len(out.Matches), out.Total)
	}
	all, err := featureFind(set, findInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Matches) != 12 {
		t.Fatalf("an empty query lists up to 25, got %d", len(all.Matches))
	}
}

// Mutation: read the record file first in fillCompactView and return when
// that fails. A record removed after it was parsed then loses its whole
// compact view instead of only the section sizes.
func TestFillCompactViewDropsOnlySectionsWhenTheFileIsGone(t *testing.T) {
	set := searchRegistry(t)
	id := "expression-printing/publishing/printing--export-latex"
	rec, err := facet.LoadRecord(set.Primary().PathForID(id), "features")
	if err != nil {
		t.Fatal(err)
	}
	rec.Path = filepath.Join(t.TempDir(), "gone.yaml")
	var view recordView
	fillCompactView(&view, rec)
	if view.Sections != nil {
		t.Errorf("sections = %+v, want none for an unreadable file", view.Sections)
	}
	if view.Summary == "" || len(view.Scenarios) != 2 || len(view.Verification) != 1 {
		t.Fatalf("the parsed parts of the view are missing: %+v", view)
	}
}
