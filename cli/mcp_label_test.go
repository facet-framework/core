// Fixtures below contain example record ids; this file tests how the MCP
// tools carry display labels rather than implementing a feature.
// @facet-ignore-file

package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/facet-framework/core/registry"
)

// labelEditProject is editProject with a record label and a label on the
// first scenario.
func labelEditProject(t *testing.T) (facet.RegistrySet, string) {
	t.Helper()
	set, path := editProject(t)
	text := strings.Replace(readText(t, path), "id: billing/invoice/dunning\n", "id: billing/invoice/dunning\nlabel: Dunning run\n", 1)
	text = strings.Replace(text, "    - id: first-reminder-after-due-date\n", "    - id: first-reminder-after-due-date\n      label: First reminder\n", 1)
	write(t, path, text)
	return set, path
}

type editedLabels struct {
	Label    string `yaml:"label"`
	Contract struct {
		Scenarios []struct {
			ID    string `yaml:"id"`
			Label string `yaml:"label"`
		} `yaml:"scenarios"`
	} `yaml:"contract"`
}

func readLabels(t *testing.T, path string) editedLabels {
	t.Helper()
	var got editedLabels
	if err := yaml.Unmarshal([]byte(readText(t, path)), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRecordEditToolsKeepLabels(t *testing.T) {
	set, path := labelEditProject(t)

	if _, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
		ID:        "first-reminder-after-due-date",
		Statement: "Given an invoice unpaid three days after its due date\nWhen the dunning run starts\nThen the customer receives the first reminder\n",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := verificationAdd(set, verificationAddInput{
		ID: "billing/invoice/dunning", Kind: "unit_tests",
		Test: "tests/test_dunning.py::test_first_reminder", Proves: []string{"stop-when-paid"},
	}); err != nil {
		t.Fatal(err)
	}
	got := readLabels(t, path)
	if got.Label != "Dunning run" {
		t.Errorf("record label = %q after the edits, want it kept", got.Label)
	}
	if len(got.Contract.Scenarios) != 2 || got.Contract.Scenarios[0].Label != "First reminder" || got.Contract.Scenarios[1].Label != "" {
		t.Errorf("scenario labels after the edits = %+v", got.Contract.Scenarios)
	}
	if !strings.Contains(readText(t, path), "      label: First reminder\n      statement: |\n        Given an invoice unpaid three days") {
		t.Errorf("the replaced scenario lost its label line:\n%s", readText(t, path))
	}
	assertValid(t, set, path)
}

func TestFeatureGetShowsLabelsInBothViews(t *testing.T) {
	set, _ := labelEditProject(t)

	out, err := featureGet(set, getInput{ID: "billing/invoice/dunning"})
	if err != nil {
		t.Fatal(err)
	}
	view := out.Records[0]
	if view.Label != "Dunning run" {
		t.Errorf("compact label = %q", view.Label)
	}
	if len(view.Scenarios) != 2 || view.Scenarios[0].Label != "First reminder" || view.Scenarios[1].Label != "" {
		t.Errorf("compact scenarios = %+v", view.Scenarios)
	}
	data, err := json.Marshal(view.Scenarios[1])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "label") {
		t.Errorf("a scenario without a label must not carry the key: %s", data)
	}

	full, err := featureGet(set, getInput{ID: "billing/invoice/dunning", Full: true})
	if err != nil {
		t.Fatal(err)
	}
	if full.Records[0].Record["label"] != "Dunning run" {
		t.Errorf("full record label = %v", full.Records[0].Record["label"])
	}
}

func labelPtr(s string) *string { return &s }

func TestScenarioUpsertSetsChangesAndRemovesALabel(t *testing.T) {
	set, path := labelEditProject(t)
	upsert := func(id, statement string, label *string) recordEditOutput {
		t.Helper()
		out, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{ID: id, Statement: statement, Label: label}})
		if err != nil {
			t.Fatal(err)
		}
		assertValid(t, set, path)
		return out
	}
	const paid = "Given an invoice in dunning\nWhen it is paid\nThen no further reminder is sent\n"
	const paidLater = "Given an invoice in dunning\nWhen it is paid late\nThen no further reminder is sent\n"

	// A new label on a scenario without one goes right after the id, also
	// when the statement below it changes in the same call.
	upsert("stop-when-paid", paidLater, labelPtr("Stop once paid"))
	if !strings.Contains(readText(t, path), "    - id: stop-when-paid\n      label: Stop once paid\n      statement: |\n        Given an invoice in dunning\n        When it is paid late\n") {
		t.Fatalf("label not inserted after the id:\n%s", readText(t, path))
	}
	upsert("stop-when-paid", paidLater, labelPtr("Stop when paid"))
	if got := readLabels(t, path).Contract.Scenarios[1].Label; got != "Stop when paid" {
		t.Errorf("changed label = %q", got)
	}
	upsert("stop-when-paid", paid, nil)
	if readLabels(t, path).Contract.Scenarios[1].Label != "Stop when paid" {
		t.Errorf("leaving label out must keep it, got %q", readLabels(t, path).Contract.Scenarios[1].Label)
	}
	upsert("stop-when-paid", paid, labelPtr(""))
	if text := readText(t, path); strings.Contains(text, "Stop when paid") || strings.Count(text, "label:") != 2 {
		t.Errorf("an empty label must remove the key and nothing else:\n%s", text)
	}
	if got := readLabels(t, path); got.Label != "Dunning run" || got.Contract.Scenarios[0].Label != "First reminder" {
		t.Errorf("other labels changed: %+v", got)
	}

	upsert("reminder-names-the-amount", "Given an unpaid invoice\nWhen a reminder is sent\nThen it names the open amount\n", labelPtr("Amount in the reminder"))
	if !strings.Contains(readText(t, path), "    - id: reminder-names-the-amount\n      label: Amount in the reminder\n      statement: |\n") {
		t.Errorf("a new scenario must carry its label after the id:\n%s", readText(t, path))
	}
}

func TestScenarioUpsertWritesNothingForAMalformedLabel(t *testing.T) {
	set, path := labelEditProject(t)
	before := readText(t, path)
	for _, label := range []string{" leading", "trailing ", "two\nlines", strings.Repeat("a", 121)} {
		_, err := scenarioUpsert(set, scenarioUpsertInput{ID: "billing/invoice/dunning", Scenario: scenarioInput{
			ID: "stop-when-paid", Statement: "Given an invoice in dunning\nWhen it is paid\nThen no further reminder is sent\n", Label: labelPtr(label),
		}})
		if err == nil {
			t.Errorf("label %q: want a schema error", label)
		}
	}
	if readText(t, path) != before {
		t.Errorf("a refused label changed the file")
	}
}

func TestScenarioUpsertLabelInputDistinguishesAbsentFromEmpty(t *testing.T) {
	var absent, empty scenarioInput
	if err := json.Unmarshal([]byte(`{"id":"a","statement":"s"}`), &absent); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"id":"a","statement":"s","label":""}`), &empty); err != nil {
		t.Fatal(err)
	}
	if absent.Label != nil || empty.Label == nil || *empty.Label != "" {
		t.Fatalf("absent = %v, empty = %v", absent.Label, empty.Label)
	}
}

// A label is searched like the id it stands for, without regard to case, and
// the hit names the scenario whose label matched.
func TestFeatureFindMatchesRecordAndScenarioLabels(t *testing.T) {
	set, path := editProject(t)
	text := strings.Replace(readText(t, path), "id: billing/invoice/dunning\n", "id: billing/invoice/dunning\nlabel: Relance des impayés\n", 1)
	text = strings.Replace(text, "    - id: stop-when-paid\n", "    - id: stop-when-paid\n      label: Arrêt après paiement\n", 1)
	write(t, path, text)

	for query, want := range map[string]findHit{
		"relance":  {Field: "label", Snippet: "Relance des impayés"},
		"IMPAYÉS":  {Field: "label", Snippet: "Relance des impayés"},
		"paiement": {Field: "label", Ref: "stop-when-paid", Snippet: "Arrêt après paiement"},
		"ARRÊT":    {Field: "label", Ref: "stop-when-paid", Snippet: "Arrêt après paiement"},
	} {
		out, err := featureFind(set, findInput{Query: query})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Matches) != 1 || out.Matches[0].ID != "billing/invoice/dunning" {
			t.Errorf("%q: matches = %v", query, findIDs(out))
			continue
		}
		if hits := out.Matches[0].Hits; len(hits) == 0 || hits[0] != want {
			t.Errorf("%q: hits = %+v, want %+v first", query, hits, want)
		}
	}
}
