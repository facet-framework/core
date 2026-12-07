// Checks that connect data-facet-ref attributes in markup to registry records.
//
// @facet: registry/layout/surface-references
// @facet-role: related
package facet

import (
	"fmt"
	"strings"
)

// CheckSurfaceRefsTested is the half of surface-refs that asks whether a test
// claims the scenario an element names.
const CheckSurfaceRefsTested = "surface-refs-tested"

// CheckSurfaceRefsMapping reports opaque tokens whose targets could not be
// checked because the registry has no private surface mapping. It is info by
// default: a public checkout without the mapping is the expected case, and a
// project that requires the mapping raises it in lint.rules.
const CheckSurfaceRefsMapping = "surface-refs-mapping"

type loadedSurfaceMap struct {
	mapping SurfaceMap
	err     error
}

// resolveOpaqueSurfaceRefs runs only on the private, local lint path. All
// checks that care about the resolved feature then see the same targets.
func resolveOpaqueSurfaceRefs(reg Registry, rep *Report, refs []SurfaceRef, opts LintOptions) []SurfaceRef {
	loaded, ok := opts.surfaceMaps[reg.Name]
	if !ok {
		loaded.mapping, loaded.err = reg.LoadSurfaceMap()
	}
	path := reg.Rel(reg.SurfaceMapPath())
	if loaded.err != nil {
		rep.add(Finding{Severity: SeverityError, Check: "surface-refs", Path: path, Message: fmt.Sprintf("cannot read private surface mapping: %v", loaded.err)})
	}
	unresolved := 0
	out := refs[:0]
	for _, ref := range refs {
		if ref.Token == "" {
			out = append(out, ref)
			continue
		}
		if resolved := loaded.mapping.Resolve(ref); resolved.ID != "" {
			out = append(out, resolved)
			continue
		}
		rel := reg.Rel(ref.Path)
		if opts.Shared != nil && opts.Shared(rel) && otherRegistryMapsToken(opts.surfaceMaps, reg.Name, ref.Token) {
			continue
		}
		if loaded.mapping == nil {
			unresolved++
			continue
		}
		if ref.Reference != "" {
			rel = ref.Reference
		}
		rep.add(Finding{
			Severity: SeverityError, Check: "surface-refs", Path: rel, Line: ref.Line,
			Message: fmt.Sprintf("opaque surface token %q has no entry in %s", ref.Token, SurfaceMapName),
			Hint:    "add the token's target to " + path + ", or replace the token with one from 'facet surface-ref new'",
		})
	}
	if unresolved > 0 && loaded.err == nil {
		rep.add(Finding{
			Severity: SeverityInfo, Check: CheckSurfaceRefsMapping, Path: path,
			Message: fmt.Sprintf("private surface mapping unavailable; checked opaque token syntax only (%d token(s) not resolved)", unresolved),
			Hint:    "targets, scenarios and test claims are checked where " + SurfaceMapName + " is available",
		})
	}
	return out
}

func otherRegistryMapsToken(maps map[string]loadedSurfaceMap, registry, token string) bool {
	for name, loaded := range maps {
		if _, ok := loaded.mapping[token]; name != registry && ok {
			return true
		}
	}
	return false
}

// lintSurfaceRefs reports data-facet-ref attributes the registry cannot
// answer: a value outside the grammar, a registry prefix nobody declared, a
// feature without a record and a scenario the record does not declare are
// errors, and a reference to an active feature without any scenario is a
// warning, because an element that presents a feature presents some part of
// it. Those findings carry the check name surface-refs.
//
// A scenario no test of the record claims through proves
// (verification.unit_tests[] or verification.e2e_tests[]) is an error too, and
// so is a reference to the feature alone when no scenario is claimed. Those two
// carry the check name surface-refs-tested, so a project can set them apart
// from the grammar and existence findings in lint.rules.
//
// A surface reference never counts as an anchor: it says which feature an
// element shows, not where the feature is built, so orphan-records and
// anchor-roles judge the comment anchors alone.
func lintSurfaceRefs(reg Registry, rep *Report, features []Record, refs []SurfaceRef, opts LintOptions) {
	byID := make(map[string]Record, len(features))
	for _, rec := range features {
		byID[rec.ID] = rec
	}
	for _, s := range refs {
		rel := reg.Rel(s.Path)
		if s.Reference != "" {
			rel = s.Reference
		}
		attr := "data-facet" + "-ref"
		if s.Token != "" && s.ID != "" {
			// A mapped token names its target only in local lint output, so
			// the reader can find the entry in the private mapping.
			attr += " " + s.Token
		}
		if s.Malformed() {
			// In markup the attribute sits on an element; in a script it may be
			// a string a test asserts on, so there it only asks.
			severity := SeverityWarning
			if s.Markup {
				severity = SeverityError
			}
			rep.add(Finding{
				Severity: severity,
				Check:    "surface-refs",
				Path:     rel,
				Line:     s.Line,
				Message:  fmt.Sprintf("%s=%q does not follow the opaque surface token or [registry:]feature-id[#scenario-id[,scenario-id…]] grammar", attr, s.Raw),
				Hint:     "use a canonical 128-bit fref_ token or a feature id with optional scenario ids",
			})
			continue
		}
		if s.Registry != "" && !opts.KnownRegistries[s.Registry] {
			rep.add(Finding{
				Severity: SeverityError,
				Check:    "surface-refs",
				ID:       s.Qualified(),
				Path:     rel,
				Line:     s.Line,
				Message:  fmt.Sprintf("%s names registry %q, which is not declared", attr, s.Registry),
				Hint:     "correct the prefix, declare the registry in " + ConfigName + ", or drop the prefix",
			})
			continue
		}
		if !s.BelongsTo(reg.Name) {
			continue
		}
		rec, ok := byID[s.ID]
		if !ok {
			// The same benefit of the doubt orphan-ids gives an anchor: code
			// shared with another registry that has the record is that
			// registry's to judge.
			if opts.OwnedElsewhere[s.ID] && opts.Shared != nil && opts.Shared(reg.Rel(s.Path)) {
				continue
			}
			rep.add(Finding{
				Severity: SeverityError,
				Check:    "surface-refs",
				ID:       s.ID,
				Path:     rel,
				Line:     s.Line,
				Message:  fmt.Sprintf("%s references %q, which has no record", attr, s.ID),
				Hint:     fmt.Sprintf("correct the feature id, or create %s", reg.Rel(reg.PathForID(s.ID))),
			})
			continue
		}
		declared := map[string]bool{}
		for _, id := range rec.ContractScenarios() {
			declared[id] = true
		}
		claimed := map[string]bool{}
		for _, p := range rec.Provenances() {
			claimed[p.Scenario] = true
		}
		var unknown []string
		var unsupported []string
		named := map[string]bool{}
		for _, sc := range s.Scenarios {
			if named[sc] {
				rep.add(Finding{
					Severity: SeverityWarning,
					Check:    "surface-refs",
					ID:       s.ID,
					Path:     rel,
					Line:     s.Line,
					Message:  fmt.Sprintf("%s names scenario %q twice", attr, sc),
					Hint:     "drop the repeated id",
				})
				continue
			}
			named[sc] = true
			if !declared[sc] {
				unknown = append(unknown, sc)
			} else if !claimed[sc] {
				unsupported = append(unsupported, sc)
			}
		}
		for _, sc := range unknown {
			rep.add(Finding{
				Severity: SeverityError,
				Check:    "surface-refs",
				ID:       s.ID,
				Path:     rel,
				Line:     s.Line,
				Message:  fmt.Sprintf("%s names scenario %q, which is not one of %q's contract.scenarios", attr, sc, s.ID),
				Hint:     "correct the scenario id to match contract.scenarios, or add the scenario if the element is right",
			})
		}
		// A record that is neither active nor planned already warns that the
		// element should go; asking its tests to stand behind it would only
		// repeat that.
		retired := !rec.ActiveAnywhere() && !plannedAnywhere(rec)
		for _, sc := range unsupported {
			if retired {
				break
			}
			rep.add(Finding{
				Severity: SeverityError,
				Check:    CheckSurfaceRefsTested,
				ID:       s.ID,
				Path:     rel,
				Line:     s.Line,
				Message:  fmt.Sprintf("%s names scenario %q of %q, which no test claims through proves", attr, sc, s.ID),
				Hint:     fmt.Sprintf("add a verification.unit_tests[] or verification.e2e_tests[] entry to %s whose proves names %q, or set the attribute once the scenario has a test", reg.Rel(rec.Path), sc),
			})
		}
		if len(s.Scenarios) == 0 && len(claimed) == 0 && !retired {
			rep.add(Finding{
				Severity: SeverityError,
				Check:    CheckSurfaceRefsTested,
				ID:       s.ID,
				Path:     rel,
				Line:     s.Line,
				Message:  fmt.Sprintf("%s references feature %q, but no scenario of it is claimed by a test through proves", attr, s.ID),
				Hint:     fmt.Sprintf("add a verification.unit_tests[] or verification.e2e_tests[] entry to %s whose proves names a scenario, or set the attribute once a scenario has a test", reg.Rel(rec.Path)),
			})
		}
		if retired {
			rep.add(Finding{
				Severity: SeverityWarning,
				Check:    "surface-refs",
				ID:       s.ID,
				Path:     rel,
				Line:     s.Line,
				Message:  fmt.Sprintf("%s presents %q, which is %s", attr, s.ID, lifecycleLabel(rec)),
				Hint:     "remove the element or point it at the feature that replaced it — a reader of the overlay would take it for a current feature",
			})
		}
		if len(s.Scenarios) == 0 && rec.ActiveAnywhere() {
			hint := "append '#<scenario-id>' for the behaviour this element shows"
			if s.Token != "" {
				hint = "add the scenario id to the target in the private surface mapping"
			}
			if ids := rec.ContractScenarios(); len(ids) > 0 {
				hint += " — " + s.ID + " declares " + strings.Join(ids, ", ")
			}
			rep.add(Finding{
				Severity: SeverityWarning,
				Check:    "surface-refs",
				ID:       s.ID,
				Path:     rel,
				Line:     s.Line,
				Message:  fmt.Sprintf("%s references active feature %q without a scenario", attr, s.ID),
				Hint:     hint,
			})
		}
	}
}

// plannedAnywhere reports a record that is planned, at the top level or on
// any variant: markup may present a feature before it ships.
func plannedAnywhere(rec Record) bool {
	variants := rec.Variants()
	if variants == nil {
		return rec.Lifecycle == "planned"
	}
	for _, state := range variants {
		if state.Lifecycle == "planned" {
			return true
		}
	}
	return false
}

// lifecycleLabel names a record's lifecycle for a message.
func lifecycleLabel(rec Record) string {
	if rec.Variants() != nil {
		return "neither active nor planned on any variant"
	}
	if rec.Lifecycle == "" {
		return "without a lifecycle"
	}
	return rec.Lifecycle
}

// isProjectSurfaceFinding reports a surface-refs finding about the value
// alone — malformed, or naming an undeclared registry. Every registry scanning
// the file reaches the same verdict, so a project reports it once.
func isProjectSurfaceFinding(f Finding) bool {
	return f.Check == "surface-refs" && (f.ID == "" || strings.Contains(f.ID, ":"))
}

// withSurfacePaths returns byID plus one placeholder anchor per surface
// reference, for the checks that ask only which files still name a feature.
// The placeholders carry no role, so no check can mistake them for a primary
// anchor; byID itself is left untouched.
func withSurfacePaths(byID map[string][]Anchor, surfaces []SurfaceRef) map[string][]Anchor {
	if len(surfaces) == 0 {
		return byID
	}
	out := make(map[string][]Anchor, len(byID))
	for id, anchors := range byID {
		out[id] = anchors
	}
	for _, s := range surfaces {
		if s.Malformed() {
			continue
		}
		out[s.ID] = append(append([]Anchor(nil), out[s.ID]...), Anchor{
			Repository: s.Repository, Reference: s.Reference,
			ID: s.ID, Registry: s.Registry, Path: s.Path, Line: s.Line,
		})
	}
	return out
}
