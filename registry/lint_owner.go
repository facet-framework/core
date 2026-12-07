// @facet: registry/integrity/record-validation
// @facet-role: related
package facet

import "fmt"

// CheckOwnerUnknown names the check that reports a record whose owner is
// declared unknown.
const CheckOwnerUnknown = "owner-unknown"

// lintOwnerUnknown warns about records whose lineage.owner.team is null. The
// schema accepts null so an author who has no evidence for an owner never has
// to invent a team; the gap stays visible here instead of in a made-up value.
// It is a warning because filling it in is owner work, not a build error.
func lintOwnerUnknown(reg Registry, rep *Report, features []Record) {
	for _, rec := range features {
		lineage, _ := rec.Fields["lineage"].(map[string]any)
		owner, ok := lineage["owner"].(map[string]any)
		if !ok {
			continue
		}
		team, present := owner["team"]
		if !present || team != nil {
			continue
		}
		rep.add(Finding{
			Severity: SeverityWarning,
			Check:    CheckOwnerUnknown,
			ID:       rec.ID,
			Path:     reg.Rel(rec.Path),
			Message:  fmt.Sprintf("record %q declares its owner unknown (lineage.owner.team: null)", rec.ID),
			Hint:     "replace null with the owning team once evidence names one (CODEOWNERS, the owner's own statement); never invent a team name",
		})
	}
}
