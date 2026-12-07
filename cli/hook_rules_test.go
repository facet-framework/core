// @facet-ignore-file

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSessionRulesAskForDecisionsAndEdgeCases checks that every phase that
// states the working rules asks for decision records with their reason, only
// above the threshold of weighed alternatives, and for one contract scenario
// per edge case; that it limits anchors to code the change implements, points
// record reads at the MCP tools and asks for one 'facet lint --changed' at the
// end instead of a lint after every edit. An adopted registry without any
// record is included: that is where a new project writes its first records,
// and a silent session start there would never deliver the rules.
//
// Every phase also carries the short guide for adjusting an existing record,
// word for word the same from the binary and from the shell fallbacks, so a
// session never needs the authoring guide to add a scenario; a monorepo
// declaring several registries takes the shell's separate branch and is
// included for that reason.
//
// Mutation: add "Run 'facet lint' for the counts and the findings." or a
// decision-record rule without the threshold to any of the three texts. The forbidden
// check below then fails for that phase. Change one word of the guide in
// scripts/hook-lib.sh and the shell runs fail the guide check.
func TestSessionRulesAskForDecisionsAndEdgeCases(t *testing.T) {
	plugin, _ := filepath.Abs(cliModuleRoot(t))
	empty := adoptedRepo(t, "demo/thing/widget")
	if err := os.Remove(filepath.Join(empty, "docs/facets/features/demo/thing/widget.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(empty, "docs/facets/features")); err != nil {
		t.Fatalf("the empty registry must still be adopted: %v", err)
	}
	multi := adoptedRepo(t, "demo/thing/widget")
	write(t, filepath.Join(multi, ".facetrc.yaml"), "registries:\n  app:\n    records: docs/facets\n    sources: [src]\n  admin:\n    records: admin/docs/facets\n    sources: [admin]\n")
	write(t, filepath.Join(multi, "admin/docs/facets/features/demo/thing/widget.yaml"), "schema_version: \"0.1\"\nid: demo/thing/widget\nlifecycle: planned\n")
	roots := map[string]string{"records": adoptedRepo(t, "demo/thing/widget"), "empty": empty, "multi": multi}
	for name, root := range roots {
		for _, shell := range []bool{false, true} {
			for _, event := range []string{"session-start", "pre-compact", "session-start-compact"} {
				t.Run(fmt.Sprintf("%s/shell=%t/%s", name, shell, event), func(t *testing.T) {
					hookEvent, source := event, "startup"
					if event == "session-start-compact" {
						hookEvent, source = "session-start", "compact"
					}
					payload, _ := json.Marshal(map[string]any{"cwd": root, "session_id": "decision-rules-" + name, "source": source})
					var cmd *exec.Cmd
					if shell {
						script := "session-start.sh"
						if event == "pre-compact" {
							script = "pre-compact.sh"
						}
						cmd = exec.Command("sh", filepath.Join(plugin, "scripts", script))
						cmd.Env = append(cmd.Environ(), "CLAUDE_PLUGIN_ROOT="+plugin, "FACET_NO_BINARY=1", "CLAUDE_PROJECT_DIR="+root)
					} else {
						cmd = exec.Command(facetBinary(t), "--root", root, "hook", hookEvent)
					}
					cmd.Stdin = strings.NewReader(string(payload))
					out, err := cmd.CombinedOutput()
					if err != nil {
						t.Fatalf("hook: %v %s", err, out)
					}
					var got hookOutput
					if err := json.Unmarshal(out, &got); err != nil {
						t.Fatalf("valid envelope: %v %s", err, out)
					}
					if !strings.Contains(got.HookSpecificOutput.AdditionalContext, recordGuide) {
						t.Errorf("the record guide is missing or differs from cli/hook.go's recordGuide in:\n%s", got.HookSpecificOutput.AdditionalContext)
					}
					rules := strings.Join(strings.Fields(got.HookSpecificOutput.AdditionalContext), " ")
					for _, required := range []string{
						"Write a decision record only when at least two real alternatives were weighed and the choice binds future work",
						"its context, the decision and the reason for it",
						"'intent.decision_records'",
						"A bug fix that restores intended behaviour, a refactor without a new rule, or a single edge-case scenario needs none",
						"Write each edge case as its own contract scenario",
						"Ground all five Knowledge slots",
						"Place '@facet:' anchors only on code this change implements. Never anchor untouched code as a side task.",
						"Read records through the plugin's MCP tools (feature_find, feature_get, read_facet for part of a large record, anchor_resolve, anchor_list) rather than cat, sed or rg over the records directory.",
						"Do not run 'facet lint' after each edit. Run 'facet lint --changed' once when the work is done",
					} {
						if !strings.Contains(rules, required) {
							t.Errorf("missing %q in %s", required, rules)
						}
					}
					for _, forbidden := range []string{
						"Record each design or architecture decision",
						"Run 'facet lint' for the counts and the findings",
						"Run 'facet lint' before committing",
						"Use the FACET specification for record structure",
						"authoring (write records)",
					} {
						if strings.Contains(rules, forbidden) {
							t.Errorf("stale rule %q in %s", forbidden, rules)
						}
					}
					if name == "empty" && event == "session-start" && !strings.Contains(rules, "docs/facets/features/<domain>/<capability>/<feature>.yaml") {
						t.Errorf("empty registry start must name the record layout: %s", rules)
					}
				})
			}
		}
	}
}

// TestRecordGuideStaysShort holds the guide under its budget: it is delivered
// at every session start and after every compaction, and it exists to replace
// tens of thousands of characters of documentation, not to become one. It
// must keep naming the tools as the default path and saying when the long
// documents are needed: a guide that waves them off for every change to an
// existing record keeps agents from the skill for lifecycle changes and
// removals, which the tools do not make.
func TestRecordGuideStaysShort(t *testing.T) {
	if n := len([]rune(recordGuide)); n >= 2500 {
		t.Fatalf("recordGuide is %d characters; the budget is under 2500", n)
	}
	// Phrases may wrap across lines; compare with the whitespace collapsed.
	flat := strings.Join(strings.Fields(recordGuide), " ")
	for _, required := range []string{"scenario_upsert", "verification_add", "kebab-case", "Given / When / Then", "feature_find", "AUTHORING.md", "not needed to add or change a scenario or a test reference", "lifecycle", "remove a scenario", "knowledge answer wrong"} {
		if !strings.Contains(flat, required) {
			t.Errorf("recordGuide lost %q", required)
		}
	}
}
