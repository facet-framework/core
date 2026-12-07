package cli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/facet-framework/core/registry"
	"github.com/spf13/cobra"
)

// sourceUnrecorded is the filter value for a scenario that declares no source.
// It is never written to a record; it exists so the listing can be asked for
// exactly the scenarios nobody has classified.
const sourceUnrecorded = "unrecorded"

// newSourcesCmd lists contract scenarios by where their statement came from.
//
// @facet: registry/integrity/scenario-sources
// @facet-role: related
func newSourcesCmd() *cobra.Command {
	var asJSON bool
	var registry string
	var only string

	cmd := &cobra.Command{
		Use:   "sources [<feature>...]",
		Short: "List contract scenarios by where their statement came from",
		Long: `Prints every contract scenario with its 'source' — 'owner' when the feature's
owner stated or confirmed it, 'code-review' when it was read from the code
alone, a dash when nobody recorded it — and the tests that claim to prove it.

The distinction matters because of a failure no other check sees: when one
agent writes the code, the scenario and the test from the same understanding,
all three agree and every check passes, whether or not the behaviour is the
one anybody wanted. A passing test on a 'code-review' scenario shows that the
code does what the code does. Only an 'owner' scenario lets it show more.

Name features to limit the listing: an argument matches a feature id exactly,
or every feature below it when it is a prefix such as 'billing/invoice'. Use
--source code-review to get the scenarios an owner still has to confirm.
Nothing here fails a run: an unconfirmed scenario is an open question, not a
defect.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch only {
			case "", facet.ScenarioSourceOwner, facet.ScenarioSourceCodeReview, sourceUnrecorded:
			default:
				return fmt.Errorf("--source must be %s, %s or %s, got %q",
					facet.ScenarioSourceOwner, facet.ScenarioSourceCodeReview, sourceUnrecorded, only)
			}

			cfg, err := configForCommand(cmd)
			if err != nil {
				return err
			}
			registries := cfg.All()
			if registry != "" {
				reg, err := cfg.Select(registry)
				if err != nil {
					return err
				}
				registries = []facet.Registry{reg}
			}

			all := []facet.ScenarioSource{}
			for _, reg := range registries {
				records, err := reg.LoadFeatures()
				if err != nil {
					return err
				}
				for _, s := range facet.DeclaredScenarioSources(records) {
					if !matchesSource(s.Source, only) || !matchesFeature(s.Feature, args) {
						continue
					}
					s.Path = reg.Rel(s.Path)
					all = append(all, s)
				}
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(all)
			}
			printSources(cmd, all)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the list as JSON")
	cmd.Flags().StringVar(&registry, "registry", "", "only this registry (default: all declared in "+facet.ConfigName+")")
	cmd.Flags().StringVar(&only, "source", "", "only scenarios with this source: owner, code-review or unrecorded")
	return cmd
}

// matchesFeature reports whether a feature id is named by one of the
// arguments, exactly or as a path prefix. No arguments match every feature.
func matchesFeature(id string, names []string) bool {
	if len(names) == 0 {
		return true
	}
	for _, name := range names {
		name = strings.TrimSuffix(name, "/")
		if id == name || strings.HasPrefix(id, name+"/") {
			return true
		}
	}
	return false
}

func matchesSource(source, only string) bool {
	switch only {
	case "":
		return true
	case sourceUnrecorded:
		return source == ""
	default:
		return source == only
	}
}

func printSources(cmd *cobra.Command, entries []facet.ScenarioSource) {
	out := cmd.OutOrStdout()
	if len(entries) == 0 {
		fmt.Fprintln(out, "No contract scenario matches.")
		return
	}

	counts := map[string]int{}
	provenFromCode := 0
	var feature string
	for _, s := range entries {
		if s.Feature != feature {
			feature = s.Feature
			fmt.Fprintf(out, "%s (%s)\n", s.Feature, s.Lifecycle)
		}
		fmt.Fprintf(out, "    %-13s %s\n", dashIfEmpty(s.Source), s.Scenario)
		if len(s.ProvenBy) > 0 {
			tests := append([]string(nil), s.ProvenBy...)
			sort.Strings(tests)
			for _, t := range tests {
				fmt.Fprintf(out, "    %-13s   proven by %s\n", "", t)
			}
		}
		key := s.Source
		if key == "" {
			key = sourceUnrecorded
		}
		counts[key]++
		if s.Source == facet.ScenarioSourceCodeReview && len(s.ProvenBy) > 0 {
			provenFromCode++
		}
	}

	fmt.Fprintf(out, "\n%d scenario(s): %d owner, %d code-review, %d unrecorded\n",
		len(entries), counts[facet.ScenarioSourceOwner], counts[facet.ScenarioSourceCodeReview], counts[sourceUnrecorded])
	if provenFromCode > 0 {
		// Said once, at the end, because it is the reason the listing exists:
		// these tests are green against a statement that was read from the
		// code they test.
		fmt.Fprintf(out, "%d code-review scenario(s) have a test; it shows the code does what the code does until an owner confirms the statement\n", provenFromCode)
	}
}
