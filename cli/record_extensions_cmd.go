// @facet: registry/layout/record-extensions
// @facet-role: related
package cli

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/facet-framework/core/registry"
)

func newExtensionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "extensions",
		Short: "Work with record extensions (<stem>.<suffix>.yaml next to a record)",
		Long: `A record can be split into its main record <id>.yaml and extension files
<id>.<suffix>.yaml next to it. The 'extensions' section of .facetrc.yaml says
which fields live in which extension; a field the record schema requires
always stays in the main record, and a field lives in exactly one place.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newExtensionsApplyCmd())
	return cmd
}

func newExtensionsApplyCmd() *cobra.Command {
	var dryRun, asJSON bool
	var registry string
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Move every field to the file the 'extensions' configuration names",
		Long: `Rearranges every feature record so each field lives where .facetrc.yaml
puts it: configured fields move out of the main record into their extension
files, and fields no longer configured move back into the main record. An
extension left with no field is deleted.

Blocks move as text: their comments and block scalars travel with them, and
every line outside a moved block stays as it was. Running it twice changes
nothing the second time. An invalid configuration is refused before anything
is written.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			registries, err := selectRegistries(cmd, registry)
			if err != nil {
				return err
			}
			// A skipped record leaves every other record rearranged, so a skip
			// is collected and reported after the changes, never instead of them.
			var all []facet.ExtensionChange
			var skips []error
			for _, reg := range registries {
				changes, err := facet.ApplyExtensions(reg, dryRun)
				for i := range changes {
					changes[i].Path = reg.Rel(changes[i].Path)
				}
				all = append(all, changes...)
				var skipped *facet.SkippedRecordsError
				if errors.As(err, &skipped) {
					skips = append(skips, err)
					continue
				}
				if err != nil {
					return err
				}
			}
			if err := printExtensionChanges(cmd, all, dryRun, asJSON, len(skips) > 0); err != nil {
				return err
			}
			return errors.Join(skips...)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list the files that would change without writing them")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable output")
	cmd.Flags().StringVar(&registry, "registry", "", "which registry, in a monorepo that declares several")
	return cmd
}

// printExtensionChanges lists every change 'extensions apply' made or, with
// dryRun, would make.
func printExtensionChanges(cmd *cobra.Command, all []facet.ExtensionChange, dryRun, asJSON, skipped bool) error {
	out := cmd.OutOrStdout()
	if asJSON {
		if all == nil {
			all = []facet.ExtensionChange{}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(all)
	}
	if len(all) == 0 {
		if !skipped {
			fmt.Fprintln(out, "Every field is already where the configuration places it.")
		}
		return nil
	}
	verb := ""
	if dryRun {
		verb = "would be "
	}
	for _, c := range all {
		fmt.Fprintf(out, "%s%s  %s\n", verb, c.Action, c.Path)
	}
	return nil
}
