// @facet: registry/layout/surface-reference-tokens
// @facet-role: primary
package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/facet-framework/core/registry"
	"github.com/spf13/cobra"
)

// newSurfaceRefCmd groups the commands that manage opaque data-facet-ref
// tokens and their private mapping.
func newSurfaceRefCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "surface-ref",
		Short: "Create opaque data-facet-ref tokens and their private mapping entries",
	}
	var registry string
	var asJSON bool
	create := &cobra.Command{
		Use:   "new <[registry:]feature-id[#scenario-id[,scenario-id…]]>",
		Short: "Add a fresh opaque token for a feature and its scenarios to the private mapping",
		Long: `Checks that the target names a feature record of the selected registry and
only scenarios its contract.scenarios declares, draws a random 128-bit token,
adds it to surface-refs.json in that registry's records directory and prints
it. The file is created when it is absent; existing entries stay as written.

Each call issues a new token, also for a target that already has one. Put the
token on the element as data-facet-ref="fref_…" and keep surface-refs.json,
like the records, out of public source and build output.

In a project with several registries, the registry is taken from --registry,
from the target's prefix, or from the one registry that has the feature.`,
		Example: `  facet surface-ref new workspace/search/palette#open-from-keyboard
  facet surface-ref new web:workspace/search/palette#open-from-keyboard,search-records --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := configForCommand(cmd)
			if err != nil {
				return err
			}
			target := strings.TrimSpace(args[0])
			reg, err := surfaceRefRegistry(cfg, registry, target)
			if err != nil {
				return err
			}
			entry, err := reg.AddSurfaceRef(target, nil)
			if err != nil {
				return err
			}
			if asJSON {
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(entry)
			}
			fmt.Fprintln(cmd.OutOrStdout(), entry.Token)
			fmt.Fprintf(cmd.ErrOrStderr(), "added %s → %s to %s\n", entry.Token, entry.Target, entry.Mapping)
			return nil
		},
	}
	create.Flags().StringVar(&registry, "registry", "", "registry whose mapping receives the token, in a project that declares several")
	create.Flags().BoolVar(&asJSON, "json", false, "emit the token, target, registry and mapping file as JSON")
	cmd.AddCommand(create)
	return cmd
}

// surfaceRefRegistry selects the registry whose mapping receives a token. A
// project without declared registries has exactly one; otherwise --registry
// and the target's prefix must agree, and without either the feature id has
// to be unique across the registries.
func surfaceRefRegistry(cfg *facet.Config, flag, target string) (facet.Registry, error) {
	prefix := ""
	if before, _, found := strings.Cut(strings.SplitN(target, "#", 2)[0], ":"); found {
		prefix = before
	}
	if flag != "" && prefix != "" && flag != prefix {
		return facet.Registry{}, fmt.Errorf("--registry %q and the target's prefix %q disagree", flag, prefix)
	}
	if flag != "" {
		return cfg.Select(flag)
	}
	if prefix != "" {
		return cfg.Select(prefix)
	}
	if !cfg.MultiRegistry() {
		return cfg.Select("")
	}
	id := strings.SplitN(target, "#", 2)[0]
	var owners []facet.Registry
	for _, reg := range cfg.All() {
		features, err := reg.LoadFeatures()
		if err != nil {
			return facet.Registry{}, err
		}
		for _, rec := range features {
			if rec.ID == id {
				owners = append(owners, reg)
				break
			}
		}
	}
	switch len(owners) {
	case 1:
		return owners[0], nil
	case 0:
		return facet.Registry{}, fmt.Errorf("no registry has a record for %q — declared: %s", id, strings.Join(cfg.Names(), ", "))
	default:
		names := make([]string, len(owners))
		for i, reg := range owners {
			names[i] = reg.Name
		}
		return facet.Registry{}, fmt.Errorf("%q has a record in several registries (%s); name one with --registry", id, strings.Join(names, ", "))
	}
}
