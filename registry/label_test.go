// Fixtures here contain example @facet: tags; this file demonstrates the
// syntax rather than implementing a feature, so it opts out of scanning.
// @facet-ignore-file

package facet

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var labelLine = regexp.MustCompile(`(?m)^label: .*\n`)

// labelFeature is a feature record whose record label and scenario label are
// filled in by the caller; an empty argument leaves the key out.
func labelFeature(recordLabel, scenarioLabel string) string {
	var b strings.Builder
	b.WriteString("schema_version: \"0.1\"\nid: ui/panel/open-record\n")
	if recordLabel != "" {
		b.WriteString("label: " + recordLabel + "\n")
	}
	b.WriteString("lifecycle: planned\n" +
		"intent:\n  summary: A record that exists to test the display label of records.\n" +
		"contract:\n  scenarios:\n    - id: opens-from-list\n")
	if scenarioLabel != "" {
		b.WriteString("      label: " + scenarioLabel + "\n")
	}
	b.WriteString("      statement: |\n        Given a list of records\n        When the user selects one\n        Then the record opens\n" +
		"lineage:\n  owner:\n    team: tasks\n  created_at: \"2026-12-01\"\n")
	return b.String()
}

// validateLabelDoc loads text as a record of category and validates it
// against the shipped schema file, returning the validation error.
func validateLabelDoc(t *testing.T, schemaFile, category, text string) error {
	t.Helper()
	path := filepath.Join(t.TempDir(), "record.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := LoadRecord(path, category)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := compileSchema(SourceTestPath(t, "schema", schemaFile))
	if err != nil {
		t.Fatal(err)
	}
	return schema.Validate(rec.Fields)
}

func TestFeatureSchemaAcceptsRecordAndScenarioLabels(t *testing.T) {
	for name, text := range map[string]string{
		"without labels":       labelFeature("", ""),
		"record label":         labelFeature("Open a record", ""),
		"scenario label":       labelFeature("", "Open from the list"),
		"both, non-ASCII":      labelFeature("Ouvrir un élément", "Depuis la liste"),
		"single character":     labelFeature("X", "Y"),
		"inner spaces allowed": labelFeature("Open  a   record", ""),
		"accents, inner space": labelFeature("Ouvrir la fiche", "Modifier la taille à l’écran"),
		"inner NBSP allowed":   labelFeature(`"Open\u00a0record"`, ""),
	} {
		if err := validateLabelDoc(t, "facet.schema.json", "features", text); err != nil {
			t.Errorf("%s: want schema-valid, got %v", name, err)
		}
	}
}

func TestFeatureSchemaRejectsMalformedLabels(t *testing.T) {
	long := strings.Repeat("a", 121)
	for name, text := range map[string]string{
		"empty record label":         labelFeature(`""`, ""),
		"empty scenario label":       labelFeature("", `""`),
		"numeric record label":       labelFeature("42", ""),
		"list scenario label":        labelFeature("", "[a, b]"),
		"leading whitespace":         labelFeature(`" Open"`, ""),
		"trailing whitespace":        labelFeature("", `"Open "`),
		"line break":                 labelFeature(`"Open\na record"`, ""),
		"longer than 120 runes":      labelFeature(long, ""),
		"scenario label too long":    labelFeature("", long),
		"whitespace only":            labelFeature(`" "`, ""),
		"leading NBSP":               labelFeature(`"\u00a0Open"`, ""),
		"trailing NBSP":              labelFeature("", `"Open\u00a0"`),
		"leading vertical tab":       labelFeature(`"\vOpen"`, ""),
		"inner carriage return":      labelFeature(`"a\rb"`, ""),
		"inner next line":            labelFeature("", `"a\u0085b"`),
		"inner line separator":       labelFeature(`"a\u2028b"`, ""),
		"inner paragraph separator":  labelFeature("", `"a\u2029b"`),
		"trailing ideographic space": labelFeature(`"Open\u3000"`, ""),
		"null scenario label":        labelFeature("", "null"),
	} {
		if err := validateLabelDoc(t, "facet.schema.json", "features", text); err == nil {
			t.Errorf("%s: want a schema error, got none", name)
		}
	}
}

func TestAdjacentRecordSchemasAcceptALabel(t *testing.T) {
	for _, tc := range []struct{ schema, category, text string }{
		{"assumption.schema.json", "assumptions", "schema_version: \"0.1\"\nid: assumption/pricing/single-code\nlabel: One code per cart\n" +
			"statement: Users expect at most one discount code per cart.\nreview_by: \"2027-01-01\"\ncriticality: low\nrisk_if_false: Stacking would need a redesign.\n"},
		{"policy.schema.json", "policies", "schema_version: \"0.1\"\nid: policy/privacy/erasure\nlabel: Erasure on request\n" +
			"intent:\n  summary: Personal data is erased within thirty days of a verified request.\n" +
			"contract:\n  clauses:\n    - id: erasure-sla\n      requirement: Erasure completes within 30 days.\n" +
			"lineage:\n  owner:\n    team: privacy\n  created_at: \"2026-12-01\"\n"},
		{"data-entity.schema.json", "data", "schema_version: \"0.1\"\nid: data/promo/discount-code\nlabel: Discount code\n" +
			"retention:\n  policy: retain-2y\nownership:\n  team: promo\n"},
	} {
		if err := validateLabelDoc(t, tc.schema, tc.category, tc.text); err != nil {
			t.Errorf("%s: a label must be schema-valid, got %v", tc.schema, err)
		}
		bad := labelLine.ReplaceAllString(tc.text, "label: \"\"\n")
		if err := validateLabelDoc(t, tc.schema, tc.category, bad); err == nil {
			t.Errorf("%s: an empty label must be a schema error", tc.schema)
		}
	}
}

func TestLintAcceptsLabelsAndReportsAnEmptyOneOnce(t *testing.T) {
	root := project(t, "")
	schema, err := os.ReadFile(SourceTestPath(t, "schema", "facet.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "docs", "facets", "schema", "facet.schema.json"), string(schema))
	path := filepath.Join(root, "docs", "facets", "features", "ui", "panel", "open-record.yaml")
	writeFile(t, path, labelFeature("Ouvrir un élément", "Depuis la liste"))

	rep := lintOwner(t, root)
	if got := findings(rep, "schema"); len(got) != 0 || rep.Failed() {
		t.Fatalf("labels must pass lint, got %+v", rep.Findings)
	}
	rec, err := LoadRecord(path, "features")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Label() != "Ouvrir un élément" {
		t.Errorf("Label() = %q", rec.Label())
	}

	writeFile(t, path, labelFeature("Ouvrir un élément", `""`))
	rep = lintOwner(t, root)
	got := findings(rep, "schema")
	if len(got) != 1 || !rep.Failed() {
		t.Fatalf("an empty scenario label must be exactly one schema error, got %+v", rep.Findings)
	}
	if !strings.Contains(got[0].Message, "label") {
		t.Errorf("the finding should name the label, got %q", got[0].Message)
	}
}

func TestLabelIsEmptyWithoutOne(t *testing.T) {
	if got := (Record{Fields: map[string]any{"id": "a/b/c"}}).Label(); got != "" {
		t.Errorf("Label() = %q, want empty", got)
	}
	if got := (Record{Fields: map[string]any{"label": 7}}).Label(); got != "" {
		t.Errorf("a non-string label must read as empty, got %q", got)
	}
}
