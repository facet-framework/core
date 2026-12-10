// Where the host keeps what it writes about an installed plugin.
package facet

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The two files the host writes about an installed plugin. A package never
// carries either: VerifyPackage refuses them in a package under check.
const (
	PluginSourceFile = ".source.json"
	PluginGrantsFile = "grants.json"
)

// ErrPluginStateNotRegular means a host state file is a symlink or another
// non-regular entry. The host only ever writes regular files there, so such an
// entry was planted, and following it would read or write somewhere else.
var ErrPluginStateNotRegular = errors.New("plugin: host state is not a regular file")

// PluginStatePath is the one place the host's state file name for plugin id
// under dir lives. Every read, write, preservation and removal goes through
// it.
//
// An installed copy is a directory the host created from a verified package,
// so its state lives inside it. A --dev install is a symlink into a working
// folder the host does not own: anyone who can change that folder could
// otherwise write the user's grant themselves. Its state therefore lives
// beside the link as dir/<id>.<name>, and the folder's own copy of the name
// is never read or written. The grant beside a link carries a name of its own
// (linkGrantsName): legacyLinkGrantsName may hold a copy of the working
// folder's own grants.json and is never read.
func PluginStatePath(dir, id, name string) (string, error) {
	if !validPluginID(id) {
		return "", fmt.Errorf("plugin: %q is not a plugin id", id)
	}
	if name != PluginSourceFile && name != PluginGrantsFile {
		return "", fmt.Errorf("plugin: %q is not host state", name)
	}
	dest := filepath.Join(dir, id)
	if info, err := os.Lstat(dest); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return besideLink(dir, id, name), nil
	}
	return filepath.Join(dest, name), nil
}

// linkGrantsName is the grant file beside a --dev link.
const linkGrantsName = "host-grants.json"

// legacyLinkGrantsName is <id>.grants.json beside a --dev link. Such a file
// may hold a copy of the working folder's grants.json, so its content may
// come from the folder rather than from the user. It is never read, and it is
// deleted whenever the plugin is installed again or removed.
const legacyLinkGrantsName = "grants.json"

func besideLink(dir, id, name string) string {
	if name == PluginGrantsFile {
		name = linkGrantsName
	}
	return filepath.Join(dir, id+"."+name)
}

// ReadPluginState reads one host state file. A missing file is
// os.ErrNotExist; a symlink or other non-regular entry is refused rather than
// followed.
func ReadPluginState(dir, id, name string) ([]byte, error) {
	p, err := PluginStatePath(dir, id, name)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s", ErrPluginStateNotRegular, p)
	}
	return os.ReadFile(p)
}

// WritePluginState replaces one host state file atomically: a reader sees the
// old bytes or the new ones, and a symlink planted at the name is replaced,
// never followed.
func WritePluginState(dir, id, name string, data []byte) error {
	p, err := PluginStatePath(dir, id, name)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".facet-state-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, p)
}

// RemovePluginState deletes one host state file. A missing file is not an
// error.
func RemovePluginState(dir, id, name string) error {
	p, err := PluginStatePath(dir, id, name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// removeLinkState deletes the state files a --dev link keeps beside itself.
// Called whenever the entry at dir/id goes away or is replaced, so a later
// install under the same id never inherits a grant meant for the link.
func removeLinkState(dir, id string) error {
	for _, p := range []string{
		besideLink(dir, id, PluginSourceFile),
		besideLink(dir, id, PluginGrantsFile),
		filepath.Join(dir, id+"."+legacyLinkGrantsName),
	} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// RemovePlugin deletes the plugin installed as id under dir, with its host
// state. The id is checked first, so the target is always a direct child of
// dir: "." or ".." can never name the store or its parent. A --dev link is
// removed as a link; the working folder it points to is left alone.
func RemovePlugin(dir, id string) error {
	if !validPluginID(id) {
		return fmt.Errorf("plugin: %q is not a plugin id", id)
	}
	target := filepath.Join(dir, id)
	if filepath.Dir(target) != filepath.Clean(dir) {
		return fmt.Errorf("plugin: %q is not a plugin id", id)
	}
	if _, err := os.Lstat(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrPluginNotInstalled, id)
		}
		return err
	}
	if err := removeLinkState(dir, id); err != nil {
		return err
	}
	return os.RemoveAll(target)
}
