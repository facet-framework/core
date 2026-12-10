package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain removes the directories the binary builders create.
func TestMain(m *testing.M) {
	// Fixtures must not inherit a repository from above the OS temporary root.
	ceiling := os.TempDir()
	if existing := os.Getenv("GIT_CEILING_DIRECTORIES"); existing != "" {
		ceiling += string(os.PathListSeparator) + existing
	}
	if err := os.Setenv("GIT_CEILING_DIRECTORIES", ceiling); err != nil {
		panic(err)
	}
	// Explicit spec fetches record approved origins in the user's
	// configuration directory; the suite keeps its own.
	// A test binary started by a test as a helper shares its parent's.
	config := ""
	if !strings.HasPrefix(filepath.Base(os.Getenv("XDG_CONFIG_HOME")), "facet-cli-config-") {
		dir, err := os.MkdirTemp("", "facet-cli-config-")
		if err != nil {
			panic(err)
		}
		if err := os.Setenv("XDG_CONFIG_HOME", dir); err != nil {
			panic(err)
		}
		config = dir
	}
	code := m.Run()
	if config != "" {
		os.RemoveAll(config)
	}
	for _, bin := range []string{facetBinaryPath, versionedPath} {
		if bin != "" {
			os.RemoveAll(filepath.Dir(bin))
		}
	}
	os.Exit(code)
}
