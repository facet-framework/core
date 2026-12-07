// @facet: delivery/distribution/core-updates
// @facet-role: primary
package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/facet-framework/core/internal/coreupdate"
	"github.com/facet-framework/core/registry"
	"github.com/facet-framework/core/release"
	"github.com/spf13/cobra"
)

func newUpdateCmd(identity release.Identity) *cobra.Command {
	return markPinExempt(&cobra.Command{
		Use:   "update",
		Short: "Check GitHub for a newer FACET Core release and offer installation steps",
		Long:  "Check GitHub for a newer FACET Core release for this platform. Shows the release and the installation route for the current executable.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
			defer cancel()
			version, err := coreupdate.Check(ctx, identity.Version)
			if err != nil {
				return fmt.Errorf("check for FACET Core updates: %w", err)
			}
			out := cmd.OutOrStdout()
			if version == "" {
				_, err := fmt.Fprintf(out, "No newer FACET Core release found for %s.\n", identity.Version)
				return err
			}
			fmt.Fprintf(out, "FACET Core %s is available (running %s).\n%s\n", version, identity.Version, coreupdate.ReleasePage+"v"+version)
			if pin, err := facet.ReadCorePin(ResolveRoot(cmd)); err != nil {
				fmt.Fprintln(out, err)
			} else if pin != nil && !pin.Satisfied(version) {
				fmt.Fprintln(out, coreUpdatePinNotice(*pin, version))
			}
			switch install := release.CurrentInstall(); install.Origin {
			case release.OriginNPM:
				fmt.Fprintf(out, "Check npm availability with 'npm view facet-framework@%s version'. Update through the same package manager and installation scope.\n", version)
			case release.OriginFacetCache:
				if command := coreCacheUpdateCommand(install.Path, version); command != "" {
					fmt.Fprintf(out, "From a checkout of the FACET plugin, run this in a POSIX shell to install and select the verified release:\n  %s\n", command)
					fmt.Fprintln(out, "An existing link made by 'facet setup link' to this cache follows the selected release.")
					break
				}
				fallthrough
			default:
				fmt.Fprintln(out, "Download the archive for your platform and checksums.txt from that release. Verify its SHA-256, then install it using the same method as your current executable.")
			}
			return nil
		},
	}, pinExemptSelf)
}

func coreUpdatePinNotice(pin facet.CorePin, version string) string {
	if base, _, exactBuild := strings.Cut(pin.Core, "+"); exactBuild && base == version {
		return fmt.Sprintf("This project requires the exact Core build %s. Check the release binary with 'facet version' before using it here.", pin.Core)
	}
	return fmt.Sprintf("This project requires Core %s. Update requires.core before using %s here.", pin.Core, version)
}

// The executable has already been resolved through any selected or PATH
// symlink. Recover the actual cache base, including a host's plugin data dir.
func coreCacheUpdateCommand(executable, version string) string {
	versionDir := filepath.Dir(executable)
	platformDir := filepath.Dir(versionDir)
	distributionDir := filepath.Dir(platformDir)
	coreDir := filepath.Dir(distributionDir)
	distDir := filepath.Dir(coreDir)
	if filepath.Base(coreDir) != "core" || filepath.Base(distDir) != "dist" {
		return ""
	}
	// Always quote this path. Shell metacharacters can appear in cache names.
	base := strings.ReplaceAll(filepath.Dir(distDir), "'", `'\''`)
	return fmt.Sprintf("CLAUDE_PLUGIN_DATA='%s' FACET_BINARY= FACET_DEV_BUILD= FACET_RELEASE_TAG= FACET_CACHE_ONLY=1 FACET_VERSION=%s FACET_REPOS=%s ./bin/facet version",
		base, version, coreupdate.Repository)
}

func maybeCheckCoreUpdate(cmd *cobra.Command, cfg *facet.Config, identity release.Identity) {
	interval := cfg.Updates.CheckInterval()
	jsonOutput, _ := cmd.Flags().GetBool("json")
	if interval == 0 || jsonOutput || !isInteractive(cmd.InOrStdin()) ||
		os.Getenv("CI") != "" || os.Getenv("FACET_NO_UPDATE_CHECK") != "" ||
		identity.Channel == "dev" || strings.HasPrefix(identity.Distribution, "source") {
		return
	}
	if pin, err := facet.ReadCorePin(ResolveRoot(cmd)); err != nil || pin != nil {
		return
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 1500*time.Millisecond)
	defer cancel()
	due, err := coreupdate.ClaimCheck(ctx, filepath.Join(cache, "facet", "core", "update-check"), interval)
	if err != nil || !due {
		return
	}
	if version, err := coreupdate.Check(ctx, identity.Version); err == nil && version != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "FACET Core %s is available. Run 'facet update' for details.\n", version)
	}
}
