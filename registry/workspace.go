// @facet: registry/layout/multi-registry
// @facet-role: related
package facet

import (
	"fmt"
	"os"
	"sort"
)

// WorkspaceMember selects a product checkout and, optionally, a registry there.
// A path of "." includes a registry of the workspace itself.
type WorkspaceMember struct {
	Path     string `yaml:"path"`
	Registry string `yaml:"registry"`
}

// ProductRegistry preserves the local registry name used by source anchors.
type ProductRegistry struct {
	Product  string
	Registry Registry
}

// WorkspaceRegistries resolves only declared members. Each member loads its own
// configuration. Child workspace declarations are not recursively expanded.
func (c *Config) WorkspaceRegistries() ([]ProductRegistry, error) {
	names := make([]string, 0, len(c.Workspace))
	for name := range c.Workspace {
		names = append(names, name)
	}
	sort.Strings(names)
	var products []ProductRegistry
	for _, name := range names {
		member := c.Workspace[name]
		if !validRegistryName(name) {
			return nil, fmt.Errorf("invalid workspace product %q", name)
		}
		cfg := c
		if member.Path != "." {
			root, err := ResolveReadDir(c.root, member.Path)
			if err != nil {
				return nil, fmt.Errorf("product %s (%s): %w", name, member.Path, err)
			}
			if _, err = os.Stat(root); err != nil {
				return nil, fmt.Errorf("product %s (%s): %w", name, member.Path, err)
			}
			cfg, err = LoadConfig(root)
			if err != nil {
				return nil, fmt.Errorf("product %s (%s): %w", name, member.Path, err)
			}
		}
		if len(cfg.Names()) > 1 && member.Registry == "" {
			return nil, fmt.Errorf("product %s (%s): select a registry from %v", name, member.Path, cfg.Names())
		}
		reg, err := cfg.Select(member.Registry)
		if err != nil {
			return nil, fmt.Errorf("product %s (%s): %w", name, member.Path, err)
		}
		if !reg.Adopted() {
			return nil, fmt.Errorf("product %s (%s): no records directory at %s", name, member.Path, reg.RecordsDir)
		}
		products = append(products, ProductRegistry{Product: name, Registry: reg})
	}
	return products, nil
}
