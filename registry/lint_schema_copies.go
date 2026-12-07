// The schema copies a project keeps in its schema directory are what 'facet
// lint' validates against. 'facet init' installs them once, so after a Core
// upgrade they stay at the version that installed them. This check names each
// copy that differs from what this binary ships, and the refresh below
// rewrites exactly those files. The framework's own root schema directory is
// the canonical source, not a copy, and is never judged or refreshed.
//
// @facet: registry/integrity/schema-copy-drift
// @facet-role: primary
package facet

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	coreschema "github.com/facet-framework/core/schema"
)

// CheckSchemaCopies is the check name of a schema copy that differs from the
// one this binary ships.
const CheckSchemaCopies = "schema-copies"

// CoreVersion is the version of the running facet, named in schema-copies
// findings. The command line sets it once at start-up; it stays empty in a
// process that is not the CLI, and the finding then names no version.
var CoreVersion string

// SchemaCopyHint is the command that refreshes the copies, quoted by the
// finding and shared with the tests.
const SchemaCopyHint = "run 'facet init --schemas' to replace the copies with this version's"

// shippedSchemas returns the schema file name -> bytes this binary ships.
func shippedSchemas() (map[string][]byte, error) {
	entries, err := fs.ReadDir(coreschema.Files, ".")
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := coreschema.Files.ReadFile(e.Name())
		if err != nil {
			return nil, err
		}
		out[e.Name()] = data
	}
	return out, nil
}

// sameJSON reports whether two documents are the same JSON value, whatever
// their formatting. A project's formatter may reflow a copy, and an
// autocrlf checkout changes its line ends; neither changes what the schema
// accepts, so neither is drift. A copy that is not JSON at all differs.
func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(x, y)
}

// SchemaCopyDrift lists, sorted, the schema files in dir that this binary also
// ships and whose content differs: every shipped schema the project has a copy
// of. A file the binary does not ship is not listed, and neither is a shipped
// file the directory lacks: a missing copy is not stale, and Core reads its
// specification schemas from its own embedded copy.
func SchemaCopyDrift(dir string) ([]string, error) {
	shipped, err := shippedSchemas()
	if err != nil {
		return nil, err
	}
	var drifted []string
	for name, want := range shipped {
		have, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if !sameJSON(have, want) {
			drifted = append(drifted, name)
		}
	}
	sort.Strings(drifted)
	return drifted, nil
}

// lintSchemaCopies reports one warning per drifted copy in the registry's
// schema directory. A project without one is the schema check's business.
func lintSchemaCopies(reg Registry, rep *Report) {
	if reg.CanonicalSchemas || !isDir(reg.SchemaDir) {
		return
	}
	drifted, err := SchemaCopyDrift(reg.SchemaDir)
	if err != nil {
		rep.add(Finding{Severity: SeverityWarning, Check: CheckSchemaCopies, Path: reg.Rel(reg.SchemaDir), Message: fmt.Sprintf("schema copies could not be compared: %v", err)})
		return
	}
	version := ""
	if CoreVersion != "" {
		version = " " + CoreVersion
	}
	for _, name := range drifted {
		path := filepath.Join(reg.SchemaDir, name)
		rep.add(Finding{
			Severity: SeverityWarning,
			Check:    CheckSchemaCopies,
			Path:     reg.Rel(path),
			Message:  fmt.Sprintf("%s differs from the copy facet%s ships; it is validated against an older or edited schema", name, version),
			Hint:     SchemaCopyHint,
		})
	}
}

// RefreshSchemaCopies replaces every drifted schema copy in dir with the
// shipped bytes and returns the file names it changed. A copy that is a
// symbolic link is returned in skipped and left alone: replacing it would turn
// the link into a regular file. A replaced file keeps its permission bits.
// Nothing else in dir is touched. With dryRun it only reports. A second run
// changes nothing.
func RefreshSchemaCopies(dir string, dryRun bool) (changed, skipped []string, err error) {
	drifted, err := SchemaCopyDrift(dir)
	if err != nil {
		return nil, nil, err
	}
	shipped, err := shippedSchemas()
	if err != nil {
		return nil, nil, err
	}
	for _, name := range drifted {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return changed, skipped, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			skipped = append(skipped, name)
			continue
		}
		if !dryRun {
			if err := replaceFile(path, shipped[name], info.Mode().Perm()); err != nil {
				return changed, skipped, err
			}
		}
		changed = append(changed, name)
	}
	return changed, skipped, nil
}

// replaceFile writes beside the file and renames over it, so an interrupted
// refresh never leaves half a schema and never writes through a symbolic link.
func replaceFile(dst string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".facet-schema-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, mode)
	}
	if err == nil {
		err = os.Rename(name, dst)
	}
	if err != nil {
		os.Remove(name)
	}
	return err
}
