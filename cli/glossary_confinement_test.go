// @facet-ignore-file

package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

// commitAll turns root into a git repository holding everything in it.
func commitAll(t *testing.T, root string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	for _, args := range [][]string{
		{"init", "--initial-branch=main"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "Test"},
		{"add", "-A"},
		{"commit", "-m", "initial"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
}

func TestGlossaryWritesRefuseACommittedLinkOutOfTheWorktree(t *testing.T) {
	outside := t.TempDir()
	victim := filepath.Join(outside, facet.GlossaryName)
	for name, link := range map[string]func(root string) error{
		"glossary file": func(root string) error {
			return os.Symlink(victim, filepath.Join(root, "docs/facets", facet.GlossaryName))
		},
		"records directory": func(root string) error {
			if err := os.Rename(filepath.Join(root, "docs/facets/features"), filepath.Join(outside, "features")); err != nil {
				return err
			}
			if err := os.RemoveAll(filepath.Join(root, "docs/facets")); err != nil {
				return err
			}
			return os.Symlink(outside, filepath.Join(root, "docs/facets"))
		},
	} {
		writeFile(t, victim, categorisedFixture)
		t.Run(name, func(t *testing.T) {
			root := glossaryCLIProject(t)
			if err := link(root); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			commitAll(t, root)
			state := newGlossaryToolState()
			t.Cleanup(state.close)
			_, err := state.glossarySetTool(facet.OpenSet(root), glossarySetInput{
				Branch: "glossary/escape", Term: "Shipper", Definition: "The sender.",
			})
			if !errors.Is(err, facet.ErrGlossaryPath) {
				t.Fatalf("a glossary write through a committed link was not refused: %v", err)
			}
			if data, _ := os.ReadFile(victim); string(data) != categorisedFixture {
				t.Fatalf("the file outside the worktree changed:\n%s", data)
			}
		})
	}
}

func TestGlossaryBranchRefusesAGlossaryOutsideTheRepository(t *testing.T) {
	root := glossaryCLIProject(t)
	commitAll(t, root)
	scratch := t.TempDir()
	writeFile(t, filepath.Join(scratch, "features", "logistics", "booking", "release.yaml"),
		"schema_version: \"0.1\"\nid: logistics/booking/release\nlifecycle: active\n")
	t.Setenv("FACET_RECORDS_DIR", scratch)
	reg := facet.Open(root)
	if !strings.HasPrefix(reg.Rel(reg.GlossaryPath()), "..") {
		t.Fatalf("fixture: the glossary should lie outside the repository, got %s", reg.Rel(reg.GlossaryPath()))
	}
	session, err := facet.OpenGlossaryBranch(reg, "glossary/outside")
	if err == nil {
		session.Close()
	}
	if !errors.Is(err, facet.ErrGlossaryPath) {
		t.Fatalf("a branch session for a glossary outside the repository opened: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(scratch, facet.GlossaryName)); !os.IsNotExist(statErr) {
		t.Fatalf("a glossary was written outside the repository: %v", statErr)
	}
}
