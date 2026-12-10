// @facet: registry/layout/multi-registry
// @facet-role: related

package facet

import (
	"fmt"
	"path/filepath"

	"github.com/facet-framework/core/internal/safepath"
)

// validateRegistryPaths refuses committed records, schema and sources
// locations that leave the repository: absolute, climbing with "..", or
// reached through a symbolic link that leads outside it. Every consumer of a
// registry reads and writes below these directories, so one location outside
// the checkout would turn a scan, a snapshot or a hook into a read or write
// of whatever it names. A location outside the repository is what the
// environment overrides are for; they are read in single(), not here.
func validateRegistryPaths(cfg *Config) error {
	root := cfg.root
	if root == "" {
		root = "."
	}
	check := func(registry, field, value string) error {
		if value == "" {
			return nil
		}
		inside := safepath.LocalRel(value)
		// A scoped registry resolves every read through its directory handle,
		// which refuses an escaping link by itself.
		if inside && cfg.readRoot == nil {
			inside = safepath.Contained(root, filepath.Join(root, filepath.FromSlash(value)))
		}
		if inside {
			return nil
		}
		return fmt.Errorf("%s%s %q must be a directory inside the repository, relative to its root", registryPathPrefix(registry), field, value)
	}
	paths := func(registry, records, schema string, sources []string) error {
		if err := check(registry, "records", records); err != nil {
			return err
		}
		if err := check(registry, "schema", schema); err != nil {
			return err
		}
		for _, source := range sources {
			if source == "" {
				return fmt.Errorf("%ssources entry must not be empty", registryPathPrefix(registry))
			}
			if err := check(registry, "sources entry", source); err != nil {
				return err
			}
		}
		return nil
	}
	if err := paths("", cfg.Records, cfg.Schema, cfg.Sources); err != nil {
		return err
	}
	for _, name := range cfg.Names() {
		entry := cfg.Registries[name]
		if err := paths(name, entry.Records, entry.Schema, entry.Sources); err != nil {
			return err
		}
	}
	return nil
}

func registryPathPrefix(registry string) string {
	if registry == "" {
		return ""
	}
	return fmt.Sprintf("registry %q: ", registry)
}

// ValidFeatureID reports whether id is a canonical feature id,
// domain/capability/feature, optionally prefixed with a registry name and a
// colon. Every path derived from an id is derived from one that passed this.
func ValidFeatureID(qualified string) bool {
	name, id := SplitID(qualified)
	if name != "" && !validRegistryName(name) {
		return false
	}
	return featureIDPattern.MatchString(id)
}
