// Fixtures here contain example @facet: tags; the file exercises a command
// rather than implementing a feature, so it opts out of scanning.
// @facet-ignore-file

package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// sourcesFixture writes a registry with one scenario per source state: stated
// by the owner, read from the code and proven by a test, and unrecorded.
func sourcesFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "docs/facets/features/billing/invoice/list.yaml"),
		`schema_version: "0.1"
id: billing/invoice/list
lifecycle: active
intent:
  summary: |
    Lists a customer's invoices so they can reconcile their own billing.
contract:
  scenarios:
    - id: list-shown
      source: owner
      statement: |
        Given invoices exist
        Then they are listed
    - id: sorted-by-date
      source: code-review
      statement: |
        Given invoices from several months
        Then the newest invoice is listed first
    - id: empty-state
      statement: |
        Given no invoices
        Then an empty list is shown
verification:
  unit_tests:
    - id: src/invoices.test.ts
      proves:
        - sorted-by-date
lineage:
  owner:
    team: billing
  created_at: "2026-09-16"
`)
	write(t, filepath.Join(root, "src/invoices.ts"),
		"// @facet: billing/invoice/list\n// @facet-role: primary\nexport function list() {}\n")
	return root
}

func runSources(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := newRootCmd()
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append([]string{"sources"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestSourcesListsEveryScenarioWithItsSource(t *testing.T) {
	out, err := runSources(t, "--root", sourcesFixture(t))
	if err != nil {
		t.Fatalf("listing sources must not fail a run: %v", err)
	}
	for _, want := range []string{
		"billing/invoice/list (active)",
		"    owner         list-shown",
		"    code-review   sorted-by-date",
		"proven by src/invoices.test.ts",
		"3 scenario(s): 1 owner, 1 code-review, 1 unrecorded",
		"1 code-review scenario(s) have a test",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected the listing to carry %q, got:\n%s", want, out)
		}
	}
	// An unrecorded source reads as unrecorded, never as a blank that could
	// pass for a measured value.
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "empty-state") && !strings.Contains(line, "—") {
			t.Errorf("an unrecorded source must print a dash, got %q", line)
		}
	}
}

// The owner's work list: only the scenarios read from the code.
func TestSourcesFiltersBySource(t *testing.T) {
	root := sourcesFixture(t)
	cases := map[string]string{
		"code-review": "sorted-by-date",
		"owner":       "list-shown",
		"unrecorded":  "empty-state",
	}
	for source, only := range cases {
		out, err := runSources(t, "--root", root, "--source", source, "--json")
		if err != nil {
			t.Fatalf("--source %s: %v", source, err)
		}
		var entries []map[string]any
		if err := json.Unmarshal([]byte(out), &entries); err != nil {
			t.Fatalf("--source %s: invalid JSON %v:\n%s", source, err, out)
		}
		if len(entries) != 1 || entries[0]["scenario"] != only {
			t.Errorf("--source %s: expected only %s, got %v", source, only, entries)
		}
	}
}

func TestSourcesRejectsAnUnknownSource(t *testing.T) {
	_, err := runSources(t, "--root", sourcesFixture(t), "--source", "agent")
	if err == nil || !strings.Contains(err.Error(), "--source must be") {
		t.Fatalf("expected a usage error for an unknown source, got %v", err)
	}
}

// No match is a legitimate state, and it must read as such in both forms.
func TestSourcesSaysSoWhenNothingMatches(t *testing.T) {
	root := sourcesFixture(t)
	out, err := runSources(t, "--root", root, "--source", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "No contract scenario matches") {
		t.Fatalf("one owner scenario exists, got:\n%s", out)
	}
	empty := t.TempDir()
	write(t, filepath.Join(empty, "docs/facets/.keep"), "")
	out, err = runSources(t, "--root", empty)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "No contract scenario matches.") {
		t.Errorf("expected the empty listing to say so, got:\n%s", out)
	}
	out, err = runSources(t, "--root", empty, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("expected an empty JSON array, got %q", out)
	}
}

// A listing can be limited to the features in question. An argument
// names a feature exactly or every feature below a prefix; others are left out.
func TestSourcesLimitsToNamedFeatures(t *testing.T) {
	root := sourcesFixture(t)
	write(t, filepath.Join(root, "docs/facets/features/billing/payment/refund.yaml"),
		`schema_version: "0.1"
id: billing/payment/refund
lifecycle: planned
intent:
  summary: |
    Refunds a payment to the customer who made it.
contract:
  scenarios:
    - id: refund-issued
      source: owner
      statement: |
        Given a settled payment
        When it is refunded
        Then the customer gets the amount back
lineage:
  owner:
    team: billing
  created_at: "2026-09-16"
`)
	cases := map[string][]string{
		"billing/invoice/list": {"list-shown", "sorted-by-date", "empty-state"},
		"billing/invoice":      {"list-shown", "sorted-by-date", "empty-state"},
		"billing/payment/":     {"refund-issued"},
		"billing":              {"list-shown", "sorted-by-date", "empty-state", "refund-issued"},
		"billing/inv":          {},
	}
	for arg, want := range cases {
		out, err := runSources(t, "--root", root, "--json", arg)
		if err != nil {
			t.Fatalf("%s: %v", arg, err)
		}
		var entries []map[string]any
		if err := json.Unmarshal([]byte(out), &entries); err != nil {
			t.Fatalf("%s: invalid JSON %v:\n%s", arg, err, out)
		}
		var got []string
		for _, e := range entries {
			got = append(got, e["scenario"].(string))
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: listed %v, want %v", arg, got, want)
		}
	}
}
