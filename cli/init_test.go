package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/facet-framework/core/cli/scaffold"
	"github.com/facet-framework/core/release"
)

func runInit(t *testing.T, identity release.Identity, args ...string) (int, string, string) {
	t.Helper()
	cmd := NewCommand(Options{Identity: &identity})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{"init"}, args...))
	var code int
	stderr := captureStream(t, &os.Stderr, func() { code = Run(cmd) })
	return code, out.String(), stderr
}

func dispatcherPin(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "tools", "facet-lint", "facet"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, `FACET_VERSION="${FACET_VERSION:-`) {
			return line
		}
	}
	t.Fatal("the scaffolded dispatcher has no FACET_VERSION default")
	return ""
}

func TestInitScaffoldsTheNamedDirectoryAndARunAgainKeepsEverything(t *testing.T) {
	dir := t.TempDir()
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("fixture: the target is not empty")
	}
	identity := release.Resolve("dev", "", "", "", "", "")
	code, out, stderr := runInit(t, identity, dir)
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, stderr)
	}
	files, err := scaffold.Payload()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f.Path))); err != nil {
			t.Errorf("%s was not written", f.Path)
		}
	}
	code, out, _ = runInit(t, identity, dir)
	if code != 0 || !strings.Contains(out, "0 file(s) written") {
		t.Fatalf("second run: exit %d\n%s", code, out)
	}
}

func TestADevelopmentBuildKeepsThePayloadsPinAndAReleaseBuildPinsItself(t *testing.T) {
	var payloadPin string
	files, err := scaffold.Payload()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == scaffold.DispatcherCopy {
			for _, line := range strings.Split(string(f.Data), "\n") {
				if strings.HasPrefix(line, `FACET_VERSION="${FACET_VERSION:-`) {
					payloadPin = line
				}
			}
		}
	}
	if payloadPin == "" {
		t.Fatal("fixture: the payload's dispatcher carries no pin")
	}

	dev := t.TempDir()
	if code, out, stderr := runInit(t, release.Resolve("dev", "", "", "", "", ""), dev); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, stderr)
	}
	if got := dispatcherPin(t, dev); got != payloadPin {
		t.Errorf("a development build pinned %s, want the payload's %s", got, payloadPin)
	}

	for _, channel := range []string{"rc", "stable"} {
		rel := t.TempDir()
		version := "0.4.2-rc.3"
		if channel == "stable" {
			version = "0.4.2"
		}
		identity := release.Resolve(version+"+gabcdef123456", "github-facet-framework-core", channel, "", "", "")
		if code, out, stderr := runInit(t, identity, rel); code != 0 {
			t.Fatalf("exit %d\n%s%s", code, out, stderr)
		}
		if got, want := dispatcherPin(t, rel), `FACET_VERSION="${FACET_VERSION:-`+version+`}"`; got != want {
			t.Errorf("a %s build pinned %s, want %s", channel, got, want)
		}
	}
}

func TestInitRefusesATargetThatIsNotADirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := runInit(t, release.Resolve("dev", "", "", "", "", ""), file)
	if code == 0 {
		t.Fatalf("exit 0 for a file target\n%s", out)
	}
	if !strings.Contains(stderr, "facet: init: "+file+" is not a directory") {
		t.Fatalf("stderr does not name the reason: %q", stderr)
	}
}

func TestInitRefusesAnUnknownOptionWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	code, _, stderr := runInit(t, release.Resolve("dev", "", "", "", "", ""), "--dry", dir)
	if code == 0 || !strings.Contains(stderr, "unknown flag") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("an unknown option still wrote into the target")
	}
}

func TestInitDryRunFlagWritesNothing(t *testing.T) {
	dir := t.TempDir()
	code, out, _ := runInit(t, release.Resolve("dev", "", "", "", "", ""), "-n", dir)
	if code != 0 || !strings.Contains(out, "[dry-run] write       .facetignore") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("the dry run wrote into the target")
	}
}

// treeOf lists every file under dir with its content, keyed by relative path.
func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		tree[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestThePluginScriptAndTheBinaryWriteTheSameTree(t *testing.T) {
	binary := facetBinary(t)
	byScript, byBinary := t.TempDir(), t.TempDir()
	env := append(os.Environ(), "FACET_BINARY="+binary, "CLAUDE_PLUGIN_ROOT="+cliModuleRoot(t))

	script := exec.Command("sh", filepath.Join(cliModuleRoot(t), "bin", "facet-init"), byScript)
	script.Env = env
	if out, err := script.CombinedOutput(); err != nil {
		t.Fatalf("bin/facet-init: %v\n%s", err, out)
	}
	direct := exec.Command(binary, "init", byBinary)
	if out, err := direct.CombinedOutput(); err != nil {
		t.Fatalf("facet init: %v\n%s", err, out)
	}

	got, want := treeOf(t, byScript), treeOf(t, byBinary)
	if _, ok := got[".facetrc.yaml"]; !ok {
		t.Fatalf("bin/facet-init wrote no .facetrc.yaml: %v", keysOf(got))
	}
	for path, content := range want {
		other, ok := got[path]
		if !ok {
			t.Errorf("bin/facet-init did not write %s", path)
		} else if other != content {
			t.Errorf("%s differs between bin/facet-init and facet init", path)
		}
	}
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("bin/facet-init wrote %s, which facet init does not", path)
		}
	}
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// The plugin script must run the Core version the plugin pins, not whatever
// `facet` stands first on PATH: an older one writes an older scaffold.
func TestThePluginScriptPinsItsOwnVersionAndIgnoresAnOlderFacetOnPath(t *testing.T) {
	skipUnlessShell(t)
	root := cliModuleRoot(t)
	pinned := regexp.MustCompile(`(?m)^FACET_VERSION="\$\{FACET_VERSION:-([^}]*)\}"$`).
		FindStringSubmatch(mustReadString(t, filepath.Join(root, "bin", "facet")))
	if pinned == nil {
		t.Fatal("bin/facet has no pinned default version")
	}
	data := t.TempDir()
	installFixture(t, data, upstreamDist, pinned[1], "pinned-ran", true)
	// An older Core first on PATH: it answers for itself and would write
	// its own scaffold if it were chosen.
	older := pathStandIn(t, "case \"$1\" in version) echo '{\"product\":\"core\",\"version\":\"0.0.1\"}';; *) echo older-ran;; esac\n")
	env := append(os.Environ(),
		"FACET_REPO=", "FACET_REPOS=", "FACET_BINARY=", "FACET_DEV_BUILD=", "FACET_VERSION=",
		"FACET_RELEASE_TAG=", "GH_TOKEN=", "GITHUB_TOKEN=",
		"FACET_TEST_UNAME_S=Linux", "FACET_TEST_UNAME_M=x86_64",
		"CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+data,
		"FACET_TEST_FIXTURES="+t.TempDir(),
		"PATH="+older+":"+archiveShims(t)+":"+sandboxPath(t))
	// Premise: without the pin the dispatcher does take the older facet.
	premise := exec.Command("sh", filepath.Join(root, "bin", "facet"), "init")
	premise.Env = env
	if out, _ := premise.CombinedOutput(); !strings.Contains(string(out), "older-ran") {
		t.Fatalf("fixture: the older facet is not what an unpinned dispatcher picks, so this proves nothing: %s", out)
	}

	cmd := exec.Command("sh", filepath.Join(root, "bin", "facet-init"), t.TempDir())
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "pinned-ran") || strings.Contains(string(out), "older-ran") {
		t.Fatalf("the pinned version %s must run, and not the older facet on PATH: %v\n%s", pinned[1], err, out)
	}
}

func mustReadString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// twoRegistryProject builds a project with two registries whose schema
// directories hold a stale facetrc schema, plus files a refresh must not touch.
func twoRegistryProject(t *testing.T) (dir string, stale []string, keep map[string]string) {
	t.Helper()
	dir = t.TempDir()
	config := "schema_version: \"0.1\"\nregistries:\n  app:\n    records: apps/app/docs/facets\n  api:\n    records: apps/api/docs/facets\n"
	keep = map[string]string{
		".facetrc.yaml":                        config,
		"tools/facet-lint/facet":               "pinned dispatcher\n",
		".github/workflows/facet-lint.yml":     "tuned workflow\n",
		"apps/app/docs/facets/own.schema.json": "{\"title\": \"own\"}\n",
	}
	for _, app := range []string{"app", "api"} {
		path := "apps/" + app + "/docs/facets/schema/facetrc.schema.json"
		stale = append(stale, path)
		keep[path] = ""
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(`{"title": "rc.1"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range keep {
		if content == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, stale, keep
}

func TestInitSchemasRefreshesEveryRegistrysCopiesAndNothingElse(t *testing.T) {
	dir, stale, keep := twoRegistryProject(t)
	identity := release.Resolve("dev", "", "", "", "", "")

	code, out, stderr := runInit(t, identity, "--schemas", dir)
	if code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out, stderr)
	}
	shipped, err := os.ReadFile(filepath.Join("..", "schema", "facetrc.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range stale {
		if data, _ := os.ReadFile(filepath.Join(dir, path)); string(data) != string(shipped) {
			t.Errorf("%s was not refreshed", path)
		}
		if !strings.Contains(out, "replaced "+path) {
			t.Errorf("the report must name %s, got\n%s", path, out)
		}
	}
	for path, content := range keep {
		if content == "" {
			continue
		}
		if data, _ := os.ReadFile(filepath.Join(dir, path)); string(data) != content {
			t.Errorf("%s must stay untouched, now %q", path, data)
		}
	}
	for _, path := range []string{"docs/framework/FACET.md", "apps/app/docs/facets/framework/FACET.md", "apps/app/docs/facets/features"} {
		if _, err := os.Stat(filepath.Join(dir, path)); err == nil {
			t.Errorf("--schemas must not scaffold %s", path)
		}
	}

	code, out, _ = runInit(t, identity, "--schemas", dir)
	if code != 0 || !strings.Contains(out, "already up to date") || strings.Contains(out, "replaced") {
		t.Fatalf("second run must change nothing: exit %d\n%s", code, out)
	}
}

func TestInitSchemasDryRunWritesNothingAndForceIsRefused(t *testing.T) {
	dir, stale, _ := twoRegistryProject(t)
	identity := release.Resolve("dev", "", "", "", "", "")

	code, out, stderr := runInit(t, identity, "--schemas", "-n", dir)
	if code != 0 || !strings.Contains(out, "would replace "+stale[0]) {
		t.Fatalf("exit %d\n%s%s", code, out, stderr)
	}
	for _, path := range stale {
		if data, _ := os.ReadFile(filepath.Join(dir, path)); string(data) != `{"title": "rc.1"}` {
			t.Errorf("a dry run changed %s", path)
		}
	}
	if code, _, stderr = runInit(t, identity, "--schemas", "--force", dir); code == 0 || !strings.Contains(stderr, "--schemas") {
		t.Fatalf("--force with --schemas must be refused, exit %d\n%s", code, stderr)
	}
}

func TestInitSchemasLeavesCanonicalSchemasAloneAndSaysSo(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "schema"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"facet.schema.json", "facetrc.schema.json"} {
		if err := os.WriteFile(filepath.Join(dir, "schema", name), []byte(`{"title": "edit"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	identity := release.Resolve("dev", "", "", "", "", "")
	code, out, stderr := runInit(t, identity, "--schemas", dir)
	if code != 0 || !strings.Contains(out, "canonical schemas, not a copy") || strings.Contains(out, "up to date") {
		t.Fatalf("exit %d\n%s%s", code, out, stderr)
	}
	for _, name := range []string{"facet.schema.json", "facetrc.schema.json"} {
		if data, _ := os.ReadFile(filepath.Join(dir, "schema", name)); string(data) != `{"title": "edit"}` {
			t.Errorf("%s was written", name)
		}
	}
}

func TestInitSchemasWithoutASchemaDirectoryDoesNotClaimUpToDate(t *testing.T) {
	dir := t.TempDir()
	identity := release.Resolve("dev", "", "", "", "", "")
	code, out, stderr := runInit(t, identity, "--schemas", dir)
	if code != 0 || !strings.Contains(out, "no schema directory") || strings.Contains(out, "up to date") {
		t.Fatalf("exit %d\n%s%s", code, out, stderr)
	}
}
