// Fixtures write @facet-proves: and data-facet-ref text, so every tag in them
// is split and this file anchors nothing.

package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	facet "github.com/facet-framework/core/registry"
)

// rulesRepo is the palette repository with the claim for search-records
// removed, so two elements name a scenario no test claims.
func rulesRepo(t *testing.T, rules string) string {
	t.Helper()
	root := surfaceRepo(t, "workspace/search/palette#search-records")
	body := strings.Replace(paletteRecordYAML, "        - search-records\n", "", 1)
	write(t, filepath.Join(root, "docs/facets/features/workspace/search/palette.yaml"), body)
	if rules != "" {
		write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nlint:\n  rules:\n"+rules)
	}
	return root
}

// With the real binary, lint.rules sets the severity of surface-refs-tested
// as the exit code and the output show it, and --skip wins for one run.
func TestLintRulesSetSurfaceRefsTestedSeverity(t *testing.T) {
	out, code := runFacet(t, rulesRepo(t, ""), nil, "lint")
	if code != 1 || !strings.Contains(out, "error: src/Results.vue:4:") {
		t.Fatalf("default must be error, exit %d:\n%s", code, out)
	}

	out, code = runFacet(t, rulesRepo(t, "    surface-refs-tested: warning\n"), nil, "lint")
	if code != 0 || !strings.Contains(out, "warning: src/Results.vue:4:") || strings.Contains(out, "error:") {
		t.Fatalf("warning must not fail the run, exit %d:\n%s", code, out)
	}

	out, code = runFacet(t, rulesRepo(t, "    surface-refs-tested: off\n"), nil, "lint")
	if code != 0 || strings.Contains(out, "which no test claims") {
		t.Fatalf("off must report nothing, exit %d:\n%s", code, out)
	}

	out, code = runFacet(t, rulesRepo(t, "    surface-refs-tested: error\n"), nil, "lint", "--skip", "surface-refs-tested")
	if code != 0 || strings.Contains(out, "which no test claims") {
		t.Fatalf("--skip must win over the rule, exit %d:\n%s", code, out)
	}
}

// proves-anchored is silent by default and, once enabled, names record,
// scenario and test file; adding the anchor to the test file silences it.
func TestLintProvesAnchoredIsOptIn(t *testing.T) {
	root := surfaceRepo(t, "workspace/search/palette#search-records")
	out, code := runFacet(t, root, nil, "lint")
	if code != 0 || strings.Contains(out, "@facet-proves:") {
		t.Fatalf("proves-anchored must be off by default, exit %d:\n%s", code, out)
	}

	write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nlint:\n  rules:\n    proves-anchored: warning\n")
	out, code = runFacet(t, root, nil, "lint")
	if code != 0 {
		t.Fatalf("a warning must not fail the run, exit %d:\n%s", code, out)
	}
	for _, want := range []string{"warning:", "workspace/search/palette", "src/palette.test.ts", "open-from-keyboard", "search-records", "@facet-proves:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}

	write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nlint:\n  rules:\n    proves-anchored: error\n")
	if out, code = runFacet(t, root, nil, "lint"); code != 1 {
		t.Fatalf("error must fail the run, exit %d:\n%s", code, out)
	}

	write(t, filepath.Join(root, "src/palette.test.ts"),
		"// @"+"facet: workspace/search/palette\n// @facet-"+"proves: open-from-keyboard, search-records\nexport {};\n")
	if out, code = runFacet(t, root, nil, "lint"); code != 0 || strings.Contains(out, "src/palette.test.ts") {
		t.Fatalf("an anchored test must lint clean, exit %d:\n%s", code, out)
	}
}

// A misspelt rule is an error of lint alone: every other command still runs.
func TestLintReportsAnUnknownCheckNameAndOtherCommandsIgnoreIt(t *testing.T) {
	root := rulesRepo(t, "    surface-refz: off\n")
	out, code := runFacet(t, root, nil, "lint")
	if code != 1 || !strings.Contains(out, `unknown check "surface-refz"`) || !strings.Contains(out, "error: .facetrc.yaml") {
		t.Fatalf("lint must report the unknown name as an error, exit %d:\n%s", code, out)
	}
	if out, code := runFacet(t, root, nil, "registries"); code != 0 {
		t.Fatalf("other commands must ignore the entry, exit %d:\n%s", code, out)
	}
}

// The check names lint.rules accepts and the --skip list stay one list: every
// --skip name is a rule name, and the few names a rule has beyond it are the
// ones --skip never listed.
func TestRuleNamesMatchTheSkipList(t *testing.T) {
	flag := newLintCmd().Flags().Lookup("skip")
	usage := flag.Usage
	open := strings.Index(usage, "(")
	closing := strings.LastIndex(usage, ")")
	if open < 0 || closing < open {
		t.Fatalf("cannot read the skip list from %q", usage)
	}
	skip := map[string]bool{}
	for _, name := range strings.Split(usage[open+1:closing], ",") {
		skip[strings.TrimSpace(name)] = true
	}
	rule := map[string]bool{}
	for _, name := range facet.LintCheckNames() {
		rule[name] = true
	}
	for name := range skip {
		if !rule[name] {
			t.Errorf("--skip accepts %q but lint.rules does not", name)
		}
	}
	for name := range rule {
		if !skip[name] && name != "config" && name != "conventions" && name != "id-path" {
			t.Errorf("lint.rules accepts %q but --skip does not list it", name)
		}
	}
}

// The check names of real findings, from a run that produces several kinds,
// are all names lint.rules accepts.
func TestEmittedCheckNamesAreRuleNames(t *testing.T) {
	raw, _ := runFacet(t, rulesRepo(t, ""), nil, "lint", "--json")
	var rep facet.Report
	if err := json.Unmarshal([]byte(raw), &rep); err != nil {
		t.Fatalf("lint --json is not a report: %v\n%s", err, raw)
	}
	rule := map[string]bool{}
	for _, name := range facet.LintCheckNames() {
		rule[name] = true
	}
	if len(rep.Findings) == 0 {
		t.Fatal("the fixture must produce findings")
	}
	for _, f := range rep.Findings {
		if !rule[f.Check] && !strings.HasPrefix(f.Check, "plugin-lint:") {
			t.Errorf("finding of check %q is not a rule name", f.Check)
		}
	}
}

// The record-write hook judges a record by lint.rules like lint does.
func TestWriteValidationFollowsLintRules(t *testing.T) {
	for _, c := range []struct {
		rules    string
		wantFix  bool
		wantSeen bool
	}{{"", true, true}, {"    id-path: warning\n", false, false}, {"    id-path: off\n", false, false}} {
		root := adoptedRepo(t, "billing/invoice/list")
		realSchema(t, filepath.Join(root, "docs/facets"))
		if c.rules != "" {
			write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nlint:\n  rules:\n"+c.rules)
		}
		path := filepath.Join(root, "docs/facets/features/billing/invoice/list.yaml")
		write(t, path, validRecord("billing/invoice/somethingelse"))
		write(t, filepath.Join(root, "src/list.ts"), "// @"+"facet: billing/invoice/list\n// @facet-role: primary\nexport const list = 1;\n")
		t.Setenv("CLAUDE_PLUGIN_DATA", t.TempDir())
		var in hookInput
		in.CWD = root
		in.SessionID = "rules-session"
		in.ToolInput.FilePath = path
		ctx, ok := resolveHookContext(newHookCmd(), in)
		if !ok {
			t.Fatal("want a context, got none")
		}
		out := captureHook(t, func() { hookPostToolUse(ctx, in) })
		if got := strings.Contains(out, "need fixing now"); got != c.wantFix {
			t.Fatalf("rules %q: error raised = %v, want %v:\n%s", c.rules, got, c.wantFix, out)
		}
	}
}

// The language server's diagnostics follow lint.rules too.
func TestLSPDiagnosticsFollowLintRules(t *testing.T) {
	for _, c := range []struct {
		rules string
		want  []int
	}{{"", []int{sevError}}, {"    id-path: warning\n", []int{sevWarning}}, {"    id-path: off\n", nil}} {
		root := adoptedRepo(t, "billing/invoice/list")
		realSchema(t, filepath.Join(root, "docs/facets"))
		if c.rules != "" {
			write(t, filepath.Join(root, ".facetrc.yaml"), "schema_version: \"0.1\"\nlint:\n  rules:\n"+c.rules)
		}
		path := filepath.Join(root, "docs/facets/features/billing/invoice/list.yaml")
		write(t, path, validRecord("billing/invoice/somethingelse"))
		regs, err := facet.OpenAll(root)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, d := range (&lspServer{}).recordDiagnostics(regs[0], path) {
			if strings.Contains(d.Message, "somethingelse") {
				got = append(got, d.Severity)
			}
		}
		if len(got) != len(c.want) || (len(got) == 1 && got[0] != c.want[0]) {
			t.Fatalf("rules %q: severities %v, want %v", c.rules, got, c.want)
		}
	}
}
