package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/facet-framework/core/cli/scaffold"
	facet "github.com/facet-framework/core/registry"
	"github.com/facet-framework/core/release"
	"github.com/spf13/cobra"
)

// newInitCmd scaffolds FACET into a project from the payload this binary
// carries. It needs no source checkout, no plugin and no network.
//
// @facet: delivery/distribution/project-scaffold
// @facet-role: related
func newInitCmd(identity release.Identity) *cobra.Command {
	var dryRun, force, schemas bool
	cmd := &cobra.Command{
		Use:   "init [DIR]",
		Short: "Scaffold FACET into a project: record layout, schemas, spec, lint suite and CI workflow",
		Long: `Scaffold FACET into a project: the record layout, the JSON schemas, the
specification, the lint suite with its pinned dispatcher, an empty
.facetignore and the CI workflow.

DIR defaults to the repository root (--root, else the git toplevel, else the
current directory). Files the project already has are kept unless --force is
given, so a second run writes nothing. FACET_RECORDS_DIR selects another
record directory than docs/facets.

What needs judgement is left undone and named in the closing report: the
contents of .facetignore and the first record.

--schemas refreshes only the project's copies of the JSON schemas, the ones
'facet lint' validates against and its schema-copies check reports as out of
date after a Core upgrade. It replaces each schema file in the schema
directory of every declared registry whose content differs from the one this
facet ships, prints the files it changed, and touches nothing else: not the
specification, the lint suite, the workflow or the configuration. Files this
facet does not ship stay as they are, and a missing copy is not created (a
plain 'facet init' writes it). It cannot be combined with --force; -n shows
what would change.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := ResolveRoot(cmd)
			if len(args) == 1 {
				root = args[0]
			}
			if schemas {
				if force {
					return errors.New("init: --schemas already replaces every schema copy that differs; --force is for the rest of the scaffold")
				}
				return refreshSchemaCopies(cmd, root, dryRun)
			}
			_, err := scaffold.Run(scaffold.Options{
				Root:       root,
				RecordsDir: os.Getenv("FACET_RECORDS_DIR"),
				DryRun:     dryRun,
				Force:      force,
				Version:    pinnedVersion(identity),
				Out:        cmd.OutOrStdout(),
			})
			var target *scaffold.TargetError
			if errors.As(err, &target) {
				return errors.New("init: " + target.Reason)
			}
			return err
		},
	}
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "print what would be written and write nothing")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "replace files the project already has")
	cmd.Flags().BoolVar(&schemas, "schemas", false, "replace only the project's schema copies that differ from the ones this facet ships")
	return cmd
}

// refreshSchemaCopies replaces the drifted schema copies of every registry the
// project at root declares. Registries that share a schema directory are
// refreshed once.
//
// @facet: registry/integrity/schema-copy-drift
// @facet-role: related
func refreshSchemaCopies(cmd *cobra.Command, root string, dryRun bool) error {
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	cfg, err := facet.LoadConfig(abs)
	if err != nil {
		return fmt.Errorf("init: %w", err)
	}
	out := cmd.OutOrStdout()
	seen := map[string]bool{}
	examined, changed, left := 0, 0, 0
	for _, reg := range cfg.All() {
		if seen[reg.SchemaDir] {
			continue
		}
		seen[reg.SchemaDir] = true
		if reg.CanonicalSchemas {
			fmt.Fprintf(out, "%s holds the canonical schemas, not a copy; nothing to refresh\n", reg.Rel(reg.SchemaDir))
			continue
		}
		info, statErr := os.Stat(reg.SchemaDir)
		if statErr != nil || !info.IsDir() {
			fmt.Fprintf(out, "no schema directory at %s; nothing to refresh (a plain 'facet init' installs it)\n", reg.Rel(reg.SchemaDir))
			continue
		}
		examined++
		files, skipped, err := facet.RefreshSchemaCopies(reg.SchemaDir, dryRun)
		for _, name := range files {
			verb := "replaced"
			if dryRun {
				verb = "would replace"
			}
			fmt.Fprintf(out, "%s %s\n", verb, reg.Rel(filepath.Join(reg.SchemaDir, name)))
			changed++
		}
		for _, name := range skipped {
			left++
			fmt.Fprintf(out, "skipped %s: symlink\n", reg.Rel(filepath.Join(reg.SchemaDir, name)))
		}
		if err != nil {
			return fmt.Errorf("init: %w", err)
		}
	}
	if examined > 0 && changed == 0 && left == 0 {
		fmt.Fprintln(out, "schema copies are already up to date")
	}
	return nil
}

// pinnedVersion is the version a scaffolded dispatcher installs. A release
// build pins itself, so the project's CI runs the version that scaffolded it;
// its build metadata is not part of a release tag. A development build has no
// release to download and keeps the pin the payload carries.
func pinnedVersion(identity release.Identity) string {
	switch identity.Channel {
	case "rc", "stable":
		version, _, _ := strings.Cut(identity.Version, "+")
		return version
	}
	return ""
}
