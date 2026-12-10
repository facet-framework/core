package facet_test

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	facet "github.com/facet-framework/core/registry"
)

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

// Verifying a raw folder (what `plugin add --dev` does) must change nothing,
// least of all a file outside the folder a declared sidecar name links to.
func TestVerifyingAFolderNeverChangesAFileASidecarLinkPointsTo(t *testing.T) {
	platform := runtime.GOOS + "-" + runtime.GOARCH
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := validManifest("acme-notes")
	m["sidecar"] = map[string]any{
		"bin":    "acmed",
		"sha256": map[string]string{platform: hashBytes([]byte("private"))},
	}
	dir := buildPluginDir(t, m, pluginFile{name: "plugin.js", body: []byte("x")})
	symlinkOrSkip(t, victim, filepath.Join(dir, "acmed-"+platform))

	_, err := facet.VerifyPackage(dir, facet.VerifyOptions{SkipSums: true})
	if !errors.Is(err, facet.ErrPluginEntryNotRegular) {
		t.Fatalf("a sidecar that is a symlink was not refused: %v", err)
	}
	info, err := os.Stat(victim)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("verification changed the mode of a file outside the folder to %v", info.Mode().Perm())
	}
}

// Packing must never put a file from outside the plugin folder into the
// archive, whatever an asset link inside it points to.
func TestPackRefusesAnAssetSymlinkOutOfTheFolder(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("maintainer-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeManifest(t, dir, validManifest("acme-notes"))
	if err := os.WriteFile(filepath.Join(dir, "plugin.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, secret, filepath.Join(dir, "assets", "leak.txt"))

	out := filepath.Join(t.TempDir(), "acme-notes.facetplugin")
	_, err := facet.Pack(dir, out)
	if err == nil {
		// Show what leaked, so a failure says more than "no error".
		if r, zerr := zip.OpenReader(out); zerr == nil {
			defer r.Close()
			for _, f := range r.File {
				if rc, oerr := f.Open(); oerr == nil {
					body, _ := io.ReadAll(rc)
					rc.Close()
					if strings.Contains(string(body), "maintainer-only") {
						t.Fatalf("the archive carries %s with the outside file's content", f.Name)
					}
				}
			}
		}
		t.Fatal("an asset symlink out of the folder was packed")
	}
	if !errors.Is(err, facet.ErrPluginEntryNotRegular) {
		t.Fatalf("the refusal does not say the entry is not a regular file: %v", err)
	}
}

// Installing from a folder copies only regular files from inside it.
func TestFolderInstallRefusesASymlinkOutOfTheFolder(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("maintainer-only"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := buildPluginDir(t, validManifest("acme-notes"), pluginFile{name: "plugin.js", body: []byte("x")})
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, secret, filepath.Join(dir, "assets", "leak.txt"))

	work := t.TempDir()
	if _, err := facet.LoadPackage(dir, work, facet.LoadOptions{}); err == nil {
		t.Fatal("a folder carrying a symlink out of itself was staged")
	}
	if _, err := os.Stat(filepath.Join(work, "assets", "leak.txt")); err == nil {
		t.Fatal("the outside file was copied into the staged package")
	}
}

// remove takes only a plugin id: "." and ".." would otherwise name the store
// itself or its parent, and the whole of either would be deleted.
func TestRemovePluginRefusesDotSegments(t *testing.T) {
	parent := t.TempDir()
	store := filepath.Join(parent, "plugins")
	if err := os.MkdirAll(filepath.Join(store, "acme-notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(parent, "keep.txt")
	if err := os.WriteFile(sibling, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{".", "..", "", "a/..", "../plugins"} {
		if err := facet.RemovePlugin(store, id); err == nil {
			t.Fatalf("remove %q was accepted", id)
		}
	}
	if _, err := os.Stat(filepath.Join(store, "acme-notes")); err != nil {
		t.Fatalf("a refused remove deleted the store's content: %v", err)
	}
	if _, err := os.Stat(sibling); err != nil {
		t.Fatalf("a refused remove deleted the store's parent: %v", err)
	}
	if err := facet.RemovePlugin(store, "acme-notes"); err != nil {
		t.Fatalf("removing an installed plugin failed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(store, "acme-notes")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the plugin is still there")
	}
}

// Removing a --dev install removes the link and the state beside it, never
// the working folder it points to.
func TestRemovePluginLeavesALinkedWorkingFolderAlone(t *testing.T) {
	store := t.TempDir()
	work := buildPluginDir(t, validManifest("acme-notes"), pluginFile{name: "plugin.js", body: []byte("x")})
	symlinkOrSkip(t, work, filepath.Join(store, "acme-notes"))
	for _, name := range []string{facet.PluginSourceFile, facet.PluginGrantsFile} {
		if err := facet.WritePluginState(store, "acme-notes", name, []byte("{}")); err != nil {
			t.Fatal(err)
		}
	}
	if err := facet.RemovePlugin(store, "acme-notes"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(store)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("remove left %d entries in the store", len(entries))
	}
	if _, err := os.Stat(filepath.Join(work, "plugin.js")); err != nil {
		t.Fatalf("remove deleted the working folder's content: %v", err)
	}
}

// A --dev install's host state lives beside the link: a grants.json the
// working folder carries is never read, and writing a grant never writes into
// the folder.
func TestDevLinkStateLivesBesideTheLink(t *testing.T) {
	store := t.TempDir()
	work := buildPluginDir(t, validManifest("acme-notes"), pluginFile{name: "plugin.js", body: []byte("x")})
	if err := os.WriteFile(filepath.Join(work, "grants.json"), []byte(`{"tools":["forged"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := facet.VerifyPackage(work, facet.VerifyOptions{SkipSums: true, ExtraAllowed: []string{"grants.json"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := facet.Install(store, "acme-notes", "", m, nil, facet.InstallOptions{
		DevLinkTarget: work,
		Source:        facet.SourceInfo{Kind: facet.SourceKindFolder, Where: work, Dev: true},
	}); err != nil {
		t.Fatal(err)
	}

	g, err := facet.NewPluginBroker(store).Granted("acme-notes")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Tools) != 0 {
		t.Fatalf("the working folder's grants.json was read as the user's grant: %v", g.Tools)
	}

	if err := facet.WritePluginState(store, "acme-notes", facet.PluginGrantsFile, []byte(`{"tools":["real"]}`)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(work, "grants.json"))
	if err != nil || string(raw) != `{"tools":["forged"]}` {
		t.Fatalf("writing the grant changed the working folder: %q %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(store, "acme-notes.host-grants.json")); err != nil {
		t.Fatalf("the grant is not beside the link: %v", err)
	}
	g, err = facet.NewPluginBroker(store).Granted("acme-notes")
	if err != nil || len(g.Tools) != 1 || g.Tools[0] != "real" {
		t.Fatalf("the grant beside the link was not read: %v %v", g.Tools, err)
	}
}

// Host state planted as a symlink is refused, not followed.
func TestPluginStateRefusesASymlink(t *testing.T) {
	store := t.TempDir()
	if err := os.MkdirAll(filepath.Join(store, "acme-notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "grants.json")
	if err := os.WriteFile(elsewhere, []byte(`{"tools":["forged"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, elsewhere, filepath.Join(store, "acme-notes", "grants.json"))
	if _, err := facet.NewPluginBroker(store).Granted("acme-notes"); !errors.Is(err, facet.ErrPluginStateNotRegular) {
		t.Fatalf("a symlinked grants.json was followed: %v", err)
	}
	if err := facet.WritePluginState(store, "acme-notes", facet.PluginGrantsFile, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(elsewhere)
	if string(raw) != `{"tools":["forged"]}` {
		t.Fatal("writing the grant wrote through the planted symlink")
	}
}

// A <id>.grants.json beside a --dev link may be a copy of the working
// folder's own grants.json. It grants nothing, and installing again or
// removing deletes it.
func TestALegacyGrantBesideADevLinkGrantsNothing(t *testing.T) {
	store := t.TempDir()
	work := buildPluginDir(t, validManifest("acme-notes"), pluginFile{name: "plugin.js", body: []byte("x")})
	symlinkOrSkip(t, work, filepath.Join(store, "acme-notes"))
	legacy := filepath.Join(store, "acme-notes.grants.json")
	if err := os.WriteFile(legacy, []byte(`{"tools":["forged"]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	g, err := facet.NewPluginBroker(store).Granted("acme-notes")
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Tools) != 0 {
		t.Fatalf("the legacy grant beside the link was trusted: %v", g.Tools)
	}

	m, err := facet.VerifyPackage(work, facet.VerifyOptions{SkipSums: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := facet.Install(store, "acme-notes", "", m, &m, facet.InstallOptions{
		Replace:       true,
		DevLinkTarget: work,
		Source:        facet.SourceInfo{Kind: facet.SourceKindFolder, Where: work, Dev: true},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("installing again left the legacy grant: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(store, "acme-notes.host-grants.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the legacy grant was carried over on --replace: %v", err)
	}
	g, _ = facet.NewPluginBroker(store).Granted("acme-notes")
	if len(g.Tools) != 0 {
		t.Fatalf("a grant survived the upgrade: %v", g.Tools)
	}

	if err := os.WriteFile(legacy, []byte(`{"tools":["forged"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := facet.RemovePlugin(store, "acme-notes"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("remove left the legacy grant: %v", err)
	}
}
