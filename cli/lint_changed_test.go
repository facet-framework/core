// @facet-ignore-file

package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// committedRepoWithWarnings is cleanCommittedRepo plus a second, untouched
// record that lints with warnings only (no Knowledge, a single scenario). Its
// warnings are the pre-existing backlog --changed must keep out of a change
// that did not touch it. The premise is checked with the real binary.
func committedRepoWithWarnings(t *testing.T) string {
	t.Helper()
	root := cleanCommittedRepo(t)
	write(t, filepath.Join(root, "docs/facets/features/billing/invoice/export.yaml"),
		"schema_version: \"0.1\"\nid: billing/invoice/export\nlifecycle: active\nintent:\n  summary: |\n    Exports a customer's invoices as a file for their own bookkeeping.\ncontract:\n  scenarios:\n    - id: exported\n      statement: |\n        Given invoices\n        When they are exported\n        Then a file is written\nlineage:\n  owner:\n    team: billing\n  created_at: \"2026-09-11\"\n")
	write(t, filepath.Join(root, "src/export.ts"), "// @facet: billing/invoice/export\n// @facet-role: primary\nexport const exportInvoices = 1;\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "backlog")
	out, code := runFacet(t, root, nil, "lint")
	if code != 0 || !strings.Contains(out, "warning:") || !strings.Contains(out, "billing/invoice/export") {
		t.Fatalf("premise: the full lint must pass with warnings on the export record, exit %d:\n%s", code, out)
	}
	return root
}

// Mutation: drop the scope filter in changedLint (return every finding of the
// full run). The untouched record's warnings are then reported.
func TestLintChangedIsSilentAboutAnUntouchedRegistry(t *testing.T) {
	root := committedRepoWithWarnings(t)

	out, code := runFacet(t, root, nil, "lint", "--changed")
	if code != 0 || !strings.Contains(out, "Nothing changed since HEAD.") {
		t.Fatalf("a clean working tree must report nothing, exit %d:\n%s", code, out)
	}

	// A change that neither is a record nor carries an anchor brings no
	// record into scope.
	write(t, filepath.Join(root, "src/plain.ts"), "export const plain = 1;\n")
	out, code = runFacet(t, root, nil, "lint", "--changed")
	if code != 0 {
		t.Fatalf("an unrelated change failed --changed, exit %d:\n%s", code, out)
	}
	if strings.Contains(out, "warning:") || strings.Contains(out, "error:") || strings.Contains(out, "billing/invoice") {
		t.Fatalf("--changed reported the untouched registry's backlog:\n%s", out)
	}
}

// Mutation: compute the change set from the index only (git diff --cached).
// The unstaged and the untracked defects below then pass.
func TestLintChangedReportsErrorsInStagedUnstagedAndNewRecords(t *testing.T) {
	// An id that does not match its path is an error of the record itself.
	broken := strings.Replace(cleanRecordYAML, "id: billing/invoice/list", "id: billing/invoice/listing", 1)
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, root string)
		want  string
	}{
		{"staged", func(t *testing.T, root string) {
			write(t, filepath.Join(root, "docs/facets/features/billing/invoice/list.yaml"), broken)
			git(t, root, "add", ".")
		}, "billing/invoice/list"},
		{"unstaged", func(t *testing.T, root string) {
			write(t, filepath.Join(root, "docs/facets/features/billing/invoice/list.yaml"), broken)
		}, "billing/invoice/list"},
		{"untracked", func(t *testing.T, root string) {
			// Active without any anchor: an orphan record, and an error.
			write(t, filepath.Join(root, "docs/facets/features/billing/invoice/void.yaml"),
				strings.Replace(cleanRecordYAML, "id: billing/invoice/list", "id: billing/invoice/void", 1))
		}, "billing/invoice/void"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := committedRepoWithWarnings(t)
			tc.setup(t, root)
			out, code := runFacet(t, root, nil, "lint", "--changed")
			if code != 1 || !strings.Contains(out, "error:") || !strings.Contains(out, tc.want) {
				t.Fatalf("the %s defect in %s was not reported, exit %d:\n%s", tc.name, tc.want, code, out)
			}
			if strings.Contains(out, "billing/invoice/export") {
				t.Fatalf("--changed named the untouched record:\n%s", out)
			}
		})
	}
}

// Mutation: keep only error findings in changedLint. The warnings of the
// changed record, and of the record a changed source file names, then vanish.
func TestLintChangedReportsWarningsOfWhatChanged(t *testing.T) {
	t.Run("changed record", func(t *testing.T) {
		root := committedRepoWithWarnings(t)
		path := filepath.Join(root, "docs/facets/features/billing/invoice/export.yaml")
		write(t, path, "# reviewed\n"+git(t, root, "show", "HEAD:docs/facets/features/billing/invoice/export.yaml"))
		out, code := runFacet(t, root, nil, "lint", "--changed")
		if code != 0 || !strings.Contains(out, "warning:") || !strings.Contains(out, "billing/invoice/export") {
			t.Fatalf("the changed record's warning was not reported, exit %d:\n%s", code, out)
		}
	})
	t.Run("anchored source", func(t *testing.T) {
		root := committedRepoWithWarnings(t)
		write(t, filepath.Join(root, "src/export.ts"), "// @facet: billing/invoice/export\n// @facet-role: primary\nexport const exportInvoices = 2;\n")
		out, code := runFacet(t, root, nil, "lint", "--changed")
		if code != 0 || !strings.Contains(out, "warning:") || !strings.Contains(out, "billing/invoice/export") {
			t.Fatalf("the warning of the record a changed file anchors was not reported, exit %d:\n%s", code, out)
		}
	})
}

// Mutation: read anchors only from the working tree copy. A deleted anchored
// file then brings no record into scope, and the record it orphaned passes.
func TestLintChangedSeesTheRecordADeletedAnchorLeft(t *testing.T) {
	root := committedRepoWithWarnings(t)
	git(t, root, "rm", "-q", "src/list.ts")
	out, code := runFacet(t, root, nil, "lint", "--changed")
	if code != 1 || !strings.Contains(out, "billing/invoice/list") {
		t.Fatalf("the record orphaned by a deleted anchor was not reported, exit %d:\n%s", code, out)
	}
}

// Mutation: drop the mutual-exclusion check. The run then lints as --staged
// and exits 0 on this clean repository.
func TestLintChangedAndStagedAreExclusive(t *testing.T) {
	root := cleanCommittedRepo(t)
	out, code := runFacet(t, root, nil, "lint", "--changed", "--staged")
	if code == 0 || !strings.Contains(out, "cannot be combined") {
		t.Fatalf("--changed --staged was accepted, exit %d:\n%s", code, out)
	}
}

// Mutation: print the text banner in JSON mode. The output then no longer
// decodes, and an empty findings list must still be [] rather than null.
func TestLintChangedJSONHasTheShapeOfLintJSON(t *testing.T) {
	root := cleanCommittedRepo(t)
	out, code := runFacet(t, root, nil, "lint", "--changed", "--json")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var got struct {
		Findings []map[string]any `json:"findings"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Findings == nil {
		t.Fatalf("--changed --json is not lint JSON with an empty findings list (%v):\n%s", err, out)
	}
}

// Mutation: drop the old path's id when a record file is renamed. The anchor
// in the untouched src/list.ts then dangles without being reported.
func TestLintChangedSeesTheAnchorARenamedRecordLeft(t *testing.T) {
	root := cleanCommittedRepo(t)
	git(t, root, "mv", "docs/facets/features/billing/invoice/list.yaml", "docs/facets/features/billing/invoice/listing.yaml")
	write(t, filepath.Join(root, "docs/facets/features/billing/invoice/listing.yaml"),
		strings.Replace(cleanRecordYAML, "id: billing/invoice/list", "id: billing/invoice/listing", 1))
	git(t, root, "add", ".")
	out, code := runFacet(t, root, nil, "lint", "--changed")
	if code != 1 || !strings.Contains(out, `src/list.ts: @facet: tag references "billing/invoice/list", which has no record`) {
		t.Fatalf("the anchor the renamed record left behind was not reported, exit %d:\n%s", code, out)
	}
}

// Mutation: skip addReferencing. Deleting a file an untouched record names
// then breaks the record silently.
func TestLintChangedSeesTheRecordThatNamesAChangedFile(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		file  string
		want  string
	}{
		{"verification test", "verification:\n  unit_tests:\n    - id: \"test/list_test.go::TestListShown\"\n      proves:\n        - shown\n        - empty\n",
			"test/list_test.go", `names "test/list_test.go::TestListShown", which is not a file`},
		{"decision record", "", "docs/adr/0001-listing.md", `intent.decision_records references "docs/adr/0001-listing.md"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := cleanCommittedRepo(t)
			record := cleanRecordYAML + tc.field
			if tc.field == "" {
				record = strings.Replace(cleanRecordYAML, "    Lists a customer's invoices so they can reconcile their own billing.\n",
					"    Lists a customer's invoices so they can reconcile their own billing.\n  decision_records:\n    - "+tc.file+"\n", 1)
			}
			write(t, filepath.Join(root, "docs/facets/features/billing/invoice/list.yaml"), record)
			write(t, filepath.Join(root, tc.file), "package list\n")
			git(t, root, "add", ".")
			git(t, root, "commit", "-qm", "reference")
			if out, code := runFacet(t, root, nil, "lint"); strings.Contains(out, tc.want) {
				t.Fatalf("premise: the reference must resolve at HEAD, exit %d:\n%s", code, out)
			}

			git(t, root, "rm", "-q", tc.file)
			out, code := runFacet(t, root, nil, "lint", "--changed")
			if !strings.Contains(out, tc.want) || !strings.Contains(out, "billing/invoice/list") {
				t.Fatalf("the broken reference of the untouched record was not reported, exit %d:\n%s", code, out)
			}
			if tc.name == "verification test" && code != 1 {
				t.Fatalf("a missing verification target is an error, but --changed exited %d:\n%s", code, out)
			}
		})
	}
}

// Mutation: key the scope by id alone. The admin-only change then also reports
// the storefront record that happens to share the id.
func TestLintChangedKeepsToTheRegistryThatChanged(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"}} {
		git(t, root, args...)
	}
	write(t, filepath.Join(root, ".facetrc.yaml"), "registries:\n  storefront:\n    records: apps/storefront/docs/facets\n    sources: [apps/storefront]\n  admin:\n    records: apps/admin/docs/facets\n    sources: [apps/admin]\n")
	record := "schema_version: \"0.1\"\nid: auth/login/password\nlifecycle: active\nintent:\n  summary: |\n    Lets a member sign in with an email and a password to reach their account.\ncontract:\n  scenarios:\n    - id: ok\n      statement: |\n        Given a member\n        Then they sign in\n    - id: bad\n      statement: |\n        Given a wrong password\n        Then sign-in is refused\nlineage:\n  owner:\n    team: a\n  created_at: \"2026-09-11\"\n"
	for _, app := range []string{"storefront", "admin"} {
		write(t, filepath.Join(root, "apps", app, "docs/facets/features/auth/login/password.yaml"), record)
		write(t, filepath.Join(root, "apps", app, "login.go"), "// @facet: auth/login/password\n// @facet-role: primary\npackage x\n")
	}
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "base")
	if out, _ := runFacet(t, root, nil, "lint"); !strings.Contains(out, "[storefront]") || !strings.Contains(out, "[admin]") {
		t.Fatalf("premise: both registries must carry warnings at HEAD:\n%s", out)
	}

	write(t, filepath.Join(root, "apps/admin/login.go"), "// @facet: auth/login/password\n// @facet-role: primary\npackage x\n\nfunc Login() {}\n")
	out, code := runFacet(t, root, nil, "lint", "--changed")
	if !strings.Contains(out, "[admin]") {
		t.Fatalf("the changed registry's record was not reported, exit %d:\n%s", code, out)
	}
	if strings.Contains(out, "[storefront]") {
		t.Fatalf("an admin-only change reported the storefront record:\n%s", out)
	}
}
