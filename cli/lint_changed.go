package cli

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/facet-framework/core/registry"
)

// changedScope is what 'facet lint --changed' judged: the files that moved
// since HEAD, by their path relative to the project root, and the records
// those files bring into scope, each keyed by its registry and id. In a project
// with several registries, two of them may document the same id; a change to
// one product must not report the other's record.
type changedScope struct {
	files map[string]bool
	// gone holds the baseline paths of renamed files. They are no change of
	// their own in the count, but a finding may still name them.
	gone map[string]bool
	ids  map[scopeKey]bool
}

// scopeKey names one record in one registry. Registry is empty in a project
// that declares no registries, just as Finding.Registry is.
type scopeKey struct {
	registry string
	id       string
}

// changedLint lints the working tree and keeps only the findings that belong
// to what changed since HEAD: staged, unstaged and untracked files alike. A
// finding belongs to the change when it is about a changed file, or about a
// record whose file changed (under its new or its old path), that an anchor in
// a changed source file names before or after the change, or that names a
// changed file itself (a verification test, a decision record, a runbook).
// Everything else in the registry is somebody else's work and stays out of the
// output, which is the point: an agent checking its own change must not be
// handed the whole registry's backlog.
//
// @facet: registry/integrity/changed-lint
// @facet-role: primary
func changedLint(root string, opts facet.LintOptions) (facet.Report, changedScope, error) {
	scope := changedScope{files: map[string]bool{}, gone: map[string]bool{}, ids: map[scopeKey]bool{}}
	top := gitToplevel(root)
	if top == "" {
		return facet.Report{}, scope, fmt.Errorf("--changed needs a git repository: there is no HEAD to compare the working tree with in %s", root)
	}
	cs := facet.LoadChangeSet(top, "HEAD")
	switch cs.Baseline.Status {
	case facet.BaselineOK, facet.BaselineMissing:
		// Missing is an unborn branch: every file is new, and all of them are
		// the change.
	default:
		return facet.Report{}, scope, fmt.Errorf("--changed cannot compare the working tree with HEAD: %s", cs.Baseline.Error)
	}

	cfg, err := facet.LoadConfig(root)
	if err != nil {
		return facet.Report{}, scope, err
	}
	registries := cfg.All()
	// git names the top level by its real path; the root may be reached
	// through a symlink. Both are compared in their real form.
	realRoot := root
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		realRoot = resolved
	}
	// relToRoot turns a path git reports, relative to the top level, into a
	// path relative to the project root, or "" when it lies outside.
	relToRoot := func(gitPath string) string {
		real := filepath.Join(top, filepath.FromSlash(gitPath))
		rel, err := filepath.Rel(realRoot, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return ""
		}
		return filepath.ToSlash(rel)
	}
	for _, change := range cs.Files {
		rel := relToRoot(change.Path)
		if rel == "" {
			continue
		}
		scope.files[rel] = true
		oldRel := ""
		if change.OldPath != "" {
			oldRel = relToRoot(change.OldPath)
			if oldRel != "" {
				scope.gone[oldRel] = true
			}
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if key, ok := changedRecordKey(registries, abs); ok {
			scope.ids[key] = true
			// A renamed record leaves its old id behind, and every anchor that
			// still names it now dangles in a file the change did not touch.
			if oldRel != "" {
				if old, ok := changedRecordKey(registries, filepath.Join(root, filepath.FromSlash(oldRel))); ok {
					scope.ids[old] = true
				}
			}
			continue
		}
		// The anchors the file carries now, and the ones it carried at HEAD:
		// a removed anchor or a deleted file changes what its record claims.
		claiming := claimingRegistries(registries, rel)
		if anchors, err := facet.ScanFile(abs); err == nil {
			for _, a := range anchors {
				scope.addAll(claiming, a.ID)
			}
		}
		before := change.Path
		if change.OldPath != "" {
			before = change.OldPath
		}
		if data, err := exec.Command("git", "-C", top, "show", "HEAD:"+before).Output(); err == nil {
			oldClaiming := claiming
			if oldRel != "" {
				oldClaiming = claimingRegistries(registries, oldRel)
			}
			for _, a := range facet.ScanContent(before, data) {
				scope.addAll(oldClaiming, a.ID)
			}
		}
	}

	out := facet.Report{Findings: []facet.Finding{}}
	if len(scope.files) == 0 {
		return out, scope, nil
	}
	scope.addReferencing(root, registries)
	full, err := facet.LintAll(root, opts)
	if err != nil {
		return full, scope, err
	}
	out.Checked = full.Checked
	for _, f := range full.Findings {
		// Info findings ask a person to look at shared use; they owe the change
		// nothing and are left to the full run.
		if f.Severity != facet.SeverityError && f.Severity != facet.SeverityWarning {
			continue
		}
		if scope.covers(root, f) {
			out.Findings = append(out.Findings, f)
		}
	}
	return out, scope, nil
}

// addAll brings id into scope in each of the given registries.
func (s changedScope) addAll(registries []facet.Registry, id string) {
	for _, reg := range registries {
		s.ids[scopeKey{reg.Name, id}] = true
	}
}

// addReferencing brings into scope every record that names a changed path,
// old or new: deleting or moving a test file, a decision record or a runbook
// breaks the record that points at it, although the record file is untouched.
func (s changedScope) addReferencing(root string, registries []facet.Registry) {
	for _, reg := range registries {
		for _, cat := range facet.Categories {
			recs, err := reg.LoadCategory(cat)
			if err != nil {
				continue
			}
			for _, rec := range recs {
				for _, ref := range rec.ReferencedPaths() {
					rel, err := filepath.Rel(root, filepath.Join(reg.Root, filepath.FromSlash(ref)))
					if err != nil {
						continue
					}
					if s.touches(filepath.ToSlash(rel)) {
						s.ids[scopeKey{reg.Name, rec.ID}] = true
						break
					}
				}
			}
		}
	}
}

// touches reports whether a changed path, old or new, is ref or lies inside
// it: a decision record may name a directory.
func (s changedScope) touches(ref string) bool {
	for _, set := range []map[string]bool{s.files, s.gone} {
		if set[ref] {
			return true
		}
		for p := range set {
			if strings.HasPrefix(p, ref+"/") {
				return true
			}
		}
	}
	return false
}

// covers reports whether a finding is about the change. A finding that names
// no registry in a project with several is matched by id in any of them.
func (s changedScope) covers(root string, f facet.Finding) bool {
	if f.ID != "" {
		if s.ids[scopeKey{f.Registry, f.ID}] {
			return true
		}
		if f.Registry == "" {
			for key := range s.ids {
				if key.id == f.ID {
					return true
				}
			}
		}
	}
	if f.Path == "" {
		return false
	}
	path := filepath.FromSlash(f.Path)
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return false
		}
		path = rel
	}
	path = filepath.ToSlash(filepath.Clean(path))
	return s.files[path] || s.gone[path]
}

// claimingRegistries lists the registries whose sources hold a root-relative
// path. A file no registry claims is scanned by none of them; its anchors are
// kept in every registry so that nothing it names can slip out of scope.
func claimingRegistries(registries []facet.Registry, rel string) []facet.Registry {
	var out []facet.Registry
	for _, reg := range registries {
		if reg.Claims(rel) {
			out = append(out, reg)
		}
	}
	if len(out) == 0 {
		return registries
	}
	return out
}

// changedRecordKey names the feature a changed record file holds, by its
// path, together with the registry it belongs to.
func changedRecordKey(registries []facet.Registry, abs string) (scopeKey, bool) {
	if ext := filepath.Ext(abs); ext != ".yaml" && ext != ".yml" {
		return scopeKey{}, false
	}
	// A changed extension file changes the record it extends.
	if main, _, ok := facet.SplitExtensionPath(abs); ok {
		abs = main
	}
	for _, reg := range registries {
		features := reg.CategoryDir("features")
		if within(features, abs) && abs != features {
			return scopeKey{reg.Name, strings.TrimSuffix(reg.IDForPath(abs), ".yml")}, true
		}
	}
	return scopeKey{}, false
}

// within reports whether path lies inside dir or is dir itself.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
