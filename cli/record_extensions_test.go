// Fixtures here contain example @facet: tags; this file demonstrates the
// syntax rather than implementing a feature.
// @facet-ignore-file

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

const extMain = `schema_version: "0.1"
id: tasks/create/quick-add
lifecycle: active
intent:
  summary: Adds a task from one line of input.
contract:
  scenarios:
    - id: one-line-creates-a-task
      statement: |
        Given an empty list
        When one line is entered
        Then a task exists
lineage:
  owner:
    team: tasks
  created_at: "2026-09-21"
`

const extKnowledge = `schema_version: "0.1"
extends: tasks/create/quick-add
knowledge:
  # Written by the support team.
  common_pitfalls:
    question: What goes wrong?
    answer: |
      Pasting several lines creates one task per line.
`

func extensionProject(t *testing.T) facet.RegistrySet {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nextensions:\n  knowledge: [knowledge]\n  media: [media]\n")
	write(t, filepath.Join(root, "docs/facets/features/tasks/create/quick-add.yaml"), extMain)
	write(t, filepath.Join(root, "docs/facets/features/tasks/create/quick-add.knowledge.yaml"), extKnowledge)
	return facet.OpenSet(root)
}

func TestFeatureGetShowsTheMainRecordUnlessExtensionsAreIncluded(t *testing.T) {
	set := extensionProject(t)

	compact, err := featureGet(set, getInput{ID: "tasks/create/quick-add"})
	if err != nil {
		t.Fatal(err)
	}
	view := compact.Records[0]
	data, _ := json.Marshal(view)
	if strings.Contains(string(data), "several lines") {
		t.Errorf("the default view must not carry knowledge: %s", data)
	}
	if len(view.Extensions) != 1 || view.Extensions[0].Suffix != "knowledge" || view.Extensions[0].Bytes != len(extKnowledge) {
		t.Errorf("the compact view must list the existing extension with its size, got %+v", view.Extensions)
	}

	full, err := featureGet(set, getInput{ID: "tasks/create/quick-add", Full: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := full.Records[0].Record["knowledge"]; ok {
		t.Error("full without include must not carry knowledge")
	}

	included, err := featureGet(set, getInput{ID: "tasks/create/quick-add", Full: true, Include: []string{"knowledge"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := included.Records[0].Record["knowledge"]; !ok {
		t.Error("include knowledge must add it to the full view")
	}
	facets, err := featureGet(set, getInput{ID: "tasks/create/quick-add", Facets: []string{"knowledge"}, Include: []string{"knowledge"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := facets.Records[0].Record["knowledge"]; !ok {
		t.Error("facets must honour include")
	}
	withSections, err := featureGet(set, getInput{ID: "tasks/create/quick-add", Include: []string{"knowledge"}})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range withSections.Records[0].Sections {
		if s.Name == "knowledge" && strings.HasSuffix(s.File, "quick-add.knowledge.yaml") {
			found = true
		}
	}
	if !found {
		t.Errorf("the compact view with include must list the extension's sections with their file: %+v", withSections.Records[0].Sections)
	}

	for _, bad := range [][]string{{"*"}, {"notes"}} {
		if _, err := featureGet(set, getInput{ID: "tasks/create/quick-add", Include: bad}); err == nil {
			t.Errorf("include %v must be an error", bad)
		}
	}
}

func TestReadFacetReadsAnExtensionVerbatimNamingTheFile(t *testing.T) {
	set := extensionProject(t)
	out, err := readFacet(set, readFacetInput{ID: "tasks/create/quick-add", Sections: []string{"knowledge"}, Include: []string{"knowledge"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, "(docs/facets/features/tasks/create/quick-add.knowledge.yaml)") {
		t.Errorf("the section must name its file:\n%s", out.Text)
	}
	if !strings.Contains(out.Text, "knowledge:\n  # Written by the support team.\n") {
		t.Errorf("the section must be verbatim, comments included:\n%s", out.Text)
	}
	if _, err := readFacet(set, readFacetInput{ID: "tasks/create/quick-add", Sections: []string{"knowledge"}}); err == nil {
		t.Error("without include, an extension section must not be readable")
	}
}

func TestFeatureFindSearchesExtensionsOnlyWhenIncluded(t *testing.T) {
	set := extensionProject(t)
	plain, err := featureFind(set, findInput{Query: "pasting"})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Total != 0 {
		t.Errorf("extension content must not be searched without include, got %+v", plain.Matches)
	}
	included, err := featureFind(set, findInput{Query: "pasting", Include: []string{"knowledge"}})
	if err != nil {
		t.Fatal(err)
	}
	if included.Total != 1 {
		t.Errorf("include knowledge must search it, got %+v", included)
	}
}

func TestRecordEditToolsRefuseAFieldPlacedInAnExtension(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nextensions:\n  tests: [verification]\n")
	write(t, filepath.Join(root, "docs/facets/features/tasks/create/quick-add.yaml"), extMain)
	write(t, filepath.Join(root, "src/quick_test.go"), "package src\n")
	_, err := verificationAdd(facet.OpenSet(root), verificationAddInput{ID: "tasks/create/quick-add", Kind: "unit_tests", Test: "src/quick_test.go", Proves: []string{"one-line-creates-a-task"}})
	if err == nil || !strings.Contains(err.Error(), "quick-add.tests.yaml") {
		t.Errorf("verification_add must refuse and name the extension file, got %v", err)
	}
}

// runSplitCheck runs 'facet split --check' through the real command tree.
func runSplitCheck(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := newRootCmd()
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{"split", "--check", "--root", root, "--json"}, args...))
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestSplitCheckCountsExtensionsAndReportsOneLeftBehind(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nextensions:\n  knowledge: [knowledge]\n")
	// The parent as it was before the split, kept aside with its extension.
	aside := filepath.Join(root, "aside/quick-add.yaml")
	write(t, aside, extMain)
	write(t, filepath.Join(root, "aside/quick-add.knowledge.yaml"), extKnowledge)
	child := strings.ReplaceAll(extMain, "tasks/create/quick-add", "tasks/create/one-line")
	childPath := filepath.Join(root, "docs/facets/features/tasks/create/one-line.yaml")
	write(t, childPath, child)
	write(t, filepath.Join(root, "docs/facets/features/tasks/create/one-line.knowledge.yaml"),
		strings.ReplaceAll(extKnowledge, "tasks/create/quick-add", "tasks/create/one-line"))

	if got := runSplitCheck(t, root, "--from", aside, "tasks/create/quick-add", "tasks/create/one-line"); strings.Contains(got, `"knowledge`) {
		t.Errorf("knowledge carried in the child's extension is no loss:\n%s", got)
	}

	// The child's extension was left behind.
	if err := os.Remove(filepath.Join(root, "docs/facets/features/tasks/create/one-line.knowledge.yaml")); err != nil {
		t.Fatal(err)
	}
	if got := runSplitCheck(t, root, "--from", aside, "tasks/create/quick-add", "tasks/create/one-line"); !strings.Contains(got, `"knowledge`) {
		t.Errorf("an extension left behind must show up as a loss:\n%s", got)
	}
}

// extSkipped is a record 'extensions apply' must skip: its scenario starts
// with the moved field 'media'.
const extSkipped = `schema_version: "0.1"
id: tasks/create/skipped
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
    team: tasks
  created_at: "2026-09-21"
`

// extMovable is extMain with a knowledge field still in the main record.
var extMovable = extMain + "knowledge:\n  common_pitfalls:\n    question: Q?\n"

// runExtensionsApply runs 'facet extensions apply' through the real command
// tree and returns its output and error.
func runExtensionsApply(t *testing.T, root string, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCmd()
	var out, errOut strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"extensions", "apply", "--root", root}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func TestExtensionsApplyReportsMigratedRecordsAlongsideASkip(t *testing.T) {
	for _, mode := range []struct {
		name string
		args []string
	}{{"text", nil}, {"json", []string{"--json"}}, {"dry-run", []string{"--dry-run"}}} {
		t.Run(mode.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nextensions:\n  knowledge: [knowledge]\n  media: [contract.scenarios.media]\n")
			dir := filepath.Join(root, "docs/facets/features/tasks/create")
			write(t, filepath.Join(dir, "quick-add.yaml"), extMovable)
			write(t, filepath.Join(dir, "skipped.yaml"), extSkipped)

			out, err := runExtensionsApply(t, root, mode.args...)
			if err == nil || !strings.Contains(err.Error(), "skipped.yaml") {
				t.Fatalf("the skip must fail the command and name the record, got %v", err)
			}
			for _, file := range []string{"quick-add.knowledge.yaml", "quick-add.yaml"} {
				if !strings.Contains(out, "docs/facets/features/tasks/create/"+file) {
					t.Errorf("the output must list %s:\n%s", file, out)
				}
			}
			if strings.Contains(out, "skipped.yaml") {
				t.Errorf("the skipped record must not be listed as changed:\n%s", out)
			}
			_, statErr := os.Stat(filepath.Join(dir, "quick-add.knowledge.yaml"))
			if written := statErr == nil; written == (mode.name == "dry-run") {
				t.Errorf("knowledge extension written=%v in mode %s", written, mode.name)
			}
		})
	}
}

func TestExtensionsApplyMigratesLaterRegistriesAfterASkip(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".facetrc.yaml"), `schema_version: "0.1"
extensions:
  knowledge: [knowledge]
  media: [contract.scenarios.media]
registries:
  admin:
    records: admin/docs/facets
  shop:
    records: shop/docs/facets
`)
	write(t, filepath.Join(root, "admin/docs/facets/features/tasks/create/skipped.yaml"), extSkipped)
	write(t, filepath.Join(root, "shop/docs/facets/features/tasks/create/quick-add.yaml"), extMovable)

	out, err := runExtensionsApply(t, root)
	if err == nil || !strings.Contains(err.Error(), "skipped.yaml") {
		t.Fatalf("the skip in the first registry must fail the command, got %v", err)
	}
	if !strings.Contains(out, "quick-add.knowledge.yaml") {
		t.Errorf("the second registry's change must be listed:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(root, "shop/docs/facets/features/tasks/create/quick-add.knowledge.yaml")); err != nil {
		t.Error("the second registry must still be migrated")
	}
}

// TestLintReportsAMalformedExtensionsEntryInsteadOfAborting runs the built
// binary on a configuration with one malformed and one valid entry: the
// malformed entry is a finding on .facetrc.yaml and the valid suffix applies.
func TestLintReportsAMalformedExtensionsEntryInsteadOfAborting(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nextensions:\n  media: media\n  knowledge: [knowledge]\n")
	write(t, filepath.Join(root, "docs/facets/features/tasks/create/quick-add.yaml"), extMain)
	write(t, filepath.Join(root, "docs/facets/features/tasks/create/quick-add.knowledge.yaml"), extKnowledge)

	out, code := runFacet(t, root, nil, "lint")
	if code != 1 {
		t.Fatalf("a malformed extensions entry is an error finding, want exit 1, got %d:\n%s", code, out)
	}
	if strings.Contains(out, "sequence is expected") {
		t.Fatalf("config loading aborted with the YAML error:\n%s", out)
	}
	for _, want := range []string{"error: .facetrc.yaml: invalid 'extensions' configuration", `"media"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
	// The valid suffix is still recognised: its file is not reported as an
	// undeclared extension.
	if strings.Contains(out, "quick-add.knowledge.yaml") {
		t.Fatalf("the valid knowledge suffix was not recognised:\n%s", out)
	}
}
