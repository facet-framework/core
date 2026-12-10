package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/facet-framework/core/registry"
	"github.com/spf13/cobra"
	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// @facet: authoring/guardrails/model-write-guard
// @facet-role: primary
func hookModelWriteReason(cmd *cobra.Command, in hookInput) string {
	switch in.ToolName {
	case "Write", "Edit", "MultiEdit", "apply_patch", "Bash":
	default:
		return ""
	}
	base := in.CWD
	if base == "" {
		base = os.Getenv("CLAUDE_PROJECT_DIR")
	}
	if base == "" {
		base = ResolveRoot(cmd)
	}
	if in.ToolName == "Bash" && in.ToolInput.Workdir != "" {
		base = modelPathAt(base, in.ToolInput.Workdir)
	}

	configs := make(map[string]*facet.Config)
	reasonFor := func(path string) string {
		ext := filepath.Ext(path)
		if ext != ".dmn" && ext != ".bpmn" {
			return ""
		}
		root := repoRootOf(path)
		if root == "" {
			// The plugin also works in projects before Git is initialized.
			for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
				if isRegularFile(facet.ConfigPath(dir)) {
					root = dir
					break
				}
				if filepath.Dir(dir) == dir {
					return ""
				}
			}
		}
		cfg, loaded := configs[root]
		if !loaded {
			cfg, _ = facet.LoadConfigUnresolved(root)
			configs[root] = cfg
		}
		if cfg == nil {
			return ""
		}
		section, directories := cfg.DMN, cfg.DMNDirectories()
		if ext == ".bpmn" {
			section, directories = cfg.BPMN, cfg.BPMNDirectories()
		}
		// An undeclared section makes no claim about where its models are
		// maintained, so it guards nothing.
		if section == nil {
			return ""
		}
		// Each directory carries its own maintenance; the deepest directory
		// that contains the file decides, so a nested directory can differ
		// from the one around it.
		var model *facet.ModelDirectory
		for i := range directories {
			inside, err := filepath.Rel(filepath.Join(root, filepath.FromSlash(directories[i].Path)), path)
			if err != nil || inside == "." || !filepath.IsLocal(inside) {
				continue
			}
			if model == nil || len(directories[i].Path) > len(model.Path) {
				model = &directories[i]
			}
		}
		if model == nil || model.MaintainedBy != facet.ModelMaintainedByModeler {
			return ""
		}
		tool := model.Tool
		if tool == "" {
			tool = "the modeler"
		}
		relative, _ := filepath.Rel(root, path)
		return fmt.Sprintf("%s is maintained in %s; describe the change as a proposal in the ticket instead of editing the file.", filepath.ToSlash(relative), tool)
	}

	switch in.ToolName {
	case "apply_patch":
		for _, path := range patchHookPaths(in.ToolInput.Command) {
			if reason := reasonFor(modelPathAt(base, path)); reason != "" {
				return reason
			}
		}
	case "Bash":
		file, err := syntax.NewParser().Parse(strings.NewReader(in.ToolInput.Command), "")
		if err == nil {
			return shellModelWriteReason(file, base, reasonFor)
		}
	default:
		if in.ToolInput.FilePath != "" {
			return reasonFor(modelPathAt(base, in.ToolInput.FilePath))
		}
	}
	return ""
}

func modelPathAt(base, name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(base, name)
}

// The hook inspects shell syntax without executing any part of the command.
// Paths produced dynamically by expansion or arbitrary scripts are opaque.
func shellModelWriteReason(tree syntax.Node, base string, reasonFor func(string) string) string {
	var reason string
	var restoreDirs []string
	check := func(path string) {
		if reason == "" && path != "" {
			reason = reasonFor(modelPathAt(base, path))
		}
	}
	syntax.Walk(tree, func(node syntax.Node) bool {
		if node == nil {
			restore := restoreDirs[len(restoreDirs)-1]
			restoreDirs = restoreDirs[:len(restoreDirs)-1]
			if restore != "" {
				base = restore
			}
			return true
		}
		if reason != "" {
			return false
		}
		restore := base
		switch n := node.(type) {
		case *syntax.Stmt:
			// Redirections on a compound statement are opened before it runs.
			for _, redir := range n.Redirs {
				switch redir.Op {
				case syntax.RdrOut, syntax.AppOut, syntax.RdrInOut, syntax.DplOut, syntax.ClbOut, syntax.RdrAll, syntax.AppAll:
					check(staticShellWord(redir.Word))
				}
			}
			if !n.Background {
				restore = ""
			}
		case *syntax.CallExpr:
			args := make([]string, 0, len(n.Args))
			for _, word := range n.Args {
				args = append(args, staticShellWord(word))
			}
			if len(args) > 0 {
				if args[0] == "cd" && len(args) == 2 && args[1] != "" && args[1] != "-" {
					base = modelPathAt(base, args[1])
				} else {
					for _, path := range shellWriteOperands(base, args[0], args[1:]) {
						check(path)
					}
				}
			}
			restore = ""
		case *syntax.Subshell, *syntax.CmdSubst, *syntax.ProcSubst:
			// Directory changes in a child shell do not affect its parent.
		case *syntax.FuncDecl:
			return false
		default:
			restore = ""
		}
		restoreDirs = append(restoreDirs, restore)
		return true
	})
	return reason
}

func staticShellWord(word *syntax.Word) string {
	literal := true
	syntax.Walk(word, func(node syntax.Node) bool {
		switch n := node.(type) {
		case nil, *syntax.Word, *syntax.Lit, *syntax.SglQuoted:
			return true
		case *syntax.DblQuoted:
			if !n.Dollar {
				return true
			}
		}
		literal = false
		return false
	})
	if !literal {
		return ""
	}
	values, err := expand.Fields(&expand.Config{}, word)
	if err != nil || len(values) != 1 {
		return ""
	}
	return values[0]
}

func shellWriteOperands(base, command string, args []string) []string {
	command = filepath.Base(command)
	var paths []string
	var inPlace, hasScript bool
	var targetDir string
	var optionsEnded bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case !optionsEnded && arg == "--":
			optionsEnded = true
		case !optionsEnded && strings.HasPrefix(arg, "-") && arg != "-":
			switch {
			case (command == "sed" || command == "perl") &&
				(arg == "--in-place" || strings.HasPrefix(arg, "--in-place=") ||
					(!strings.HasPrefix(arg, "--") && strings.Contains(arg, "i") &&
						!strings.HasPrefix(arg, "-e") && !strings.HasPrefix(arg, "-f"))):
				inPlace = true
				if command == "sed" && arg == "-i" && i+1 < len(args) && args[i+1] == "" {
					i++ // BSD sed accepts an explicit empty backup suffix.
				}
			case (command == "sed" || command == "perl") &&
				slices.Contains([]string{"-e", "-f", "--expression", "--file"}, arg):
				hasScript = true
				i++
			case (command == "sed" || command == "perl") &&
				(strings.HasPrefix(arg, "-e") || strings.HasPrefix(arg, "-f") ||
					strings.HasPrefix(arg, "--expression=") || strings.HasPrefix(arg, "--file=")):
				hasScript = true
			case slices.Contains([]string{"-t", "--target-directory"}, arg) &&
				slices.Contains([]string{"cp", "mv", "install", "ln"}, command) && i+1 < len(args):
				i++
				targetDir = args[i]
			case strings.HasPrefix(arg, "--target-directory="):
				targetDir = strings.TrimPrefix(arg, "--target-directory=")
			case slices.Contains([]string{"-r", "--reference", "-d", "--date", "-t"}, arg) && command == "touch":
				i++
			case slices.Contains([]string{"-r", "--reference", "-s", "--size"}, arg) && command == "truncate":
				i++
			case slices.Contains([]string{"-m", "-o", "-g", "--mode", "--owner", "--group"}, arg) && command == "install":
				i++
			}
		default:
			paths = append(paths, arg)
		}
	}
	switch command {
	case "touch", "tee", "truncate", "rm", "unlink":
		return paths
	case "sed", "perl":
		if !inPlace || len(paths) == 0 {
			return nil
		}
		if !hasScript {
			paths = paths[1:]
		}
		return paths
	case "cp", "mv", "install", "ln":
		if targetDir == "" && len(paths) < 2 {
			return nil
		}
		sources := paths
		destination := targetDir
		if destination == "" {
			sources, destination = paths[:len(paths)-1], paths[len(paths)-1]
		}
		var writes []string
		if command == "mv" {
			writes = append(writes, sources...)
		}
		if destination != "" {
			if targetDir != "" || isDirectoryOnDisk(modelPathAt(base, destination)) {
				for _, source := range sources {
					if source != "" {
						writes = append(writes, filepath.Join(destination, filepath.Base(source)))
					}
				}
			} else {
				writes = append(writes, destination)
			}
		}
		return writes
	case "dd":
		for _, path := range paths {
			if target, ok := strings.CutPrefix(path, "of="); ok {
				return []string{target}
			}
		}
	}
	return nil
}
