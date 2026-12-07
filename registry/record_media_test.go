package facet

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestRecordMediaDirectoryConfig(t *testing.T) {
	for _, tc := range []struct {
		config, want string
		invalid      bool
	}{
		{config: ""},
		{config: "record_media: {directory: docs/screenshots}\n", want: "docs/screenshots"},
		{config: "record_media: {directory: ../screenshots}\n", invalid: true},
		{config: "record_media: {directory: /screenshots}\n", invalid: true},
		{config: "record_media: {}\n", invalid: true},
	} {
		cfg, err := LoadConfig(project(t, tc.config))
		if tc.invalid {
			if err == nil {
				t.Fatalf("accepted %q", tc.config)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if tc.want == "" && cfg.RecordMedia != nil ||
			tc.want != "" && (cfg.RecordMedia == nil || cfg.RecordMedia.Directory != tc.want) {
			t.Fatalf("record media = %+v, want %q", cfg.RecordMedia, tc.want)
		}
	}
}

func TestFeatureAndScenarioMediaPaths(t *testing.T) {
	for _, tc := range []struct {
		path    string
		invalid bool
	}{
		{"checkout/Payment declined.webp", false},
		{"checkout.png", false},
		{"confirmation.jpg", false},
		{"confirmation.gif", false},
		{"checkout/payment declined.mp4", false},
		{"checkout/web-recording.webm", false},
		{"/checkout.png", true},
		{"checkout/../other.png", true},
		{"https://example.org/checkout.png", true},
		{"C:/checkout.png", true},
		{"checkout.svg", true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			root := t.TempDir()
			copySchemas(t, root)
			mustWrite(t, filepath.Join(root, "docs/facets/features/commerce/pricing/checkout.yaml"), fmt.Sprintf(`schema_version: "0.1"
id: commerce/pricing/checkout
lifecycle: planned
media: %q
intent:
  summary: Shows checkout when a shopper is ready to order.
contract:
  scenarios:
    - id: view-checkout
      media: %q
      statement: |
        Given a cart
        When a shopper opens checkout
        Then the checkout opens
lineage:
  owner:
    team: commerce
  created_at: "2026-10-08"
`, tc.path, tc.path))
			errors := ruleSchemaErrors(lintWithSchema(t, Open(root)))
			want := 0
			if tc.invalid {
				want = 2
			}
			if len(errors) != want {
				t.Fatalf("schema errors = %v, want %d", errors, want)
			}
		})
	}
}
