package facet

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// rulesProject is a registry with one active record whose scenario a test
// claims, a markup element naming a second scenario no test claims, and, when
// anchored is false, a test file without the proves anchor.
func rulesProject(t *testing.T, config string, anchored bool) string {
	t.Helper()
	root := project(t, config)
	body := "schema_version: \"0.1\"\nid: workspace/search/palette\nlifecycle: active\ncontract:\n  scenarios:\n" + paletteContract +
		"verification:\n  unit_tests:\n    - id: \"src/palette_test.go::TestPalette\"\n      proves:\n        - open-from-keyboard\n"
	writeFile(t, filepath.Join(root, "docs", "facets", "features", "workspace", "search", "palette.yaml"), body)
	test := "package src\n"
	if anchored {
		test = "// @" + "facet: workspace/search/palette\n// @facet-" + "proves: open-from-keyboard\npackage src\n"
	}
	writeFile(t, filepath.Join(root, "src", "palette_test.go"), test)
	writeFile(t, filepath.Join(root, "src", "palette.ts"), "// @"+"facet: workspace/search/palette\n// @facet-role: primary\nexport const p = 1;\n")
	writeFile(t, filepath.Join(root, "index.html"), "<a data-facet-ref=\"workspace/search/palette#search-records\"></a>\n")
	return root
}

func rulesConfig(rules string) string {
	return "schema_version: \"0.1\"\nlint:\n  rules:\n" + rules
}

func TestSurfaceRefsTestedFollowsRuleSeverity(t *testing.T) {
	cases := []struct {
		name, rules string
		want        Severity
		count       int
		failed      bool
	}{
		{"default is error", "", SeverityError, 1, true},
		{"error", "    surface-refs-tested: error\n", SeverityError, 1, true},
		{"warning", "    surface-refs-tested: warning\n", SeverityWarning, 1, false},
		{"off", "    surface-refs-tested: off\n", "", 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			config := ""
			if c.rules != "" {
				config = rulesConfig(c.rules)
			}
			rep := lintProject(t, rulesProject(t, config, true))
			got := findings(rep, CheckSurfaceRefsTested)
			if len(got) != c.count {
				t.Fatalf("want %d surface-refs-tested findings, got %+v", c.count, got)
			}
			if c.count == 1 && got[0].Severity != c.want {
				t.Fatalf("want severity %s, got %+v", c.want, got[0])
			}
			if rep.Failed() != c.failed {
				t.Fatalf("Failed() = %v, want %v: %+v", rep.Failed(), c.failed, rep.Findings)
			}
		})
	}
}

func TestSurfaceRefsAndTestedAreSeparateChecks(t *testing.T) {
	root := rulesProject(t, rulesConfig("    surface-refs: off\n"), true)
	writeFile(t, filepath.Join(root, "index.html"),
		"<a data-facet-ref=\"workspace/search/palette#search-records\"></a>\n<a data-facet-ref=\"workspace/search/palette#nope\"></a>\n")
	rep := lintProject(t, root)
	if got := findings(rep, "surface-refs"); len(got) != 0 {
		t.Fatalf("surface-refs is off, got %+v", got)
	}
	if got := findings(rep, CheckSurfaceRefsTested); len(got) != 1 {
		t.Fatalf("surface-refs-tested must still report the unclaimed scenario, got %+v", got)
	}

	root = rulesProject(t, rulesConfig("    surface-refs-tested: off\n"), true)
	writeFile(t, filepath.Join(root, "index.html"),
		"<a data-facet-ref=\"workspace/search/palette#search-records\"></a>\n<a data-facet-ref=\"workspace/search/palette#nope\"></a>\n")
	rep = lintProject(t, root)
	if got := findings(rep, "surface-refs"); len(got) != 1 || !strings.Contains(got[0].Message, `"nope"`) {
		t.Fatalf("surface-refs must still report the unknown scenario, got %+v", got)
	}
	if got := findings(rep, CheckSurfaceRefsTested); len(got) != 0 {
		t.Fatalf("surface-refs-tested is off, got %+v", got)
	}
}

func TestProvesAnchoredIsOffByDefault(t *testing.T) {
	rep := lintProject(t, rulesProject(t, "", false))
	if got := findings(rep, CheckProvesAnchored); len(got) != 0 {
		t.Fatalf("an unconfigured proves-anchored must stay silent, got %+v", got)
	}
}

func TestProvesAnchoredReportsAMissingAnchor(t *testing.T) {
	rep := lintProject(t, rulesProject(t, rulesConfig("    proves-anchored: error\n"), false))
	got := findings(rep, CheckProvesAnchored)
	if len(got) != 1 {
		t.Fatalf("want one finding, got %+v", got)
	}
	f := got[0]
	if f.Severity != SeverityError || f.ID != "workspace/search/palette" || f.Path != "docs/facets/features/workspace/search/palette.yaml" ||
		!strings.Contains(f.Message, "open-from-keyboard") || !strings.Contains(f.Message, "src/palette_test.go") {
		t.Fatalf("finding must name record, scenario and test file at error severity: %+v", f)
	}
	if !rep.Failed() {
		t.Fatal("an error-level proves-anchored finding must fail the run")
	}
}

func TestProvesAnchoredIsSilentWhenTheAnchorIsThere(t *testing.T) {
	rep := lintProject(t, rulesProject(t, rulesConfig("    proves-anchored: error\n"), true))
	if got := findings(rep, CheckProvesAnchored); len(got) != 0 {
		t.Fatalf("an anchored test must be clean, got %+v", got)
	}
}

func TestProvesAnchoredRejectsAnAnchorForAnotherScenarioOrRecord(t *testing.T) {
	root := rulesProject(t, rulesConfig("    proves-anchored: warning\n"), true)
	writeFile(t, filepath.Join(root, "src", "palette_test.go"),
		"// @"+"facet: workspace/search/palette\n// @facet-"+"proves: search-records\npackage src\n")
	if got := findings(lintProject(t, root), CheckProvesAnchored); len(got) != 1 || got[0].Severity != SeverityWarning {
		t.Fatalf("an anchor for another scenario is no anchor for this one, got %+v", got)
	}
	writeFile(t, filepath.Join(root, "src", "palette_test.go"),
		"// @"+"facet: workspace/search/other\n// @facet-"+"proves: open-from-keyboard\npackage src\n")
	if got := findings(lintProject(t, root), CheckProvesAnchored); len(got) != 1 {
		t.Fatalf("an anchor of another record is no anchor for this one, got %+v", got)
	}
}

func TestProvesAnchoredIgnoresAMissingTestFile(t *testing.T) {
	root := rulesProject(t, rulesConfig("    proves-anchored: error\n"), false)
	if err := os.Remove(filepath.Join(root, "src", "palette_test.go")); err != nil {
		t.Fatal(err)
	}
	rep := lintProject(t, root)
	if got := findings(rep, CheckProvesAnchored); len(got) != 0 {
		t.Fatalf("a missing file is verification-targets' finding, got %+v", got)
	}
	if got := findings(rep, "verification-targets"); len(got) != 1 {
		t.Fatalf("verification-targets must report the missing file, got %+v", got)
	}
}

func TestProvesAnchoredOffAndSkipSuppress(t *testing.T) {
	rep := lintProject(t, rulesProject(t, rulesConfig("    proves-anchored: off\n"), false))
	if got := findings(rep, CheckProvesAnchored); len(got) != 0 {
		t.Fatalf("off must stay silent, got %+v", got)
	}
	root := rulesProject(t, rulesConfig("    proves-anchored: error\n"), false)
	skipped, err := LintAll(root, LintOptions{Skip: map[string]bool{"schema": true, "knowledge": true, CheckProvesAnchored: true}, Today: "2026-07-27"})
	if err != nil {
		t.Fatal(err)
	}
	if got := findings(skipped, CheckProvesAnchored); len(got) != 0 {
		t.Fatalf("--skip must win over the rule, got %+v", got)
	}
}

func TestRulesRestateSeverityOfAnyCheck(t *testing.T) {
	root := rulesProject(t, rulesConfig("    proves: error\n"), true)
	var warned bool
	for _, f := range findings(lintProject(t, root), "proves") {
		if f.Severity != SeverityError {
			t.Fatalf("proves was set to error, got %+v", f)
		}
		warned = true
	}
	if !warned {
		t.Fatal("fixture must produce a proves finding (an unproven scenario)")
	}
}

func TestUnknownRuleNameIsAConfigErrorOfLintOnly(t *testing.T) {
	root := rulesProject(t, rulesConfig("    surface-refz: off\n    proves: error\n"), true)
	cfg, err := LoadConfig(root)
	if err != nil {
		t.Fatalf("a misspelt rule must not break loading the configuration: %v", err)
	}
	if rules := cfg.LintRules(); len(rules) != 1 || rules["proves"] != SeverityError {
		t.Fatalf("the unknown entry must be ignored and the valid one kept, got %+v", rules)
	}
	got := findings(lintProject(t, root), "config")
	if len(got) != 1 || got[0].Severity != SeverityError || !strings.Contains(got[0].Message, `unknown check "surface-refz"`) || got[0].Path != ".facetrc.yaml" {
		t.Fatalf("lint must report the unknown rule as one config error, got %+v", got)
	}
}

func TestInvalidRuleSeverityIsAConfigErrorOfLintOnly(t *testing.T) {
	root := rulesProject(t, rulesConfig("    surface-refs: fatal\n"), true)
	if _, err := LoadConfig(root); err != nil {
		t.Fatalf("an invalid severity must not break loading: %v", err)
	}
	got := findings(lintProject(t, root), "config")
	if len(got) != 1 || !strings.Contains(got[0].Message, "off, warning or error") {
		t.Fatalf("want one config error naming the allowed values, got %+v", got)
	}
}

func TestRulesApplyToSharedClaims(t *testing.T) {
	root := project(t, rulesConfig("    shared-symbol: error\n    repeated-primary: off\n"))
	sharedUseRecord(t, root, "docs/facets", "arithmetic/calculation/difference", [3]string{"basic", "Given a\nWhen b\nThen c", ""})
	sharedUseRecord(t, root, "docs/facets", "arithmetic/calculation/subtraction", [3]string{"basic", "Given x\nWhen y\nThen z", ""})
	writeFile(t, filepath.Join(root, "src", "math.go"), "package src\n\n// @"+"facet: arithmetic/calculation/subtraction\n// @facet-role: primary\n// @"+"facet: arithmetic/calculation/difference\n// @facet-role: primary\nfunc Sub(a, b int) int { return a - b }\n")
	rep := lintShared(t, root)
	got := findings(rep, CheckSharedSymbol)
	if len(got) != 1 || got[0].Severity != SeverityError {
		t.Fatalf("shared-symbol must be restated as an error, got %+v", got)
	}
	if !rep.Failed() {
		t.Fatal("an error-level shared claim must fail the run")
	}
}

func TestRulesApplyToTheOtherSharedClaimChecks(t *testing.T) {
	rules := map[string]Severity{
		CheckSharedSpecCase: SeverityError, CheckSharedSymbol: SeverityWarning, CheckRepeatedPrimary: SeverityError,
		CheckIdenticalScenarios: SeverityError, CheckSharedClaimsIncomplete: SeverityError,
	}
	opts := LintOptions{Rules: rules}.withRules(rules)
	var in []Finding
	for check := range rules {
		in = append(in, Finding{Severity: SeverityInfo, Check: check})
	}
	for _, f := range opts.applyRules(in) {
		if f.Severity != rules[f.Check] {
			t.Fatalf("%s must follow its rule, got %+v", f.Check, f)
		}
	}
	off := LintOptions{Rules: map[string]Severity{CheckSharedSymbol: SeverityOff}}
	off = off.withRules(off.Rules)
	if got := off.applyRules([]Finding{{Check: CheckSharedSymbol, Severity: SeverityInfo}}); len(got) != 0 {
		t.Fatalf("off must drop the finding, got %+v", got)
	}
}

func TestPluginLintFindingsAnswerToThePluginLintRule(t *testing.T) {
	opts := LintOptions{Rules: map[string]Severity{"plugin-lint": SeverityWarning}}
	opts = opts.withRules(opts.Rules)
	got := opts.applyRules([]Finding{{Check: "plugin-lint:dmn", Severity: SeverityError}})
	if len(got) != 1 || got[0].Severity != SeverityWarning {
		t.Fatalf("a plugin finding must follow the plugin-lint rule, got %+v", got)
	}
	opts = LintOptions{Rules: map[string]Severity{"plugin-lint": SeverityOff}}
	opts = opts.withRules(opts.Rules)
	if got := opts.applyRules([]Finding{{Check: "plugin-lint:dmn", Severity: SeverityError}}); len(got) != 0 {
		t.Fatalf("off must drop plugin findings, got %+v", got)
	}
}

func TestSharedClaimsIsAValidRuleName(t *testing.T) {
	root := rulesProject(t, rulesConfig("    shared-claims: off\n"), true)
	if got := findings(lintProject(t, root), "config"); len(got) != 0 {
		t.Fatalf("shared-claims is a check name, got %+v", got)
	}
}

func TestRecordExtensionsIsAValidRuleName(t *testing.T) {
	root := rulesProject(t, rulesConfig("    record-extensions: off\n"), true)
	if got := findings(lintProject(t, root), "config"); len(got) != 0 {
		t.Fatalf("record-extensions is a check name, got %+v", got)
	}
}

func TestProvesAnchoredReadsATestFileOutsideTheSources(t *testing.T) {
	root := rulesProject(t, "schema_version: \"0.1\"\nsources:\n  - src\nlint:\n  rules:\n    proves-anchored: error\n", false)
	writeFile(t, filepath.Join(root, "test", "palette_test.go"), "// @"+"facet: workspace/search/palette\n// @facet-"+"proves: open-from-keyboard\npackage test\n")
	record := filepath.Join(root, "docs", "facets", "features", "workspace", "search", "palette.yaml")
	body, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, record, strings.Replace(string(body), "src/palette_test.go::TestPalette", "test/palette_test.go::TestPalette", 1))
	if got := findings(lintProject(t, root), CheckProvesAnchored); len(got) != 0 {
		t.Fatalf("an anchored test outside sources must satisfy the check, got %+v", got)
	}
	writeFile(t, filepath.Join(root, "test", "palette_test.go"), "// @"+"facet-ignore-file\n// @"+"facet: workspace/search/palette\n// @facet-"+"proves: open-from-keyboard\npackage test\n")
	if got := findings(lintProject(t, root), CheckProvesAnchored); len(got) != 1 {
		t.Fatalf("a file that opts out of anchor scanning carries no anchor, got %+v", got)
	}
}

// Every name a finding can carry is a name lint.rules accepts: the Check
// literals in the sources, the --skip list of 'facet lint' lives in the cli
// package's own test.
func TestLintCheckNamesCoverEveryEmittedCheck(t *testing.T) {
	known := knownCheckNames()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`Check:\s+"([a-z][a-z-]*)"`)
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			seen++
			if !known[m[1]] {
				t.Errorf("%s emits check %q, which lint.rules does not accept: add it to LintCheckNames", f, m[1])
			}
		}
	}
	if seen < 30 {
		t.Fatalf("the scan found only %d Check literals; the pattern no longer matches the sources", seen)
	}
	for _, name := range []string{CheckSurfaceRefsTested, CheckSurfaceRefsMapping, CheckProvesAnchored, CheckSharedSpecCase, CheckSharedSymbol, CheckRepeatedPrimary, CheckIdenticalScenarios, CheckSharedClaimsIncomplete, CheckMissingAnchors} {
		if !known[name] {
			t.Errorf("constant check name %q is missing from LintCheckNames", name)
		}
	}
}

func TestRulesApplyToEveryRegistry(t *testing.T) {
	root := project(t, "schema_version: \"0.1\"\nlint:\n  rules:\n    surface-refs-tested: warning\nregistries:\n  one:\n    records: one/docs/facets\n  two:\n    records: two/docs/facets\n")
	for _, name := range []string{"one", "two"} {
		body := "schema_version: \"0.1\"\nid: workspace/search/" + name + "\nlifecycle: active\ncontract:\n  scenarios:\n" + paletteContract
		writeFile(t, filepath.Join(root, name, "docs", "facets", "features", "workspace", "search", name+".yaml"), body)
		writeFile(t, filepath.Join(root, name, "src", "a.ts"), "// @"+"facet: "+name+":workspace/search/"+name+"\n// @facet-role: primary\n")
		writeFile(t, filepath.Join(root, name, "index.html"), "<a data-facet-ref=\""+name+":workspace/search/"+name+"#search-records\"></a>\n")
	}
	got := findings(lintProject(t, root), CheckSurfaceRefsTested)
	if len(got) != 2 {
		t.Fatalf("want one finding per registry, got %+v", got)
	}
	for _, f := range got {
		if f.Severity != SeverityWarning {
			t.Fatalf("the project-wide rule must reach every registry, got %+v", f)
		}
	}
}
