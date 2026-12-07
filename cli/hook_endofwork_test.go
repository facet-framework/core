// Fixtures below contain example @facet: tags; this file exercises the Stop
// hook rather than implementing a feature.
// @facet-ignore-file

package cli

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The Stop hook's review notice names 'facet lint --changed' as the check to
// run once the work is done, in the binary and in the shell fallback, so the
// end of the work is where a lint of the change happens.
//
// Mutation: drop the 'facet lint --changed' sentence from either review text.
// The matching subtest then fails.
func TestStopReviewNamesTheEndOfWorkLint(t *testing.T) {
	plugin, _ := filepath.Abs(cliModuleRoot(t))
	for _, shell := range []bool{false, true} {
		t.Run(fmt.Sprintf("shell=%t", shell), func(t *testing.T) {
			root := driftFixture(t,
				map[string]string{
					"docs/facets/features/tasks/create/quick-add.yaml": recordWith("active"),
					"src/quick_add.ts": "// @facet: tasks/create/quick-add\nexport function quickAdd() {}\n",
				},
				map[string]string{
					"src/quick_add.ts": "// @facet: tasks/create/quick-add\nexport function quickAdd(input: string) {}\n",
				},
			)
			payload, _ := json.Marshal(map[string]any{
				"cwd":        root,
				"session_id": fmt.Sprintf("end-of-work-%t-%d", shell, time.Now().UnixNano()),
			})
			var cmd *exec.Cmd
			if shell {
				cmd = exec.Command("sh", filepath.Join(plugin, "scripts", "session-drift.sh"))
				cmd.Env = append(cmd.Environ(), "CLAUDE_PLUGIN_ROOT="+plugin, "FACET_NO_BINARY=1", "CLAUDE_PROJECT_DIR="+root)
			} else {
				cmd = exec.Command(facetBinary(t), "--root", root, "hook", "stop")
			}
			cmd.Env = append(cmd.Environ(), "CLAUDE_PLUGIN_DATA="+t.TempDir())
			cmd.Stdin = strings.NewReader(string(payload))
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("stop hook: %v %s", err, out)
			}
			var got struct {
				Decision string `json:"decision"`
				Reason   string `json:"reason"`
			}
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("valid envelope: %v %s", err, out)
			}
			if got.Decision != "block" || !strings.Contains(got.Reason, "tasks/create/quick-add") {
				t.Fatalf("premise: the drift notice must fire for the changed source: %s", out)
			}
			if !strings.Contains(got.Reason, "'facet lint --changed'") || !strings.Contains(got.Reason, "'facet drift --json'") {
				t.Fatalf("the review notice does not name the end-of-work checks: %s", got.Reason)
			}
		})
	}
}
