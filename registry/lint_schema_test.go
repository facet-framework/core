package facet

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLifecycleAndVariantsSchemaDiagnostic(t *testing.T) {
	const validRecord = `schema_version: "0.1"
id: commerce/pricing/discount-codes
intent:
  summary: Applies eligible discount codes at checkout.
contract:
  scenarios:
    - id: discount-cap-applied
      statement: |
        Given a code that would produce more than 50% off
        When the code is applied
        Then the discount is exactly 50% of the subtotal
lineage:
  owner:
    team: commerce
  created_at: "2026-10-08"
`
	const lifecycle = "lifecycle: planned\n"
	const variants = "variants: {web: {lifecycle: planned}}\n"
	const diagnostic = "(document root): a feature record must declare exactly one of 'lifecycle' or 'variants'"
	tests := []struct {
		name, state      string
		wantChoice       bool
		otherFindingPath string
	}{
		{name: "neither field", wantChoice: true},
		{name: "both fields", state: lifecycle + variants, wantChoice: true},
		{name: "both fields with invalid lifecycle", state: "lifecycle: paused\n" + variants, wantChoice: true, otherFindingPath: "lifecycle:"},
		{name: "lifecycle only", state: lifecycle},
		{name: "variants only", state: variants},
		{name: "invalid variant", state: "variants: {web: {}}\n", otherFindingPath: "variants/web:"},
	}
	root := t.TempDir()
	copySchemas(t, root)
	reg := Open(root)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, "docs/facets/features/commerce/pricing/discount-codes.yaml")
			mustWrite(t, path, validRecord+tc.state)
			findings := ruleSchemaErrors(lintWithSchema(t, reg))
			var choices, others int
			for _, f := range findings {
				switch {
				case f.Message == diagnostic:
					choices++
				case tc.otherFindingPath != "" && strings.HasPrefix(f.Message, tc.otherFindingPath):
					others++
				default:
					t.Errorf("unexpected schema finding: %s", f.Message)
				}
			}
			if (tc.wantChoice && choices != 1) || (!tc.wantChoice && choices != 0) {
				t.Errorf("choice findings = %d, want one = %v", choices, tc.wantChoice)
			}
			if tc.otherFindingPath != "" && others != 1 {
				t.Errorf("findings at %q = %d, want one", tc.otherFindingPath, others)
			}
		})
	}
}
