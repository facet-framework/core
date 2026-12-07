// Fixtures here contain example @facet: tags; the file exercises the check
// rather than implementing it, so it opts out of scanning.
// @facet-ignore-file

package facet

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func missingPaths(found []MissingAnchor) []string {
	out := make([]string, len(found))
	for i, m := range found {
		out[i] = m.Path
	}
	return out
}

// The gap the neighbourhood heuristics cannot see: a small file in a directory
// nobody anchored. The declaration names it regardless of its neighbours.
func TestRequiredFileWithoutAnchorIsMissing(t *testing.T) {
	root := "/repo"
	files := []SourceFile{
		hotspotFile(root, "src/billing/invoice.ts", 12, false, false),
		hotspotFile(root, "src/billing/tax.ts", 30, false, false),
		hotspotFile(root, "src/search/palette.ts", 400, true, false),
	}
	req, missing, _ := DeclaredCoverage(root, files, AnchorPolicy{Required: []string{"src/**/*.ts"}}, nil)
	cov := CoverageOf(req)
	if want := []string{"src/billing/invoice.ts", "src/billing/tax.ts"}; !reflect.DeepEqual(missingPaths(missing), want) {
		t.Fatalf("missing = %v, want %v", missingPaths(missing), want)
	}
	if cov != (AnchorCoverage{Required: 3, Anchored: 1}) {
		t.Fatalf("coverage = %+v, want 1 of 3", cov)
	}
	if cov.Percent() != 33 {
		t.Errorf("Percent = %d, want 33", cov.Percent())
	}
}

func TestExemptAndUnmatchedFilesAreNotRequired(t *testing.T) {
	root := "/repo"
	files := []SourceFile{
		hotspotFile(root, "src/generated/api.ts", 900, false, false),
		hotspotFile(root, "src/index.ts", 5, false, false),
		hotspotFile(root, "scripts/release.sh", 200, false, false),
		hotspotFile(root, "src/app.ts", 50, true, false),
	}
	policy := AnchorPolicy{Required: []string{"src/"}, Exempt: []string{"src/generated/", "src/index.ts"}}
	req, missing, _ := DeclaredCoverage(root, files, policy, nil)
	cov := CoverageOf(req)
	if len(missing) != 0 {
		t.Fatalf("exempt and unmatched files must not be reported, got %v", missingPaths(missing))
	}
	if cov != (AnchorCoverage{Required: 1, Anchored: 1}) {
		t.Fatalf("coverage = %+v, want only src/app.ts required", cov)
	}
}

func TestTestsEmptyAndOptedOutFilesAreNeverRequired(t *testing.T) {
	root := "/repo"
	files := []SourceFile{
		hotspotFile(root, "src/app_test.go", 300, false, false),
		hotspotFile(root, "src/empty.go", 0, false, false),
		hotspotFile(root, "src/fixture.go", 80, false, true),
	}
	req, missing, _ := DeclaredCoverage(root, files, AnchorPolicy{Required: []string{"src/**"}}, nil)
	cov := CoverageOf(req)
	if len(missing) != 0 || cov.Required != 0 {
		t.Fatalf("want nothing required, got coverage %+v and missing %v", cov, missingPaths(missing))
	}
	if cov.Percent() != 0 {
		t.Errorf("an empty denominator must read 0%%, not complete; got %d", cov.Percent())
	}
}

func TestPatternHitsCountSelectionsBeforeExemption(t *testing.T) {
	root := "/repo"
	files := []SourceFile{hotspotFile(root, "src/generated/api.ts", 10, false, false)}
	policy := AnchorPolicy{Required: []string{"src/**/*.ts", "lib/**"}, Exempt: []string{"src/generated/**"}}
	_, _, hits := DeclaredCoverage(root, files, policy, nil)
	if hits["src/**/*.ts"] != 1 || hits["lib/**"] != 0 {
		t.Fatalf("hits = %v: an exempted match still proves the pattern is not a typo", hits)
	}
}

// anchorProject is a repository with one anchored and one unanchored source
// file and the given .facetrc.yaml body appended to the schema version.
func anchorProject(t *testing.T, config string) string {
	t.Helper()
	root := project(t, "schema_version: \"0.1\"\n"+config)
	writeFile(t, filepath.Join(root, "docs", "facets", "features", "billing", "invoices", "issue.yaml"),
		"schema_version: \"0.1\"\nid: billing/invoices/issue\nlifecycle: active\n")
	writeFile(t, filepath.Join(root, "src", "invoice.go"), "// @"+"facet: billing/invoices/issue\npackage src\n")
	writeFile(t, filepath.Join(root, "src", "tax.go"), "package src\n\nfunc Rate() int { return 19 }\n")
	return root
}

func TestLintReportsMissingAnchorsAndCoverage(t *testing.T) {
	root := anchorProject(t, "anchors:\n  required:\n    - \"src/**/*.go\"\n")
	rep := lintProject(t, root)
	got := findings(rep, CheckMissingAnchors)
	if len(got) != 1 || got[0].Path != "src/tax.go" || got[0].Severity != SeverityWarning {
		t.Fatalf("want one warning for src/tax.go, got %+v", got)
	}
	if !strings.Contains(got[0].Message, "anchors.required") {
		t.Errorf("the message must name the declaration it enforces: %q", got[0].Message)
	}
	if c := rep.Checked.AnchorCoverage; c == nil || *c != (AnchorCoverage{Required: 2, Anchored: 1}) {
		t.Fatalf("coverage = %+v, want 1 of 2", rep.Checked.AnchorCoverage)
	}
	if rep.Failed() {
		t.Error("a missing anchor is a warning and must not fail the run by default")
	}
}

func TestMissingAnchorsFollowsRuleSeverity(t *testing.T) {
	root := anchorProject(t, "anchors:\n  required: [\"src/\"]\nlint:\n  rules:\n    missing-anchors: error\n")
	got := findings(lintProject(t, root), CheckMissingAnchors)
	if len(got) != 1 || got[0].Severity != SeverityError {
		t.Fatalf("lint.rules must raise missing-anchors to error, got %+v", got)
	}
}

func TestUnmatchedRequiredPatternIsReported(t *testing.T) {
	root := anchorProject(t, "anchors:\n  required: [\"src/\", \"srcc/**\"]\n")
	var unmatched []Finding
	for _, f := range findings(lintProject(t, root), CheckMissingAnchors) {
		if f.Path == ".facetrc.yaml" {
			unmatched = append(unmatched, f)
		}
	}
	if len(unmatched) != 1 || !strings.Contains(unmatched[0].Message, `"srcc/**"`) {
		t.Fatalf("want one finding naming the pattern that matches nothing, got %+v", unmatched)
	}
}

func TestDeclaredPolicyReplacesNeighbourhoodHeuristics(t *testing.T) {
	root := anchorProject(t, "anchors:\n  required: [\"src/\"]\n")
	// Large enough for both heuristics to fire without a declaration.
	writeFile(t, filepath.Join(root, "src", "big.go"), "package src\n"+strings.Repeat("var _ = 1\n", 400))
	rep := lintProject(t, root)
	for _, check := range []string{"unanchored-hotspots", "undocumented-directories"} {
		if got := findings(rep, check); len(got) != 0 {
			t.Errorf("%s must not run beside a declared policy, got %+v", check, got)
		}
	}
	if got := findings(rep, CheckMissingAnchors); len(got) != 2 {
		t.Fatalf("want src/big.go and src/tax.go reported once each, got %+v", got)
	}
}

func TestNoDeclarationRunsTheNeighbourhoodHeuristics(t *testing.T) {
	root := anchorProject(t, "")
	writeFile(t, filepath.Join(root, "src", "big.go"), "package src\n"+strings.Repeat("var _ = 1\n", 400))
	writeFile(t, filepath.Join(root, "lib", "util.go"), "package lib\n"+strings.Repeat("var _ = 1\n", 400))
	writeFile(t, filepath.Join(root, "src", "more.go"), "// @"+"facet: billing/invoices/issue\npackage src\n"+strings.Repeat("var _ = 1\n", 1200))
	rep := lintProject(t, root)
	if len(findings(rep, "unanchored-hotspots")) == 0 {
		t.Error("without a declaration unanchored-hotspots must still run")
	}
	if len(findings(rep, "undocumented-directories")) == 0 {
		t.Error("without a declaration undocumented-directories must still run")
	}
	if rep.Checked.AnchorCoverage != nil {
		t.Fatalf("without anchors.required there is no coverage to report, got %+v", rep.Checked.AnchorCoverage)
	}
	if got := findings(rep, CheckMissingAnchors); len(got) != 0 {
		t.Fatalf("missing-anchors must stay silent without a declaration, got %+v", got)
	}
}

func TestConfigSchemaAcceptsAndRejectsTheAnchorsBlock(t *testing.T) {
	good := anchorProject(t, "anchors:\n  required: [\"src/\"]\n  exempt: [\"src/gen/\"]\n")
	bad := anchorProject(t, "anchors:\n  exempt: [\"src/gen/\"]\n")
	copySchemas(t, good)
	copySchemas(t, bad)
	lint := func(root string) []Finding {
		rep, err := LintAll(root, LintOptions{Skip: map[string]bool{"knowledge": true}, Today: "2026-07-27"})
		if err != nil {
			t.Fatal(err)
		}
		var out []Finding
		for _, f := range rep.Findings {
			if f.Check == "schema" && strings.Contains(f.Path, ".facetrc.yaml") {
				out = append(out, f)
			}
		}
		return out
	}
	if got := lint(good); len(got) != 0 {
		t.Fatalf("a valid anchors block must pass the config schema, got %+v", got)
	}
	if got := lint(bad); len(got) == 0 {
		t.Fatal("an anchors block without 'required' must fail the config schema")
	}
}

// Registries that share a directory, or one without sources that scans the
// whole repository, see the same file. It is one file to anchor and one line
// in the report, not one per registry.
func TestOverlappingRegistriesCountAFileOnce(t *testing.T) {
	for name, config := range map[string]string{
		"shared sources": "schema_version: \"0.1\"\nanchors:\n  required: [\"src/\"]\nregistries:\n  shop:\n    records: apps/shop/docs/facets\n    sources: [src]\n  admin:\n    records: apps/admin/docs/facets\n    sources: [src]\n",
		"no sources":     "schema_version: \"0.1\"\nanchors:\n  required: [\"src/\"]\nregistries:\n  shop:\n    records: apps/shop/docs/facets\n  admin:\n    records: apps/admin/docs/facets\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := project(t, config)
			writeFile(t, filepath.Join(root, "apps", "shop", "docs", "facets", "features", ".keep"), "")
			writeFile(t, filepath.Join(root, "apps", "admin", "docs", "facets", "features", ".keep"), "")
			writeFile(t, filepath.Join(root, "src", "a.go"), "// @"+"facet: shop/cart/add\npackage src\n")
			writeFile(t, filepath.Join(root, "src", "b.go"), "package src\n")
			rep := lintProject(t, root)
			if c := rep.Checked.AnchorCoverage; c == nil || *c != (AnchorCoverage{Required: 2, Anchored: 1}) {
				t.Fatalf("coverage = %+v, want 1 of 2", rep.Checked.AnchorCoverage)
			}
			var paths []string
			for _, f := range findings(rep, CheckMissingAnchors) {
				paths = append(paths, f.Path)
			}
			if !reflect.DeepEqual(paths, []string{"src/b.go"}) {
				t.Fatalf("want src/b.go reported once, got %v", paths)
			}
		})
	}
}

// Narrowed to one registry, the run cannot tell whether another registry's
// files satisfy a pattern, so it does not call the pattern unmatched.
func TestNarrowedRunDoesNotReportUnmatchedPatterns(t *testing.T) {
	config := "schema_version: \"0.1\"\nanchors:\n  required: [\"shop/\", \"admin/\"]\nregistries:\n  shop:\n    records: docs/shop\n    sources: [shop]\n  admin:\n    records: docs/admin\n    sources: [admin]\n"
	root := project(t, config)
	writeFile(t, filepath.Join(root, "docs", "shop", "features", ".keep"), "")
	writeFile(t, filepath.Join(root, "docs", "admin", "features", ".keep"), "")
	writeFile(t, filepath.Join(root, "shop", "cart.go"), "package shop\n")
	writeFile(t, filepath.Join(root, "admin", "users.go"), "package admin\n")
	rep, err := LintAll(root, LintOptions{Skip: map[string]bool{"schema": true, "knowledge": true}, Today: "2026-07-27", Registry: "shop"})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range findings(rep, CheckMissingAnchors) {
		paths = append(paths, f.Path)
	}
	if !reflect.DeepEqual(paths, []string{"shop/cart.go"}) {
		t.Fatalf("want only the shop file and no unmatched-pattern warning, got %v", paths)
	}
	if c := rep.Checked.AnchorCoverage; c == nil || *c != (AnchorCoverage{Required: 1}) {
		t.Fatalf("coverage = %+v, want the shop registry's file only", rep.Checked.AnchorCoverage)
	}
}

// The staged commit gate compares findings by message. Growing a file that
// was already unanchored must leave the finding's message unchanged.
func TestMissingAnchorMessageDoesNotDependOnFileSize(t *testing.T) {
	root := anchorProject(t, "anchors:\n  required: [\"src/\"]\n")
	before := findings(lintProject(t, root), CheckMissingAnchors)
	writeFile(t, filepath.Join(root, "src", "tax.go"), "package src\n\nfunc Rate() int { return 19 }\n\nfunc Reduced() int { return 7 }\n")
	after := findings(lintProject(t, root), CheckMissingAnchors)
	if len(before) != 1 || len(after) != 1 || before[0].Message != after[0].Message {
		t.Fatalf("the message changed with the file size:\n%+v\n%+v", before, after)
	}
}

func TestOffRuleDropsFindingsAndCoverage(t *testing.T) {
	rep := lintProject(t, anchorProject(t, "anchors:\n  required: [\"src/\"]\nlint:\n  rules:\n    missing-anchors: \"off\"\n"))
	if got := findings(rep, CheckMissingAnchors); len(got) != 0 || rep.Checked.AnchorCoverage != nil {
		t.Fatalf("off must stop the check and its measurement, got %+v and %+v", got, rep.Checked.AnchorCoverage)
	}
}

func TestCoverageReachesTheJSONReport(t *testing.T) {
	rep := lintProject(t, anchorProject(t, "anchors:\n  required: [\"src/\"]\n"))
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"anchor_coverage":{"required":2,"anchored":1}`) {
		t.Fatalf("checked.anchor_coverage missing from the JSON report: %s", data)
	}
}

func TestSingleStarStaysInsideOneDirectory(t *testing.T) {
	for _, tc := range []struct {
		pattern, rel string
		want         bool
	}{
		{"src/*.ts", "src/a.ts", true},
		{"src/*.ts", "src/a/b.ts", false},
		{"src/**/*.ts", "src/a/b.ts", true},
		{"src/**/*.ts", "src/a.ts", true},
		{"src/", "src/a/b/c.go", true},
		{"./src/", "src/a.go", true},
	} {
		if got := anchorGlobMatch(tc.pattern, tc.rel); got != tc.want {
			t.Errorf("anchorGlobMatch(%q, %q) = %v, want %v", tc.pattern, tc.rel, got, tc.want)
		}
	}
}
