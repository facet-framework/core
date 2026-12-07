// @facet: registry/integrity/scenario-sources
// @facet-role: primary
package facet

import "sort"

// How a scenario's statement entered the record. Closed, because a reader
// weighs a passing test by it — see the field's description in
// schema/facet.schema.json and FACET.md §3.2.
const (
	ScenarioSourceCodeReview = "code-review"
	ScenarioSourceOwner      = "owner"
)

// ScenarioSource is one contract scenario with the source its record declares
// for it and the tests that claim to prove it.
type ScenarioSource struct {
	// Feature is the record's id.
	Feature string `json:"feature"`
	// Scenario is the scenario id.
	Scenario string `json:"scenario"`
	// Path is the record's location, for reporting.
	Path string `json:"path,omitempty"`
	// Lifecycle is the record's lifecycle, so a planned scenario can be told
	// from one the product already ships.
	Lifecycle string `json:"lifecycle"`
	// Source is the declared source, or "" when nobody recorded one. Empty
	// means unrecorded, never "written by a person".
	Source string `json:"source,omitempty"`
	// ProvenBy lists the verification entries that name this scenario, in
	// record order. A test proving a code-review scenario shows that the code
	// does what the code does, not that anyone wanted it.
	ProvenBy []string `json:"proven_by"`
}

// ScenarioSources returns every contract scenario on the record with its
// declared source, in the order the scenarios are written.
func (r Record) ScenarioSources() []ScenarioSource {
	contract, ok := r.Fields["contract"].(map[string]any)
	if !ok {
		return nil
	}
	scenarios, ok := contract["scenarios"].([]any)
	if !ok {
		return nil
	}
	proven := r.provingTests()

	var out []ScenarioSource
	for _, raw := range scenarios {
		scenario, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, _ := scenario["id"].(string)
		if id == "" {
			continue
		}
		s := ScenarioSource{Feature: r.ID, Scenario: id, Path: r.Path, Lifecycle: r.Lifecycle}
		s.Source, _ = scenario["source"].(string)
		s.ProvenBy = proven[id]
		if s.ProvenBy == nil {
			s.ProvenBy = []string{}
		}
		out = append(out, s)
	}
	return out
}

// provingTests maps each scenario id to the verification entries whose
// 'proves' list names it, across every kind of test the record declares.
func (r Record) provingTests() map[string][]string {
	out := map[string][]string{}
	verification, ok := r.Fields["verification"].(map[string]any)
	if !ok {
		return out
	}
	kinds := make([]string, 0, len(verification))
	for kind := range verification {
		kinds = append(kinds, kind)
	}
	// Map iteration order is random; a listing that reorders itself between
	// runs cannot be diffed.
	sort.Strings(kinds)
	for _, kind := range kinds {
		entries, ok := verification[kind].([]any)
		if !ok {
			continue
		}
		for _, raw := range entries {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			test, _ := entry["id"].(string)
			proves, _ := entry["proves"].([]any)
			for _, p := range proves {
				if id, ok := p.(string); ok && test != "" {
					out[id] = append(out[id], test)
				}
			}
		}
	}
	return out
}

// DeclaredScenarioSources lists every contract scenario across the records, in
// registry order. This is the question the field exists to make answerable:
// which promises were only read from the code, and which an owner stated.
func DeclaredScenarioSources(records []Record) []ScenarioSource {
	var out []ScenarioSource
	for _, rec := range records {
		out = append(out, rec.ScenarioSources()...)
	}
	return out
}
