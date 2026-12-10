package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestModelWriteGuardThroughHookCommand(t *testing.T) {
	const config = `dmn:
  directory: models/decisions
  maintained_by: modeler
  tool: Example Modeler
bpmn:
  directory: models/processes
  maintained_by: registry
`
	const defaultDMN = "dmn: {}\n"
	const defaultBPMN = "bpmn:\n  tool: Process Modeler\n"
	const labelled = `bpmn:
  tool: Process Modeler
  directories:
    - label: Ordering
      path: models/processes
    - label: Shipping
      path: other/shipping
      tool: Shipping Modeler
    - label: Drafts
      path: models/processes/drafts
      maintained_by: registry
`
	// The nested directory listed first: the deepest directory decides,
	// not the last one listed.
	const nestedFirst = `bpmn:
  tool: Process Modeler
  directories:
    - label: Drafts
      path: models/processes/drafts
      maintained_by: registry
    - label: Ordering
      path: models/processes
`
	tests := []struct {
		name, config, tool, field, value, workdir, path, owner string
	}{
		{name: "Write", config: config, tool: "Write", field: "file_path", value: "models/decisions/a.dmn", path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Edit absolute path from a subdirectory", config: config, tool: "Edit", field: "file_path", value: "@root/models/decisions/nested/a.dmn", workdir: "models", path: "models/decisions/nested/a.dmn", owner: "Example Modeler"},
		{name: "MultiEdit new model", config: config, tool: "MultiEdit", field: "file_path", value: "models/decisions/new/a.dmn", path: "models/decisions/new/a.dmn", owner: "Example Modeler"},
		{name: "apply_patch move destination", config: config, tool: "apply_patch", field: "command", value: "*** Begin Patch\n*** Update File: other/a.dmn\n*** Move to: models/decisions/a.dmn\n*** End Patch", path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Bash quoted redirection after cd", config: config, tool: "Bash", field: "command", value: `cd models && printf x >'decisions/name with spaces.dmn'`, path: "models/decisions/name with spaces.dmn", owner: "Example Modeler"},
		{name: "Bash escaped path", config: config, tool: "Bash", field: "command", value: `touch models/decisions/name\ with\ spaces.dmn`, path: "models/decisions/name with spaces.dmn", owner: "Example Modeler"},
		{name: "Bash concatenated filename", config: config, tool: "Bash", field: "command", value: `touch models/decisions/a."dmn"`, path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Bash here document", config: config, tool: "Bash", field: "command", value: "cat >models/decisions/a.dmn <<'EOF'\n<definitions/>\nEOF", path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Codex command workdir", config: config, tool: "exec_command", field: "cmd", value: `printf x | tee -a a.dmn`, workdir: "models/decisions", path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Bash in-place edit", config: config, tool: "Bash", field: "command", value: `sed -i '' -e 's/x/y/' models/decisions/a.dmn`, path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Bash copy into directory", config: config, tool: "Bash", field: "command", value: `cp other/a.dmn models/decisions`, path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Bash move out of directory", config: config, tool: "Bash", field: "command", value: `mv models/decisions/a.dmn other/a.dmn`, path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Bash dd output", config: config, tool: "Bash", field: "command", value: `dd if=example.txt of=models/decisions/a.dmn`, path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "Bash nested command", config: config, tool: "Bash", field: "command", value: `printf '%s' "$(cd models && touch decisions/a.dmn)"`, path: "models/decisions/a.dmn", owner: "Example Modeler"},
		{name: "registry ownership", config: config, tool: "Write", field: "file_path", value: "models/processes/a.bpmn"},
		{name: "BPMN default ownership", config: defaultBPMN, tool: "Bash", field: "command", value: `touch docs/bpmn/a.bpmn`, path: "docs/bpmn/a.bpmn", owner: "Process Modeler"},
		{name: "DMN declared defaults", config: defaultDMN, tool: "Edit", field: "file_path", value: "rules/a.dmn", path: "rules/a.dmn", owner: "the modeler"},
		{name: "DMN section absent", config: defaultBPMN, tool: "Write", field: "file_path", value: "rules/a.dmn"},
		{name: "BPMN section absent", config: defaultDMN, tool: "Bash", field: "command", value: `touch docs/bpmn/a.bpmn`},
		{name: "no model sections", config: "schema_version: '0.1'\n", tool: "Bash", field: "command", value: `echo x >> rules/a.dmn`},
		{name: "no config", tool: "Write", field: "file_path", value: "docs/bpmn/a.bpmn"},
		{name: "outside configured directory", config: config, tool: "Write", field: "file_path", value: "models/decisions-other/a.dmn"},
		{name: "other extension", config: config, tool: "Write", field: "file_path", value: "models/decisions/a.txt"},
		{name: "Read", config: config, tool: "Read", field: "file_path", value: "models/decisions/a.dmn"},
		{name: "Bash reads and prints path", config: config, tool: "Bash", field: "command", value: `cat < models/decisions/a.dmn; printf '%s' 'touch models/decisions/a.dmn'`},
		{name: "Bash copies out", config: config, tool: "Bash", field: "command", value: `cp models/decisions/a.dmn other/a.dmn`},
		{name: "Bash reads with sed", config: config, tool: "Bash", field: "command", value: `sed -e 's/x/y/' models/decisions/a.dmn`},
		{name: "labelled directory inherits section tool", config: labelled, tool: "Write", field: "file_path", value: "models/processes/a.bpmn", path: "models/processes/a.bpmn", owner: "Process Modeler"},
		{name: "labelled directory overrides tool", config: labelled, tool: "Write", field: "file_path", value: "other/shipping/a.bpmn", path: "other/shipping/a.bpmn", owner: "Shipping Modeler"},
		{name: "nested labelled directory overrides ownership", config: labelled, tool: "Write", field: "file_path", value: "models/processes/drafts/a.bpmn"},
		{name: "nested directory listed first still decides", config: nestedFirst, tool: "Write", field: "file_path", value: "models/processes/drafts/a.bpmn"},
		{name: "outer directory listed last guards its own files", config: nestedFirst, tool: "Write", field: "file_path", value: "models/processes/a.bpmn", path: "models/processes/a.bpmn", owner: "Process Modeler"},
		{name: "outside every labelled directory", config: labelled, tool: "Write", field: "file_path", value: "other/a.bpmn"},
		{name: "Bash cd inside subshell stays local", config: config, tool: "Bash", field: "command", value: `(cd models/decisions && pwd); touch a.dmn`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{".git", "models/decisions", "models/processes", "other"} {
				if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if tc.config != "" {
				writeFile(t, filepath.Join(root, ".facetrc.yaml"), tc.config)
			}
			cwd := root
			input := map[string]string{tc.field: strings.ReplaceAll(tc.value, "@root", filepath.ToSlash(root))}
			if tc.workdir != "" && tc.tool == "exec_command" {
				input["workdir"] = filepath.Join(root, filepath.FromSlash(tc.workdir))
			} else if tc.workdir != "" {
				cwd = filepath.Join(root, filepath.FromSlash(tc.workdir))
			}
			payload, err := json.Marshal(map[string]any{"cwd": cwd, "tool_name": tc.tool, "tool_input": input})
			if err != nil {
				t.Fatal(err)
			}
			cmd := newHookCmd()
			cmd.SetArgs([]string{"pre-tool-use"})
			cmd.SetIn(bytes.NewReader(payload))
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if tc.owner == "" {
				if stdout.Len() != 0 {
					t.Fatalf("unexpected hook output %s", stdout.String())
				}
				return
			}
			var out hookOutput
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatalf("expected deny output, got %q: %v", stdout.String(), err)
			}
			want := tc.path + " is maintained in " + tc.owner + "; describe the change as a proposal in the ticket instead of editing the file."
			if result := out.HookSpecificOutput; result.HookEventName != "PreToolUse" || result.PermissionDecision != "deny" || result.PermissionDecisionReason != want {
				t.Fatalf("got %+v, want PreToolUse denial %q", result, want)
			}
		})
	}
}

func TestModelWriteGuardIsRegisteredForWriteTools(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(cliModuleRoot(t), "hooks", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Command string }
		}
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	var tools []string
	for _, hook := range manifest.Hooks["PreToolUse"] {
		for _, command := range hook.Hooks {
			if strings.Contains(command.Command, "/scripts/commit-gate.sh") {
				tools = append(tools, strings.Split(hook.Matcher, "|")...)
			}
		}
	}
	for _, tool := range []string{"Write", "Edit", "MultiEdit", "Bash", "exec_command", "apply_patch"} {
		if !slices.Contains(tools, tool) {
			t.Errorf("%s does not invoke the PreToolUse write guard", tool)
		}
	}
}
