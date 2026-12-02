package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestDriftNoticeAttributesCodexWorkdirToLinkedWorktree(t *testing.T) {
	main := driftingRepo(t)
	worktree := filepath.Join(t.TempDir(), "feature")
	git(t, main, "worktree", "add", "-q", "-b", "feature", worktree)
	drift(t, worktree)
	cwd, session := main, "worktree-edit"
	run := func(event, tool string, input map[string]string) string {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"cwd": cwd, "session_id": session, "tool_name": tool, "tool_input": input})
		command := NewCommand(Options{})
		var output bytes.Buffer
		command.SetIn(bytes.NewReader(payload))
		command.SetOut(&output)
		command.SetArgs([]string{"--root", cwd, "hook", event})
		if err := command.Execute(); err != nil {
			t.Fatal(err)
		}
		return output.String()
	}
	if got := run("stop", "", nil); got != "" {
		t.Fatalf("unrelated worktree reported: %s", got)
	}
	if out, code := runFacet(t, main, nil, "drift", "--json"); code != 0 || strings.Contains(out, "billing/invoice/list") {
		t.Fatalf("standalone drift included another checkout, exit %d: %s", code, out)
	}
	run("post-tool-use", "exec_command", map[string]string{"cmd": "echo updated src/list.ts", "workdir": filepath.Join(worktree, "src")})
	if got := run("stop", "", nil); !strings.Contains(got, "changed: src/list.ts (checkout: "+worktree+")") {
		t.Fatalf("missing worktree finding or path: %s", got)
	}
	if got := run("stop", "", nil); got != "" {
		t.Fatalf("worktree finding repeated: %s", got)
	}
	drift(t, main)
	if got := run("stop", "", nil); !strings.Contains(got, "billing/invoice/list") {
		t.Fatalf("primary checkout finding suppressed: %s", got)
	}
	cwd, session = t.TempDir(), "outside-checkout"
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	run("post-tool-use", "exec_command", map[string]string{"cmd": "echo updated src/list.ts", "workdir": worktree})
	if got := run("stop", "", nil); !strings.Contains(got, "changed: src/list.ts (checkout: "+worktree+")") {
		t.Fatalf("a session outside FACET projects lost its worktree finding: %s", got)
	}

}
