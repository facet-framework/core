// @facet: delivery/distribution/registry-snapshot
// @facet-role: related

package facet

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// ErrScopedReadBudget indicates that a registry scan exceeded a resource limit.
var ErrScopedReadBudget = errors.New("workspace load limit exceeded")

// scopedReadBudget limits one load, shared across every registry in its tree.
type scopedReadBudget struct {
	Context   context.Context
	Remaining int64
	Entries   int
	sizes     map[string]int64
	used      int64
}

func (r Registry) checkReadBudget() error {
	if r.readBudget == nil || r.readBudget.Context == nil {
		return nil
	}
	return r.readBudget.Context.Err()
}

// ScopedBudget returns a binding function so every registry in a tree can
// share the same limits and cancellation signal.
func (r Registry) ScopedBudget(ctx context.Context, bytes int64, entries int) func(Registry) Registry {
	budget := &scopedReadBudget{Context: ctx, Remaining: bytes, Entries: entries}
	return func(reg Registry) Registry { reg.readBudget = budget; return reg }
}

// ScopedReadUsage reports bytes from distinct paths seen by the current budget.
func (r Registry) ScopedReadUsage() int64 {
	if r.readBudget == nil {
		return 0
	}
	return r.readBudget.used
}

// LoadScopedConfig decodes verified bytes into c without reopening the config
// path. The caller retains the root handle until its readers are done.
func (c *Config) LoadScopedConfig(root *os.Root, data []byte, runningCore string) error {
	if root == nil {
		return fmt.Errorf("a workspace directory handle is required")
	}
	path := ConfigPath(root.Name())
	data = slices.Clone(data)
	pin, err := corePinFromYAML(path, data)
	if err != nil {
		return err
	}
	if pin != nil && !pin.Satisfied(runningCore) {
		return fmt.Errorf("%s requires FACET Core %s, but the reader contains Core %s", path, pin.Core, runningCore)
	}
	cfg := &Config{root: root.Name(), readRoot: root}
	cfg, err = decodeConfig(cfg, path, data, "", nil, true)
	if err != nil {
		return err
	}
	if cfg.SourceViews != nil || len(cfg.SpecSources) > 0 {
		return fmt.Errorf("a scoped registry requires local records and sources")
	}
	*c = *cfg
	return nil
}

// ScopedConfig returns the configuration bound to the registry's directory
// handle. An ordinary registry returns nil.
func (r Registry) ScopedConfig() *Config {
	if r.readRoot == nil {
		return nil
	}
	return r.config
}

func (r Registry) readRelative(path string) (string, error) {
	rel, err := filepath.Rel(r.Root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", &fs.PathError{Op: "scope", Path: path, Err: fs.ErrPermission}
	}
	return rel, nil
}

// ConfigBytes returns the verified input when the registry is scoped.
func (c *Config) ConfigBytes() []byte { return slices.Clone(c.data) }

// OpenReadFile opens a regular file. Scoped registries resolve it through the
// approved directory handle, even while names in the workspace change.
func (r Registry) OpenReadFile(path string) (*os.File, error) {
	if r.readRoot == nil {
		return os.Open(path)
	}
	if err := r.checkReadBudget(); err != nil {
		return nil, err
	}
	rel, err := r.readRelative(path)
	if err != nil {
		return nil, err
	}
	f, err := openScopedFile(r.readRoot, rel)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && info.Mode().IsRegular() {
		return f, nil
	}
	f.Close()
	if err == nil {
		err = &fs.PathError{Op: "open", Path: path, Err: fs.ErrInvalid}
	}
	return nil, err
}

// ReadFile reads through the registry's scoped handle when one was supplied.
func (r Registry) ReadFile(path string) ([]byte, error) {
	if r.readRoot == nil {
		return os.ReadFile(path)
	}
	if path == ConfigPath(r.Root) {
		data := r.config.ConfigBytes()
		return data, r.chargeScopedRead(path, int64(len(data)))
	}
	f, err := r.OpenReadFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if r.readBudget == nil {
		return io.ReadAll(f)
	}
	b := r.readBudget
	limit := min(16<<20, b.Remaining+b.sizes[path])
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		size := int64(len(data))
		if info, statErr := f.Stat(); statErr == nil {
			size = max(size, info.Size())
		}
		return nil, r.chargeScopedRead(path, size)
	}
	return data, errors.Join(err, r.chargeScopedRead(path, int64(len(data))))
}

func (r Registry) chargeScopedRead(path string, size int64) error {
	b := r.readBudget
	if b == nil {
		return nil
	}
	n := max(0, size-b.sizes[path])
	b.used += min(n, (1<<62)-b.used)
	if size > 16<<20 || n > b.Remaining {
		return fmt.Errorf("%w: %s", ErrScopedReadBudget, r.Rel(path))
	}
	b.Remaining -= n
	if b.sizes == nil {
		b.sizes = make(map[string]int64)
	}
	b.sizes[path] = size
	return nil
}

// StatReadPath observes metadata through the approved directory handle.
func (r Registry) StatReadPath(path string) (fs.FileInfo, error) {
	if r.readRoot == nil {
		return os.Stat(path)
	}
	rel, err := r.readRelative(path)
	if err != nil {
		return nil, err
	}
	return r.readRoot.Stat(rel)
}

// WalkReadPath walks through the approved directory handle, passing absolute
// display paths to the callback. Walking follows no directory symlinks.
func (r Registry) WalkReadPath(path string, visit fs.WalkDirFunc) error {
	if r.readRoot == nil {
		return filepath.WalkDir(path, visit)
	}
	rel, err := r.readRelative(path)
	if err != nil {
		return err
	}
	if r.readBudget != nil {
		return r.walkBudgeted(rel, nil, visit)
	}
	return fs.WalkDir(r.readRoot.FS(), filepath.ToSlash(rel), func(name string, entry fs.DirEntry, err error) error {
		if stop := r.checkReadBudget(); stop != nil {
			return stop
		}
		if r.readBudget != nil {
			if r.readBudget.Entries <= 0 {
				return ErrScopedReadBudget
			}
			r.readBudget.Entries--
		}
		return visit(filepath.Join(r.Root, filepath.FromSlash(name)), entry, err)
	})
}

func (r Registry) walkBudgeted(rel string, entry fs.DirEntry, visit fs.WalkDirFunc) error {
	path := filepath.Join(r.Root, rel)
	if err := r.checkReadBudget(); err != nil {
		return err
	}
	if r.readBudget.Entries <= 0 {
		return ErrScopedReadBudget
	}
	r.readBudget.Entries--
	if entry == nil {
		info, err := r.readRoot.Lstat(rel)
		if err != nil {
			return visit(path, nil, err)
		}
		entry = fs.FileInfoToDirEntry(info)
	}
	if err := visit(path, entry, nil); err != nil || !entry.IsDir() {
		if err == fs.SkipDir && entry.IsDir() {
			return nil
		}
		return err
	}
	dir, err := r.readRoot.OpenRoot(rel)
	if err != nil {
		return visit(path, entry, err)
	}
	defer dir.Close()
	file, err := dir.Open(".")
	if err != nil {
		return visit(path, entry, err)
	}
	defer file.Close()
	for {
		children, err := file.ReadDir(128)
		for _, child := range children {
			if err := r.walkBudgeted(filepath.Join(rel, child.Name()), child, visit); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return visit(path, entry, err)
		}
	}
}
