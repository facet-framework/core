package facet

import (
	"reflect"
	"strings"
	"testing"
)

// The schema accepts exactly the two declared sources and an absent field. A
// third value would be a source nobody defined, and a reader weighing a passing
// test by it would not know what it means.
func TestScenarioSourceMatchesShippedSchema(t *testing.T) {
	record, err := LoadRecord(PackageTestPath(t, "testdata", "representative-record.yaml"), "features")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := compileSchema(SourceTestPath(t, "schema", "facet.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	scenario := record.Fields["contract"].(map[string]any)["scenarios"].([]any)[0].(map[string]any)
	for _, source := range []string{"", "code-review", "owner", "manual", "agent"} {
		t.Run(source, func(t *testing.T) {
			if source == "" {
				delete(scenario, "source")
			} else {
				scenario["source"] = source
			}
			err := schema.Validate(record.Fields)
			wantInvalid := source == "manual" || source == "agent"
			if (err != nil) != wantInvalid {
				t.Fatalf("validation with source %q returned %v", source, err)
			}
			if wantInvalid && !strings.Contains(err.Error(), "source") {
				t.Fatalf("the error must name the 'source' field, got %v", err)
			}
		})
	}
}

// An owner cannot both want a behaviour and declare it unintended. The schema
// refuses the pair, as it refuses a deviation beside an unbacked gap; a
// deviation on a scenario read from the code is the ordinary case and passes.
func TestScenarioOwnerSourceBesideDeviationIsRejected(t *testing.T) {
	record, err := LoadRecord(PackageTestPath(t, "testdata", "representative-record.yaml"), "features")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := compileSchema(SourceTestPath(t, "schema", "facet.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	scenario := record.Fields["contract"].(map[string]any)["scenarios"].([]any)[0].(map[string]any)
	delete(scenario, "backing")
	scenario["deviation"] = map[string]any{"reason": "the filter is built and never applied"}

	for source, wantInvalid := range map[string]bool{"": false, "code-review": false, "owner": true} {
		t.Run(source, func(t *testing.T) {
			if source == "" {
				delete(scenario, "source")
			} else {
				scenario["source"] = source
			}
			err := schema.Validate(record.Fields)
			if (err != nil) != wantInvalid {
				t.Fatalf("deviation with source %q returned %v", source, err)
			}
			if wantInvalid && !strings.Contains(err.Error(), "source") {
				t.Fatalf("the error must name the 'source' field, got %v", err)
			}
		})
	}
}

// Every scenario is listed with its declared source and the tests that name it,
// and an absent source stays empty rather than being read as a person's.
func TestScenarioSourcesListsSourceAndProvingTests(t *testing.T) {
	record := Record{
		ID:        "billing/invoice/list",
		Lifecycle: "active",
		Fields: map[string]any{
			"contract": map[string]any{
				"scenarios": []any{
					map[string]any{"id": "list-shown", "source": "owner"},
					map[string]any{"id": "sorted-by-date", "source": "code-review"},
					map[string]any{"id": "empty-state"},
				},
			},
			"verification": map[string]any{
				"unit_tests": []any{
					map[string]any{"id": "invoices_test.go", "proves": []any{"list-shown", "sorted-by-date"}},
				},
				"e2e_tests": []any{
					map[string]any{"id": "e2e/invoices.spec.ts", "proves": []any{"sorted-by-date"}},
				},
			},
		},
	}

	got := DeclaredScenarioSources([]Record{record})
	want := []ScenarioSource{
		{Feature: "billing/invoice/list", Scenario: "list-shown", Lifecycle: "active", Source: "owner", ProvenBy: []string{"invoices_test.go"}},
		{Feature: "billing/invoice/list", Scenario: "sorted-by-date", Lifecycle: "active", Source: "code-review", ProvenBy: []string{"e2e/invoices.spec.ts", "invoices_test.go"}},
		{Feature: "billing/invoice/list", Scenario: "empty-state", Lifecycle: "active", Source: "", ProvenBy: []string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scenario sources:\n got %#v\nwant %#v", got, want)
	}
}

// A record without a contract has nothing to list, and must not fail the
// listing for the records that do.
func TestScenarioSourcesWithoutContractIsEmpty(t *testing.T) {
	if got := (Record{ID: "a/b/c", Fields: map[string]any{}}).ScenarioSources(); got != nil {
		t.Fatalf("expected no entries, got %#v", got)
	}
}
