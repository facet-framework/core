package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"

	"github.com/facet-framework/core/registry"
)

// The two record-editing tools cover the most common record change: an
// existing record follows a behaviour change with one scenario and the test
// that proves it. Without them an agent read the authoring guide, the skills
// and the schema to get the YAML shape right, wrote it by hand, ran lint and
// repaired what lint reported. The tools validate before they write, so a
// broken record never reaches the working tree, and they splice only the
// changed lines into the file, so comments, key order and block scalars of
// everything else stay byte for byte as they were.

type scenarioExamplesInput struct {
	Name    string   `json:"name,omitempty" jsonschema:"optional heading for this block of cases"`
	Columns []string `json:"columns,omitempty" jsonschema:"column names; each fills a <name> placeholder in the statement"`
	Rows    [][]any  `json:"rows" jsonschema:"cases, one array of scalar cells per row, matched to the columns by position; a cell is substituted as text, so pass 1.0 as the string \"1.0\" to keep its form"`
}

type scenarioInput struct {
	ID        string                   `json:"id" jsonschema:"kebab-case scenario id, unique in the record; an existing id is replaced"`
	Statement string                   `json:"statement" jsonschema:"Given / When / Then lines, one observable behaviour"`
	Label     *string                  `json:"label,omitempty" jsonschema:"optional display name in the team's language that readers show instead of the id: one line of 1 to 120 characters without leading or trailing whitespace; the id stays the address. Leave it out to keep the label the scenario has, pass \"\" to remove it"`
	Examples  *[]scenarioExamplesInput `json:"examples,omitempty" jsonschema:"optional example tables for a scenario outline; leave it out to keep the table the scenario has, pass [] to remove it"`
}

type scenarioUpsertInput struct {
	ID       string        `json:"id" jsonschema:"existing feature id, optionally prefixed with its registry as registry:domain/capability/feature"`
	Scenario scenarioInput `json:"scenario"`
}

type verificationAddInput struct {
	ID     string   `json:"id" jsonschema:"existing feature id, optionally prefixed with its registry as registry:domain/capability/feature"`
	Kind   string   `json:"kind" jsonschema:"unit_tests, property_tests, integration_tests or e2e_tests"`
	Test   string   `json:"test" jsonschema:"test reference as path/to/test_file::test name; the path is relative to the registry root and must exist"`
	Proves []string `json:"proves" jsonschema:"ids of this record's scenarios that the test body exercises"`
}

type recordEditOutput struct {
	Path string `json:"path"`
	// Action is added, replaced, merged or unchanged.
	Action string `json:"action"`
	Diff   string `json:"diff,omitempty"`
	// Note says what the check could not cover, such as a registry without a
	// schema directory.
	Note string `json:"note,omitempty"`
}

// recordEditMu serialises the record-editing tools. The MCP server runs tool
// calls concurrently, and two edits that both read the file before either
// wrote it would each report success while the second write drops the first
// edit. Holding the lock from the read to the rename makes every edit see the
// one before it.
var recordEditMu sync.Mutex

// errRecordChanged reports that the file on disk is no longer the one the
// edit was computed from; another process wrote it in between.
var errRecordChanged = errors.New("record changed meanwhile, retry")

// verificationKinds are the verification lists the feature schema declares.
// Schema validation is still the authority; this list only lets the tool name
// the choices instead of answering with a schema path.
var verificationKinds = []string{"unit_tests", "property_tests", "integration_tests", "e2e_tests"}

// addRecordEditTools registers scenario_upsert and verification_add.
//
// @facet: authoring/guardrails/record-edit-tools
// @facet-role: primary
func addRecordEditTools(server *mcp.Server, set facet.RegistrySet) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "scenario_upsert",
		Description: "Default path for adjusting a record: add one contract scenario to an existing feature record, or replace the scenario with the same id (keys other than statement, label and examples are kept; leaving examples out keeps the table, examples: [] removes it; leaving label out keeps the label, label: \"\" removes it). Validates the resulting record against the schema before writing; on an error nothing is written and the errors are returned. On success it writes only that record file, keeps its comments and layout, and returns a unified diff. Needs neither the authoring guide nor the schema.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in scenarioUpsertInput) (*mcp.CallToolResult, recordEditOutput, error) {
		out, err := scenarioUpsert(set, in)
		return nil, out, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "verification_add",
		Description: "Default path for recording a test in an existing feature record: add a verification entry {id: test, proves} under kind, or merge the scenario ids into the entry the test already has. Checks that the test file (the part before '::') exists and that every proves id is a scenario of the record, then validates the resulting record against the schema before writing; on an error nothing is written. Name only scenarios the test body really exercises. Returns a unified diff.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in verificationAddInput) (*mcp.CallToolResult, recordEditOutput, error) {
		out, err := verificationAdd(set, in)
		return nil, out, err
	})
}

// extensionHasExamples reports whether the scenario's examples table lives
// in an extension file, read from the full record. Leaving examples out of an
// upsert keeps that table, so the statement may name its placeholders.
func extensionHasExamples(reg facet.Registry, path, scenario string) bool {
	if reg.Extensions.Placement(facet.FieldPath{Scenario: true, Name: "examples"}) == "" {
		return false
	}
	rec, err := reg.LoadRecord(path, "features")
	if err != nil {
		return false
	}
	contract, _ := rec.Fields["contract"].(map[string]any)
	list, _ := contract["scenarios"].([]any)
	for _, item := range list {
		if sc, ok := item.(map[string]any); ok && sc["id"] == scenario {
			_, has := sc["examples"]
			return has
		}
	}
	return false
}

// refuseExtensionField refuses an edit of a field the project's 'extensions'
// configuration places in an extension file. These tools splice the main
// record only; writing the field there would put it in the wrong file.
func refuseExtensionField(reg facet.Registry, path string, field facet.FieldPath) error {
	suffix := reg.Extensions.Placement(field)
	if suffix == "" {
		return nil
	}
	return fmt.Errorf("%s is placed in the %q record extension (%s) by %s; this tool edits main records only, so edit that file instead, nothing was written",
		field, suffix, reg.Rel(facet.ExtensionPath(path, suffix)), facet.ConfigName)
}

// editableRecord resolves a feature id to the one record file a write may
// change. Like read_facet, an id two registries hold must be qualified: a
// write that picked one of them would be a quiet guess. The id is a path
// below the features directory, so '.', '..' and empty segments and a
// leading '/' are refused before it is resolved, and the resolved file, links
// followed, must still lie inside that directory: otherwise an id such as
// ../policies/p would let the tool edit a record of another category or any
// YAML file it can reach.
func editableRecord(set facet.RegistrySet, qualified string) (facet.Registry, string, error) {
	_, id := facet.SplitID(qualified)
	if strings.HasPrefix(id, "/") {
		return facet.Registry{}, "", fmt.Errorf("feature id %q must not start with '/'", qualified)
	}
	for _, segment := range strings.Split(id, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return facet.Registry{}, "", fmt.Errorf("feature id %q is not a feature id: segments are separated by single '/' and are neither '.' nor '..'", qualified)
		}
	}
	owners := set.Owners(qualified)
	if len(owners) == 0 {
		expected := set.Primary()
		return facet.Registry{}, "", fmt.Errorf("unknown feature id %q: no record at %s — use feature_find to discover ids; a new record is written by hand following the authoring skill",
			qualified, expected.Rel(expected.PathForID(id)))
	}
	if len(owners) > 1 {
		return facet.Registry{}, "", fmt.Errorf("%q exists in %d registries — prefix it with one, as registry:%s", qualified, len(owners), id)
	}
	reg := owners[0]
	path := reg.PathForID(id)
	if !insideDir(reg.CategoryDir("features"), path) {
		return facet.Registry{}, "", fmt.Errorf("%s lies outside %s; the tools edit feature records only", reg.Rel(path), reg.Rel(reg.CategoryDir("features")))
	}
	return reg, path, nil
}

// insideDir reports whether path lies below dir, both as written and with
// symbolic links resolved.
func insideDir(dir, path string) bool {
	if !pathBelow(dir, path) {
		return false
	}
	realPath, err := filepath.EvalSymlinks(path)
	return err == nil && resolvedInside(dir, realPath)
}

// resolvedInside reports whether realPath, a path with its links already
// resolved, lies below dir with dir's links resolved.
func resolvedInside(dir, realPath string) bool {
	realDir, err := filepath.EvalSymlinks(dir)
	return err == nil && pathBelow(realDir, realPath)
}

// pathBelow reports whether path lies strictly below dir, comparing the paths as
// written.
func pathBelow(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && !filepath.IsAbs(rel) && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// recordText is a record file as the tools edit it: line breaks normalised
// to LF and a final newline present, so the line editor and the YAML parser
// see one form, and the way back to the file's own form.
type recordText struct {
	raw  []byte // the file as read, compared again right before the write
	text []byte // LF line breaks, ending in a newline
	crlf bool
	// addedNewline says the file had no final newline. The edit adds one:
	// without it, a line appended at the end would run into the last line,
	// and a block scalar at the end of the file would change its value.
	addedNewline bool
}

func loadRecordText(path string) (recordText, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return recordText{}, err
	}
	text := string(raw)
	crlf := strings.Contains(text, "\r\n")
	if crlf {
		if strings.Count(text, "\r\n") != strings.Count(text, "\n") {
			return recordText{}, errors.New("the record mixes CRLF and LF line endings; give it one kind first")
		}
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	added := text != "" && !strings.HasSuffix(text, "\n")
	if added {
		text += "\n"
	}
	return recordText{raw: raw, text: []byte(text), crlf: crlf, addedNewline: added}, nil
}

// encode turns edited LF text back into the file's line endings, so new lines
// end the way the lines around them do.
func (r recordText) encode(lf []byte) []byte {
	if !r.crlf {
		return lf
	}
	return bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
}

// refuseAnchors refuses a record that uses YAML anchors or aliases. A spliced
// edit could drop an anchor another key still refers to, or change a value
// that an alias elsewhere repeats, and neither would show in the diff.
func refuseAnchors(n *yaml.Node) error {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return fmt.Errorf("the record uses YAML anchors or aliases (&name, *name, line %d); the tools do not edit such a record, edit it by hand", n.Line)
	}
	for _, c := range n.Content {
		if err := refuseAnchors(c); err != nil {
			return err
		}
	}
	return nil
}

// scenarioUpsert adds or replaces one scenario in contract.scenarios.
//
// @facet: authoring/guardrails/record-edit-tools
// @facet-role: primary
func scenarioUpsert(set facet.RegistrySet, in scenarioUpsertInput) (recordEditOutput, error) {
	if strings.TrimSpace(in.Scenario.ID) == "" || strings.TrimSpace(in.Scenario.Statement) == "" {
		return recordEditOutput{}, errors.New("scenario.id and scenario.statement are required")
	}
	reg, path, err := editableRecord(set, in.ID)
	if err != nil {
		return recordEditOutput{}, err
	}
	if in.Scenario.Examples != nil {
		if err := refuseExtensionField(reg, path, facet.FieldPath{Scenario: true, Name: "examples"}); err != nil {
			return recordEditOutput{}, err
		}
	}
	if in.Scenario.Label != nil {
		if err := refuseExtensionField(reg, path, facet.FieldPath{Scenario: true, Name: "label"}); err != nil {
			return recordEditOutput{}, err
		}
	}
	recordEditMu.Lock()
	defer recordEditMu.Unlock()
	rec, err := loadRecordText(path)
	if err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w", reg.Rel(path), err)
	}
	doc, err := parseRecordNode(rec.text)
	if err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w", reg.Rel(path), err)
	}
	if err := refuseAnchors(doc); err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w", reg.Rel(path), err)
	}
	ed := newLineEditor(rec.text)

	contractKey, contract := mappingEntry(doc, "contract")
	if contract == nil || contract.Kind != yaml.MappingNode {
		return recordEditOutput{}, fmt.Errorf("%s has no contract mapping to add a scenario to", reg.Rel(path))
	}
	scenariosKey, scenarios := mappingEntry(contract, "scenarios")
	if scenarios == nil || scenarios.Kind != yaml.SequenceNode {
		return recordEditOutput{}, fmt.Errorf("%s has no contract.scenarios list", reg.Rel(path))
	}
	chain := []mappingStep{{contract, scenariosKey}, {doc, contractKey}}

	var matches []int
	for i, item := range scenarios.Content {
		if _, idNode := mappingEntry(item, "id"); idNode != nil && idNode.Value == in.Scenario.ID {
			matches = append(matches, i)
		}
	}
	if len(matches) > 1 {
		return recordEditOutput{}, fmt.Errorf("%s holds scenario id %q %d times; make the ids unique by hand first, nothing was written", reg.Rel(path), in.Scenario.ID, len(matches))
	}

	var examples *yaml.Node
	if in.Scenario.Examples != nil && len(*in.Scenario.Examples) > 0 {
		if examples, err = examplesNode(*in.Scenario.Examples); err != nil {
			return recordEditOutput{}, err
		}
	}
	var existing, existingExamples *yaml.Node
	if len(matches) == 1 {
		existing = scenarios.Content[matches[0]]
		if existing.Style&yaml.FlowStyle != 0 {
			return recordEditOutput{}, fmt.Errorf("%s: scenario %q is written inline ({id: ..., statement: ...}); rewrite it as a block mapping first or edit it by hand, nothing was written", reg.Rel(path), in.Scenario.ID)
		}
		_, existingExamples = mappingEntry(existing, "examples")
	}
	// Leaving examples out keeps the table the scenario has: a caller that
	// rewords an outline should not lose its cases by not repeating them.
	// Only an explicit [] removes it.
	keepsTable := examples != nil || (in.Scenario.Examples == nil && (existingExamples != nil || extensionHasExamples(reg, path, in.Scenario.ID)))
	if names := (facet.Outline{Statement: in.Scenario.Statement}).Placeholders(); len(names) > 0 && !keepsTable {
		return recordEditOutput{}, fmt.Errorf("%s: the statement names <%s> but the scenario would have no examples table to fill it; pass examples, or leave examples out to keep the existing table", reg.Rel(path), strings.Join(names, ">, <"))
	}

	wanted := statementNode(in.Scenario.Statement)
	var newExamples any
	if examples != nil {
		if err := examples.Decode(&newExamples); err != nil {
			return recordEditOutput{}, err
		}
	}
	action := "added"
	var expect func(scenarios []any) ([]any, error)
	switch {
	case existing != nil:
		action = "replaced"
		index := matches[0]
		change := examplesChange(existingExamples, in.Scenario.Examples)
		err = ed.replaceScenarioFields(existing, ed.itemLimit(scenarios, index, chain), wanted, change, examples, in.Scenario.Label)
		expect = func(list []any) ([]any, error) {
			item, ok := list[index].(map[string]any)
			if !ok {
				return nil, errors.New("the scenario is not a mapping")
			}
			item["statement"] = wanted.Value
			switch {
			case in.Scenario.Label == nil:
			case *in.Scenario.Label == "":
				delete(item, "label")
			default:
				item["label"] = *in.Scenario.Label
			}
			switch change {
			case examplesSet:
				item["examples"] = newExamples
			case examplesRemove:
				delete(item, "examples")
			}
			return list, nil
		}
	default:
		item := mappingNode(keyValue("id", scalarNode(in.Scenario.ID)))
		added := map[string]any{"id": in.Scenario.ID, "statement": wanted.Value}
		if in.Scenario.Label != nil && *in.Scenario.Label != "" {
			item.Content = append(item.Content, scalarNode("label"), scalarNode(*in.Scenario.Label))
			added["label"] = *in.Scenario.Label
		}
		item.Content = append(item.Content, scalarNode("statement"), wanted)
		if examples != nil {
			item.Content = append(item.Content, scalarNode("examples"), examples)
			added["examples"] = newExamples
		}
		if len(scenarios.Content) == 0 && scenarios.Style&yaml.FlowStyle != 0 {
			// scenarios: [] becomes a block list holding the new scenario.
			err = ed.apply(ed.setMappingValue(contract, scenariosKey, ed.followingLine([]mappingStep{{doc, contractKey}}), sequenceNode(item)))
		} else {
			err = ed.appendSequenceItem(scenarios, chain, item)
		}
		expect = func(list []any) ([]any, error) { return append(list, added), nil }
	}
	if err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w", reg.Rel(path), err)
	}
	updated := ed.bytes()

	if err := confirmOnlyEdited(rec.text, updated, func(doc map[string]any) error {
		contract, _ := doc["contract"].(map[string]any)
		if contract == nil {
			return errors.New("no contract")
		}
		list, _ := contract["scenarios"].([]any)
		list, err := expect(list)
		contract["scenarios"] = list
		return err
	}); err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w; nothing was written", reg.Rel(path), err)
	}
	return commitRecordEdit(reg, path, rec, updated, action)
}

// examplesAction is what an upsert does to an existing scenario's table.
type examplesAction int

const (
	examplesKeep examplesAction = iota
	examplesSet
	examplesRemove
)

// examplesChange decides the table edit: absent input keeps the table, []
// removes it, and a table equal by value keeps its lines.
func examplesChange(existing *yaml.Node, in *[]scenarioExamplesInput) examplesAction {
	switch {
	case in == nil:
		return examplesKeep
	case len(*in) == 0 && existing == nil:
		return examplesKeep
	case len(*in) == 0:
		return examplesRemove
	case existing != nil && sameExamples(existing, *in):
		return examplesKeep
	default:
		return examplesSet
	}
}

// confirmOnlyEdited decodes the record before and after the edit and requires
// the result to equal the old record with only the intended change applied,
// which expect makes on the decoded old record. A line splice works on text,
// so a slip at a block boundary — a keep-chomped scalar that swallows or
// loses blank lines, a comment taken for the end of a block — would change a
// value the edit never named; this check refuses such an edit instead of
// writing it.
func confirmOnlyEdited(before, after []byte, expect func(map[string]any) error) error {
	var want, got map[string]any
	if err := yaml.Unmarshal(before, &want); err != nil {
		return fmt.Errorf("the record does not decode (%v)", err)
	}
	if err := yaml.Unmarshal(after, &got); err != nil {
		return fmt.Errorf("the edit would leave invalid YAML (%v); edit this record by hand", err)
	}
	if err := expect(want); err != nil {
		return err
	}
	if reflect.DeepEqual(want, got) {
		return nil
	}
	var keys []string
	for k := range want {
		if !reflect.DeepEqual(want[k], got[k]) {
			keys = append(keys, k)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return fmt.Errorf("the edit would also change values it was not asked to change (under %s), likely because of how the record is laid out; edit this record by hand", strings.Join(keys, ", "))
}

// verificationAdd adds a test reference to verification.<kind>, or merges new
// scenario ids into the entry the test already has.
//
// @facet: authoring/guardrails/record-edit-tools
// @facet-role: primary
func verificationAdd(set facet.RegistrySet, in verificationAddInput) (recordEditOutput, error) {
	known := false
	for _, k := range verificationKinds {
		known = known || k == in.Kind
	}
	if !known {
		return recordEditOutput{}, fmt.Errorf("kind %q is not a verification kind; use one of %s", in.Kind, strings.Join(verificationKinds, ", "))
	}
	if len(in.Proves) == 0 {
		return recordEditOutput{}, errors.New("proves needs at least one scenario id")
	}
	reg, path, err := editableRecord(set, in.ID)
	if err != nil {
		return recordEditOutput{}, err
	}
	if err := refuseExtensionField(reg, path, facet.FieldPath{Name: "verification"}); err != nil {
		return recordEditOutput{}, err
	}
	file, _, _ := strings.Cut(in.Test, "::")
	file = strings.TrimSpace(file)
	if file == "" || filepath.IsAbs(file) || strings.HasPrefix(filepath.Clean(file), "..") {
		return recordEditOutput{}, fmt.Errorf("test %q must start with a path relative to %s", in.Test, reg.Root)
	}
	if info, err := os.Stat(filepath.Join(reg.Root, filepath.FromSlash(file))); err != nil || info.IsDir() {
		return recordEditOutput{}, fmt.Errorf("test file %s does not exist", file)
	}

	recordEditMu.Lock()
	defer recordEditMu.Unlock()
	rec, err := loadRecordText(path)
	if err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w", reg.Rel(path), err)
	}
	doc, err := parseRecordNode(rec.text)
	if err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w", reg.Rel(path), err)
	}
	if err := refuseAnchors(doc); err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w", reg.Rel(path), err)
	}
	scenarioIDs := map[string]bool{}
	var ordered []string
	if _, contract := mappingEntry(doc, "contract"); contract != nil {
		if _, scenarios := mappingEntry(contract, "scenarios"); scenarios != nil {
			for _, item := range scenarios.Content {
				if _, idNode := mappingEntry(item, "id"); idNode != nil {
					scenarioIDs[idNode.Value] = true
					ordered = append(ordered, idNode.Value)
				}
			}
		}
	}
	var unknown []string
	for _, id := range in.Proves {
		if !scenarioIDs[id] {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		return recordEditOutput{}, fmt.Errorf("%s has no scenario %s; its scenarios are: %s — add a missing one with scenario_upsert first",
			reg.Rel(path), strings.Join(unknown, ", "), strings.Join(ordered, ", "))
	}

	newEntry := testRefNode(in.Test, in.Proves)
	var decodedEntry any
	if err := newEntry.Decode(&decodedEntry); err != nil {
		return recordEditOutput{}, err
	}
	ed := newLineEditor(rec.text)
	verificationKey, verification := mappingEntry(doc, "verification")
	action := "added"
	// expect applies the same change to the decoded record, for the check
	// that nothing else moved.
	var expect func(verification map[string]any) error
	appendEntry := func(v map[string]any) error {
		list, _ := v[in.Kind].([]any)
		v[in.Kind] = append(list, decodedEntry)
		return nil
	}
	switch {
	case verification == nil:
		contractKey, _ := mappingEntry(doc, "contract")
		if contractKey < 0 {
			return recordEditOutput{}, fmt.Errorf("%s has no contract to place verification after", reg.Rel(path))
		}
		err = ed.insertMappingEntry(doc, []mappingStep{{doc, contractKey}},
			keyValue("verification", mappingNode(keyValue(in.Kind, sequenceNode(newEntry)))))
		expect = appendEntry
	case verification.Kind != yaml.MappingNode:
		return recordEditOutput{}, fmt.Errorf("%s: verification is not a mapping", reg.Rel(path))
	default:
		kindKey, list := mappingEntry(verification, in.Kind)
		chain := []mappingStep{{verification, kindKey}, {doc, verificationKey}}
		switch {
		case list == nil:
			err = ed.insertMappingEntry(verification, []mappingStep{{verification, len(verification.Content)/2 - 1}, {doc, verificationKey}},
				keyValue(in.Kind, sequenceNode(newEntry)))
			expect = appendEntry
		case list.Kind != yaml.SequenceNode:
			return recordEditOutput{}, fmt.Errorf("%s: verification.%s is not a list", reg.Rel(path), in.Kind)
		case len(list.Content) == 0 && list.Style&yaml.FlowStyle != 0:
			// unit_tests: [] becomes a block list holding the new entry.
			err = ed.apply(ed.setMappingValue(verification, kindKey, ed.followingLine([]mappingStep{{doc, verificationKey}}), sequenceNode(newEntry)))
			expect = appendEntry
		default:
			index := -1
			for i, entry := range list.Content {
				if _, idNode := mappingEntry(entry, "id"); idNode != nil && idNode.Value == in.Test {
					index = i
					break
				}
			}
			if index < 0 {
				err = ed.appendSequenceItem(list, chain, followSiblingStyle(newEntry, list))
				expect = appendEntry
				break
			}
			entry := list.Content[index]
			if entry.Style&yaml.FlowStyle != 0 {
				return recordEditOutput{}, fmt.Errorf("%s: the verification.%s entry for %q is written inline ({id: ..., proves: ...}); rewrite it as a block mapping first or edit it by hand", reg.Rel(path), in.Kind, in.Test)
			}
			_, proves := mappingEntry(entry, "proves")
			if proves == nil || proves.Kind != yaml.SequenceNode {
				return recordEditOutput{}, fmt.Errorf("%s: verification.%s entry %q has no proves list", reg.Rel(path), in.Kind, in.Test)
			}
			have := map[string]bool{}
			for _, p := range proves.Content {
				have[p.Value] = true
			}
			var added []any
			for _, id := range in.Proves {
				if !have[id] {
					have[id] = true
					proves.Content = append(proves.Content, scalarNode(id))
					added = append(added, id)
				}
			}
			if len(added) == 0 {
				return recordEditOutput{Path: reg.Rel(path), Action: "unchanged"}, nil
			}
			action = "merged"
			provesKey, _ := mappingEntry(entry, "proves")
			err = ed.apply(ed.setMappingValue(entry, provesKey, ed.itemLimit(list, index, chain), proves))
			expect = func(v map[string]any) error {
				entries, _ := v[in.Kind].([]any)
				e, ok := entries[index].(map[string]any)
				if !ok {
					return errors.New("the verification entry is not a mapping")
				}
				old, _ := e["proves"].([]any)
				e["proves"] = append(old, added...)
				return nil
			}
		}
	}
	if err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w", reg.Rel(path), err)
	}
	updated := ed.bytes()
	if err := confirmOnlyEdited(rec.text, updated, func(doc map[string]any) error {
		v, _ := doc["verification"].(map[string]any)
		if v == nil {
			v = map[string]any{}
			doc["verification"] = v
		}
		return expect(v)
	}); err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: %w; nothing was written", reg.Rel(path), err)
	}
	return commitRecordEdit(reg, path, rec, updated, action)
}

// commitRecordEdit validates the edited record and writes it only when the
// edit introduced no error. Errors the record already had are not the
// edit's doing; refusing on them would block every change to a record that
// is being repaired one step at a time.
func commitRecordEdit(reg facet.Registry, path string, rec recordText, after []byte, action string) (recordEditOutput, error) {
	rel := reg.Rel(path)
	if bytes.Equal(rec.text, after) {
		return recordEditOutput{Path: rel, Action: "unchanged"}, nil
	}
	written := rec.encode(after)
	rules := projectLintRules(reg.Root)
	errorsOf := func(rep facet.Report) []string {
		var out []string
		for _, f := range facet.ApplyLintRules(rep, rules).Findings {
			if f.Severity == facet.SeverityError && filepath.Join(reg.Root, f.Path) == path {
				out = append(out, f.Message)
			}
		}
		return out
	}
	old := map[string]int{}
	if rep, err := facet.ValidateRecordContent(reg, path, rec.raw); err == nil {
		for _, m := range errorsOf(rep) {
			old[m]++
		}
	}
	rep, err := facet.ValidateRecordContent(reg, path, written)
	if err != nil {
		return recordEditOutput{}, fmt.Errorf("%s: the edited record does not load (%v); nothing was written", rel, err)
	}
	var introduced []string
	for _, m := range errorsOf(rep) {
		if old[m] > 0 {
			old[m]--
			continue
		}
		introduced = append(introduced, "- "+m)
	}
	if len(introduced) > 0 {
		return recordEditOutput{}, fmt.Errorf("%s was not changed; the edit would add these errors:\n%s", rel, strings.Join(introduced, "\n"))
	}
	if err := writeFileAtomically(reg.CategoryDir("features"), path, rec.raw, written); err != nil {
		if errors.Is(err, errRecordChanged) {
			return recordEditOutput{}, fmt.Errorf("%s: %w; nothing was written", rel, err)
		}
		return recordEditOutput{}, err
	}
	out := recordEditOutput{Path: rel, Action: action, Diff: unifiedDiff(rel, rec.text, after)}
	var notes []string
	if info, err := os.Stat(reg.SchemaDir); err != nil || !info.IsDir() {
		notes = append(notes, "no schema directory at "+reg.Rel(reg.SchemaDir)+", so the record was checked without its schema")
	}
	if rec.addedNewline {
		notes = append(notes, "the file had no final newline; one was added")
	}
	out.Note = strings.Join(notes, "; ")
	return out, nil
}

// writeFileAtomically replaces path with data through a temporary file
// beside the file it writes, keeping that file's mode, so a reader never sees
// half a record. A record that is a symbolic link stays a link: the link is
// resolved, the resolved target must still lie inside dir (the same rule
// editableRecord applies, checked again because the link may have changed
// since), and the target is the file replaced. Renaming over the link itself
// would turn it into a regular file and cut it off from its target. Right
// before the rename it reads the file again: if it is no longer expect,
// someone else wrote it since the edit was computed, and replacing it would
// silently drop their change.
func writeFileAtomically(dir, path string, expect, data []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if !resolvedInside(dir, target) {
		return fmt.Errorf("%s resolves to %s, which lies outside %s; nothing was written", path, target, dir)
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, info.Mode().Perm()); err != nil {
		return err
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expect) {
		return errRecordChanged
	}
	return os.Rename(name, target)
}

func parseRecordNode(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("record is not valid YAML: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("record is not a YAML mapping")
	}
	return doc.Content[0], nil
}

// mappingEntry returns the key index and the value node of key in m, or -1
// and nil.
func mappingEntry(m *yaml.Node, key string) (int, *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return -1, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i / 2, m.Content[i+1]
		}
	}
	return -1, nil
}

func scalarNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func mappingNode(pairs ...[2]*yaml.Node) *yaml.Node {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, p := range pairs {
		m.Content = append(m.Content, p[0], p[1])
	}
	return m
}

func sequenceNode(items ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: items}
}

func keyValue(key string, value *yaml.Node) [2]*yaml.Node {
	return [2]*yaml.Node{scalarNode(key), value}
}

func testRefNode(test string, proves []string) *yaml.Node {
	id := scalarNode(test)
	if strings.Contains(test, ":") {
		id.Style = yaml.DoubleQuotedStyle
	}
	var ids []*yaml.Node
	seen := map[string]bool{}
	for _, p := range proves {
		if !seen[p] {
			seen[p] = true
			ids = append(ids, scalarNode(p))
		}
	}
	return mappingNode(keyValue("id", id), keyValue("proves", sequenceNode(ids...)))
}

// followSiblingStyle writes a new verification entry the way the last entry
// of its list is written — a quoted or plain id, an inline or block proves
// list — so the record keeps one look.
func followSiblingStyle(entry, list *yaml.Node) *yaml.Node {
	if len(list.Content) == 0 {
		return entry
	}
	last := list.Content[len(list.Content)-1]
	if _, id := mappingEntry(last, "id"); id != nil {
		_, own := mappingEntry(entry, "id")
		own.Style = id.Style
	}
	if _, proves := mappingEntry(last, "proves"); proves != nil {
		_, own := mappingEntry(entry, "proves")
		own.Style = proves.Style
	}
	return entry
}

// statementNode writes a multi-line statement as a literal block, the way
// records keep their Given / When / Then lines.
func statementNode(statement string) *yaml.Node {
	lines := strings.Split(strings.TrimRight(statement, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	n := scalarNode(strings.Join(lines, "\n"))
	if len(lines) > 1 {
		n.Value += "\n"
		n.Style = yaml.LiteralStyle
	}
	return n
}

func cellNode(cell any) (*yaml.Node, error) {
	switch v := cell.(type) {
	case string:
		return scalarNode(v), nil
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}, nil
	case int:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(v)}, nil
	case float64:
		tag := "!!float"
		if v == float64(int64(v)) {
			tag = "!!int"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: strconv.FormatFloat(v, 'f', -1, 64)}, nil
	default:
		return nil, fmt.Errorf("example cell %v is not a string, number or boolean", cell)
	}
}

func examplesNode(blocks []scenarioExamplesInput) (*yaml.Node, error) {
	seq := sequenceNode()
	for _, b := range blocks {
		block := mappingNode()
		if b.Name != "" {
			block.Content = append(block.Content, scalarNode("name"), scalarNode(b.Name))
		}
		if len(b.Columns) > 0 {
			cols := sequenceNode()
			cols.Style = yaml.FlowStyle
			for _, c := range b.Columns {
				cols.Content = append(cols.Content, scalarNode(c))
			}
			block.Content = append(block.Content, scalarNode("columns"), cols)
		}
		rows := sequenceNode()
		for _, r := range b.Rows {
			row := sequenceNode()
			row.Style = yaml.FlowStyle
			for _, c := range r {
				cell, err := cellNode(c)
				if err != nil {
					return nil, err
				}
				row.Content = append(row.Content, cell)
			}
			rows.Content = append(rows.Content, row)
		}
		block.Content = append(block.Content, scalarNode("rows"), rows)
		seq.Content = append(seq.Content, block)
	}
	return seq, nil
}

// sameExamples compares an examples node of the record with the input by
// value, the way both arrive at the validator.
func sameExamples(node *yaml.Node, in []scenarioExamplesInput) bool {
	var have any
	if err := node.Decode(&have); err != nil {
		return false
	}
	normalise := func(v any) (string, bool) {
		data, err := json.Marshal(v)
		if err != nil {
			return "", false
		}
		var out any
		if err := json.Unmarshal(data, &out); err != nil {
			return "", false
		}
		data, err = json.Marshal(out)
		return string(data), err == nil
	}
	a, okA := normalise(have)
	b, okB := normalise(in)
	return okA && okB && a == b
}

// mappingStep names one key of a mapping, from the innermost mapping outward;
// a chain of them says where a block ends: at the next key of the nearest
// mapping that has one.
type mappingStep struct {
	mapping *yaml.Node
	key     int
}

// lineEditor splices rendered YAML into the original lines, so every line
// outside the edited block stays exactly as written.
type lineEditor struct {
	lines        []string
	trailingNewl bool
}

func newLineEditor(data []byte) *lineEditor {
	text := string(data)
	ed := &lineEditor{trailingNewl: strings.HasSuffix(text, "\n")}
	text = strings.TrimSuffix(text, "\n")
	ed.lines = strings.Split(text, "\n")
	return ed
}

func (ed *lineEditor) bytes() []byte {
	out := strings.Join(ed.lines, "\n")
	if ed.trailingNewl {
		out += "\n"
	}
	return []byte(out)
}

// followingLine is the 1-based line of the first node after the block the
// chain's innermost key opens, or one past the last line.
func (ed *lineEditor) followingLine(chain []mappingStep) int {
	for _, step := range chain {
		next := 2 * (step.key + 1)
		if next < len(step.mapping.Content) {
			return step.mapping.Content[next].Line
		}
	}
	return len(ed.lines) + 1
}

// itemLimit is the 1-based line where whatever follows seq.Content[index]
// starts.
func (ed *lineEditor) itemLimit(seq *yaml.Node, index int, chain []mappingStep) int {
	if index+1 < len(seq.Content) {
		return seq.Content[index+1].Line
	}
	return ed.followingLine(chain)
}

// lineEdit replaces lines [from, to) with lines; from == to inserts.
type lineEdit struct {
	from, to int
	lines    []string
	err      error
}

// apply performs edits computed against the original lines, bottom first,
// so that each one's line numbers are still those of the parsed document.
func (ed *lineEditor) apply(edits ...lineEdit) error {
	for _, e := range edits {
		if e.err != nil {
			return e.err
		}
	}
	// Bottom first; at the same start line a replacement goes before an
	// insertion, so the inserted lines land above the replaced ones instead
	// of being replaced with them.
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].from != edits[j].from {
			return edits[i].from > edits[j].from
		}
		return edits[i].to > edits[j].to
	})
	for _, e := range edits {
		ed.splice(e.from, e.to, e.lines)
	}
	return nil
}

// valueEnd is the 0-based index one past the last line of key i's value in
// m, whose own block ends before the 1-based line limit.
func (ed *lineEditor) valueEnd(m *yaml.Node, i, limit int) int {
	next := limit
	if 2*(i+1) < len(m.Content) {
		next = m.Content[2*(i+1)].Line
	}
	return ed.blockEnd(next, m.Content[2*i].Column-1)
}

// setMappingValue renders key i of m with value in place of the lines the
// pair has now; a nil value removes the pair. Every other key keeps its
// lines, comments and style untouched.
func (ed *lineEditor) setMappingValue(m *yaml.Node, i, limit int, value *yaml.Node) lineEdit {
	key := m.Content[2*i]
	indent := key.Column - 1
	start := key.Line - 1
	if start < 0 || start >= len(ed.lines) || len(ed.lines[start]) < indent {
		return lineEdit{err: errors.New("cannot locate the key " + key.Value)}
	}
	// The first key of a list item shares its line with the '- '; that
	// prefix is kept, and the pair cannot be removed without the item.
	prefix := ed.lines[start][:indent]
	end := ed.valueEnd(m, i, limit)
	if value == nil {
		if strings.TrimSpace(prefix) != "" {
			return lineEdit{err: errors.New(key.Value + " opens its list item; edit this record by hand")}
		}
		return lineEdit{from: start, to: end}
	}
	rendered, err := render(mappingNode(keyValue(key.Value, value)), indent)
	if err != nil {
		return lineEdit{err: err}
	}
	rendered[0] = prefix + rendered[0][indent:]
	return lineEdit{from: start, to: end, lines: rendered}
}

// insertAfterValue renders a new pair right after the value of key i of m.
func (ed *lineEditor) insertAfterValue(m *yaml.Node, i, limit int, pair [2]*yaml.Node) lineEdit {
	indent := m.Content[2*i].Column - 1
	rendered, err := render(mappingNode(pair), indent)
	if err != nil {
		return lineEdit{err: err}
	}
	at := ed.valueEnd(m, i, limit)
	return lineEdit{from: at, to: at, lines: rendered}
}

// replaceScenarioFields changes the statement, the label and the examples of
// an existing scenario and nothing else: backing, tickets, source, variants,
// comments and the id line stay as they are written. change says what
// happens to the table (see examplesChange); a nil label keeps the label, ""
// removes it and any other value sets it, a new label going right after the
// id. An unchanged statement or an equal table keeps
// its lines, since a cell's quoting is not part of its value and rewriting it
// would put lines into the diff that the change did not touch.
func (ed *lineEditor) replaceScenarioFields(item *yaml.Node, limit int, wanted *yaml.Node, change examplesAction, examples *yaml.Node, label *string) error {
	statementKey, statement := mappingEntry(item, "statement")
	examplesKey, existing := mappingEntry(item, "examples")
	var edits []lineEdit
	switch {
	case statement == nil:
		return errors.New("the scenario has no statement")
	case statement.Value != wanted.Value:
		edits = append(edits, ed.setMappingValue(item, statementKey, limit, wanted))
	}
	if label != nil {
		labelKey, current := mappingEntry(item, "label")
		idKey, _ := mappingEntry(item, "id")
		switch {
		case current == nil && *label == "":
		case current != nil && *label == "":
			edits = append(edits, ed.setMappingValue(item, labelKey, limit, nil))
		case current != nil && current.Value == *label:
		case current != nil:
			edits = append(edits, ed.setMappingValue(item, labelKey, limit, scalarNode(*label)))
		case idKey < 0:
			return errors.New("the scenario has no id")
		default:
			edits = append(edits, ed.insertAfterValue(item, idKey, limit, keyValue("label", scalarNode(*label))))
		}
	}
	switch {
	case change == examplesSet && existing == nil:
		edits = append(edits, ed.insertAfterValue(item, statementKey, limit, keyValue("examples", examples)))
	case change == examplesSet:
		edits = append(edits, ed.setMappingValue(item, examplesKey, limit, examples))
	case change == examplesRemove:
		edits = append(edits, ed.setMappingValue(item, examplesKey, limit, nil))
	}
	return ed.apply(edits...)
}

// blockEnd returns the 0-based index one past the last line of a block that
// runs up to the 1-based line limit, leaving out blank lines and comments
// indented no deeper than indent: those belong to what follows.
func (ed *lineEditor) blockEnd(limit, indent int) int {
	end := limit - 1
	if end > len(ed.lines) {
		end = len(ed.lines)
	}
	for end > 0 {
		l := ed.lines[end-1]
		trimmed := strings.TrimLeft(l, " ")
		if trimmed == "" || (strings.HasPrefix(trimmed, "#") && len(l)-len(trimmed) <= indent) {
			end--
			continue
		}
		break
	}
	return end
}

// dashColumn returns the 0-based column of the '-' that opens a block
// sequence item.
func (ed *lineEditor) dashColumn(item *yaml.Node) (int, error) {
	if item.Line < 1 || item.Line > len(ed.lines) {
		return 0, errors.New("cannot locate the list item")
	}
	l := ed.lines[item.Line-1]
	col := len(l) - len(strings.TrimLeft(l, " "))
	if col >= len(l) || l[col] != '-' || col >= item.Column-1 {
		return 0, errors.New("list items must start with '- ' on the line of their first key; edit this record by hand")
	}
	return col, nil
}

func render(n *yaml.Node, indent int) ([]string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	pad := strings.Repeat(" ", indent)
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return lines, nil
}

func (ed *lineEditor) splice(from, to int, with []string) {
	out := append([]string{}, ed.lines[:from]...)
	out = append(out, with...)
	ed.lines = append(out, ed.lines[to:]...)
}

func (ed *lineEditor) checkBlockSequence(seq *yaml.Node) error {
	if seq.Style&yaml.FlowStyle != 0 || len(seq.Content) == 0 {
		return errors.New("the list is written inline ([...]); rewrite it as a block list first")
	}
	return nil
}

// appendSequenceItem renders item after the last item of seq.
func (ed *lineEditor) appendSequenceItem(seq *yaml.Node, chain []mappingStep, item *yaml.Node) error {
	if err := ed.checkBlockSequence(seq); err != nil {
		return err
	}
	col, err := ed.dashColumn(seq.Content[len(seq.Content)-1])
	if err != nil {
		return err
	}
	rendered, err := render(sequenceNode(item), col)
	if err != nil {
		return err
	}
	at := ed.blockEnd(ed.followingLine(chain), col)
	ed.splice(at, at, rendered)
	return nil
}

// insertMappingEntry renders a new key/value pair into m, after the block of
// the key the chain's first step names.
func (ed *lineEditor) insertMappingEntry(m *yaml.Node, chain []mappingStep, pair [2]*yaml.Node) error {
	if m.Kind != yaml.MappingNode || len(m.Content) == 0 || m.Style&yaml.FlowStyle != 0 {
		return errors.New("the mapping is written inline; rewrite it as a block first")
	}
	indent := m.Content[0].Column - 1
	rendered, err := render(mappingNode(pair), indent)
	if err != nil {
		return err
	}
	at := ed.blockEnd(ed.followingLine(chain), indent)
	ed.splice(at, at, rendered)
	return nil
}

// unifiedDiff describes the one contiguous change a record edit makes, with
// three lines of context.
func unifiedDiff(rel string, before, after []byte) string {
	a := strings.Split(strings.TrimSuffix(string(before), "\n"), "\n")
	b := strings.Split(strings.TrimSuffix(string(after), "\n"), "\n")
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	const contextLines = 3
	start := max(prefix-contextLines, 0)
	endA := min(len(a)-suffix+contextLines, len(a))
	endB := min(len(b)-suffix+contextLines, len(b))
	header := func(from, to int) string {
		n := to - from
		if n == 0 {
			return fmt.Sprintf("%d,0", from)
		}
		return fmt.Sprintf("%d,%d", from+1, n)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n@@ -%s +%s @@\n", rel, rel, header(start, endA), header(start, endB))
	for i := start; i < prefix; i++ {
		out.WriteString(" " + a[i] + "\n")
	}
	for i := prefix; i < len(a)-suffix; i++ {
		out.WriteString("-" + a[i] + "\n")
	}
	for i := prefix; i < len(b)-suffix; i++ {
		out.WriteString("+" + b[i] + "\n")
	}
	for i := len(a) - suffix; i < endA; i++ {
		out.WriteString(" " + a[i] + "\n")
	}
	return out.String()
}
