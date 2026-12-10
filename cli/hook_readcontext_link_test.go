// @facet-ignore-file

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A record that is a link to another directory of the repository is a record
// (FACET.md §2.3); one that links out of the repository is not read.
func TestReadContextFollowsARecordLinkedInsideTheRepository(t *testing.T) {
	for _, tc := range []struct {
		name   string
		inside bool
	}{{"sibling directory", true}, {"outside the repository", false}} {
		t.Run(tc.name, func(t *testing.T) {
			root := adoptedRepo(t, "demo/thing/widget")
			t.Setenv("CLAUDE_PLUGIN_DATA", t.TempDir())
			body := "schema_version: \"0.1\"\nid: demo/thing/widget\nlifecycle: active\nintent:\n  summary: Linked promise.\ncontract:\n  scenarios:\n    - id: promised-result\n"
			target := filepath.Join(root, "docs/facets/features/shared/place/real.yaml")
			link := "../../shared/place/real.yaml"
			if !tc.inside {
				target = filepath.Join(t.TempDir(), "real.yaml")
				link = target
			}
			write(t, target, body)
			record := filepath.Join(root, "docs/facets/features/demo/thing/widget.yaml")
			if err := os.Remove(record); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(record), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(link, record); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			source := filepath.Join(root, "src/main.go")
			write(t, source, "// @facet: demo/thing/widget\n// @facet-role: primary\npackage example\n")
			var in hookInput
			in.SessionID = "linked-" + map[bool]string{true: "in", false: "out"}[tc.inside]
			in.CWD = root
			in.ToolInput.FilePath = source
			out := captureHook(t, func() { hookReadContext(newHookContext(root), in) })
			if !tc.inside {
				if strings.Contains(out, "Linked promise.") {
					t.Fatalf("a record linked out of the repository reached the context: %s", out)
				}
				return
			}
			var envelope hookOutput
			if err := json.Unmarshal([]byte(out), &envelope); err != nil {
				t.Fatalf("expected context for an in-repository link: %q (%v)", out, err)
			}
			if c := envelope.HookSpecificOutput.AdditionalContext; !strings.Contains(c, "Linked promise.") {
				t.Fatalf("the linked record's claims are missing: %s", c)
			}
		})
	}
}
