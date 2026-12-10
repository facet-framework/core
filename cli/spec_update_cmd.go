package cli

import (
	"fmt"
	"os"
	"slices"

	"github.com/facet-framework/core/internal/sourceview"
	"github.com/facet-framework/core/internal/spec"
	"github.com/facet-framework/core/registry"
	"github.com/spf13/cobra"
)

// @facet: registry/integrity/spec-pin
// @facet-role: related

func newSpecUpdateCmd() *cobra.Command {
	var only []string
	cmd := &cobra.Command{
		Use:   "update [source...]",
		Short: "Update the specification lock from the configured branches",
		Long: `Updates the specification lock from the configured branches. A successful
fetch approves the source's Git URL for the session-start refresh of this
checkout path. A new clone or worktree is not refreshed at session start
until this command or 'facet spec drift' has run in it.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			root := ResolveRoot(cmd)
			cfg, err := facet.LoadConfigUnresolved(root)
			if err != nil {
				return err
			}
			sources, err := selectSpecSources(cfg.SpecSources, args)
			if err != nil {
				return err
			}
			overrides, err := sourceview.LoadLocalSpecSources(root)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			for id, checkout := range overrides {
				if checkout == "" {
					return fmt.Errorf("spec source %q has an empty local checkout path", id)
				}
			}
			changes, err := spec.Update(cmd.Context(), root, sources, overrides, only)
			if err != nil {
				return err
			}
			advanced := map[string]int{}
			var order []string
			for _, change := range changes {
				if change.Kind == spec.Advanced {
					if advanced[change.Source] == 0 {
						order = append(order, change.Source)
					}
					advanced[change.Source]++
					continue
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s %s:%s [%s]\n", change.Kind, change.Source, change.Address, change.Binding)
			}
			// Commit-only moves are summarised so the cases whose content changed stay readable.
			for _, source := range order {
				noun := "pins"
				if advanced[source] == 1 {
					noun = "pin"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "advanced %s: %d unchanged %s to the follow commit\n", source, advanced[source], noun)
			}
			if len(changes) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no scenario pins changed")
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&only, "only", nil, "update only this <spec-id>#<case> address (repeatable)")
	return cmd
}

func selectSpecSources(sources []spec.Source, args []string) ([]spec.Source, error) {
	if len(args) > 0 {
		for _, id := range args {
			if !slices.ContainsFunc(sources, func(source spec.Source) bool { return source.ID == id }) {
				return nil, fmt.Errorf("spec source %q is not declared", id)
			}
		}
		sources = slices.DeleteFunc(slices.Clone(sources), func(source spec.Source) bool {
			return !slices.Contains(args, source.ID)
		})
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("no spec sources are declared")
	}
	return sources, nil
}

func newSpecCheckLockCmd() *cobra.Command {
	return &cobra.Command{
		Use: "check-lock", Short: "Check record references against the specification lock",
		Hidden: true, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			report, err := facet.LintSpecConformance(ResolveRoot(cmd))
			if err != nil {
				return err
			}
			return emitLintReport(report, false)
		},
	}
}
