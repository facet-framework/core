// Fixtures here contain example @facet: tags; this file demonstrates the
// syntax rather than implementing a feature, so it opts out of scanning.
// @facet-ignore-file

package facet

import (
	"os"
	"path/filepath"
	"testing"
)

// ownerRecord writes a record next to the shipped schema, so the run really
// validates it.
func ownerRecord(t *testing.T, root, id, owner string) {
	t.Helper()
	schema, err := os.ReadFile(SourceTestPath(t, "schema", "facet.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "docs", "facets", "schema", "facet.schema.json"), string(schema))
	path := filepath.Join(root, "docs", "facets", "features", filepath.FromSlash(id)+".yaml")
	writeFile(t, path, "schema_version: \"0.1\"\nid: "+id+"\nlifecycle: planned\n"+
		"intent:\n  summary: A record that exists to test the owner rule of the linter.\n"+
		"contract:\n  scenarios: []\nlineage:\n  owner:\n"+owner+"  created_at: \"2026-12-01\"\n")
}

func lintOwner(t *testing.T, root string) Report {
	t.Helper()
	rep, err := LintAll(root, LintOptions{
		Skip:  map[string]bool{"knowledge": true, "created-at-history": true},
		Today: "2026-12-07",
	})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestAnUnknownOwnerIsSchemaValidAndOnlyWarns(t *testing.T) {
	root := project(t, "")
	ownerRecord(t, root, "ui/panel/data", "    team: null\n")

	rep := lintOwner(t, root)
	if rep.Failed() {
		t.Fatalf("an unknown owner must not fail the run: %+v", rep.Findings)
	}
	if got := findings(rep, "schema"); len(got) != 0 {
		t.Fatalf("team: null must be schema-valid, got %+v", got)
	}
	got := findings(rep, CheckOwnerUnknown)
	if len(got) != 1 {
		t.Fatalf("want one owner-unknown finding, got %+v", got)
	}
	if got[0].Severity != SeverityWarning || got[0].ID != "ui/panel/data" {
		t.Errorf("unexpected finding %+v", got[0])
	}
}

func TestAKnownOwnerDoesNotWarn(t *testing.T) {
	root := project(t, "")
	ownerRecord(t, root, "ui/panel/data", "    team: tasks\n")
	if got := findings(lintOwner(t, root), CheckOwnerUnknown); len(got) != 0 {
		t.Fatalf("a named team must not warn, got %+v", got)
	}
}

func TestAMissingTeamKeyIsStillASchemaError(t *testing.T) {
	root := project(t, "")
	ownerRecord(t, root, "ui/panel/data", "    individual: someone@example.com\n")
	rep := lintOwner(t, root)
	if got := findings(rep, "schema"); len(got) == 0 || !rep.Failed() {
		t.Fatalf("an owner without a team key must stay an error, got %+v", rep.Findings)
	}
}

func TestTheOwnerUnknownCheckCanBeSkipped(t *testing.T) {
	root := project(t, "")
	ownerRecord(t, root, "ui/panel/data", "    team: null\n")
	rep, err := LintAll(root, LintOptions{
		Skip:  map[string]bool{"knowledge": true, "created-at-history": true, CheckOwnerUnknown: true},
		Today: "2026-12-07",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := findings(rep, CheckOwnerUnknown); len(got) != 0 {
		t.Fatalf("skipping the check must silence it, got %+v", got)
	}
}
