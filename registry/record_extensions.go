// @facet: registry/layout/record-extensions
// @facet-role: primary
package facet

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/facet-framework/core/internal/yamlguard"
	coreschema "github.com/facet-framework/core/schema"
)

// ExtensionConfig is the 'extensions' section of .facetrc.yaml: for each
// extension suffix, the record fields that live in <stem>.<suffix>.yaml next
// to the main record instead of in the main record itself. A field path is
// either a top-level record property ("knowledge") or a property of every
// contract scenario ("contract.scenarios.media").
type ExtensionConfig map[string][]string

// UnmarshalYAML decodes the section tolerantly: an entry that is not a list of
// strings is left out instead of failing the whole configuration. The valid
// entries stay; extensionProblems returns what was left out, and lint reports
// it. A bad suffix is kept here and reported by validateExtensionConfig.
func (c *ExtensionConfig) UnmarshalYAML(data []byte) error {
	var raw any
	if err := yamlguard.Unmarshal(data, &raw); err != nil {
		return err
	}
	*c, _ = decodeExtensionConfig(raw, ConfigExtensionsKey)
	return nil
}

// ConfigExtensionsKey names the section in problem messages.
const ConfigExtensionsKey = "extensions"

// decodeExtensionConfig turns a generic YAML value into a configuration plus
// one message per entry it could not accept. where names the section.
func decodeExtensionConfig(value any, where string) (ExtensionConfig, []string) {
	out := ExtensionConfig{}
	if value == nil {
		return out, nil
	}
	entries, ok := value.(map[string]any)
	if !ok {
		return out, []string{fmt.Sprintf("%s must map each suffix to a list of field paths", where)}
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	var problems []string
	for _, name := range names {
		list, ok := entries[name].([]any)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: entry %q must be a list of field paths", where, name))
			continue
		}
		fields := make([]string, 0, len(list))
		valid := true
		for _, item := range list {
			field, isString := item.(string)
			if !isString {
				problems = append(problems, fmt.Sprintf("%s: entry %q: %v is not a field path string", where, name, item))
				valid = false
				break
			}
			fields = append(fields, field)
		}
		if valid {
			out[name] = fields
		}
	}
	return out, problems
}

// extensionProblems reads the problems of every 'extensions' section of a
// .facetrc.yaml: the shared one and each registry's own, keyed by registry
// name ("" for the shared section).
func extensionProblems(data []byte) map[string][]string {
	var raw struct {
		Extensions any `yaml:"extensions"`
		Registries map[string]struct {
			Extensions any `yaml:"extensions"`
		} `yaml:"registries"`
	}
	if err := yamlguard.Unmarshal(data, &raw); err != nil {
		return nil
	}
	out := map[string][]string{}
	if _, p := decodeExtensionConfig(raw.Extensions, ConfigExtensionsKey); len(p) > 0 {
		out[""] = p
	}
	for name, entry := range raw.Registries {
		if _, p := decodeExtensionConfig(entry.Extensions, "registries."+name+".extensions"); len(p) > 0 {
			out[name] = p
		}
	}
	return out
}

// CheckRecordExtensions is the lint check for extension files and their
// configuration.
const CheckRecordExtensions = "record-extensions"

// scenarioFieldPrefix introduces a per-scenario field path.
const scenarioFieldPrefix = "contract.scenarios."

var extensionSuffixPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// ValidExtensionSuffix reports whether s may name an extension file.
func ValidExtensionSuffix(s string) bool { return extensionSuffixPattern.MatchString(s) }

// FieldPath is one parsed entry of an extension's field list.
type FieldPath struct {
	// Scenario is true for contract.scenarios.<Name>, false for a top-level
	// record property.
	Scenario bool
	Name     string
}

func (p FieldPath) String() string {
	if p.Scenario {
		return scenarioFieldPrefix + p.Name
	}
	return p.Name
}

// ParseFieldPath parses one configured field path. Only the two supported
// forms are accepted.
func ParseFieldPath(s string) (FieldPath, bool) {
	if rest, ok := strings.CutPrefix(s, scenarioFieldPrefix); ok {
		if rest == "" || strings.Contains(rest, ".") {
			return FieldPath{}, false
		}
		return FieldPath{Scenario: true, Name: rest}, true
	}
	if s == "" || strings.Contains(s, ".") {
		return FieldPath{}, false
	}
	return FieldPath{Name: s}, true
}

// Suffixes lists the declared suffixes in sorted order.
func (c ExtensionConfig) Suffixes() []string {
	out := make([]string, 0, len(c))
	for s := range c {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// Declares reports whether suffix is a configured extension.
func (c ExtensionConfig) Declares(suffix string) bool {
	_, ok := c[suffix]
	return ok
}

// Fields returns the parsed, valid field paths of one extension.
func (c ExtensionConfig) Fields(suffix string) []FieldPath {
	var out []FieldPath
	for _, raw := range c[suffix] {
		if p, ok := ParseFieldPath(raw); ok {
			out = append(out, p)
		}
	}
	return out
}

// Placement returns the suffix a field path is configured into, or "" when the
// field stays in the main record. With an invalid configuration that names a
// path twice, the first suffix in sorted order wins; lint reports the conflict.
func (c ExtensionConfig) Placement(p FieldPath) string {
	for _, suffix := range c.Suffixes() {
		for _, q := range c.Fields(suffix) {
			if q == p {
				return suffix
			}
		}
	}
	return ""
}

// recordSchemaShape is the part of the feature record schema the extension
// configuration is checked against.
type recordSchemaShape struct {
	top, topRequired           map[string]bool
	scenario, scenarioRequired map[string]bool
}

func set(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

func parseRecordSchemaShape(data []byte) (recordSchemaShape, error) {
	type object struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	var doc struct {
		object
		Definitions map[string]object `json:"definitions"`
		Defs        map[string]object `json:"$defs"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return recordSchemaShape{}, err
	}
	scenario, ok := doc.Definitions["scenario"]
	if !ok {
		scenario = doc.Defs["scenario"]
	}
	keys := func(m map[string]json.RawMessage) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		return out
	}
	return recordSchemaShape{
		top: set(keys(doc.Properties)), topRequired: set(doc.Required),
		scenario: set(keys(scenario.Properties)), scenarioRequired: set(scenario.Required),
	}, nil
}

// recordSchemaBytes returns the feature record schema the registry validates
// against, falling back to the schema built into this binary.
func (r Registry) recordSchemaBytes() []byte {
	if data, err := os.ReadFile(filepath.Join(r.SchemaDir, SchemaFor("features"))); err == nil {
		return data
	}
	data, _ := coreschema.Files.ReadFile("facet.schema.json")
	return data
}

// ValidateExtensions checks the registry's effective 'extensions'
// configuration against the record schema: every suffix must be kebab-case,
// every path one of the two supported forms naming a property the schema
// defines and does not require, and no path may appear in two extensions.
// It returns one message per problem, sorted.
func (r Registry) ValidateExtensions() []string {
	problems := append([]string(nil), r.ExtensionProblems...)
	problems = append(problems, validateExtensionConfig(r.Extensions, r.recordSchemaBytes())...)
	sort.Strings(problems)
	return problems
}

func validateExtensionConfig(cfg ExtensionConfig, schemaJSON []byte) []string {
	if len(cfg) == 0 {
		return nil
	}
	shape, err := parseRecordSchemaShape(schemaJSON)
	if err != nil {
		return []string{fmt.Sprintf("record schema could not be read: %v", err)}
	}
	var problems []string
	owner := map[string]string{}
	for _, suffix := range cfg.Suffixes() {
		if !ValidExtensionSuffix(suffix) {
			problems = append(problems, fmt.Sprintf("extension suffix %q must match ^[a-z][a-z0-9-]*$", suffix))
		}
		for _, raw := range cfg[suffix] {
			p, ok := ParseFieldPath(raw)
			if !ok {
				problems = append(problems, fmt.Sprintf("extension %q: field path %q must be a top-level record property or contract.scenarios.<property>", suffix, raw))
				continue
			}
			known, required := shape.top, shape.topRequired
			if p.Scenario {
				known, required = shape.scenario, shape.scenarioRequired
			}
			switch {
			case !known[p.Name]:
				problems = append(problems, fmt.Sprintf("extension %q: %q is not a property the record schema defines", suffix, raw))
			case required[p.Name]:
				problems = append(problems, fmt.Sprintf("extension %q: %q is required by the record schema and always stays in the main record", suffix, raw))
			}
			switch first, dup := owner[raw]; {
			case !dup:
				owner[raw] = suffix
			case first != suffix:
				problems = append(problems, fmt.Sprintf("field %q is assigned to both %q and %q; a field lives in exactly one place", raw, first, suffix))
			default:
				problems = append(problems, fmt.Sprintf("extension %q lists %q twice", suffix, raw))
			}
		}
	}
	sort.Strings(problems)
	return problems
}

// ExtensionPath is where a record's extension with the given suffix lives.
func ExtensionPath(mainPath, suffix string) string {
	return strings.TrimSuffix(mainPath, ".yaml") + "." + suffix + ".yaml"
}

// SplitExtensionPath recognises an extension file name: a .yaml file whose
// stem contains a dot. It returns the main record's path and the suffix (which
// may itself be invalid, such as "a.b").
func SplitExtensionPath(path string) (mainPath, suffix string, ok bool) {
	if filepath.Ext(path) != ".yaml" {
		return "", "", false
	}
	base := strings.TrimSuffix(filepath.Base(path), ".yaml")
	i := strings.IndexByte(base, '.')
	if i <= 0 || i == len(base)-1 {
		return "", "", false
	}
	return filepath.Join(filepath.Dir(path), base[:i]+".yaml"), base[i+1:], true
}

// RecordExtension is one loaded extension file of a record.
type RecordExtension struct {
	Suffix string
	Path   string
	// Fields is the decoded extension document, including schema_version and
	// extends.
	Fields map[string]any
}

// MainFields returns the main record's own fields, without any extension.
// For a record without extensions this is Fields.
func (r Record) MainFields() map[string]any {
	if r.main != nil {
		return r.main
	}
	return r.Fields
}

// Extension returns the loaded extension with the given suffix.
func (r Record) Extension(suffix string) (RecordExtension, bool) {
	for _, e := range r.Extensions {
		if e.Suffix == suffix {
			return e, true
		}
	}
	return RecordExtension{}, false
}

// View returns the main record merged with the named extensions only. Suffixes
// the record has no file for contribute nothing; checking that every suffix is
// declared is CheckInclude's job.
func (r Record) View(include []string) map[string]any {
	if len(r.Extensions) == 0 {
		return r.Fields
	}
	var picked []RecordExtension
	for _, e := range r.Extensions {
		for _, s := range include {
			if e.Suffix == s {
				picked = append(picked, e)
				break
			}
		}
	}
	if len(picked) == len(r.Extensions) {
		return r.Fields
	}
	return mergeExtensions(r.MainFields(), picked)
}

// CheckInclude refuses an include list naming a suffix the registry does not
// declare. There is no wildcard: an agent names each extension it wants.
func (r Registry) CheckInclude(include []string) error {
	for _, s := range include {
		if !r.Extensions.Declares(s) {
			declared := r.Extensions.Suffixes()
			if len(declared) == 0 {
				return fmt.Errorf("include: %q is not a declared record extension; this registry declares none", s)
			}
			return fmt.Errorf("include: %q is not a declared record extension; declared: %s", s, strings.Join(declared, ", "))
		}
	}
	return nil
}

// extensionMeta are the keys an extension file carries besides its fields.
var extensionMeta = map[string]bool{"schema_version": true, "extends": true}

// mergeExtensions returns a copy of main with every extension's fields added.
// Scenario fields are matched by scenario id. A field the main record already
// holds keeps the main record's value; lint reports the duplicate.
func mergeExtensions(main map[string]any, exts []RecordExtension) map[string]any {
	if len(exts) == 0 {
		return main
	}
	out, _ := cloneValue(main).(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	for _, e := range exts {
		for key, value := range e.Fields {
			if extensionMeta[key] {
				continue
			}
			if key == "contract" {
				mergeScenarioFields(out, value)
				continue
			}
			if _, held := out[key]; !held {
				out[key] = cloneValue(value)
			}
		}
	}
	return out
}

func mergeScenarioFields(out map[string]any, contract any) {
	c, _ := contract.(map[string]any)
	list, _ := c["scenarios"].([]any)
	mainContract, _ := out["contract"].(map[string]any)
	mainList, _ := mainContract["scenarios"].([]any)
	byID := map[string]map[string]any{}
	for _, item := range mainList {
		if s, ok := item.(map[string]any); ok {
			if id, _ := s["id"].(string); id != "" {
				byID[id] = s
			}
		}
	}
	for _, item := range list {
		s, _ := item.(map[string]any)
		id, _ := s["id"].(string)
		target := byID[id]
		if target == nil {
			continue
		}
		for k, v := range s {
			if k == "id" {
				continue
			}
			if _, held := target[k]; !held {
				target[k] = cloneValue(v)
			}
		}
	}
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = cloneValue(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = cloneValue(x)
		}
		return out
	default:
		return v
	}
}

// attachExtensions loads every declared extension file next to rec and merges
// it into rec.Fields, keeping the main record's own fields in rec.main.
func (r Registry) attachExtensions(rec *Record, read func(string) ([]byte, error)) error {
	if len(r.Extensions) == 0 {
		return nil
	}
	var exts []RecordExtension
	for _, suffix := range r.Extensions.Suffixes() {
		path := ExtensionPath(rec.Path, suffix)
		data, err := read(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		var fields map[string]any
		if err := yamlguard.Unmarshal(data, &fields); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if fields == nil {
			fields = map[string]any{}
		}
		exts = append(exts, RecordExtension{Suffix: suffix, Path: path, Fields: fields})
	}
	if len(exts) == 0 {
		return nil
	}
	rec.Extensions = exts
	rec.main = rec.Fields
	rec.Fields = mergeExtensions(rec.Fields, exts)
	return nil
}

// LoadRecord reads one record with every declared extension merged in.
// Unlike the package-level LoadRecord, which reads the main record alone, this
// is the full record internal tooling works on.
func (r Registry) LoadRecord(path, category string) (Record, error) {
	return r.loadRecordFull(path, category, r.ReadRecordFile)
}

func (r Registry) loadRecordFull(path, category string, read func(string) ([]byte, error)) (Record, error) {
	rec, err := loadRecordWith(path, category, read)
	if err != nil {
		return Record{}, err
	}
	if err := r.attachExtensions(&rec, read); err != nil {
		return Record{}, err
	}
	return rec, nil
}

// fileFor names the file that holds the value at an instance location of the
// merged record: the extension that contributed it, or the main record.
func (r Record) fileFor(loc []string) string {
	if len(r.Extensions) == 0 || len(loc) == 0 || loc[0] == "" {
		return r.Path
	}
	if loc[0] != "contract" {
		for _, e := range r.Extensions {
			if _, ok := e.Fields[loc[0]]; ok {
				return e.Path
			}
		}
		return r.Path
	}
	if len(loc) < 4 || loc[1] != "scenarios" {
		return r.Path
	}
	for _, e := range r.Extensions {
		c, _ := e.Fields["contract"].(map[string]any)
		list, _ := c["scenarios"].([]any)
		for _, item := range list {
			if s, ok := item.(map[string]any); ok {
				if _, ok := s[loc[3]]; ok {
					return e.Path
				}
			}
		}
	}
	return r.Path
}

// MergeRecordYAML returns the full record a main record and its extension
// texts make together, as YAML. Tools that compare records read from git,
// where no registry loader runs, use it to see the same full record.
func MergeRecordYAML(main []byte, extensions [][]byte) ([]byte, error) {
	if len(extensions) == 0 {
		return main, nil
	}
	var fields map[string]any
	if err := yamlguard.Unmarshal(main, &fields); err != nil {
		return nil, err
	}
	var exts []RecordExtension
	for _, data := range extensions {
		var ext map[string]any
		if err := yamlguard.Unmarshal(data, &ext); err != nil {
			return nil, err
		}
		exts = append(exts, RecordExtension{Fields: ext})
	}
	return yaml.Marshal(mergeExtensions(fields, exts))
}
