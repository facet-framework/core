// @facet-ignore-file
package facet

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestJoinStatementLines(t *testing.T) {
	cases := []struct {
		name, statement string
		want            []string
	}{
		{"hard wraps join the step above", "Given a cart\n  with two\n  items\nWhen it is paid\nThen it is empty\n",
			[]string{"Given a cart with two items", "When it is paid", "Then it is empty"}},
		{"every keyword starts a step", "Given a\nAnd b\nBut c\n* d\nWhen e\nThen f",
			[]string{"Given a", "And b", "But c", "* d", "When e", "Then f"}},
		{"table rows stay", "Given prices\n  | item | price |\n  | tea  | 2     |\nThen done",
			[]string{"Given prices", "| item | price |", "| tea  | 2     |", "Then done"}},
		{"doc strings keep their lines and relative indentation", "Given a body\n  \"\"\"\n  first\n    indented\n\n  last\n  \"\"\"\nThen it is read",
			[]string{"Given a body", `"""`, "first", "  indented", "", "last", `"""`, "Then it is read"}},
		{"a keyword must be a whole word", "Given a\nGivenness wraps", []string{"Given a Givenness wraps"}},
		{"a leading line without keyword stays", "a cart\nGiven b", []string{"a cart", "Given b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := joinStatementLines(tc.statement)
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func recordScenarioFixture(t *testing.T) []Record {
	t.Helper()
	rec, err := LoadRecord(filepath.Join("testdata", "record-scenarios", "add-items.yaml"), "features")
	if err != nil {
		t.Fatal(err)
	}
	return []Record{rec}
}

func writeTestRecord(t *testing.T, dir, name, content string) Record {
	t.Helper()
	path := filepath.Join(dir, name+".yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := LoadRecord(path, "features")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func materialiseFixture(t *testing.T, dir string, scenarios []recordScenario) ([]*specTestFile, map[string]*ScenarioTestResult) {
	t.Helper()
	claims := map[string]*ScenarioTestResult{}
	files, err := materialiseRecordScenarios(dir, scenarios, func(s recordScenario) *ScenarioTestResult {
		claims[s.id] = &ScenarioTestResult{ID: s.id, Source: ScenarioSourceRecord, State: TestUnmeasured}
		return claims[s.id]
	})
	if err != nil {
		t.Fatal(err)
	}
	return files, claims
}

// Named mutation: render outlines as plain scenarios, drop the @case tag, keep
// an unjoined wrap or materialise an invalid statement. The generated feature
// must equal the golden file the real runners executed.
func TestRecordScenarioFeatureGeneration(t *testing.T) {
	dir := t.TempDir()
	scenarios := collectRecordScenarios(recordScenarioFixture(t), nil)
	if len(scenarios) != 6 {
		t.Fatalf("want six scenarios, got %d", len(scenarios))
	}
	invalid := scenarios[5]
	if invalid.id != "not-gherkin" || invalid.steps != nil || invalid.result.State != TestUnmeasured ||
		!strings.Contains(invalid.result.Message, "not one Gherkin scenario") {
		t.Fatalf("an invalid statement must be unmeasured and never materialised: %+v %+v", invalid, invalid.result)
	}
	files, _ := materialiseFixture(t, dir, scenarios)
	if len(files) != 1 || files[0].path != filepath.Join(dir, "shop/cart/add-items.feature") {
		t.Fatalf("unexpected files %+v", files)
	}
	got, err := os.ReadFile(files[0].path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "record-scenarios", "add-items.feature"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("generated feature differs from the golden file:\n%s", got)
	}
	if len(files[0].cases) != 5 || len(files[0].expected) != 7 {
		t.Fatalf("five claimed cases and seven compiled test cases expected: %d %d", len(files[0].cases), len(files[0].expected))
	}
}

// Named mutation: ignore the names cache, materialise planned records or
// scenarios with a specification reference, or drop variant tags.
func TestRecordScenarioSelectionNamesAndVariants(t *testing.T) {
	dir := t.TempDir()
	active := writeTestRecord(t, dir, "active", `id: shop/cart/active
lifecycle: active
contract:
  scenarios:
    - id: named
      statement: |
        Given a cart
        Then it is empty
      variants: [web, app]
    - id: pinned
      specified_by: product:cart#pinned
      statement: Given a pinned case
`)
	planned := writeTestRecord(t, dir, "planned", "id: shop/cart/planned\nlifecycle: planned\ncontract:\n  scenarios:\n    - id: later\n      statement: Given later\n")
	byVariant := writeTestRecord(t, dir, "variant", "id: shop/cart/variant\nvariants:\n  web:\n    lifecycle: active\ncontract:\n  scenarios:\n    - id: on-web\n      statement: Given the web\n")
	names := map[string]string{scenarioDigest([]string{"Given a cart", "Then it is empty"}): "An  empty\ncart"}
	scenarios := collectRecordScenarios([]Record{active, planned, byVariant}, names)
	if len(scenarios) != 2 || scenarios[0].id != "named" || scenarios[1].id != "on-web" {
		t.Fatalf("unexpected selection: %+v", scenarios)
	}
	if scenarios[0].name != "An empty cart" || scenarios[1].name != "On web" {
		t.Fatalf("names: %q %q", scenarios[0].name, scenarios[1].name)
	}
	files, _ := materialiseFixture(t, t.TempDir(), scenarios[:1])
	data, _ := os.ReadFile(files[0].path)
	if !strings.Contains(string(data), "@record:shop/cart/active\nFeature: shop/cart/active\n") ||
		!strings.Contains(string(data), "  @case:named @variant:web @variant:app\n  Scenario: An empty cart\n") {
		t.Fatalf("unexpected feature:\n%s", data)
	}
	root := t.TempDir()
	if got, err := readScenarioNames(root); got != nil || err != nil {
		t.Fatalf("a missing cache is no names: %v %v", got, err)
	}
	os.MkdirAll(filepath.Join(root, ".facet/cache"), 0o755)
	os.WriteFile(filepath.Join(root, ScenarioNamesCache), []byte(`{"abc": "Name"}`), 0o644)
	if got, err := readScenarioNames(root); err != nil || got["abc"] != "Name" {
		t.Fatalf("cache not read: %v %v", got, err)
	}
	os.WriteFile(filepath.Join(root, ScenarioNamesCache), []byte(`[1]`), 0o644)
	if _, err := readScenarioNames(root); err == nil {
		t.Fatal("an invalid cache must be reported")
	}
}

// Named mutation: let one passing example row stand for the outline, count an
// undefined or skipped step as a pass, or bind by scenario name instead of the
// @case tag. The reports were written by godog v0.16.0, cucumber-js 13.3.0 and
// the Cypress Cucumber preprocessor 28.0.1 running the golden feature.
func TestRecordScenarioBindingAcrossCucumberImplementations(t *testing.T) {
	want := map[string]string{
		"adds-items":            TestPassed,
		"starts-from-pre-state": TestPassed,
		"shows-total":           TestFailed,
		"applies-coupon":        TestUnproven,
		"adds-many":             TestFailed,
	}
	for _, name := range []string{"godog", "cucumber-js", "cypress"} {
		t.Run(name, func(t *testing.T) {
			report := func(t *testing.T, cwd string, mutate func([]map[string]any)) (map[string]*ScenarioTestResult, []*specTestFile) {
				files, claims := materialiseFixture(t, filepath.Join(cwd, "features", "fixture"), collectRecordScenarios(recordScenarioFixture(t), nil))
				data, err := os.ReadFile(filepath.Join("testdata", "record-scenarios", name+".json"))
				if err != nil {
					t.Fatal(err)
				}
				data = []byte(strings.ReplaceAll(string(data), "{{DIR}}", filepath.ToSlash(filepath.Join(cwd, "features", "fixture"))))
				if mutate != nil {
					var raw []map[string]any
					json.Unmarshal(data, &raw)
					mutate(raw)
					data, _ = json.Marshal(raw)
				}
				var features []cucumberFeature
				if err := json.Unmarshal(data, &features); err != nil {
					t.Fatal(err)
				}
				measureSpecCases(cwd, features, files)
				return claims, files
			}
			claims, _ := report(t, t.TempDir(), nil)
			for id, state := range want {
				if claims[id].State != state {
					t.Errorf("%s: %s, want %s", id, claims[id].State, state)
				}
			}
			// Every row of the outline passes: the failure came from one row only.
			passing := func(raw []map[string]any) {
				for _, element := range raw[0]["elements"].([]any) {
					for _, step := range element.(map[string]any)["steps"].([]any) {
						result := step.(map[string]any)["result"].(map[string]any)
						delete(result, "duration")
						if result["status"] != "passed" {
							result["status"] = "passed"
						}
					}
				}
			}
			claims, _ = report(t, t.TempDir(), passing)
			if claims["adds-many"].State != TestPassed || claims["shows-total"].State != TestPassed {
				t.Errorf("an outline with every row passing and no durations must pass: %s", claims["adds-many"].State)
			}
			// One row is missing from the report: the outline did not fully run.
			claims, _ = report(t, t.TempDir(), func(raw []map[string]any) {
				passing(raw)
				elements := raw[0]["elements"].([]any)
				raw[0]["elements"] = elements[:len(elements)-1]
			})
			if claims["adds-many"].State != TestNotRun {
				t.Errorf("a missing outline row must leave the scenario not-run: %s", claims["adds-many"].State)
			}
		})
	}
}

// awk-based runner: reports every received feature, with step statuses chosen
// by the scenario's @case tag suffix, and records what it received.
const recordScenarioRunner = `set -eu
printf '%s\n' "$@" > "$OUT/args"
cp "$FACET_SCENARIOS" "$OUT/scenarios.json"
printf '%s\n' "$FACET_SCENARIOS" > "$OUT/scenarios-path"
printf '[' > report.json
separator=
for feature do
  cp "$feature" "$OUT/$(basename "$feature")"
  printf '%s{"uri":"%s","elements":[' "$separator" "$feature" >> report.json
  separator=,
  awk '
    function emit() {
      if (tag == "" || tag ~ /missing$/) return
      printf "%s{\"type\":\"scenario\",\"line\":9000,\"tags\":[{\"name\":\"%s\"}],\"steps\":[%s]}", sep, tag, steps
      sep=","
    }
    /^[[:space:]]*@case:/ { emit(); tag=$1; steps=""; next }
    /^[[:space:]]*(Given|When|Then|And) / {
      status="passed"
      if (tag ~ /failure$/) status="failed"
      if (tag ~ /undefined$/) status="undefined"
      if (tag ~ /skipped$/) status="skipped"
      steps = steps (steps == "" ? "" : ",") sprintf("{\"line\":%d,\"result\":{\"status\":\"%s\"}}", NR, status)
    }
    END { emit() }
  ' "$feature" >> report.json
  printf ']}' >> report.json
done
printf ']\n' >> report.json
exit "${EXIT:-0}"
`

func recordScenarioProject(t *testing.T, ids ...string) (*Config, Registry, string) {
	t.Helper()
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "docs/facets/features/shop/cart")
	os.MkdirAll(dir, 0o755)
	record := "id: shop/cart/run\nlifecycle: active\ncontract:\n  scenarios:\n"
	for _, id := range ids {
		record += "    - id: " + id + "\n      statement: |\n        Given a cart\n        Then " + id + "\n          happens\n"
		if id == "passing" {
			record += "      pre_state:\n        items: 3\n"
		}
	}
	os.WriteFile(filepath.Join(dir, "run.yaml"), []byte(record), 0o644)
	os.WriteFile(filepath.Join(root, "run.sh"), []byte(recordScenarioRunner), 0o644)
	cfg := &Config{root: root, Runners: map[string]Runner{"cucumber": {
		Command: `OUT=` + out + ` sh run.sh "$@"`, Report: "cucumber-json", ReportFile: "report.json", Scenarios: "record"}}}
	return cfg, cfg.All()[0], out
}

func recordScenarioStates(t *testing.T, result TestExecution) map[string]string {
	t.Helper()
	states := map[string]string{}
	for _, feature := range result.Features {
		for _, scenario := range feature.Scenarios {
			states[scenario.ID] = scenario.State
		}
	}
	return states
}

// Named mutation: write scenarios.json into the project, keep it after the
// run, drop pre_state, or pass no feature paths to the runner.
func TestExecuteRecordScenariosBindsEachScenario(t *testing.T) {
	cfg, reg, out := recordScenarioProject(t, "passing", "failure", "undefined", "missing")
	result, err := ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"passing": TestPassed, "failure": TestFailed, "undefined": TestUnproven, "missing": TestNotRun}
	if got := recordScenarioStates(t, result); len(got) != 4 || got["passing"] != want["passing"] || got["failure"] != want["failure"] ||
		got["undefined"] != want["undefined"] || got["missing"] != want["missing"] {
		t.Fatalf("states %v, want %v", got, want)
	}
	if result.Features[0].State != TestFailed || result.ExitCode() != 1 {
		t.Fatalf("a failed scenario fails the run: %s exit %d", result.Features[0].State, result.ExitCode())
	}
	args, _ := os.ReadFile(filepath.Join(out, "args"))
	paths := strings.Fields(string(args))
	if len(paths) != 1 || !filepath.IsAbs(paths[0]) || !strings.HasSuffix(paths[0], "/shop/cart/run.feature") ||
		strings.HasPrefix(paths[0], reg.Root) {
		t.Fatalf("runner must receive the temporary feature outside the project: %q", args)
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Fatalf("generated feature survives the run: %v", err)
	}
	feature, _ := os.ReadFile(filepath.Join(out, "run.feature"))
	if !strings.Contains(string(feature), "    Then passing happens\n") || !strings.Contains(string(feature), "@case:passing\n") {
		t.Fatalf("feature misses the joined step or the case tag:\n%s", feature)
	}
	scenariosPath, _ := os.ReadFile(filepath.Join(out, "scenarios-path"))
	if path := strings.TrimSpace(string(scenariosPath)); path == "" || strings.HasPrefix(path, reg.Root) {
		t.Fatalf("scenarios.json must live outside the project: %q", path)
	} else if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("scenarios.json survives the run: %v", err)
	}
	var data map[string]map[string]scenarioData
	raw, _ := os.ReadFile(filepath.Join(out, "scenarios.json"))
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	entry := data["shop/cart/run"]["@case:passing"]
	if entry.Record != "shop/cart/run" || entry.Scenario != "passing" || entry.PreState.(map[string]any)["items"] != float64(3) {
		t.Fatalf("scenarios.json lacks pre_state: %s", raw)
	}
}

// Named mutation: let the runner's exit code decide alone, ignore fail_on, or
// treat an unexplained nonzero exit as explained.
func TestRecordScenarioExitCodeFollowsConfiguration(t *testing.T) {
	cases := []struct {
		name   string
		ids    []string
		exit   string
		failOn []string
		want   int
	}{
		{"unproven tolerated by default although the runner failed", []string{"passing", "undefined"}, "1", nil, 0},
		{"unproven fails when configured", []string{"passing", "undefined"}, "1", []string{"failed", "unproven"}, 1},
		{"not-run counts as unproven", []string{"passing", "missing"}, "0", []string{"failed", "unproven"}, 1},
		{"a failed scenario fails with a passing exit", []string{"passing", "failure"}, "0", nil, 1},
		{"an unexplained runner exit is kept", []string{"passing"}, "5", nil, 5},
		{"a report of passes only keeps a nonzero exit", []string{"passing"}, "1", nil, 1},
		{"not-run scenarios never explain an exit", []string{"passing", "missing"}, "1", nil, 1},
		{"skipped steps never explain an exit", []string{"passing", "skipped"}, "1", nil, 1},
		{"all passed", []string{"passing"}, "0", nil, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, reg, _ := recordScenarioProject(t, tc.ids...)
			runner := cfg.Runners["cucumber"]
			runner.Command = "EXIT=" + tc.exit + " " + runner.Command
			runner.FailOn = tc.failOn
			cfg.Runners["cucumber"] = runner
			result, err := ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := result.ExitCode(); got != tc.want {
				t.Fatalf("exit %d, want %d: %+v", got, tc.want, result)
			}
		})
	}
	// A runner whose global setup crashed: an empty report and exit one.
	cfg, reg, _ := recordScenarioProject(t, "passing", "undefined")
	runner := cfg.Runners["cucumber"]
	runner.Command = "printf '[]' > report.json; exit 1"
	cfg.Runners["cucumber"] = runner
	result, err := ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	if err != nil || result.ExitCode() != 1 || result.Runners[0].ExitExplained || recordScenarioStates(t, result)["passing"] != TestNotRun {
		t.Fatalf("an empty report must keep the runner's exit: %+v %v", result, err)
	}
	cfg, reg, _ = recordScenarioProject(t, "passing")
	runner = cfg.Runners["cucumber"]
	runner.Command = "exit 3"
	cfg.Runners["cucumber"] = runner
	result, err = ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	if err != nil || result.ExitCode() != 3 || result.Runners[0].ExitExplained || recordScenarioStates(t, result)["passing"] != TestUnmeasured {
		t.Fatalf("a runner without a report keeps its exit and leaves scenarios unmeasured: %+v %v", result, err)
	}
}

// Named mutation: leave generated features or the created features_dir in the
// project, or write scenarios.json next to them.
func TestRecordScenarioFeaturesDirIsCleanedUp(t *testing.T) {
	cfg, reg, out := recordScenarioProject(t, "passing")
	runner := cfg.Runners["cucumber"]
	runner.FeaturesDir = "gen/features"
	cfg.Runners["cucumber"] = runner
	result, err := ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	if err != nil || recordScenarioStates(t, result)["passing"] != TestPassed {
		t.Fatalf("%+v %v", result, err)
	}
	args, _ := os.ReadFile(filepath.Join(out, "args"))
	if !strings.HasPrefix(strings.TrimSpace(string(args)), filepath.Join(reg.Root, "gen/features/facet-scenarios-")) {
		t.Fatalf("features_dir not used: %s", args)
	}
	scenariosPath, _ := os.ReadFile(filepath.Join(out, "scenarios-path"))
	if strings.HasPrefix(string(scenariosPath), reg.Root) {
		t.Fatalf("scenarios.json written into the project: %s", scenariosPath)
	}
	if _, err := os.Stat(filepath.Join(reg.Root, "gen")); !os.IsNotExist(err) {
		t.Fatalf("created features_dir survives: %v", err)
	}
	os.MkdirAll(filepath.Join(reg.Root, "gen/features"), 0o755)
	os.WriteFile(filepath.Join(reg.Root, "gen/features/keep.feature"), []byte("Feature: keep\n"), 0o644)
	if _, err = ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(reg.Root, "gen/features"))
	if len(entries) != 1 || entries[0].Name() != "keep.feature" {
		t.Fatalf("an existing features_dir must keep its own files only: %v", entries)
	}
}

// Named mutation: bind every proves entry to the whole hand-written file. The
// file has one tagged scenario; the record claims three.
func TestTaggedFeatureFileBindsProvesPerScenario(t *testing.T) {
	cfg, reg := discoveryFixture(t, "printf 'tests/manual.feature\\n'")
	dir := filepath.Join(reg.RecordsDir, "features/shop/cart")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "manual.yaml"), []byte("id: shop/cart/manual\nlifecycle: active\nverification:\n  e2e_tests:\n    - id: tests/manual.feature\n      proves: [first, second, third]\n"), 0o644)
	os.WriteFile(filepath.Join(reg.Root, "tests/manual.feature"), []byte("Feature: manual\n\n  @case:first\n  Scenario: First\n    Given a manual step\n"), 0o644)
	runner := cfg.Runners["go"]
	runner.Report, runner.ReportFile = "cucumber-json", "report.json"
	runner.Command = `printf '%s' '[{"uri":"tests/manual.feature","elements":[{"type":"scenario","line":4,"tags":[{"name":"@case:first"}],"steps":[{"keyword":"Before","hidden":true,"result":{"status":"passed"}},{"line":5,"result":{"status":"passed"}}]}]}]' > report.json`
	cfg.Runners["go"] = runner
	result, err := ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	feature := result.Features[0]
	counts := map[string]int{}
	for _, scenario := range feature.Scenarios {
		if scenario.Source != ScenarioSourceFile || scenario.File != "tests/manual.feature" {
			t.Fatalf("unexpected scenario %+v", scenario)
		}
		counts[scenario.State]++
	}
	if counts[TestPassed] != 1 || counts[TestUnproven] != 2 || feature.Files["tests/manual.feature"] != TestPassed || feature.State != TestUnmeasured {
		t.Fatalf("one of three must give 1 passed and 2 unproven: %+v", feature)
	}
	// Without @case tags the file keeps its file-level evidence alone.
	os.WriteFile(filepath.Join(reg.Root, "tests/manual.feature"), []byte("Feature: manual\n\n  Scenario: First\n    Given a manual step\n"), 0o644)
	runner.Command = `printf '%s' '[{"uri":"tests/manual.feature","elements":[{"type":"scenario","line":3,"steps":[{"line":4,"result":{"status":"passed"}}]}]}]' > report.json`
	cfg.Runners["go"] = runner
	result, err = ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	if err != nil || len(result.Features[0].Scenarios) != 0 || result.Features[0].State != TestPassed {
		t.Fatalf("an untagged file must keep file evidence: %+v %v", result.Features[0], err)
	}
}

// Named mutation: let a hook in the step array count as a missing source step.
func TestCucumberHookStepsDoNotHideFileEvidence(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "sample.feature"), []byte("Feature: sample\n Scenario: measured\n  Given observed\n"), 0o600)
	report := `[{"uri":"sample.feature","elements":[{"type":"scenario","line":2,"steps":[{"keyword":"Before","hidden":true,"result":{"status":"passed"}},{"line":3,"result":{"status":"passed"}},{"keyword":"After","hidden":true,"result":{"status":"passed"}}]}]}]`
	got, err := parseCucumberResults(root, root, []byte(report), []string{"sample.feature"})
	if err != nil || got["sample.feature"] != TestPassed {
		t.Fatalf("hooks hid a complete pass: %v %v", got, err)
	}
	report = strings.Replace(report, `"keyword":"After","hidden":true,"result":{"status":"passed"}`, `"keyword":"After","hidden":true,"result":{"status":"failed"}`, 1)
	if got, _ = parseCucumberResults(root, root, []byte(report), []string{"sample.feature"}); got["sample.feature"] != TestFailed {
		t.Fatalf("a failed hook must still fail the file: %v", got)
	}
}

func TestRunnerScenarioFieldsAreValidated(t *testing.T) {
	ok := Runner{Command: "x", Report: "cucumber-json", ReportFile: "r.json", Scenarios: "record", FeaturesDir: "e2e/features", FailOn: []string{"failed", "unproven"}}
	if err := validateRunners(map[string]Runner{"a": ok}); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Runner){
		"unknown scenarios":        func(r *Runner) { r.Scenarios = "all" },
		"scenarios without report": func(r *Runner) { r.Report, r.ReportFile = "junit", "r.xml" },
		"features_dir alone":       func(r *Runner) { r.Scenarios = "" },
		"features_dir escapes":     func(r *Runner) { r.FeaturesDir = "../out" },
		"fail_on without failed":   func(r *Runner) { r.FailOn = []string{"unproven"} },
		"fail_on unknown state":    func(r *Runner) { r.FailOn = []string{"failed", "not-run"} },
		"fail_on repeated":         func(r *Runner) { r.FailOn = []string{"failed", "failed"} },
		"fail_on without cucumber": func(r *Runner) { r.Scenarios, r.FeaturesDir, r.Report, r.ReportFile = "", "", "junit", "r.xml" },
	} {
		r := ok
		mutate(&r)
		if err := validateRunners(map[string]Runner{"a": r}); err == nil {
			t.Errorf("%s: accepted %+v", name, r)
		}
	}
}

// Named mutation: let a local runner replace a shared one, read a tracked
// local file, or ignore the local file.
func TestLocalRunnersExtendTheConfiguration(t *testing.T) {
	write := func(t *testing.T, root, name, content string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755)
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	write(t, root, ConfigName, "runners:\n  shared:\n    command: go test ./...\n")
	write(t, root, LocalRunnersName, "runners:\n  local:\n    command: cucumber-js \"$@\"\n    report: cucumber-json\n    report_file: r.json\n    scenarios: record\n")
	cfg, err := LoadConfig(root)
	if err != nil || cfg.Runners["shared"].Command == "" || cfg.Runners["local"].Scenarios != "record" {
		t.Fatalf("local runner not added: %+v %v", cfg, err)
	}
	if unresolved, err := LoadConfigUnresolved(root); err != nil || len(unresolved.Runners) != 1 {
		t.Fatalf("the committed view must not read local runners: %+v %v", unresolved, err)
	}
	write(t, root, LocalRunnersName, "runners:\n  shared:\n    command: other\n")
	if _, err := LoadConfig(root); err == nil || !strings.Contains(err.Error(), "already declared") {
		t.Fatalf("a repeated name must be an error: %v", err)
	}
	write(t, root, LocalRunnersName, "runners:\n  local:\n    command: x\n    surprise: true\n")
	if _, err := LoadConfig(root); err == nil {
		t.Fatal("an unknown runner field must be an error")
	}
	write(t, root, LocalRunnersName, "registries:\n  web:\n    runners:\n      local:\n        command: x\n")
	if _, err := LoadConfig(root); err == nil {
		t.Fatal("registries in a single-registry project must be an error")
	}

	multi := t.TempDir()
	write(t, multi, ConfigName, "registries:\n  web:\n    records: web/docs/facets\n    runners:\n      shared:\n        command: x\n")
	write(t, multi, LocalRunnersName, "registries:\n  web:\n    runners:\n      local:\n        command: y\n")
	cfg, err = LoadConfig(multi)
	if err != nil || cfg.Registries["web"].Runners["local"].Command != "y" || cfg.Registries["web"].Runners["shared"].Command != "x" {
		t.Fatalf("multi-registry local runner not added: %+v %v", cfg, err)
	}
	write(t, multi, LocalRunnersName, "registries:\n  api:\n    runners:\n      local:\n        command: y\n")
	if _, err := LoadConfig(multi); err == nil {
		t.Fatal("an unknown registry must be an error")
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	write(t, root, LocalRunnersName, "runners:\n  local:\n    command: y\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "-f", LocalRunnersName}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if _, err := LoadConfig(root); err == nil || !strings.Contains(err.Error(), "must be ignored") {
		t.Fatalf("a tracked local file must be refused: %v", err)
	}
}

// Named mutation: drop the new runner fields from the shipped schema, or let
// it accept what validateRunners refuses.
func TestShippedSchemaAgreesOnScenarioRunnerFields(t *testing.T) {
	root := project(t, "")
	copySchemas(t, root)
	compiled, err := compileSchema(filepath.Join(root, "docs/facets/schema/facetrc.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	valid := map[string]any{"command": "x", "report": "cucumber-json", "report_file": "r.json", "scenarios": "record",
		"features_dir": "e2e/features", "fail_on": []any{"failed", "unproven"}}
	if err := compiled.Validate(map[string]any{"runners": map[string]any{"a": valid}}); err != nil {
		t.Fatalf("valid declaration rejected: %v", err)
	}
	for name, change := range map[string]map[string]any{
		"unknown scenarios":        {"scenarios": "all"},
		"scenarios with junit":     {"report": "junit"},
		"fail_on without failed":   {"fail_on": []any{"unproven"}},
		"fail_on unknown state":    {"fail_on": []any{"failed", "not-run"}},
		"fail_on repeated":         {"fail_on": []any{"failed", "failed"}},
		"features_dir without run": {"scenarios": nil},
	} {
		fields := map[string]any{}
		for key, value := range valid {
			fields[key] = value
		}
		for key, value := range change {
			if value == nil {
				delete(fields, key)
			} else {
				fields[key] = value
			}
		}
		if err := compiled.Validate(map[string]any{"runners": map[string]any{"a": fields}}); err == nil {
			t.Errorf("%s: schema accepted %+v", name, fields)
		}
	}
}

// Named mutation: count only unmeasured features as a measurement gap. A
// failed feature still hides a scenario the runner never ran.
func TestFailUnmeasuredCountsScenariosThatNeverRan(t *testing.T) {
	execution := func(source, state string) TestExecution {
		return TestExecution{Features: []FeatureTestResult{{ID: "a/b/c", State: TestFailed,
			Scenarios: []ScenarioTestResult{{ID: "x", State: TestFailed, Source: source}, {ID: "y", State: state, Source: source}}}}}
	}
	for _, state := range []string{TestNotRun, TestUnmeasured} {
		if !execution(ScenarioSourceRecord, state).HasUnmeasured() || !execution(ScenarioSourceFile, state).HasUnmeasured() {
			t.Fatalf("a %s scenario in a failed feature must count as a measurement gap", state)
		}
	}
	if execution(ScenarioSourceRecord, TestPassed).HasUnmeasured() {
		t.Fatal("a measured failure is no gap")
	}
	cfg, reg, _ := recordScenarioProject(t, "failure", "missing")
	result, err := ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	if err != nil || result.Features[0].State != TestFailed || !result.HasUnmeasured() {
		t.Fatalf("a not-run record scenario must count as unmeasured evidence: %+v %v", result, err)
	}
}

// Named mutation: let a later passing attempt replace an earlier failure in a
// report that does not mark retries. cucumber-js and the Cypress preprocessor
// write only the last attempt (the fixture is a real cucumber-js --retry 1
// run whose first attempt failed), so their last attempt decides.
func TestRetriedScenarios(t *testing.T) {
	feature, err := os.ReadFile(filepath.Join("testdata", "record-scenarios", "retry.feature"))
	if err != nil {
		t.Fatal(err)
	}
	measure := func(t *testing.T, report []byte) string {
		cwd := t.TempDir()
		path := filepath.Join(cwd, "retry.feature")
		os.WriteFile(path, feature, 0o644)
		expected, err := compileCucumberCases(strings.NewReader(string(feature)), path)
		if err != nil {
			t.Fatal(err)
		}
		claim := &ScenarioTestResult{ID: "flaky", State: TestUnmeasured}
		var features []cucumberFeature
		if err := json.Unmarshal(report, &features); err != nil {
			t.Fatal(err)
		}
		measureSpecCases(cwd, features, []*specTestFile{{path: path, expected: expected, cases: map[string][]*ScenarioTestResult{"@case:flaky": {claim}}}})
		return claim.State
	}
	real, err := os.ReadFile(filepath.Join("testdata", "record-scenarios", "cucumber-js-retry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := measure(t, real); got != TestPassed {
		t.Fatalf("the last attempt of a retried scenario decides: %s", got)
	}
	element := `{"type":"scenario","line":5,"tags":[{"name":"@case:flaky"}],"steps":[{"line":6,"result":{"status":"%s"}}]}`
	twice := `[{"uri":"retry.feature","elements":[` + strings.Replace(element, "%s", "failed", 1) + "," + strings.Replace(element, "%s", "passed", 1) + `]}]`
	if got := measure(t, []byte(twice)); got != TestFailed {
		t.Fatalf("an unmarked repeat must not hide the failure: %s", got)
	}
}

// Named mutation: create features_dir before checking where it resolves, or
// leave directories behind when preparation panics.
func TestFeaturesDirSafety(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if _, _, err := featuresDirectory(root, root, Runner{FeaturesDir: "link/new/features"}); err == nil {
		t.Fatal("a features_dir behind a symlink out of the repository was accepted")
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Fatalf("directories were created outside the repository: %v", err)
	}

	cfg, reg, _ := recordScenarioProject(t, "passing")
	runner := cfg.Runners["cucumber"]
	runner.FeaturesDir = "gen/features"
	cfg.Runners["cucumber"] = runner
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	afterFeaturesDirectory = func(string) { panic("injected") }
	defer func() { afterFeaturesDirectory = func(string) {} }()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the injected panic was swallowed")
			}
		}()
		ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	}()
	if _, err := os.Stat(filepath.Join(reg.Root, "gen")); !os.IsNotExist(err) {
		t.Fatalf("a panic left features_dir behind: %v", err)
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Fatalf("a panic left temporary directories behind: %v", entries)
	}
}

// Named mutation: write generated features into a watched product checkout
// without ignoring them; the source view then reports its inputs changed.
func TestFeaturesDirInsideASourceView(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	repo, _ := gitProject(t, map[string]string{"run.sh": recordScenarioRunner, ".gitignore": "report.json\n"}, nil)
	record := "id: tasks/create/quick-add\nlifecycle: active\ncontract:\n  scenarios:\n    - id: passing\n      statement: |\n        Given a cart\n        Then passing happens\n"
	root, reg := gitProject(t, map[string]string{quickAddRecord: record}, nil)
	reg.SourceView = consumerView(t, root, repo)
	out := t.TempDir()
	cfg := &Config{Runners: map[string]Runner{"cucumber": {Repository: "product", Command: "OUT=" + out + ` sh run.sh "$@"`,
		Report: "cucumber-json", ReportFile: "report.json", Scenarios: "record", FeaturesDir: "e2e/features"}}}
	result, err := ExecuteTests(context.Background(), cfg, reg, "", false, nil, nil)
	if err != nil || result.InputProblem != "" || recordScenarioStates(t, result)["passing"] != TestPassed {
		t.Fatalf("generated features tripped the source view: %+v %v", result, err)
	}
	args, _ := os.ReadFile(filepath.Join(out, "args"))
	if !strings.HasPrefix(strings.TrimSpace(string(args)), filepath.Join(repo, "e2e/features/facet-scenarios-")) {
		t.Fatalf("features not written below the product's features_dir: %s", args)
	}
	if _, err := os.Stat(filepath.Join(repo, "e2e")); !os.IsNotExist(err) {
		t.Fatalf("features_dir survives in the product checkout: %v", err)
	}
}
