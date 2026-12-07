// @facet: registry/integrity/declared-anchor-coverage
// @facet-role: primary
package facet

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// CheckMissingAnchors is the lint check for a file that anchors.required says
// should carry an anchor and does not.
const CheckMissingAnchors = "missing-anchors"

// anchorsEntry is the 'anchors:' section of .facetrc.yaml.
type anchorsEntry struct {
	Required []string `yaml:"required"`
	Exempt   []string `yaml:"exempt"`
}

// AnchorPolicy says where anchors belong: every scanned file matching a
// Required pattern and no Exempt pattern. Patterns are repository-relative,
// slash-separated globs; `**` spans directories.
type AnchorPolicy struct {
	Required []string
	Exempt   []string
}

// Declared reports whether the project said where anchors belong. Without a
// required pattern there is nothing to measure against, and the neighbourhood
// heuristics remain the only signal.
func (p *AnchorPolicy) Declared() bool { return p != nil && len(p.Required) > 0 }

// AnchorPolicy returns the project's declared anchor policy, or nil when
// .facetrc.yaml declares none.
func (c *Config) AnchorPolicy() *AnchorPolicy {
	if c == nil || len(c.Anchors.Required) == 0 {
		return nil
	}
	return &AnchorPolicy{
		Required: append([]string(nil), c.Anchors.Required...),
		Exempt:   append([]string(nil), c.Anchors.Exempt...),
	}
}

// AnchorCoverage counts the files a declared policy requires to carry an
// anchor, and how many do. It is a count of files, not of code: one anchor
// anywhere in a file makes it count as anchored.
type AnchorCoverage struct {
	Required int `json:"required"`
	Anchored int `json:"anchored"`
}

// Percent is the anchored share, rounded down. A policy that matched nothing
// reports 0 rather than 100: an empty denominator means the declaration missed
// the source, not that the source is complete.
func (c AnchorCoverage) Percent() int {
	if c.Required == 0 {
		return 0
	}
	return c.Anchored * 100 / c.Required
}

// MissingAnchor is one required file without an anchor.
type MissingAnchor struct {
	// Path is relative to the registry root.
	Path string
	// Loc is the file's line count.
	Loc int
}

// DeclaredCoverage measures files against a declared policy. Test code, empty
// files and files that opted out with the ignore marker are neither required
// nor counted, as in the neighbourhood checks. Files outside root, which a
// source view can scan from another checkout, are outside a repository-relative
// pattern's reach and are skipped. required maps each required file's
// repository-relative path to whether it is anchored, so a project-wide caller
// can merge passes that scanned the same file. hits counts, per required
// pattern, the files it selected before any filter, so a pattern that selects
// nothing can be reported as a likely mistake.
func DeclaredCoverage(root string, files []SourceFile, policy AnchorPolicy, isTest func(string) bool) (required map[string]bool, missing []MissingAnchor, hits map[string]int) {
	if isTest == nil {
		isTest = IsTestPath
	}
	required = map[string]bool{}
	hits = make(map[string]int, len(policy.Required))
	for _, p := range policy.Required {
		hits[p] = 0
	}
	for _, f := range files {
		rel := relTo(root, f.Path)
		if rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(filepath.FromSlash(rel)) {
			continue
		}
		selected := false
		for _, p := range policy.Required {
			if anchorGlobMatch(p, rel) {
				hits[p]++
				selected = true
			}
		}
		if !selected || f.Loc == 0 || f.OptedOut || isTest(rel) || matchesAny(policy.Exempt, rel) {
			continue
		}
		required[rel] = required[rel] || f.Anchored
		if !f.Anchored {
			missing = append(missing, MissingAnchor{Path: rel, Loc: f.Loc})
		}
	}
	// Path order: the findings are a list to work through, and a stable order
	// lets two runs be compared line by line.
	sort.Slice(missing, func(i, j int) bool { return missing[i].Path < missing[j].Path })
	return required, missing, hits
}

// CoverageOf counts a set of required files and how many are anchored.
func CoverageOf(required map[string]bool) AnchorCoverage {
	cov := AnchorCoverage{Required: len(required)}
	for _, anchored := range required {
		if anchored {
			cov.Anchored++
		}
	}
	return cov
}

func matchesAny(patterns []string, rel string) bool {
	for _, p := range patterns {
		if anchorGlobMatch(p, rel) {
			return true
		}
	}
	return false
}

// anchorGlobMatch matches a policy pattern against a repository-relative path.
// A pattern ending in '/' names a directory and matches everything below it.
// Matching goes segment by segment even without '**', so '*' never crosses a
// '/' — filepath.Match on a whole path would let it on Windows.
func anchorGlobMatch(pattern, rel string) bool {
	pattern = strings.TrimPrefix(filepath.ToSlash(pattern), "./")
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}
	return matchDoubleStar(strings.Split(pattern, "/"), strings.Split(rel, "/"))
}

// lintMissingAnchors reports every required file without an anchor and returns
// the required files with their state, which the report carries whether or
// not anything is missing.
func lintMissingAnchors(reg Registry, rep *Report, walked []SourceFile, policy AnchorPolicy, isTest func(string) bool) (map[string]bool, map[string]int) {
	required, missing, hits := DeclaredCoverage(reg.Root, walked, policy, isTest)
	for _, m := range missing {
		rep.add(Finding{
			Severity: SeverityWarning,
			Check:    CheckMissingAnchors,
			Path:     m.Path,
			// The message stays free of the line count: the staged commit gate
			// compares findings by message, and an edit that only changes the
			// size of an already unanchored file must not read as a new finding.
			Message: fmt.Sprintf(
				"%s carries no @facet: anchor, and anchors.required in %s says it should",
				m.Path, ConfigName),
			Hint: fmt.Sprintf("%d lines; anchor it to the record that describes it, or write the record it needs; if no record should ever claim it, add it to anchors.exempt", m.Loc),
		})
	}
	return required, hits
}

// lintUnmatchedAnchorPatterns reports a required pattern that selected no
// scanned file in any registry. Such a pattern is a typo or points outside
// 'sources', and either way it makes the coverage number describe less than
// the declaration claims.
func lintUnmatchedAnchorPatterns(rep *Report, configPath string, policy AnchorPolicy, hits map[string]int) {
	for _, p := range policy.Required {
		if hits[p] > 0 {
			continue
		}
		rep.add(Finding{
			Severity: SeverityWarning,
			Check:    CheckMissingAnchors,
			Path:     configPath,
			Message:  fmt.Sprintf("anchors.required pattern %q matches no scanned source file", p),
			Hint:     "check the pattern for a typo, and that the files it means lie inside the directories 'sources' scans",
		})
	}
}
