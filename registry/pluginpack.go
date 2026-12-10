package facet

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func Pack(dir, outPath string) (PackageManifest, error) {

	extra, err := sidecarBinariesIn(dir)
	if err != nil {
		return PackageManifest{}, err
	}
	manifest, err := VerifyPackage(dir, VerifyOptions{SkipSums: true, ExtraAllowed: extra})
	if err != nil {
		return PackageManifest{}, err
	}

	files, err := readPackFiles(dir, manifest, extra)
	if err != nil {
		return PackageManifest{}, err
	}
	sums := make(map[string]string, len(files))
	for name, f := range files {
		sum := sha256.Sum256(f.content)
		sums[name] = hex.EncodeToString(sum[:])
	}

	if manifest.Sidecar != nil {
		manifest.Sidecar.SHA256 = sumsForSidecar(sums, manifest.Sidecar.Bin)
	}

	manifestRaw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return PackageManifest{}, err
	}

	manifestSum := sha256.Sum256(manifestRaw)
	sums["plugin.json"] = hex.EncodeToString(manifestSum[:])

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return PackageManifest{}, err
	}
	out, err := os.Create(outPath)
	if err != nil {
		return PackageManifest{}, err
	}
	defer out.Close()

	zw := zip.NewWriter(out)
	if err := writeZipEntry(zw, "plugin.json", manifestRaw, 0o644); err != nil {
		return PackageManifest{}, err
	}
	if err := writeZipEntry(zw, "SHA256SUMS", []byte(sumsFileBody(sums)), 0o644); err != nil {
		return PackageManifest{}, err
	}
	names := make([]string, 0, len(sums))
	for name := range sums {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if name == "plugin.json" {
			continue // written above, with the measured sidecar sums
		}
		// The bytes that were hashed above, not a second read: what
		// SHA256SUMS names is exactly what the archive carries.
		f := files[name]
		if err := writeZipEntry(zw, name, f.content, f.mode); err != nil {
			return PackageManifest{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return PackageManifest{}, err
	}
	return manifest, nil
}

// PackageIDVersion reads a plugin folder's id and version from its
// plugin.json, for naming the package, without verifying anything — Pack
// verifies. Both must be present; their shape is Pack's to judge.
func PackageIDVersion(dir string) (string, string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return "", "", fmt.Errorf("plugin: %w", err)
	}
	var m struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", "", fmt.Errorf("plugin: plugin.json is not JSON: %w", err)
	}
	if m.ID == "" || m.Version == "" {
		return "", "", fmt.Errorf("plugin: plugin.json names no id or no version")
	}
	return m.ID, m.Version, nil
}

// sidecarBinariesIn names the files at dir's root that are the manifest's
// sidecar built for a platform the schema knows: "<bin>-<os>-<arch>", with
// ".exe" for windows. Only those — anything else at the root stays subject to
// the ordinary allow-list. A manifest without a sidecar names none.
func sidecarBinariesIn(dir string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		// VerifyPackage reports a missing or unreadable manifest itself.
		return nil, nil
	}
	var m struct {
		Sidecar *struct {
			Bin string `json:"bin"`
		} `json:"sidecar"`
	}
	if json.Unmarshal(raw, &m) != nil || m.Sidecar == nil || !validSidecarBin(m.Sidecar.Bin) {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		for _, platform := range sidecarPlatforms {
			if e.Name() == sidecarFileName(m.Sidecar.Bin, platform) {
				out = append(out, e.Name())
			}
		}
	}
	return out, nil
}

// sidecarPlatforms is every "<os>-<arch>" the manifest schema accepts as a
// key of sidecar.sha256 (schema/plugin-manifest.schema.json).
var sidecarPlatforms = []string{
	"linux-amd64", "linux-arm64",
	"darwin-amd64", "darwin-arm64",
	"windows-amd64", "windows-arm64",
}

// sumsForSidecar narrows a full sums map down to the platform => hex map a
// manifest's sidecar.sha256 wants, by reversing sidecarFileName back to the
// platform it was built for.
func sumsForSidecar(sums map[string]string, bin string) map[string]string {
	out := map[string]string{}
	prefix := bin + "-"
	for name, sum := range sums {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		platform := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".exe")
		out[platform] = sum
	}
	return out
}

// packFile is one file read for packing: its bytes, hashed and archived from
// the same read, and its mode.
type packFile struct {
	content []byte
	mode    os.FileMode
}

// readPackFiles reads every allowed file under dir once, through a handle
// anchored at dir. A symlink or other non-regular entry is refused, and the
// anchored open cannot leave dir even if an entry is swapped for a link after
// the walk, so nothing outside the plugin folder reaches the archive.
func readPackFiles(dir string, m PackageManifest, extra []string) (map[string]packFile, error) {
	allow := allowedNames(m)
	for _, name := range extra {
		allow[name] = true
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := map[string]packFile{}
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if rel == "SHA256SUMS" {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%w: %s", ErrPluginEntryNotRegular, rel)
		}
		if !nameAllowed(rel, allow) {
			return fmt.Errorf("%w: %s", ErrPluginEntryOutsideAllowList, rel)
		}
		f, err := readAnchoredRegular(root, rel)
		if err != nil {
			return err
		}
		files[rel] = f
		return nil
	})
	return files, err
}

// readAnchoredRegular reads rel under root only if it is a regular file both
// before and after it is opened.
func readAnchoredRegular(root *os.Root, rel string) (packFile, error) {
	name := filepath.FromSlash(rel)
	before, err := root.Lstat(name)
	if err != nil {
		return packFile{}, err
	}
	if !before.Mode().IsRegular() {
		return packFile{}, fmt.Errorf("%w: %s", ErrPluginEntryNotRegular, rel)
	}
	file, err := root.Open(name)
	if err != nil {
		return packFile{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return packFile{}, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return packFile{}, fmt.Errorf("%w: %s changed while it was read", ErrPluginEntryNotRegular, rel)
	}
	if opened.Size() > pluginPkgMaxFileBytes {
		return packFile{}, fmt.Errorf("plugin: %s exceeds %d bytes", rel, pluginPkgMaxFileBytes)
	}
	content, err := io.ReadAll(io.LimitReader(file, pluginPkgMaxFileBytes+1))
	if err != nil {
		return packFile{}, err
	}
	if int64(len(content)) > pluginPkgMaxFileBytes {
		return packFile{}, fmt.Errorf("plugin: %s exceeds %d bytes", rel, pluginPkgMaxFileBytes)
	}
	return packFile{content: content, mode: opened.Mode()}, nil
}

func sumsFileBody(sums map[string]string) string {
	names := make([]string, 0, len(sums))
	for name := range sums {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, "%s  %s\n", sums[name], name)
	}
	return b.String()
}

func writeZipEntry(zw *zip.Writer, name string, content []byte, mode os.FileMode) error {
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
	hdr.SetMode(mode)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = w.Write(content)
	return err
}
