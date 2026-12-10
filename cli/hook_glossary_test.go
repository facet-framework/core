package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestSessionStartGlossaryRankingAndLimit(t *testing.T) {
	root := adoptedRepo(t, "billing/invoice/list")
	records := filepath.Join(root, "docs/facets")
	write(t, filepath.Join(records, "glossary.yaml"), `terms:
  - term: Profile
    definition: Personal details.
  - term: Template
    definition: A reusable layout.
  - term: Invoice
    definition: A payment request.
`)
	write(t, filepath.Join(records, "features/billing/invoice/list.yaml"), `schema_version: "0.1"
id: billing/invoice/list
lifecycle: active
intent:
  summary: “Template”, Profile, Invoice. Profiles and profile do not count.
contract:
  scenarios:
    - id: select-template
      statement: Select a Template—then confirm.
`)
	start := func() string {
		return captureHook(t, func() { hookSessionStart(newHookContext(root)) })
	}
	got := start()
	template := strings.Index(got, `\"Template\": \"A reusable layout.\"`)
	profile := strings.Index(got, `\"Profile\": \"Personal details.\"`)
	invoice := strings.Index(got, `\"Invoice\": \"A payment request.\"`)
	if template < 0 || profile <= template || invoice <= profile || !strings.Contains(got, "glossary_list") {
		t.Fatalf("unexpected glossary context: %s", got)
	}

	write(t, filepath.Join(root, ".facetrc.yaml"), "hooks:\n  session_glossary_limit: 1\n")
	got = start()
	if !strings.Contains(got, `\"Template\": \"A reusable layout.\"`) || strings.Contains(got, `\"Profile\": \"Personal details.\"`) {
		t.Fatalf("expected only the first glossary term: %s", got)
	}
	write(t, filepath.Join(root, ".facetrc.yaml"), "hooks:\n  session_glossary_limit: 0\n")
	if got := start(); strings.Contains(got, "Project glossary (") {
		t.Fatalf("expected no glossary context: %s", got)
	}
}

func TestSessionStartGlossaryWithExplicitSourceView(t *testing.T) {
	f := sourceViewIntegrationSetup(t)
	t.Setenv("FACET_SOURCE_VIEW", "unavailable")
	write(t, filepath.Join(f.registry, "docs/facets/glossary.yaml"), `terms:
  - term: Template
    definition: A reusable layout.
`)
	cmd := NewCommand(Options{Commands: []*cobra.Command{newHookCmd()}})
	cmd.SetIn(strings.NewReader("{}"))
	cmd.SetArgs([]string{"--root", f.registry, "--source-view", "selected", "hook", "session-start"})
	got := captureHook(t, func() {
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(got, `\"Template\": \"A reusable layout.\"`) {
		t.Fatalf("explicit source view lost glossary context: %s", got)
	}
}
