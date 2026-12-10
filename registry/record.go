// @facet: registry/integrity/record-validation
// @facet-role: related
package facet

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/facet-framework/core/internal/safepath"
	"github.com/facet-framework/core/internal/yamlguard"
)

// Bounds on reading records. A record is a few kilobytes of prose and lists;
// the limits sit far above any real registry and exist so that a checkout
// cannot make a routine lint, an editor or an agent tool read without end.
const (
	// MaxRecordBytes caps one record or record extension file.
	MaxRecordBytes = 1 << 20
	// MaxRecordFiles caps how many record files one category holds.
	MaxRecordFiles = 100_000
	// MaxCategoryBytes caps the bytes one category load reads.
	MaxCategoryBytes = 256 << 20
)

// ErrRecordFile is a record path that is not a regular file below the records
// directory: a symbolic link, a FIFO, a device, or a path that leaves it.
var ErrRecordFile = errors.New("not a record file")

// ErrRecordLimit is a registry above MaxRecordFiles or MaxCategoryBytes.
var ErrRecordLimit = errors.New("registry exceeds the record limits")

// Record is a loaded FACET record. Fields is the full decoded document, kept
// alongside the typed fields so schema validation and generic access work
// without a second parse.
type Record struct {
	Path          string
	Category      string
	ID            string         `yaml:"id"`
	SchemaVersion string         `yaml:"schema_version"`
	Lifecycle     string         `yaml:"lifecycle"`
	Fields        map[string]any `yaml:"-"`
	// Extensions are the record's extension files (<stem>.<suffix>.yaml),
	// already merged into Fields. MainFields returns the main record alone.
	Extensions []RecordExtension `yaml:"-"`
	main       map[string]any
}

// loadRecordDecode is the private, one-source-parse view used by LoadRecord.
// Record deliberately has no YAML hook: callers that unmarshal a Record keep
// the legacy behaviour, including its Path and Category fields. The decoder
// callback reuses the parsed YAML AST for both legacy decode targets.
type loadRecordDecode struct {
	record Record
}

func (d *loadRecordDecode) UnmarshalYAML(unmarshal func(any) error) error {
	if err := unmarshal(&d.record); err != nil {
		return err
	}
	return unmarshal(&d.record.Fields)
}

// Intent returns the record's intent summary, or "" when absent.
func (r Record) Intent() string {
	intent, ok := r.Fields["intent"].(map[string]any)
	if !ok {
		return ""
	}
	s, _ := intent["summary"].(string)
	return s
}

// Label returns the record's display name, or "" when it declares none. The
// label is for readers only; every reference resolves by ID (FACET §2.2.1).
func (r Record) Label() string {
	s, _ := r.Fields["label"].(string)
	return s
}

// ContractScenarios lists the ids of the record's contract scenarios, in the
// order they are written.
func (r Record) ContractScenarios() []string {
	contract, ok := r.Fields["contract"].(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := contract["scenarios"].([]any)
	if !ok {
		return nil
	}
	var ids []string
	for _, item := range raw {
		scenario, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := scenario["id"].(string); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// ScenarioStatements lists the prose statement of every contract scenario, in
// declaration order — the Gherkin-style sentence a Given/When/Then is authored
// as. Unlike ContractScenarios, which returns the stable ids, this is the
// human-authored text an identifier extractor (facet errors) reads.
func (r Record) ScenarioStatements() []string {
	contract, ok := r.Fields["contract"].(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := contract["scenarios"].([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, item := range raw {
		scenario, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if s, _ := scenario["statement"].(string); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// CommonPitfallsText returns every prose string under
// knowledge.common_pitfalls — the shared answer, plus any per-variant
// override answers — for identifier extraction. A slot with a question but no
// answer contributes nothing: that is a legitimate Knowledge gap
// (KnowledgeGaps reports it), not text to scan.
func (r Record) CommonPitfallsText() []string {
	knowledge, ok := r.Fields["knowledge"].(map[string]any)
	if !ok {
		return nil
	}
	slot, ok := knowledge["common_pitfalls"].(map[string]any)
	if !ok {
		return nil
	}
	var out []string
	if answer, _ := slot["answer"].(string); answer != "" {
		out = append(out, answer)
	}
	bySurface, ok := slot["by_variant"].(map[string]any)
	if !ok {
		return out
	}
	// Sorted so extraction over a record with several overrides produces the
	// same mention order on every run — spec §6.3.
	names := make([]string, 0, len(bySurface))
	for name := range bySurface {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		override, ok := bySurface[name].(map[string]any)
		if !ok {
			continue
		}
		if answer, _ := override["answer"].(string); answer != "" {
			out = append(out, answer)
		}
	}
	return out
}

// verificationKinds are the four buckets `verification` may declare, in the
// order the schema lists them.
var verificationKinds = []string{"unit_tests", "property_tests", "integration_tests", "e2e_tests"}

// VerificationKinds returns the schema-defined test categories in display order.
// Callers receive their own slice and cannot change Core discovery behavior.
func VerificationKinds() []string { return append([]string(nil), verificationKinds...) }

// Provenance is one `proves` entry: a single test named as evidence for a
// single contract scenario. A test_ref with three scenarios in `proves`
// flattens to three Provenance values, one per scenario.
type Provenance struct {
	// Kind is which verification bucket the test was declared under
	// (unit_tests, property_tests, integration_tests, e2e_tests).
	Kind string
	// TestID is the test_ref's own id — a file path, a file-and-test-name
	// pair, or a CI job id, in whatever form the project writes it.
	TestID string
	// Scenario is the contract scenario id this test claims to prove.
	Scenario string
}

// Provenances flattens every verification.*[].proves entry on the record, in
// the order the document declares them.
func (r Record) Provenances() []Provenance {
	verification, ok := r.Fields["verification"].(map[string]any)
	if !ok {
		return nil
	}
	var out []Provenance
	for _, kind := range verificationKinds {
		raw, ok := verification[kind].([]any)
		if !ok {
			continue
		}
		for _, item := range raw {
			ref, ok := item.(map[string]any)
			if !ok {
				continue
			}
			testID, _ := ref["id"].(string)
			proves, ok := ref["proves"].([]any)
			if !ok {
				continue
			}
			for _, p := range proves {
				scenario, ok := p.(string)
				if !ok || scenario == "" {
					continue
				}
				out = append(out, Provenance{Kind: kind, TestID: testID, Scenario: scenario})
			}
		}
	}
	return out
}

// LoadRecord reads and decodes a single record, the main record alone. The
// file must be a regular file no larger than MaxRecordBytes; the caller
// decides where it may lie. Readers of a registry use Registry.LoadMainRecord,
// which also keeps the file inside the repository.
func LoadRecord(path, category string) (Record, error) {
	return loadRecordWith(path, category, func(p string) ([]byte, error) {
		return safepath.ReadRegular(p, MaxRecordBytes)
	})
}

// LoadMainRecord reads one record of this registry without its extensions,
// confined the way ReadRecordFile confines it: a link to another directory of
// the repository is followed, one out of the repository is refused.
func (r Registry) LoadMainRecord(path, category string) (Record, error) {
	return loadRecordWith(path, category, r.ReadRecordFile)
}

// ReadRecordFile reads a record or extension file of this registry. The path
// must name a regular file no larger than MaxRecordBytes that resolves inside
// the repository: a record, or a records directory, that is a symbolic link
// to another tree is refused. A records directory set through
// FACET_RECORDS_DIR confines reads to itself instead, wherever it lies.
func (r Registry) ReadRecordFile(path string) ([]byte, error) {
	if r.readRoot != nil {
		data, err := r.ReadFile(path)
		if err == nil && len(data) > MaxRecordBytes {
			return nil, &fs.PathError{Op: "read", Path: path, Err: safepath.ErrTooLarge}
		}
		return data, err
	}
	dir, err := r.recordConfinement()
	if err != nil {
		return nil, err
	}
	data, err := safepath.ReadFile(dir, path, MaxRecordBytes)
	switch {
	case errors.Is(err, safepath.ErrOutside):
		return nil, fmt.Errorf("%w: %s resolves outside the repository", ErrRecordFile, r.Rel(path))
	case errors.Is(err, safepath.ErrNotRegular):
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrRecordFile, r.Rel(path))
	}
	return data, err
}

// HasRecordFile reports whether path is a record file ReadRecordFile would
// read.
func (r Registry) HasRecordFile(path string) bool {
	if r.readRoot != nil {
		info, err := r.StatReadPath(path)
		return err == nil && info.Mode().IsRegular()
	}
	dir, err := r.recordConfinement()
	return err == nil && safepath.StatRegular(dir, path)
}

// recordConfinement is the directory record reads may not leave.
func (r Registry) recordConfinement() (string, error) {
	if r.recordsFromEnv || r.Root == "" {
		return r.RecordsDir, nil
	}
	return r.Root, nil
}

// RecordEntry reports whether a directory entry met while walking a category
// is a record: a .yaml file, or a symbolic link named like one, whose stem has
// no extension suffix. A FIFO, device or socket named like a record is an
// error, not a record. A link is read only if it resolves to a regular file
// inside the repository (see ReadRecordFile).
func RecordEntry(path string, d fs.DirEntry) (bool, error) {
	if d.IsDir() || filepath.Ext(path) != ".yaml" {
		return false, nil
	}
	if _, _, extension := SplitExtensionPath(path); extension {
		return false, nil
	}
	if t := d.Type(); !t.IsRegular() && t&fs.ModeSymlink == 0 {
		return false, fmt.Errorf("%w: a special file", ErrRecordFile)
	}
	return true, nil
}

func loadRecordWith(path, category string, read func(string) ([]byte, error)) (Record, error) {
	data, err := read(path)
	if err != nil {
		return Record{}, err
	}
	decoded := loadRecordDecode{record: Record{Path: path, Category: category}}
	if err := yamlguard.Unmarshal(data, &decoded); err != nil {
		return Record{}, err
	}
	return decoded.record, nil
}

// loadYAMLFields decodes any YAML document into a generic map, for documents
// that are validated against a schema without being feature records.
func loadYAMLFields(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return decodeYAMLFields(data)
}

// decodeYAMLFields is loadYAMLFields for content already in memory. Empty or
// malformed content yields nil, which the schema check then reports.
func decodeYAMLFields(data []byte) map[string]any {
	var fields map[string]any
	if err := yamlguard.Unmarshal(data, &fields); err != nil {
		return nil
	}
	return fields
}

type categoryLoad struct {
	records []Record
	err     error
}

// LoadCategory reads every record of one category, sorted by path so output is
// deterministic — FACET spec 6.3 requires byte-identical results for identical
// inputs at the same registry revision.
func (r Registry) LoadCategory(category string) (records []Record, err error) {
	if r.categorySnapshot != nil {
		if loaded, ok := r.categorySnapshot[category]; ok {
			return loaded.records, loaded.err
		}
		defer func() { r.categorySnapshot[category] = categoryLoad{records, err} }()
	}
	return r.loadCategory(category)
}

func (r Registry) loadCategory(category string) ([]Record, error) {
	dir := r.CategoryDir(category)
	if info, err := r.StatReadPath(dir); err != nil || !info.IsDir() {
		return nil, nil
	}
	var paths []string
	err := r.WalkReadPath(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// A dotted stem is an extension file (<stem>.<suffix>.yaml), never a
		// record of its own; attachExtensions reads the declared ones and lint
		// reports the rest.
		record, err := RecordEntry(path, d)
		if err != nil {
			return fmt.Errorf("%s: %w", r.Rel(path), err)
		}
		if record {
			if len(paths) >= MaxRecordFiles {
				return fmt.Errorf("%w: more than %d records under %s", ErrRecordLimit, MaxRecordFiles, r.Rel(dir))
			}
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)

	records := make([]Record, 0, len(paths))
	var total int64
	read := func(path string) ([]byte, error) {
		data, err := r.ReadRecordFile(path)
		total += int64(len(data))
		if err == nil && total > MaxCategoryBytes {
			return nil, fmt.Errorf("%w: more than %d bytes of records under %s", ErrRecordLimit, MaxCategoryBytes, r.Rel(dir))
		}
		return data, err
	}
	for _, p := range paths {
		rec, err := r.loadRecordFull(p, category, read)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	return records, nil
}

// LoadFeatures is the common case: every feature record in the registry.
func (r Registry) LoadFeatures() ([]Record, error) {
	return r.LoadCategory("features")
}
