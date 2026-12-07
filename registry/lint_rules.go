// Per-check severity and options from .facetrc.yaml's lint.rules, applied
// where findings are collected so every check honours them the same way.
//
// @facet: registry/integrity/lint-rule-severity
// @facet-role: primary
package facet

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// SeverityOff, as a rule value, switches a check off. It is never the severity
// of a finding.
const SeverityOff Severity = "off"

// LintCheckNames lists every check name a finding can carry and that
// lint.rules may therefore address.
func LintCheckNames() []string {
	names := []string{
		"schema", "orphan-ids", "orphan-records", "variants", "taxonomy", "glossary",
		"duplicate-glossary-term", "glossary-near-miss", "duplicate-glossary-category",
		"undeclared-glossary-category", "empty-glossary-category", "sizing",
		"registry-refs", "flags", "id-path", "knowledge", "backing", "deviation",
		"examples", "spec-conformance", "broken-links", "dependencies",
		"superseded-by", "proves", "verification-targets", "unclaimed-tests",
		"sibling-suffix", "created-at-history", "no-scenarios", CheckOwnerUnknown, "anchor-proves",
		"shared-claims", "surface-refs", CheckSurfaceRefsTested, CheckSurfaceRefsMapping, "proves-anchored", "anchor-roles",
		"test-only-anchors", "enum-divergence", "unanchored-hotspots",
		"undocumented-directories", "error-codes", "lost-anchors", "plugin-lint",
		"config", "conventions", CheckSchemaCopies, CheckRecordExtensions,
		CheckSharedSpecCase, CheckSharedSymbol, CheckRepeatedPrimary,
		CheckIdenticalScenarios, CheckSharedClaimsIncomplete, CheckMissingAnchors,
	}
	sort.Strings(names)
	return names
}

// lintEntry is the 'lint:' section of .facetrc.yaml.
type lintEntry struct {
	Rules map[string]lintRule `yaml:"rules"`
}

// lintRule is one entry of lint.rules, in the two shapes ESLint uses: a
// severity alone ("sizing: off"), or a list of the severity and the check's
// options ("sizing: [warning, {max_scenarios: 30}]"). Switching a check on or
// off and moving its defaults therefore sit in one place.
type lintRule struct {
	Severity string
	Options  map[string]any
	// hasOptions is true when a second list item was written, even an empty
	// map, so a check that takes no options can refuse it.
	hasOptions bool
	// shape names what was written instead of either form; empty when the
	// entry has one of them.
	shape string
}

// UnmarshalYAML reads either form. It never fails: an entry of the wrong shape
// is kept with shape set, so LintRuleProblems can report it and every command
// that has nothing to do with lint still reads the configuration.
func (r *lintRule) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		r.shape = "an unreadable value"
		return nil
	}
	switch v := raw.(type) {
	case string:
		r.Severity = v
	case []any:
		if len(v) == 0 || len(v) > 2 {
			r.shape = fmt.Sprintf("a list of %d items", len(v))
			return nil
		}
		severity, ok := v[0].(string)
		if !ok {
			r.shape = "a list that does not start with the severity"
			return nil
		}
		r.Severity = severity
		if len(v) == 2 {
			options, ok := v[1].(map[string]any)
			if !ok {
				r.shape = "a list whose second item is not a map of options"
				return nil
			}
			r.Options = options
			r.hasOptions = true
		}
	default:
		r.shape = fmt.Sprintf("%v", raw)
	}
	return nil
}

// ruleOption checks one option value and returns the problem with it, or "".
type ruleOption func(value any) string

// lintRuleOptions lists, per check, the options its lint.rules entry accepts.
// A check not listed takes none.
var lintRuleOptions = map[string]map[string]ruleOption{
	"sizing": {
		"max_scenarios": func(value any) string {
			n, ok := wholeNumber(value)
			if !ok || n < sizingFloor {
				return fmt.Sprintf("must be a whole number of at least %d; the built-in ceiling of %d applies", sizingFloor, sizingCeiling)
			}
			return ""
		},
	},
}

func init() {
	lintRuleOptions["glossary-near-miss"] = map[string]ruleOption{
		"builtin_inflections": func(value any) string {
			if _, ok := value.(bool); !ok {
				return "must be true or false; the built-in heuristic stays on"
			}
			return ""
		},
		"inflections": func(value any) string {
			if _, problem := readInflectionRules(value); problem != "" {
				return problem
			}
			return ""
		},
	}
}

// readInflectionRules turns the inflections option into rules, or says what is
// wrong with it.
func readInflectionRules(value any) ([]inflectionRule, string) {
	list, ok := value.([]any)
	if !ok {
		return nil, "must be a list of {term, word} maps"
	}
	var out []inflectionRule
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok || len(m) != 2 {
			return nil, fmt.Sprintf("item %d must be a map with exactly the keys term and word", i+1)
		}
		term, okT := m["term"].(string)
		word, okW := m["word"].(string)
		if !okT || !okW {
			return nil, fmt.Sprintf("item %d must be a map with exactly the string keys term and word", i+1)
		}
		if word == "" || term == word || !onlyLetters(term) || !onlyLetters(word) {
			return nil, fmt.Sprintf("item %d: word must be non-empty, differ from term, and both must be letters only", i+1)
		}
		out = append(out, inflectionRule{Term: term, Word: word})
	}
	return out, ""
}

func onlyLetters(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// wholeNumber reads an integer the YAML decoder may have produced as any
// numeric type.
func wholeNumber(value any) (int, bool) {
	switch n := value.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case uint64:
		return int(n), true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	}
	return 0, false
}

// problems lists what is wrong with one lint.rules entry, in the order a reader
// would fix it. An entry with any problem is ignored as a whole.
func (r lintRule) problems(name string, known map[string]bool) []string {
	if !known[name] {
		return []string{fmt.Sprintf("lint.rules: unknown check %q (known: %s)", name, strings.Join(LintCheckNames(), ", "))}
	}
	if r.shape != "" {
		return []string{fmt.Sprintf("lint.rules.%s: %s is neither a severity nor [severity, {options}]", name, r.shape)}
	}
	if !validRuleSeverity(Severity(r.Severity)) {
		return []string{fmt.Sprintf("lint.rules.%s: %q must be off, warning or error", name, r.Severity)}
	}
	accepted := lintRuleOptions[name]
	if r.hasOptions && len(r.Options) == 0 && len(accepted) == 0 {
		return []string{fmt.Sprintf("lint.rules.%s: the check takes no options, but a second list item is set", name)}
	}
	keys := make([]string, 0, len(r.Options))
	for key := range r.Options {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out []string
	for _, key := range keys {
		check, ok := accepted[key]
		switch {
		case len(accepted) == 0:
			out = append(out, fmt.Sprintf("lint.rules.%s: the check takes no options, but %q is set", name, key))
		case !ok:
			out = append(out, fmt.Sprintf("lint.rules.%s: unknown option %q (known: %s)", name, key, strings.Join(optionNames(accepted), ", ")))
		default:
			if problem := check(r.Options[key]); problem != "" {
				out = append(out, fmt.Sprintf("lint.rules.%s: %s %s", name, key, problem))
			}
		}
	}
	return out
}

func optionNames(m map[string]ruleOption) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// validRules returns the lint.rules entries without a problem: an entry naming
// no check, of the wrong shape, holding no severity or an option it does not
// accept is left out as a whole (LintRuleProblems reports it), so a typo never
// breaks a command that has nothing to do with lint.
func (c *Config) validRules() map[string]lintRule {
	if c == nil || len(c.Lint.Rules) == 0 {
		return nil
	}
	known := knownCheckNames()
	out := make(map[string]lintRule, len(c.Lint.Rules))
	for name, rule := range c.Lint.Rules {
		if len(rule.problems(name, known)) == 0 {
			out[name] = rule
		}
	}
	return out
}

// LintRules returns the project's severity per check name: Severity or
// SeverityOff. The map is project-wide — like error_codes and hooks it is not
// repeated per registry. Only entries without a problem count. Nil for a nil
// Config or when none is declared.
func (c *Config) LintRules() map[string]Severity {
	rules := c.validRules()
	if len(rules) == 0 {
		return nil
	}
	out := make(map[string]Severity, len(rules))
	for name, rule := range rules {
		out[name] = Severity(rule.Severity)
	}
	return out
}

// SizingCeiling is the most contract scenarios an active record may declare
// before the sizing check reports it: the max_scenarios option of
// lint.rules.sizing, or the built-in ceiling when the entry sets none or has a
// problem.
func (c *Config) SizingCeiling() int {
	rule, ok := c.validRules()["sizing"]
	if !ok {
		return sizingCeiling
	}
	if n, ok := wholeNumber(rule.Options["max_scenarios"]); ok {
		return n
	}
	return sizingCeiling
}

// NearMissInflections is how the glossary-near-miss check recognises an
// inflected form of a term: the built-in heuristic, unless builtin_inflections
// is false, plus the project's inflections. A nil Config, an entry with a
// problem or a missing option gives the defaults.
func (c *Config) NearMissInflections() nearMissInflections {
	out := defaultNearMissInflections()
	rule, ok := c.validRules()["glossary-near-miss"]
	if !ok {
		return out
	}
	if b, ok := rule.Options["builtin_inflections"].(bool); ok {
		out.Builtin = b
	}
	if v, ok := rule.Options["inflections"]; ok {
		out.Rules, _ = readInflectionRules(v)
	}
	return out
}

func knownCheckNames() map[string]bool {
	known := map[string]bool{}
	for _, name := range LintCheckNames() {
		known[name] = true
	}
	return known
}

func validRuleSeverity(s Severity) bool {
	return s == SeverityOff || s == SeverityWarning || s == SeverityError
}

// LintRuleProblems lists, sorted by rule name, what is wrong with each
// lint.rules entry: no such check, neither form, no severity, or an option the
// check does not accept or a value it cannot take. 'facet lint' reports each
// as a config error; every other command ignores the entry, because a misspelt
// rule would otherwise change nothing and still look like one that holds.
func (c *Config) LintRuleProblems() []string {
	if c == nil {
		return nil
	}
	known := knownCheckNames()
	names := make([]string, 0, len(c.Lint.Rules))
	for name := range c.Lint.Rules {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []string
	for _, name := range names {
		out = append(out, c.Lint.Rules[name].problems(name, known)...)
	}
	return out
}

// withRules folds the configured rules into the options: a check set to off is
// added to Skip, so it does not run at all, on a copy that leaves the caller's
// map alone. --skip entries stay and apply.
func (o LintOptions) withRules(rules map[string]Severity) LintOptions {
	if len(rules) == 0 {
		return o
	}
	if o.Rules == nil {
		o.Rules = rules
	}
	skip := make(map[string]bool, len(o.Skip)+len(o.Rules))
	for name, on := range o.Skip {
		skip[name] = on
	}
	for name, severity := range o.Rules {
		// proves-anchored is off by default and handled by its own gate.
		if severity == SeverityOff {
			skip[name] = true
		}
	}
	o.Skip = skip
	return o
}

// applyRules restates the severity of each finding by its check and drops the
// findings of a check that is off or skipped. Checks the rules do not name keep
// the severity they were reported with.
func (o LintOptions) applyRules(findings []Finding) []Finding {
	if len(o.Rules) == 0 && len(o.Skip) == 0 {
		return findings
	}
	out := findings[:0]
	for _, f := range findings {
		// surface-refs, surface-refs-tested and surface-refs-mapping come out
		// of one pass, so the pass itself cannot be skipped for one of them
		// alone.
		if (f.Check == "surface-refs" || f.Check == CheckSurfaceRefsTested || f.Check == CheckSurfaceRefsMapping) && o.Skip[f.Check] {
			continue
		}
		if s, ok := ruleFor(o.Rules, f.Check); ok {
			if s == SeverityOff {
				continue
			}
			f.Severity = s
		}
		out = append(out, f)
	}
	return out
}

// ruleFor finds the rule for a finding's check. A plugin's findings carry
// "plugin-lint:<id>" and answer to the "plugin-lint" rule.
func ruleFor(rules map[string]Severity, check string) (Severity, bool) {
	if s, ok := rules[check]; ok {
		return s, true
	}
	if strings.HasPrefix(check, "plugin-lint:") {
		s, ok := rules["plugin-lint"]
		return s, ok
	}
	return "", false
}

// ApplyLintRules restates a report's findings by lint.rules, for callers that
// run single-record validation instead of a whole lint: the record-write hook
// and the language server.
func ApplyLintRules(rep Report, rules map[string]Severity) Report {
	if len(rules) == 0 {
		return rep
	}
	skip := map[string]bool{}
	for name, s := range rules {
		if s == SeverityOff {
			skip[name] = true
		}
	}
	rep.Findings = LintOptions{Rules: rules, Skip: skip}.applyRules(rep.Findings)
	if rep.Findings == nil {
		rep.Findings = []Finding{}
	}
	return rep
}
