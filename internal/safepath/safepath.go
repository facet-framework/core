// @facet: registry/integrity/record-validation
// @facet-role: related

// Package safepath reads and checks files below a directory the caller trusts,
// so that a path taken from a checkout, a configuration file or a tool call
// cannot lead outside that directory, through a symbolic link or otherwise.
package safepath

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ErrOutside is a path that names a location outside the directory it was
// resolved against: absolute, climbing with "..", or reached through a
// symbolic link that leaves it.
var ErrOutside = errors.New("path leaves its directory")

// ErrNotRegular is a path that exists but is not a regular file: a directory,
// a symbolic link where none is allowed, a FIFO or a device.
var ErrNotRegular = errors.New("not a regular file")

// ErrTooLarge is a file above the limit the caller set.
var ErrTooLarge = errors.New("file is larger than the read limit")

// LocalRel reports whether p is a relative location that stays inside the
// directory it is joined to: not empty, not absolute in any form, without a
// backslash or NUL, and without any ".." segment, even one that cleaning
// would cancel. "." and "./" segments are allowed. This is the rule the
// repositoryDir definition of schema/facetrc.schema.json states.
func LocalRel(p string) bool {
	if p == "" || strings.ContainsAny(p, "\\\x00") {
		return false
	}
	if filepath.IsAbs(p) || filepath.VolumeName(p) != "" || strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') {
		return false
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == ".." {
			return false
		}
	}
	return true
}

// Rel turns path into a location relative to dir, refusing one outside it
// lexically. It does not look at the file system.
func Rel(dir, p string) (string, error) {
	rel, err := filepath.Rel(dir, p)
	if err != nil || (rel != "." && !filepath.IsLocal(rel)) {
		return "", fmt.Errorf("%w: %s", ErrOutside, p)
	}
	return rel, nil
}

// Contained reports whether p, once every symbolic link in it is resolved as
// far as it exists, still lies inside dir. A path whose tail does not exist
// yet is judged by its nearest existing ancestor.
func Contained(dir, p string) bool {
	root, target := resolveExisting(dir), resolveExisting(p)
	if root == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(root, target)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func resolveExisting(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	for probe := abs; ; {
		if resolved, err := filepath.EvalSymlinks(probe); err == nil {
			rest, relErr := filepath.Rel(probe, abs)
			if relErr != nil {
				return resolved
			}
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return ""
		}
		probe = parent
	}
}

// ReadFile reads the regular file at p, which must lie below dir once every
// symbolic link in either is resolved. Links that stay inside dir, with
// relative or absolute targets, are followed; one that leaves it is refused.
// The resolved file is then opened through an os.Root on the resolved dir, so
// a link swapped in after the check cannot lead outside it either. A FIFO,
// device or directory is refused before it is opened for reading, and a file
// above limit bytes is refused without being read whole. A negative limit
// reads without one.
func ReadFile(dir, p string, limit int64) ([]byte, error) {
	resolvedDir, rel, err := resolveBeneath(dir, p)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(resolvedDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return ReadRootFile(root, rel, limit)
}

// resolveBeneath resolves dir and p and answers p relative to resolved dir,
// refusing a p that lies outside it lexically or once resolved. A missing p
// answers the file system's not-exist error.
func resolveBeneath(dir, p string) (string, string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	absPath, err := filepath.Abs(p)
	if err != nil {
		return "", "", err
	}
	if _, err := Rel(absDir, absPath); err != nil {
		return "", "", err
	}
	resolvedDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return "", "", err
	}
	resolved, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return "", "", err
	}
	rel, err := Rel(resolvedDir, resolved)
	if err != nil || rel == "." {
		return "", "", fmt.Errorf("%w: %s", ErrOutside, p)
	}
	return resolvedDir, rel, nil
}

// ReadRootFile is ReadFile for a root the caller already holds.
func ReadRootFile(root *os.Root, rel string, limit int64) ([]byte, error) {
	name := filepath.FromSlash(rel)
	// Stat before Open: opening a FIFO for reading blocks until a writer
	// appears. The opened file is checked again below, so a swap between the
	// two calls is caught as well.
	info, err := root.Stat(name)
	if err != nil {
		return nil, outsideOr(err)
	}
	if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: rel, Err: ErrNotRegular}
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, outsideOr(err)
	}
	defer f.Close()
	return readOpened(f, rel, limit)
}

// readOpened reads an opened file after checking, on the descriptor, that it
// is regular and within limit.
func readOpened(f *os.File, rel string, limit int64) ([]byte, error) {
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: rel, Err: ErrNotRegular}
	}
	if limit >= 0 && opened.Size() > limit {
		return nil, &fs.PathError{Op: "read", Path: rel, Err: fmt.Errorf("%w (%d bytes)", ErrTooLarge, limit)}
	}
	reader := io.Reader(f)
	if limit >= 0 {
		reader = io.LimitReader(f, limit+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	if limit >= 0 && int64(len(data)) > limit {
		return nil, &fs.PathError{Op: "read", Path: rel, Err: fmt.Errorf("%w (%d bytes)", ErrTooLarge, limit)}
	}
	return data, nil
}

// ReadRegular reads p, already located by a confined lookup, as ReadFile
// reads it but without a directory to stay in: only a regular file, and no
// more than limit bytes.
func ReadRegular(p string, limit int64) ([]byte, error) {
	info, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: p, Err: ErrNotRegular}
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readOpened(f, p, limit)
}

// StatRegular reports whether p is a regular file below dir, resolved the
// way ReadFile resolves it.
func StatRegular(dir, p string) bool {
	resolvedDir, rel, err := resolveBeneath(dir, p)
	if err != nil {
		return false
	}
	root, err := os.OpenRoot(resolvedDir)
	if err != nil {
		return false
	}
	defer root.Close()
	info, err := root.Stat(rel)
	return err == nil && info.Mode().IsRegular()
}

// NoSymlinks refuses rel when any existing component of it below root is a
// symbolic link. Components that do not exist yet are fine: whatever creates
// them creates a directory or file, not a link. Use it where a write must
// stay visible in the tree it was meant for, which a link inside the root
// would still defeat.
func NoSymlinks(root *os.Root, rel string) error {
	rel = filepath.ToSlash(rel)
	if !LocalRel(rel) {
		return fmt.Errorf("%w: %s", ErrOutside, rel)
	}
	parts := strings.Split(path.Clean(rel), "/")
	for i := range parts {
		prefix := strings.Join(parts[:i+1], "/")
		if prefix == "." {
			continue
		}
		info, err := root.Lstat(filepath.FromSlash(prefix))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return outsideOr(err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return &fs.PathError{Op: "write", Path: prefix, Err: fmt.Errorf("%w: a symbolic link", ErrNotRegular)}
		}
	}
	return nil
}

// outsideOr reports an os.Root escape as ErrOutside and passes everything
// else through.
func outsideOr(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && strings.Contains(pathErr.Err.Error(), "escapes") {
		return &fs.PathError{Op: pathErr.Op, Path: pathErr.Path, Err: ErrOutside}
	}
	return err
}
