package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/facet-framework/core/registry"
)

func TestCoreUpdateOfferSelectsTheRunningInstallCache(t *testing.T) {
	skipUnlessShell(t)
	const oldVersion, newVersion = "1.2.3", "1.2.4"
	data := filepath.Join(t.TempDir(), "cache's folder; keep")
	old := installFixture(t, data, upstreamDist, oldVersion, "old-cache-binary", true)
	installFixture(t, data, upstreamDist, newVersion, "new-cache-binary", true)
	sameVersionOnPath := pathStandIn(t, `if [ "$1" = version ] && [ "$2" = --json ]; then
  echo '{"product":"core","version":"1.2.4"}'
else
  echo binary-installed-elsewhere
fi
`)
	oldExe := filepath.Join(old, "facet")
	command := coreCacheUpdateCommand(oldExe, newVersion)
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = cliModuleRoot(t)
	env := offlineEnv(t, filepath.Join(t.TempDir(), "unrelated-cache"))
	env[len(env)-1] = "PATH=" + sameVersionOnPath + ":" + strings.TrimPrefix(env[len(env)-1], "PATH=")
	cmd.Env = append(cmd.Environ(), env...)
	cmd.Env = append(cmd.Env,
		"FACET_BINARY="+oldExe, "FACET_DEV_BUILD=1", "FACET_RELEASE_TAG=v9.9.9",
		"FACET_TEST_UNAME_S=Linux", "FACET_TEST_UNAME_M=x86_64")
	if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "new-cache-binary" {
		t.Fatalf("using the offered command: %v\n%s", err, out)
	}
	selected := filepath.Join(data, "dist", "core", "selected", "facet")
	if out, err := os.ReadFile(selected); err != nil || string(out) != string(stubScript("new-cache-binary")) {
		t.Fatalf("selected binary %q = %s, %v", selected, out, err)
	}
}

func TestCoreUpdateNoticeDistinguishesVersionAndBuildPins(t *testing.T) {
	pin := facet.CorePin{Core: "1.2.3+gdeadbeefcafe"}
	if got := coreUpdatePinNotice(pin, "1.2.3"); !strings.Contains(got, "Check the release binary") || strings.Contains(got, "Update requires.core") {
		t.Errorf("same version with an exact build pin: %s", got)
	}
	if got := coreUpdatePinNotice(pin, "1.2.4"); !strings.Contains(got, "Update requires.core") {
		t.Errorf("conflicting pin: %s", got)
	}
}
