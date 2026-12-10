// @facet: registry/integrity/record-scenario-execution
// @facet-role: primary

package facet

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	gherkin "github.com/cucumber/gherkin/go/v41"
)

// ScenariosEnv names the environment variable that carries the path of the
// temporary scenarios.json to a runner that executes record scenarios.
const ScenariosEnv = "FACET_SCENARIOS"

// ScenarioNamesCache maps a digest of a scenario's materialised steps to the
// Gherkin scenario name. Project tooling may fill it; Core only reads it.
const ScenarioNamesCache = ".facet/cache/scenario-names.json"

// Scenario result sources besides a specification reference: a record
// scenario materialised as a temporary feature, and a scenario bound through
// its @case tag in a hand-written feature file named in verification.
const (
	ScenarioSourceRecord = "record"
	ScenarioSourceFile   = "file"
)

// A statement line that starts a step. Anything else that is neither a table
// row nor a doc string is a hard wrap of the step above it.
var gherkinStepLine = regexp.MustCompile(`^(Given|When|Then|And|But|\*)(\s|$)`)

// joinStatementLines turns a record statement into the step lines of one
// Gherkin scenario: blank lines are dropped, a line without a step keyword is
// appended to the line above, and table rows and doc strings keep their own
// lines. Doc string content keeps its indentation relative to the delimiter.
func joinStatementLines(statement string) []string {
	var out []string
	fence, fenceIndent := "", 0
	for _, raw := range strings.Split(strings.ReplaceAll(statement, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				out = append(out, line)
				fence = ""
				continue
			}
			indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
			out = append(out, strings.TrimRight(raw[min(indent, fenceIndent):], " \t"))
			continue
		}
		switch {
		case line == "":
		case strings.HasPrefix(line, `"""`) || strings.HasPrefix(line, "```"):
			fence, fenceIndent = line[:3], len(raw)-len(strings.TrimLeft(raw, " \t"))
			out = append(out, line)
		case len(out) == 0 || strings.HasPrefix(line, "|") || gherkinStepLine.MatchString(line):
			out = append(out, line)
		default:
			out[len(out)-1] += " " + line
		}
	}
	return out
}

// scenarioDigest keys ScenarioNamesCache: the first 16 hexadecimal digits of
// the SHA-256 of the materialised step lines, trimmed and joined by line feeds.
func scenarioDigest(steps []string) string {
	trimmed := make([]string, len(steps))
	for i, step := range steps {
		trimmed[i] = strings.TrimSpace(step)
	}
	sum := sha256.Sum256([]byte(strings.Join(trimmed, "\n")))
	return hex.EncodeToString(sum[:])[:16]
}

// readableScenarioID is the fallback scenario name: the id with hyphens as
// spaces and its first letter capitalised.
func readableScenarioID(id string) string {
	name := strings.ReplaceAll(id, "-", " ")
	if name == "" {
		return id
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// readScenarioNames reads the optional names cache. A missing file is no
// names; an unreadable one is reported and ignored, because a name only labels
// a scenario and never decides its result.
func readScenarioNames(root string) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ScenarioNamesCache)))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names map[string]string
	if err := json.Unmarshal(data, &names); err != nil {
		return nil, fmt.Errorf("%s: expected an object of digest to name: %w", ScenarioNamesCache, err)
	}
	return names, nil
}

func scenarioName(names map[string]string, id string, steps []string) string {
	name := strings.Join(strings.Fields(names[scenarioDigest(steps)]), " ")
	if name == "" {
		return readableScenarioID(id)
	}
	return name
}

// recordScenario is one record scenario ready to materialise.
type recordScenario struct {
	record, id, name string
	steps            []string
	blocks           []ExamplesBlock
	variants         []string
	pre, post        any
	result           *ScenarioTestResult
}

func gherkinCell(value any) string {
	text := ""
	if value != nil {
		text = fmt.Sprint(value)
	}
	return strings.NewReplacer(`\`, `\\`, "|", `\|`, "\n", `\n`).Replace(text)
}

func (s recordScenario) render(b *strings.Builder) {
	b.WriteString("  @case:" + s.id)
	for _, variant := range s.variants {
		b.WriteString(" @variant:" + variant)
	}
	keyword := "Scenario"
	if len(s.blocks) > 0 {
		keyword = "Scenario Outline"
	}
	fmt.Fprintf(b, "\n  %s: %s\n", keyword, s.name)
	for _, step := range s.steps {
		b.WriteString("    " + step + "\n")
	}
	for _, block := range s.blocks {
		b.WriteString("\n    Examples:")
		if block.Name != "" {
			b.WriteString(" " + strings.Join(strings.Fields(block.Name), " "))
		}
		b.WriteString("\n")
		row := func(cells []string) {
			b.WriteString("      |")
			for _, cell := range cells {
				b.WriteString(" " + cell + " |")
			}
			b.WriteString("\n")
		}
		header := make([]string, len(block.Columns))
		for i, column := range block.Columns {
			header[i] = gherkinCell(column)
		}
		row(header)
		for _, values := range block.Rows {
			cells := make([]string, len(values))
			for i, value := range values {
				cells[i] = gherkinCell(value)
			}
			row(cells)
		}
	}
}

// validate parses the rendered scenario on its own: it must be exactly one
// scenario with steps that yields at least one test case.
func (s recordScenario) validate() error {
	var b strings.Builder
	b.WriteString("Feature: check\n\n")
	s.render(&b)
	next := 0
	newID := func() string { next++; return fmt.Sprint(next) }
	document, err := gherkin.ParseGherkinDocument(strings.NewReader(b.String()), newID)
	if err != nil {
		return fmt.Errorf("statement is not valid Gherkin after joining wrapped lines: %w", err)
	}
	children := document.Feature.Children
	if len(children) != 1 || children[0].Scenario == nil || len(children[0].Scenario.Steps) == 0 {
		return fmt.Errorf("statement is not one Gherkin scenario of steps after joining wrapped lines")
	}
	if len(gherkin.Pickles(*document, "check.feature", newID)) == 0 {
		return fmt.Errorf("scenario outline has no example rows")
	}
	return nil
}

func recordActive(rec Record) bool {
	if rec.Lifecycle == "active" {
		return true
	}
	for _, variant := range rec.Variants() {
		if variant.Lifecycle == "active" {
			return true
		}
	}
	return false
}

// collectRecordScenarios returns the active records' scenarios that are not
// bound to a specification source, in record order. A scenario whose
// statement is not a valid Gherkin scenario is returned with an unmeasured
// result and no steps, so it is reported but never materialised.
func collectRecordScenarios(records []Record, names map[string]string) []recordScenario {
	var out []recordScenario
	for _, rec := range records {
		if !recordActive(rec) {
			continue
		}
		outlines := map[string][]ExamplesBlock{}
		for _, outline := range rec.Outlines() {
			outlines[outline.Scenario] = outline.Blocks
		}
		contract, _ := rec.Fields["contract"].(map[string]any)
		raw, _ := contract["scenarios"].([]any)
		for _, item := range raw {
			fields, _ := item.(map[string]any)
			id, _ := fields["id"].(string)
			if id == "" {
				continue
			}
			if ref, _ := fields["specified_by"].(string); ref != "" {
				continue
			}
			statement, _ := fields["statement"].(string)
			s := recordScenario{record: rec.ID, id: id, steps: joinStatementLines(statement), blocks: outlines[id],
				pre: fields["pre_state"], post: fields["post_state"],
				result: &ScenarioTestResult{ID: id, Source: ScenarioSourceRecord, State: TestUnmeasured}}
			s.variants = stringList(fields["variants"])
			s.name = scenarioName(names, id, s.steps)
			if err := s.validate(); err != nil {
				s.steps, s.result.Message = nil, err.Error()
			}
			out = append(out, s)
		}
	}
	return out
}

// afterFeaturesDirectory lets tests interrupt preparation once a runner's
// features directory exists.
var afterFeaturesDirectory = func(string) {}

// scenarioRun is what one runner receives and measures beyond its discovered
// files: feature paths passed as positional arguments, the files whose
// tagged scenarios its report binds, and extra environment.
type scenarioRun struct {
	args    []string
	files   []*specTestFile
	env     []string
	records []*specTestFile
}

type scenarioPart struct {
	runner Runner
	result *ScenarioTestResult
	name   string
}

// scenarioMerge combines one reported scenario result from the results each
// runner measured for it.
type scenarioMerge struct {
	result *ScenarioTestResult
	parts  []scenarioPart
}

type scenarioPlan struct {
	runs     map[string]*scenarioRun
	results  map[string][]*ScenarioTestResult
	merges   []*scenarioMerge
	cleanups []func()
	findings []TestFinding
}

func (p *scenarioPlan) run(name string) *scenarioRun {
	if p.runs[name] == nil {
		p.runs[name] = &scenarioRun{}
	}
	return p.runs[name]
}

func (p *scenarioPlan) cleanup() {
	for i := len(p.cleanups) - 1; i >= 0; i-- {
		p.cleanups[i]()
	}
}

// featuresDirectory creates the directory a runner's generated features go
// to: a fresh system temporary directory, or a fresh directory below the
// runner's features_dir. The nearest existing ancestor of features_dir must
// resolve inside the repository before anything is created, and the result is
// checked again afterwards. The fresh directory holds a .gitignore that
// ignores everything in it, so the generated files never count as changes to
// a repository whose content a source view watches. The cleanup removes it,
// and features_dir and its parents too where this run created them.
func featuresDirectory(root, cwd string, r Runner) (string, func(), error) {
	if r.FeaturesDir == "" {
		dir, err := os.MkdirTemp("", "facet-scenarios-")
		return dir, func() { os.RemoveAll(dir) }, err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", func() {}, err
	}
	inside := func(path string) error {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(realRoot, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("features_dir %q resolves outside the repository", r.FeaturesDir)
		}
		return nil
	}
	base := filepath.Join(cwd, r.FeaturesDir)
	var created []string
	existing := base
	for {
		if _, err := os.Lstat(existing); err == nil || existing == filepath.Dir(existing) {
			break
		}
		created = append(created, existing)
		existing = filepath.Dir(existing)
	}
	if err := inside(existing); err != nil {
		return "", func() {}, err
	}
	removeCreated := func() {
		for _, dir := range created {
			os.Remove(dir)
		}
	}
	fail := func(err error) (string, func(), error) {
		removeCreated()
		return "", func() {}, err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return fail(err)
	}
	if err := inside(base); err != nil {
		return fail(err)
	}
	dir, err := os.MkdirTemp(base, "facet-scenarios-")
	if err != nil {
		return fail(err)
	}
	cleanup := func() { os.RemoveAll(dir); removeCreated() }
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return dir, cleanup, nil
}

type scenarioData struct {
	Record    string `json:"record"`
	Scenario  string `json:"scenario"`
	PreState  any    `json:"pre_state,omitempty"`
	PostState any    `json:"post_state,omitempty"`
}

// writeScenarioData writes scenarios.json to its own system temporary
// directory, never into the project: record id, then the @case tag, then the
// scenario's structured states.
func writeScenarioData(scenarios []recordScenario) (string, func(), error) {
	data := map[string]map[string]scenarioData{}
	for _, s := range scenarios {
		if s.steps == nil {
			continue
		}
		if data[s.record] == nil {
			data[s.record] = map[string]scenarioData{}
		}
		data[s.record]["@case:"+s.id] = scenarioData{s.record, s.id, s.pre, s.post}
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return "", func() {}, err
	}
	dir, err := os.MkdirTemp("", "facet-scenario-data-")
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	path := filepath.Join(dir, "scenarios.json")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return path, cleanup, nil
}

// materialiseRecordScenarios writes one temporary <record-id>.feature per
// record into dir and returns the files with one claim per scenario.
func materialiseRecordScenarios(dir string, scenarios []recordScenario, claim func(recordScenario) *ScenarioTestResult) ([]*specTestFile, error) {
	var files []*specTestFile
	byRecord := map[string][]recordScenario{}
	var order []string
	for _, s := range scenarios {
		if s.steps == nil {
			continue
		}
		if byRecord[s.record] == nil {
			order = append(order, s.record)
		}
		byRecord[s.record] = append(byRecord[s.record], s)
	}
	for _, id := range order {
		var b strings.Builder
		fmt.Fprintf(&b, "@record:%s\nFeature: %s\n", id, id)
		for _, s := range byRecord[id] {
			b.WriteString("\n")
			s.render(&b)
		}
		path := filepath.Join(dir, filepath.FromSlash(id)+".feature")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
			return nil, err
		}
		expected, err := compileCucumberCases(strings.NewReader(b.String()), path)
		if err != nil {
			return nil, fmt.Errorf("generated feature for %s does not compile: %w", id, err)
		}
		file := &specTestFile{path: path, expected: expected, cases: map[string][]*ScenarioTestResult{}}
		for _, s := range byRecord[id] {
			file.cases["@case:"+s.id] = append(file.cases["@case:"+s.id], claim(s))
		}
		files = append(files, file)
	}
	return files, nil
}

// prepareScenarioPlan prepares the per-scenario evidence of one execution:
// record scenarios for every discovered runner that declares scenarios:
// record, and @case-tagged hand-written feature files named in verification
// for every cucumber-json runner that discovered them.
func prepareScenarioPlan(root string, reg Registry, records []Record, runners map[string]Runner, discovery TestDiscovery) *scenarioPlan {
	plan := &scenarioPlan{runs: map[string]*scenarioRun{}, results: map[string][]*ScenarioTestResult{}}
	// The caller defers the cleanup only once this returns; a panic while
	// preparing must not leave the directories written so far behind.
	defer func() {
		if recovered := recover(); recovered != nil {
			plan.cleanup()
			panic(recovered)
		}
	}()
	var recordRunners []string
	for _, d := range discovery.Runners {
		if runners[d.Name].Scenarios == "record" {
			recordRunners = append(recordRunners, d.Name)
		}
	}
	if len(recordRunners) > 0 {
		names, err := readScenarioNames(root)
		if err != nil {
			plan.findings = append(plan.findings, TestFinding{Severity: "warning", Code: "scenario-names-unreadable", Path: ScenarioNamesCache,
				Message: err.Error() + "; scenario ids name the scenarios"})
		}
		scenarios := collectRecordScenarios(records, names)
		merges := map[*ScenarioTestResult]*scenarioMerge{}
		for _, s := range scenarios {
			plan.results[s.record] = append(plan.results[s.record], s.result)
			if s.steps != nil {
				merges[s.result] = &scenarioMerge{result: s.result}
				plan.merges = append(plan.merges, merges[s.result])
			}
		}
		for _, name := range recordRunners {
			r := runners[name]
			var parts []*ScenarioTestResult
			claim := func(s recordScenario) *ScenarioTestResult {
				part := &ScenarioTestResult{ID: s.id, Source: ScenarioSourceRecord, State: TestUnmeasured}
				merges[s.result].parts = append(merges[s.result].parts, scenarioPart{r, part, name})
				parts = append(parts, part)
				return part
			}
			fail := func(err error) {
				for _, s := range scenarios {
					if s.steps != nil {
						claim(s).Message = err.Error()
					}
				}
			}
			runnerRoot, _, err := selectedRunnerRoot(reg, r)
			if err != nil {
				fail(err)
				continue
			}
			dir, cleanup, err := featuresDirectory(runnerRoot, filepath.Join(runnerRoot, r.Cwd), r)
			plan.cleanups = append(plan.cleanups, cleanup)
			if err != nil {
				fail(err)
				continue
			}
			afterFeaturesDirectory(dir)
			files, err := materialiseRecordScenarios(dir, scenarios, claim)
			if err != nil {
				for _, part := range parts {
					part.Message = err.Error()
				}
				continue
			}
			data, cleanup, err := writeScenarioData(scenarios)
			plan.cleanups = append(plan.cleanups, cleanup)
			if err != nil {
				for _, part := range parts {
					part.Message = err.Error()
				}
				continue
			}
			run := plan.run(name)
			run.env = append(run.env, ScenariosEnv+"="+data)
			run.records = files
			for _, file := range files {
				run.args = append(run.args, file.path)
				run.files = append(run.files, file)
			}
		}
	}
	plan.bindTaggedFiles(reg, records, runners, discovery)
	return plan
}

// bindTaggedFiles binds each proves entry of a hand-written feature file to
// the scenario carrying its @case tag. Only a file with @case tags is bound
// this way; a proves id without its tag in such a file is unproven, never
// carried by the file's other scenarios.
func (p *scenarioPlan) bindTaggedFiles(reg Registry, records []Record, runners map[string]Runner, discovery TestDiscovery) {
	for _, rec := range records {
		proves := map[string][]string{}
		var files []string
		for _, provenance := range rec.Provenances() {
			path, ok := verificationPath(provenance.TestID)
			if !ok || filepath.Ext(path) != ".feature" {
				continue
			}
			rel, err := selectedTestReference(reg, path)
			if err != nil {
				continue
			}
			if proves[rel] == nil {
				files = append(files, rel)
			}
			if !containsString(proves[rel], provenance.Scenario) {
				proves[rel] = append(proves[rel], provenance.Scenario)
			}
		}
		for _, rel := range files {
			data, err := readSelectedTest(reg, rel)
			if err != nil {
				continue
			}
			expected, err := compileCucumberCases(strings.NewReader(string(data)), rel)
			if err != nil {
				continue
			}
			tagged := map[string]bool{}
			for _, c := range expected {
				for _, tag := range c.tags {
					if strings.HasPrefix(tag, "@case:") {
						tagged[tag] = true
					}
				}
			}
			if len(tagged) == 0 {
				continue
			}
			for _, id := range proves[rel] {
				result := &ScenarioTestResult{ID: id, Source: ScenarioSourceFile, File: rel, State: TestUnmeasured}
				p.results[rec.ID] = append(p.results[rec.ID], result)
				if !tagged["@case:"+id] {
					result.State, result.Message = TestUnproven, fmt.Sprintf("%s has no @case:%s scenario", rel, id)
					continue
				}
				merge := &scenarioMerge{result: result}
				p.merges = append(p.merges, merge)
				for _, d := range discovery.Runners {
					r := runners[d.Name]
					if r.Report != "cucumber-json" || !containsString(d.Files, rel) {
						continue
					}
					path, err := runnerFilePath(reg, r, rel)
					if err != nil {
						continue
					}
					part := &ScenarioTestResult{ID: id, Source: ScenarioSourceFile, File: rel, State: TestUnmeasured}
					merge.parts = append(merge.parts, scenarioPart{r, part, d.Name})
					run := p.run(d.Name)
					var file *specTestFile
					for _, existing := range run.files {
						if existing.path == path {
							file = existing
						}
					}
					if file == nil {
						file = &specTestFile{path: path, expected: expected, cases: map[string][]*ScenarioTestResult{}}
						run.files = append(run.files, file)
					}
					file.cases["@case:"+id] = append(file.cases["@case:"+id], part)
				}
				if len(merge.parts) == 0 {
					result.Message = fmt.Sprintf("no cucumber-json runner discovered %s", rel)
				}
			}
		}
	}
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// runnerFilePath is the absolute path of a selected test reference in the
// checkout its runner works in.
func runnerFilePath(reg Registry, r Runner, rel string) (string, error) {
	if reg.SourceView == nil {
		root, err := filepath.Abs(reg.Root)
		return filepath.Join(root, filepath.FromSlash(rel)), err
	}
	src, path, err := reg.SourceView.ResolveReference(rel)
	if err != nil {
		return "", err
	}
	if src.Repository != r.Repository {
		return "", fmt.Errorf("%s belongs to another repository", rel)
	}
	return filepath.Join(src.Root, filepath.FromSlash(path)), nil
}

// scenarioRank orders combined states: a failure in any runner wins, then a
// pass in any runner, because a runner without the step definitions for a
// scenario reports it undefined while another runner proves it.
var scenarioRank = map[string]int{TestNotRun: 1, TestUnproven: 2, TestUnmeasured: 3, TestPassed: 4, TestFailed: 5}

// finalize combines every runner's measurement into the reported results and
// decides which of them fail the run under each runner's fail_on.
func (p *scenarioPlan) finalize() {
	for _, merge := range p.merges {
		if len(merge.parts) == 0 {
			continue
		}
		state, runners, messages := "", []string{}, []string{}
		for _, part := range merge.parts {
			if scenarioRank[part.result.State] > scenarioRank[state] {
				state = part.result.State
			}
			runners = append(runners, part.name)
			if part.result.Message != "" {
				messages = append(messages, "runner "+part.name+": "+part.result.Message)
			}
		}
		if state == "" {
			state = TestUnmeasured
		}
		sort.Strings(runners)
		merge.result.State, merge.result.Runners = state, runners
		if state != TestPassed {
			merge.result.Message = strings.Join(messages, "; ")
		}
		for _, part := range merge.parts {
			if part.runner.failsOn(state) {
				merge.result.fails = true
			}
		}
	}
}

// explainsExit reports whether a runner's fresh report accounts for a nonzero
// exit: a file it reports failed, or a generated scenario whose reported steps
// failed or are undefined or pending. Scenarios absent from the report,
// skipped ones and unmeasured files explain nothing, so a runner that crashed
// before running anything keeps its exit code.
func (run *scenarioRun) explainsExit(results map[string]string) bool {
	for _, state := range results {
		if state == TestFailed {
			return true
		}
	}
	for _, file := range run.records {
		for _, claims := range file.cases {
			for _, claim := range claims {
				if claim.explainsExit {
					return true
				}
			}
		}
	}
	return false
}
