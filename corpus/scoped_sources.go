// @facet: delivery/distribution/registry-snapshot
// @facet-role: related

package corpus

import (
	"bytes"
	"errors"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	gitignore "github.com/boyter/gocodewalker/go-gitignore"
	facet "github.com/facet-framework/core/registry"
)

// Discover candidates and read ignore rules through the same rooted registry
// as the corpus. External Git configuration and filters are outside this scope.
func scopedSourceFiles(reg facet.Registry, found func(int, string)) ([]string, error) {
	roots := reg.Sources
	if len(roots) == 0 {
		roots = []string{"."}
	}
	var files []string
	seen := map[string]bool{}
	for _, source := range roots {
		if !filepath.IsLocal(source) {
			return nil, &fs.PathError{Op: "scan", Path: source, Err: fs.ErrPermission}
		}
		root := filepath.Join(reg.Root, source)
		active := []gitignore.GitIgnore(nil)
		dir := reg.Root
		relative, err := filepath.Rel(reg.Root, root)
		if err != nil {
			return nil, err
		}
		for _, name := range strings.Split(relative, string(filepath.Separator)) {
			if dir == root {
				break
			}
			active, err = scopedDirectoryRules(reg, dir, active)
			if err != nil {
				return nil, err
			}
			dir = filepath.Join(dir, name)
		}
		rules := map[string][]gitignore.GitIgnore{filepath.Dir(root): active}
		err = reg.WalkReadPath(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				if path == root && errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if path != root {
				if entry.Name() == ".git" || entry.Name() == ".hg" || entry.Name() == ".svn" {
					if entry.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				if scopedIgnored(rules[filepath.Dir(path)], path, entry.IsDir()) {
					if entry.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
			}
			if entry.IsDir() {
				active, err := scopedDirectoryRules(reg, path, rules[filepath.Dir(path)])
				if err == nil {
					rules[path] = active
				}
				return err
			}
			if !entry.Type().IsRegular() || seen[path] {
				return nil
			}
			seen[path] = true
			files = append(files, path)
			found(len(files), path)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	return files, nil
}

func scopedDirectoryRules(reg facet.Registry, path string, inherited []gitignore.GitIgnore) ([]gitignore.GitIgnore, error) {
	rules := append([]gitignore.GitIgnore(nil), inherited...)
	for _, name := range []string{".gitignore", ".ignore", facet.IgnoreFile} {
		raw, err := reg.ReadFile(filepath.Join(path, name))
		if err == nil {
			rules = append(rules, gitignore.New(bytes.NewReader(raw), path, func(gitignore.Error) bool { return true }))
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return rules, nil
}

func scopedIgnored(rules []gitignore.GitIgnore, path string, isDir bool) bool {
	ignored := false
	for _, rule := range rules {
		if match := rule.Absolute(path, isDir); match != nil {
			ignored = match.Ignore()
		}
	}
	return ignored
}

// MeasureScoped counts the files selected for a scoped load without reading
// their contents. Ignore files are read through the caller's scan budget.
func (*Corpus) MeasureScoped(reg facet.Registry, files map[string]int64) error {
	records, err := recordPaths(reg)
	if err != nil {
		return err
	}
	sources, err := scopedSourceFiles(reg, func(int, string) {})
	if err != nil {
		return err
	}
	for _, path := range append(append(records, sources...), facet.ConfigPath(reg.Root), reg.TaxonomyPath(), reg.GlossaryPath()) {
		if _, ok := files[path]; ok {
			continue
		}
		info, err := reg.StatReadPath(path)
		if err == nil && info.Mode().IsRegular() {
			files[path] = info.Size()
		}
	}
	return nil
}
