// Per-check severity from .facetrc.yaml's lint.rules, applied where findings
// are collected so every check honours it the same way.
//
// @facet: registry/integrity/lint-rule-severity
// @facet-role: primary
package facet

import (
	"fmt"
	"sort"
	"strings"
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
		"sibling-suffix", "created-at-history", "no-scenarios", "anchor-proves",
		"shared-claims", "surface-refs", "surface-refs-tested", "proves-anchored", "anchor-roles",
		"test-only-anchors", "enum-divergence", "unanchored-hotspots",
		"undocumented-directories", "error-codes", "lost-anchors", "plugin-lint",
		"config", "conventions",
		CheckSharedSpecCase, CheckSharedSymbol, CheckRepeatedPrimary,
		CheckIdenticalScenarios, CheckSharedClaimsIncomplete,
	}
	sort.Strings(names)
	return names
}

// lintEntry is the 'lint:' section of .facetrc.yaml.
type lintEntry struct {
	Rules map[string]string `yaml:"rules"`
}

// LintRules returns the project's severity per check name: Severity or
// SeverityOff. The map is project-wide — like error_codes and hooks it is not
// repeated per registry. An entry naming no check, or holding no severity, is
// left out (LintRuleProblems reports it), so a typo never breaks a command
// that has nothing to do with lint. Nil for a nil Config or when none is
// declared.
func (c *Config) LintRules() map[string]Severity {
	if c == nil || len(c.Lint.Rules) == 0 {
		return nil
	}
	known := knownCheckNames()
	out := make(map[string]Severity, len(c.Lint.Rules))
	for name, value := range c.Lint.Rules {
		if !known[name] || !validRuleSeverity(Severity(value)) {
			continue
		}
		out[name] = Severity(value)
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

// LintRuleProblems lists, sorted by rule name, the lint.rules entries that name
// no check or hold no severity. 'facet lint' reports each as a config error;
// every other command ignores the entry, because a misspelt rule would
// otherwise change nothing and still look like one that holds.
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
		switch {
		case !known[name]:
			out = append(out, fmt.Sprintf("lint.rules: unknown check %q (known: %s)", name, strings.Join(LintCheckNames(), ", ")))
		case !validRuleSeverity(Severity(c.Lint.Rules[name])):
			out = append(out, fmt.Sprintf("lint.rules.%s: %q must be off, warning or error", name, c.Lint.Rules[name]))
		}
	}
	return out
}

// withRules folds the configured rules into the options: a check set to off is
// added to Skip, so it does not run at all, on a copy that leaves the caller's
// map alone. --skip entries stay and apply as before.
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
		// surface-refs and surface-refs-tested come out of one pass, so the
		// pass itself cannot be skipped for one of them alone.
		if (f.Check == "surface-refs" || f.Check == "surface-refs-tested") && o.Skip[f.Check] {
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
