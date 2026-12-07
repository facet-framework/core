// Checks record dependencies and supersession.
package facet

import (
	"fmt"
	"slices"
	"strings"
)

type recordReferenceField struct {
	facet string
	key   string
}

func (f recordReferenceField) path() string {
	if f.facet == "" {
		return f.key
	}
	return f.facet + "." + f.key
}

// lintDependencies checks that explicit record references resolve within the project.
func lintDependencies(reg Registry, rep *Report, known map[string]bool) {
	if known == nil {
		known = knownIDs([]Registry{reg})
	}
	for _, cat := range Categories {
		recs, err := reg.LoadCategory(cat)
		if err != nil {
			continue
		}
		fields := []recordReferenceField{
			{"lineage", "depends_on"},
			{"lineage", "depended_on_by"},
			{"lineage", "superseded_by"},
		}
		switch cat {
		case "features":
			fields = append(fields, recordReferenceField{"lineage", "related_assumptions"}, recordReferenceField{"lineage", "related_policies"})
		case "assumptions":
			fields = append(fields, recordReferenceField{"", "referenced_by"})
		case "policies":
			fields = append(fields, recordReferenceField{"scope", "governs_features"})
		}
		for _, rec := range recs {
			for _, field := range fields {
				values := rec.Fields
				if field.facet != "" {
					values, _ = values[field.facet].(map[string]any)
				}
				for _, id := range referenceIDs(values[field.key]) {
					if known[id] {
						continue
					}
					rep.add(Finding{
						Severity: SeverityError,
						Check:    "dependencies",
						ID:       rec.ID,
						Path:     reg.Rel(rec.Path),
						Message:  fmt.Sprintf("%s names %q, which no record in this project has", field.path(), id),
						Hint:     "correct the id, write the record it names, or drop the reference",
					})
				}
			}
		}
	}
}

func lineageIDs(rec Record, field string) []string {
	lineage, _ := rec.Fields["lineage"].(map[string]any)
	return slices.DeleteFunc(referenceIDs(lineage[field]), func(id string) bool { return id == "" })
}

// referenceIDs accepts lists and single-valued references such as superseded_by.
func referenceIDs(value any) []string {
	switch raw := value.(type) {
	case []any:
		var out []string
		for _, item := range raw {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		if raw == "" {
			return nil
		}
		return []string{raw}
	default:
		return nil
	}
}

// supersededBy reads a record's lineage.superseded_by, or "" if absent.
func supersededBy(rec Record) string {
	lineage, ok := rec.Fields["lineage"].(map[string]any)
	if !ok {
		return ""
	}
	s, _ := lineage["superseded_by"].(string)
	return s
}

// lintSupersededBy warns when a resolving superseded_by reference coexists with
// active lifecycle, or when an active successor leaves the predecessor anchored.
// Removing replaced code can be a legitimate transition, so it does not block
// the build. Dangling successor references belong to lintDependencies.
func lintSupersededBy(reg Registry, rep *Report, features []Record, byID map[string][]Anchor) {
	activeAnywhere := make(map[string]bool, len(features))
	for _, rec := range features {
		if rec.ActiveAnywhere() {
			activeAnywhere[rec.ID] = true
		}
	}

	for _, rec := range features {
		successor := supersededBy(rec)
		if successor == "" {
			continue
		}

		if rec.Lifecycle == "active" {
			rep.add(Finding{
				Severity: SeverityWarning,
				Check:    "superseded-by",
				ID:       rec.ID,
				Path:     reg.Rel(rec.Path),
				Message:  fmt.Sprintf("record declares it was superseded by %q but is still active", successor),
				Hint:     "set lifecycle: deprecated, or drop the reference — a record cannot be both the current implementation and the replaced one",
			})
		}

		if !activeAnywhere[successor] {
			continue
		}
		paths := AnchorPaths(byID[rec.ID])
		if len(paths) == 0 {
			continue
		}
		rel := make([]string, len(paths))
		for i, p := range paths {
			rel[i] = reg.Rel(p)
		}
		rep.add(Finding{
			Severity: SeverityWarning,
			Check:    "superseded-by",
			ID:       rec.ID,
			Path:     reg.Rel(rec.Path),
			Message: fmt.Sprintf("superseded by %q, which is active, but still anchored in %d file(s)",
				successor, len(paths)),
			Hint: "move the implementation out, or reconsider whether it is really superseded — anchored in " + strings.Join(rel, ", "),
		})
	}
}
