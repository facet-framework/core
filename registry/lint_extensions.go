// @facet: registry/layout/record-extensions
// @facet-role: related
package facet

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/facet-framework/core/internal/yamlguard"
)

// lintRecordExtensions reports an invalid 'extensions' configuration, every
// extension file that does not fit it, and every configured field still found
// in a main record. All findings are errors: a field lives in exactly one
// place, and the configuration says which.
func lintRecordExtensions(reg Registry, rep *Report, features []Record) error {
	for _, problem := range reg.ValidateExtensions() {
		rep.add(Finding{
			Severity: SeverityError, Check: CheckRecordExtensions,
			Path:    reg.Rel(ConfigPath(reg.Root)),
			Message: "invalid 'extensions' configuration: " + problem,
			Hint:    "fix the 'extensions' section of " + ConfigName,
		})
	}

	for _, category := range Categories {
		dir := reg.CategoryDir(category)
		if info, err := reg.StatReadPath(dir); err != nil || !info.IsDir() {
			continue
		}
		var files []string
		err := reg.WalkReadPath(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if _, _, ok := SplitExtensionPath(path); ok {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return err
		}
		sort.Strings(files)
		for _, path := range files {
			mainPath, suffix, _ := SplitExtensionPath(path)
			lintExtensionFile(reg, rep, path, mainPath, suffix, reg.ReadFile)
		}
	}

	for _, rec := range features {
		lintMisplacedFields(reg, rep, rec)
	}
	return nil
}

// lintMisplacedFields reports a field the configuration places in an
// extension that is still written in the main record.
func lintMisplacedFields(reg Registry, rep *Report, rec Record) {
	if len(reg.Extensions) == 0 {
		return
	}
	main := rec.MainFields()
	keys := make([]string, 0, len(main))
	for k := range main {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		suffix := reg.Extensions.Placement(FieldPath{Name: key})
		if suffix == "" {
			continue
		}
		target := ExtensionPath(rec.Path, suffix)
		rep.add(Finding{
			Severity: SeverityError, Check: CheckRecordExtensions,
			Path: reg.Rel(rec.Path), ID: rec.ID,
			Message: fmt.Sprintf("field %q belongs in the %q extension, not in the main record", key, suffix),
			Hint:    fmt.Sprintf("move it to %s (facet extensions apply does this for every record)", reg.Rel(target)),
		})
	}
	contract, _ := main["contract"].(map[string]any)
	list, _ := contract["scenarios"].([]any)
	reported := map[string]bool{}
	for _, item := range list {
		s, _ := item.(map[string]any)
		id, _ := s["id"].(string)
		props := make([]string, 0, len(s))
		for k := range s {
			props = append(props, k)
		}
		sort.Strings(props)
		for _, prop := range props {
			suffix := reg.Extensions.Placement(FieldPath{Scenario: true, Name: prop})
			if suffix == "" || reported[id+"\x00"+prop] {
				continue
			}
			reported[id+"\x00"+prop] = true
			rep.add(Finding{
				Severity: SeverityError, Check: CheckRecordExtensions,
				Path: reg.Rel(rec.Path), ID: rec.ID,
				Message: fmt.Sprintf("scenario %q: field %q belongs in the %q extension, not in the main record", id, prop, suffix),
				Hint:    fmt.Sprintf("move it to %s (facet extensions apply does this for every record)", reg.Rel(ExtensionPath(rec.Path, suffix))),
			})
		}
	}
}

// lintExtensionFile checks one extension file against the configuration and
// the main record it extends.
func lintExtensionFile(reg Registry, rep *Report, path, mainPath, suffix string, read func(string) ([]byte, error)) {
	rel := reg.Rel(path)
	add := func(message, hint string) {
		rep.add(Finding{Severity: SeverityError, Check: CheckRecordExtensions, Path: rel, Message: message, Hint: hint})
	}
	if !reg.Extensions.Declares(suffix) {
		declared := "none"
		if s := reg.Extensions.Suffixes(); len(s) > 0 {
			declared = fmt.Sprint(s)
		}
		add(fmt.Sprintf("%q is not a declared record extension, so this file is neither a record nor an extension (declared: %s)", suffix, declared),
			"declare the suffix under 'extensions' in "+ConfigName+", or rename the file")
		return
	}
	mainData, err := read(mainPath)
	if err != nil {
		add(fmt.Sprintf("extension without a main record: %s does not exist", reg.Rel(mainPath)),
			"move the extension next to its record, or delete it")
		return
	}
	data, err := read(path)
	if err != nil {
		add(fmt.Sprintf("extension could not be read: %v", err), "")
		return
	}
	var ext map[string]any
	if err := yamlguard.Unmarshal(data, &ext); err != nil {
		add(fmt.Sprintf("extension could not be parsed: %v", err), "")
		return
	}
	var main map[string]any
	_ = yamlguard.Unmarshal(mainData, &main)
	mainID, _ := main["id"].(string)
	if extends, _ := ext["extends"].(string); extends != mainID {
		add(fmt.Sprintf("extends is %q but the main record %s has id %q", extends, reg.Rel(mainPath), mainID),
			fmt.Sprintf("set 'extends: %s'", mainID))
	}

	keys := make([]string, 0, len(ext))
	for k := range ext {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if extensionMeta[key] {
			continue
		}
		if key == "contract" {
			lintExtensionScenarios(reg, suffix, ext[key], main, add)
			continue
		}
		if owner := reg.Extensions.Placement(FieldPath{Name: key}); owner != suffix {
			add(fmt.Sprintf("field %q is not assigned to the %q extension", key, suffix), placementHint(reg, mainPath, owner))
		} else if _, held := main[key]; held {
			add(fmt.Sprintf("field %q is written both here and in the main record", key), "keep it only in "+filepath.Base(path))
		}
	}
}

func placementHint(reg Registry, mainPath, owner string) string {
	if owner == "" {
		return "move it to the main record " + reg.Rel(mainPath)
	}
	return "move it to " + reg.Rel(ExtensionPath(mainPath, owner))
}

func lintExtensionScenarios(reg Registry, suffix string, contract any, main map[string]any, add func(string, string)) {
	c, ok := contract.(map[string]any)
	if !ok {
		add("contract must be a mapping holding only 'scenarios'", "")
		return
	}
	for key := range c {
		if key != "scenarios" {
			add(fmt.Sprintf("contract.%s cannot live in an extension; only per-scenario fields can", key), "")
		}
	}
	mainContract, _ := main["contract"].(map[string]any)
	mainScenarios := map[string]map[string]any{}
	if list, ok := mainContract["scenarios"].([]any); ok {
		for _, item := range list {
			if s, ok := item.(map[string]any); ok {
				if id, _ := s["id"].(string); id != "" {
					mainScenarios[id] = s
				}
			}
		}
	}
	list, _ := c["scenarios"].([]any)
	for _, item := range list {
		s, _ := item.(map[string]any)
		id, _ := s["id"].(string)
		if id == "" {
			add("an extension scenario entry needs the id of the scenario it extends", "")
			continue
		}
		target, found := mainScenarios[id]
		if !found {
			add(fmt.Sprintf("scenario %q does not exist in the main record", id), "rename the entry to an existing scenario id, or remove it")
			continue
		}
		props := make([]string, 0, len(s))
		for k := range s {
			props = append(props, k)
		}
		sort.Strings(props)
		for _, prop := range props {
			if prop == "id" {
				continue
			}
			if owner := reg.Extensions.Placement(FieldPath{Scenario: true, Name: prop}); owner != suffix {
				add(fmt.Sprintf("scenario %q: field %q is not assigned to the %q extension", id, prop, suffix), "")
			} else if _, held := target[prop]; held {
				add(fmt.Sprintf("scenario %q: field %q is written both here and in the main record", id, prop), "")
			}
		}
	}
}
