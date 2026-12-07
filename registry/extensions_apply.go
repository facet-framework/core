// @facet: registry/layout/record-extensions
// @facet-role: related
package facet

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	yamlv3 "gopkg.in/yaml.v3"
)

// The writers below move YAML text, not decoded values: a block that moves
// between the main record and an extension keeps its comments, its block
// scalars and its key order, and every line outside a moved block stays byte
// for byte as it was.

// textBlock is one mapping entry cut out of a YAML document: its key and its
// lines, including comment lines written directly above the key. Lines keep
// their original indentation; column is the key's column.
type textBlock struct {
	key    string
	column int
	lines  []string
	// from is the suffix of the extension the block was read from, empty
	// for the main record.
	from string
}

// reindent shifts the block so its key starts at column to.
func (b textBlock) reindent(to int) []string {
	delta := to - b.column
	out := make([]string, len(b.lines))
	for i, line := range b.lines {
		switch {
		case strings.TrimSpace(line) == "":
			out[i] = line
		case delta > 0:
			out[i] = strings.Repeat(" ", delta) + line
		default:
			trim := -delta
			for trim > 0 && strings.HasPrefix(line, " ") {
				line = line[1:]
				trim--
			}
			out[i] = line
		}
	}
	return out
}

func yamlLines(data []byte) []string {
	text := string(data)
	if text == "" {
		return nil
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	lines := strings.SplitAfter(text, "\n")
	return lines[:len(lines)-1]
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// blockRange returns the 0-based half-open line range of the mapping entry
// whose key sits on keyLine (1-based) at column (1-based, as yaml.v3 counts).
// The entry runs until the first non-blank line indented no deeper than the
// key, except a sequence item at the key's own column (an indentless
// sequence). Comment lines directly above the key belong to it.
func blockRange(lines []string, keyLine, column int) (int, int) {
	col := column - 1
	start := keyLine - 1
	end := start + 1
	for end < len(lines) {
		line := strings.TrimRight(lines[end], "\r\n")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			end++
			continue
		}
		ind := indentOf(line)
		if ind > col || (ind == col && (strings.HasPrefix(trimmed, "- ") || trimmed == "-")) {
			end++
			continue
		}
		break
	}
	for end > start+1 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	for start > 0 {
		prev := strings.TrimRight(lines[start-1], "\r\n")
		if strings.HasPrefix(strings.TrimSpace(prev), "#") && indentOf(prev) == col {
			start--
			continue
		}
		break
	}
	return start, end
}

func parseDoc(data []byte) (*yamlv3.Node, error) {
	var doc yamlv3.Node
	if err := yamlv3.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		return &yamlv3.Node{Kind: yamlv3.MappingNode}, nil
	}
	root := doc.Content[0]
	if root.Kind != yamlv3.MappingNode {
		return nil, fmt.Errorf("the document is not a mapping")
	}
	return root, nil
}

func mappingValue(m *yamlv3.Node, key string) *yamlv3.Node {
	if m == nil || m.Kind != yamlv3.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// cut is a line range to remove from a document.
type cut struct{ from, to int }

func removeRanges(lines []string, cuts []cut) []string {
	sort.Slice(cuts, func(i, j int) bool { return cuts[i].from > cuts[j].from })
	out := append([]string(nil), lines...)
	for _, c := range cuts {
		// A removed block between two blank lines would leave a double gap.
		to := c.to
		if c.from > 0 && to < len(out) && strings.TrimSpace(out[c.from-1]) == "" && strings.TrimSpace(out[to]) == "" {
			to++
		}
		out = append(out[:c.from], out[to:]...)
	}
	return out
}

// extensionText is an extension file held as text blocks.
type extensionText struct {
	preamble  []string
	top       []textBlock
	scenarios map[string][]textBlock // keyed by scenario id; blocks at any column
	order     []string               // scenario ids in file order
}

func (e *extensionText) empty() bool {
	if len(e.top) > 0 {
		return false
	}
	for _, blocks := range e.scenarios {
		if len(blocks) > 0 {
			return false
		}
	}
	return true
}

func (e *extensionText) hasTop(key string) bool {
	for _, b := range e.top {
		if b.key == key {
			return true
		}
	}
	return false
}

func (e *extensionText) hasScenarioField(id, key string) bool {
	for _, b := range e.scenarios[id] {
		if b.key == key {
			return true
		}
	}
	return false
}

// errSkipRecord marks a record the writer cannot rearrange safely; the run
// goes on with the other records and reports it at the end.
type errSkipRecord struct{ msg string }

func (e errSkipRecord) Error() string { return e.msg }

func (e *extensionText) addScenarioBlock(id string, b textBlock) {
	if e.scenarios == nil {
		e.scenarios = map[string][]textBlock{}
	}
	if _, ok := e.scenarios[id]; !ok {
		e.order = append(e.order, id)
	}
	e.scenarios[id] = append(e.scenarios[id], b)
}

func parseExtensionText(data []byte) (*extensionText, error) {
	ext := &extensionText{scenarios: map[string][]textBlock{}}
	if len(bytes.TrimSpace(data)) == 0 {
		return ext, nil
	}
	root, err := parseDoc(data)
	if err != nil {
		return nil, err
	}
	lines := yamlLines(data)
	if len(root.Content) > 0 {
		first, _ := blockRange(lines, root.Content[0].Line, root.Content[0].Column)
		ext.preamble = append(ext.preamble, lines[:first]...)
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i], root.Content[i+1]
		if extensionMeta[key.Value] {
			continue
		}
		if key.Value == "contract" {
			seq := mappingValue(value, "scenarios")
			if seq == nil || seq.Kind != yamlv3.SequenceNode {
				continue
			}
			for _, item := range seq.Content {
				idNode := mappingValue(item, "id")
				if idNode == nil {
					continue
				}
				if _, ok := ext.scenarios[idNode.Value]; !ok {
					ext.order = append(ext.order, idNode.Value)
					ext.scenarios[idNode.Value] = nil
				}
				for j := 0; j+1 < len(item.Content); j += 2 {
					k := item.Content[j]
					if k.Value == "id" {
						continue
					}
					if ext.hasScenarioField(idNode.Value, k.Value) {
						return nil, fmt.Errorf("scenario %q field %q is written twice", idNode.Value, k.Value)
					}
					from, to := blockRange(lines, k.Line, k.Column)
					ext.scenarios[idNode.Value] = append(ext.scenarios[idNode.Value],
						textBlock{key: k.Value, column: k.Column - 1, lines: lines[from:to]})
				}
			}
			continue
		}
		if ext.hasTop(key.Value) {
			return nil, fmt.Errorf("field %q is written twice", key.Value)
		}
		from, to := blockRange(lines, key.Line, key.Column)
		ext.top = append(ext.top, textBlock{key: key.Value, column: key.Column - 1, lines: lines[from:to]})
	}
	return ext, nil
}

// render writes the extension file. Scenario entries follow the main
// record's scenario order; ids the main record lacks keep their place at
// the end, so lint can report them.
func (e *extensionText) render(schemaVersion, id string, scenarioOrder []string) []byte {
	var b strings.Builder
	for _, line := range e.preamble {
		b.WriteString(line)
	}
	if schemaVersion == "" {
		schemaVersion = "0.1"
	}
	fmt.Fprintf(&b, "schema_version: %q\nextends: %s\n", schemaVersion, id)
	for _, block := range e.top {
		for _, line := range block.reindent(0) {
			b.WriteString(line)
		}
	}
	var ids []string
	seen := map[string]bool{}
	for _, sid := range scenarioOrder {
		if len(e.scenarios[sid]) > 0 && !seen[sid] {
			ids = append(ids, sid)
			seen[sid] = true
		}
	}
	for _, sid := range e.order {
		if len(e.scenarios[sid]) > 0 && !seen[sid] {
			ids = append(ids, sid)
			seen[sid] = true
		}
	}
	if len(ids) > 0 {
		b.WriteString("contract:\n  scenarios:\n")
		for _, sid := range ids {
			fmt.Fprintf(&b, "    - id: %s\n", sid)
			for _, block := range e.scenarios[sid] {
				for _, line := range block.reindent(6) {
					b.WriteString(line)
				}
			}
		}
	}
	return []byte(b.String())
}

// ExtensionChange is one file the extension writer created, changed or
// deleted.
type ExtensionChange struct {
	Path    string `json:"path"`
	Action  string `json:"action"` // written or deleted
	content []byte
}

// recordFiles is one record's main text and extension texts, ready to be
// rearranged and written back.
type recordFiles struct {
	reg      Registry
	mainPath string
	main     []byte
	exts     map[string]*extensionText
	original map[string][]byte
}

func loadRecordFiles(reg Registry, mainPath string) (*recordFiles, error) {
	main, err := os.ReadFile(mainPath)
	if err != nil {
		return nil, err
	}
	rf := &recordFiles{reg: reg, mainPath: mainPath, main: main, exts: map[string]*extensionText{}, original: map[string][]byte{}}
	for _, suffix := range reg.Extensions.Suffixes() {
		path := ExtensionPath(mainPath, suffix)
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			rf.exts[suffix] = &extensionText{scenarios: map[string][]textBlock{}}
			continue
		}
		if err != nil {
			return nil, err
		}
		ext, err := parseExtensionText(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", reg.Rel(path), err)
		}
		rf.exts[suffix] = ext
		rf.original[suffix] = data
	}
	return rf, nil
}

// arrange moves every block to the file the configuration names.
func (rf *recordFiles) arrange() error {
	cfg := rf.reg.Extensions
	root, err := parseDoc(rf.main)
	if err != nil {
		return fmt.Errorf("%s: %w", rf.reg.Rel(rf.mainPath), err)
	}
	lines := yamlLines(rf.main)
	var cuts []cut
	rel := rf.reg.Rel
	extRel := func(suffix string) string { return rel(ExtensionPath(rf.mainPath, suffix)) }
	// A field in two files is never merged or overwritten: which copy is
	// right is the author's decision, so nothing is written.
	duplicate := func(field, other string) error {
		return fmt.Errorf("%s is written both in %s and in %s; keep it in one of them by hand, nothing was written",
			field, rel(rf.mainPath), other)
	}
	// Main record → extensions.
	for i := 0; i+1 < len(root.Content); i += 2 {
		key := root.Content[i]
		if key.Value == "contract" {
			seq := mappingValue(root.Content[i+1], "scenarios")
			if seq == nil || seq.Kind != yamlv3.SequenceNode {
				continue
			}
			for _, item := range seq.Content {
				idNode := mappingValue(item, "id")
				if idNode == nil || item.Kind != yamlv3.MappingNode || item.Style&yamlv3.FlowStyle != 0 {
					continue
				}
				for j := 0; j+1 < len(item.Content); j += 2 {
					k := item.Content[j]
					suffix := cfg.Placement(FieldPath{Scenario: true, Name: k.Value})
					if suffix == "" || k.Value == "id" {
						continue
					}
					if j == 0 {
						// The key shares its line with the item's '- '; moving
						// it would cut the item marker.
						return errSkipRecord{fmt.Sprintf("%s: scenario %q starts with %q; put 'id' first so the field can move, this record was skipped",
							rel(rf.mainPath), idNode.Value, k.Value)}
					}
					if rf.exts[suffix].hasScenarioField(idNode.Value, k.Value) {
						return duplicate(fmt.Sprintf("scenario %q field %q", idNode.Value, k.Value), extRel(suffix))
					}
					from, to := blockRange(lines, k.Line, k.Column)
					rf.exts[suffix].addScenarioBlock(idNode.Value, textBlock{key: k.Value, column: k.Column - 1, lines: lines[from:to]})
					cuts = append(cuts, cut{from, to})
				}
			}
			continue
		}
		suffix := cfg.Placement(FieldPath{Name: key.Value})
		if suffix == "" {
			continue
		}
		if rf.exts[suffix].hasTop(key.Value) {
			return duplicate(fmt.Sprintf("field %q", key.Value), extRel(suffix))
		}
		from, to := blockRange(lines, key.Line, key.Column)
		rf.exts[suffix].top = append(rf.exts[suffix].top, textBlock{key: key.Value, column: key.Column - 1, lines: lines[from:to]})
		cuts = append(cuts, cut{from, to})
	}
	lines = removeRanges(lines, cuts)

	// Extensions → wherever the configuration now places each field.
	var backTop []textBlock
	backScenario := map[string][]textBlock{}
	mainKeys := map[string]bool{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if cfg.Placement(FieldPath{Name: root.Content[i].Value}) == "" {
			mainKeys[root.Content[i].Value] = true
		}
	}
	for _, suffix := range cfg.Suffixes() {
		ext := rf.exts[suffix]
		var keep []textBlock
		for _, block := range ext.top {
			block.from = suffix
			switch owner := cfg.Placement(FieldPath{Name: block.key}); owner {
			case suffix:
				keep = append(keep, block)
			case "":
				if mainKeys[block.key] {
					return duplicate(fmt.Sprintf("field %q", block.key), extRel(suffix))
				}
				backTop = append(backTop, block)
			default:
				if rf.exts[owner].hasTop(block.key) {
					return fmt.Errorf("field %q is written both in %s and in %s; keep it in one of them by hand, nothing was written",
						block.key, extRel(suffix), extRel(owner))
				}
				rf.exts[owner].top = append(rf.exts[owner].top, block)
			}
		}
		ext.top = keep
		for _, sid := range append([]string(nil), ext.order...) {
			var stay []textBlock
			for _, block := range ext.scenarios[sid] {
				block.from = suffix
				switch owner := cfg.Placement(FieldPath{Scenario: true, Name: block.key}); owner {
				case suffix:
					stay = append(stay, block)
				case "":
					backScenario[sid] = append(backScenario[sid], block)
				default:
					if rf.exts[owner].hasScenarioField(sid, block.key) {
						return fmt.Errorf("scenario %q field %q is written both in %s and in %s; keep it in one of them by hand, nothing was written",
							sid, block.key, extRel(suffix), extRel(owner))
					}
					rf.exts[owner].addScenarioBlock(sid, block)
				}
			}
			ext.scenarios[sid] = stay
		}
	}
	if len(backTop) > 0 || len(backScenario) > 0 {
		if lines, err = rf.returnToMain(lines, backTop, backScenario); err != nil {
			return err
		}
	}
	rf.main = []byte(strings.Join(lines, ""))
	return nil
}

// returnToMain writes blocks back into the main record: per-scenario fields
// at the end of their scenario, top-level fields at the end of the record.
func (rf *recordFiles) returnToMain(lines []string, top []textBlock, scenarios map[string][]textBlock) ([]string, error) {
	rel := rf.reg.Rel
	if len(scenarios) > 0 {
		root, err := parseDoc([]byte(strings.Join(lines, "")))
		if err != nil {
			return nil, fmt.Errorf("%s: cannot return scenario fields to the main record: %w; nothing was written", rel(rf.mainPath), err)
		}
		seq := mappingValue(mappingValue(root, "contract"), "scenarios")
		type insert struct {
			at    int
			lines []string
		}
		var inserts []insert
		if seq != nil {
			for _, item := range seq.Content {
				idNode := mappingValue(item, "id")
				if idNode == nil || len(scenarios[idNode.Value]) == 0 || len(item.Content) == 0 || item.Kind != yamlv3.MappingNode {
					continue
				}
				// A field cannot be inserted as text into a flow mapping
				// ('- {id: s, ...}'); without this the field would be reported
				// as having no matching scenario.
				if item.Style&yamlv3.FlowStyle != 0 {
					return nil, fmt.Errorf("%s: scenario %q is written in flow style; write it in block style so its fields can return, nothing was written",
						rel(rf.mainPath), idNode.Value)
				}
				for j := 0; j+1 < len(item.Content); j += 2 {
					for _, block := range scenarios[idNode.Value] {
						if item.Content[j].Value == block.key {
							return nil, fmt.Errorf("scenario %q field %q is written both in %s and in %s; keep it in one of them by hand, nothing was written",
								idNode.Value, block.key, rel(rf.mainPath), rel(ExtensionPath(rf.mainPath, block.from)))
						}
					}
				}
				last := item.Content[len(item.Content)-2]
				_, end := blockRange(lines, last.Line, last.Column)
				var add []string
				for _, block := range scenarios[idNode.Value] {
					add = append(add, block.reindent(item.Content[0].Column-1)...)
				}
				inserts = append(inserts, insert{end, add})
				delete(scenarios, idNode.Value)
			}
		}
		// A block whose scenario the main record no longer has would be lost
		// together with its emptied extension file.
		if len(scenarios) > 0 {
			var left []string
			for sid, blocks := range scenarios {
				for _, b := range blocks {
					left = append(left, fmt.Sprintf("scenario %q field %q in %s", sid, b.key, rel(ExtensionPath(rf.mainPath, b.from))))
				}
			}
			sort.Strings(left)
			return nil, fmt.Errorf("%s has no matching scenario for %s; rename or remove the entries by hand, nothing was written",
				rel(rf.mainPath), strings.Join(left, ", "))
		}
		sort.Slice(inserts, func(i, j int) bool { return inserts[i].at > inserts[j].at })
		for _, in := range inserts {
			lines = append(lines[:in.at], append(in.lines, lines[in.at:]...)...)
		}
	}
	if len(lines) > 0 && !strings.HasSuffix(lines[len(lines)-1], "\n") {
		lines[len(lines)-1] += "\n"
	}
	for _, block := range top {
		lines = append(lines, block.reindent(0)...)
	}
	return lines, nil
}

// changes renders every file that differs from what is on disk.
func (rf *recordFiles) changes(original []byte) ([]ExtensionChange, error) {
	var out []ExtensionChange
	if !bytes.Equal(original, rf.main) {
		out = append(out, ExtensionChange{Path: rf.mainPath, Action: "written", content: rf.main})
	}
	var fields map[string]any
	if err := yamlv3.Unmarshal(rf.main, &fields); err != nil {
		return nil, fmt.Errorf("%s: the rearranged record does not parse: %w", rf.reg.Rel(rf.mainPath), err)
	}
	id, _ := fields["id"].(string)
	version, _ := fields["schema_version"].(string)
	var order []string
	if c, ok := fields["contract"].(map[string]any); ok {
		if list, ok := c["scenarios"].([]any); ok {
			for _, item := range list {
				if s, ok := item.(map[string]any); ok {
					if sid, ok := s["id"].(string); ok {
						order = append(order, sid)
					}
				}
			}
		}
	}
	for _, suffix := range rf.reg.Extensions.Suffixes() {
		ext := rf.exts[suffix]
		path := ExtensionPath(rf.mainPath, suffix)
		before, existed := rf.original[suffix]
		if ext.empty() {
			if existed {
				out = append(out, ExtensionChange{Path: path, Action: "deleted"})
			}
			continue
		}
		data := ext.render(version, id, order)
		if existed && bytes.Equal(before, data) {
			continue
		}
		if existed && !rf.touched(suffix) {
			continue
		}
		out = append(out, ExtensionChange{Path: path, Action: "written", content: data})
	}
	return out, nil
}

// touched reports whether arrange changed what an existing extension holds.
// An untouched extension keeps its exact bytes even when a re-render would
// lay it out differently.
func (rf *recordFiles) touched(suffix string) bool {
	before, err := parseExtensionText(rf.original[suffix])
	if err != nil {
		return true
	}
	return !sameBlocks(before, rf.exts[suffix])
}

func sameBlocks(a, b *extensionText) bool {
	key := func(e *extensionText) string {
		var s strings.Builder
		for _, t := range e.top {
			s.WriteString(t.key + "\x00" + strings.Join(t.lines, "") + "\x01")
		}
		ids := make([]string, 0, len(e.scenarios))
		for id, blocks := range e.scenarios {
			if len(blocks) > 0 {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		for _, id := range ids {
			s.WriteString(id + "\x02")
			for _, t := range e.scenarios[id] {
				s.WriteString(t.key + "\x00" + strings.Join(t.reindent(6), "") + "\x01")
			}
		}
		return s.String()
	}
	return key(a) == key(b)
}

// ApplyExtensions rearranges every feature record of reg so each field lives
// where the 'extensions' configuration puts it: configured fields move out of
// the main record into <stem>.<suffix>.yaml, and fields no longer configured
// move back into the main record. Running it twice changes nothing the second
// time. With dryRun nothing is written.
func ApplyExtensions(reg Registry, dryRun bool) ([]ExtensionChange, error) {
	if problems := reg.ValidateExtensions(); len(problems) > 0 {
		return nil, fmt.Errorf("invalid 'extensions' configuration: %s", strings.Join(problems, "; "))
	}
	dir := reg.CategoryDir("features")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, nil
	}
	var mains []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".yaml" {
			return nil
		}
		if _, _, ok := SplitExtensionPath(path); ok {
			return nil
		}
		mains = append(mains, path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(mains)
	// Extensions of suffixes no longer configured are read too, so their
	// fields can return to the main record.
	stale, err := staleExtensionSuffixes(dir, reg.Extensions)
	if err != nil {
		return nil, err
	}
	var all []ExtensionChange
	var skipped []string
	for _, mainPath := range mains {
		changes, err := arrangeRecord(reg, mainPath, stale)
		var skip errSkipRecord
		if errors.As(err, &skip) {
			skipped = append(skipped, skip.msg)
			continue
		}
		if err != nil {
			return nil, err
		}
		all = append(all, changes...)
	}
	if !dryRun {
		if err := applyChanges(all); err != nil {
			return all, err
		}
	}
	if len(skipped) > 0 {
		return all, &SkippedRecordsError{Records: skipped}
	}
	return all, nil
}

// SkippedRecordsError lists the records ApplyExtensions left as they were.
// Every other record was still rearranged, so the changes returned with it
// are real and must be reported.
type SkippedRecordsError struct{ Records []string }

func (e *SkippedRecordsError) Error() string {
	return fmt.Sprintf("%d record(s) skipped:\n  %s", len(e.Records), strings.Join(e.Records, "\n  "))
}

// applyChanges writes extension files first, then main records, and deletes
// emptied extensions last: an interrupted run leaves a field in two places,
// which lint reports, rather than in none.
func applyChanges(changes []ExtensionChange) error {
	rank := func(c ExtensionChange) int {
		switch {
		case c.Action == "deleted":
			return 2
		case isExtensionFile(c.Path):
			return 0
		default:
			return 1
		}
	}
	ordered := append([]ExtensionChange(nil), changes...)
	sort.SliceStable(ordered, func(i, j int) bool { return rank(ordered[i]) < rank(ordered[j]) })
	for _, c := range ordered {
		if err := applyChange(c); err != nil {
			return err
		}
	}
	return nil
}

func isExtensionFile(path string) bool {
	_, _, ok := SplitExtensionPath(path)
	return ok
}

// staleExtensionSuffixes lists valid suffixes found on disk that the
// configuration no longer declares.
func staleExtensionSuffixes(dir string, cfg ExtensionConfig) ([]string, error) {
	found := map[string]bool{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if _, suffix, ok := SplitExtensionPath(path); ok && !d.IsDir() && ValidExtensionSuffix(suffix) && !cfg.Declares(suffix) {
			found[suffix] = true
		}
		return nil
	})
	var out []string
	for s := range found {
		out = append(out, s)
	}
	sort.Strings(out)
	return out, err
}

func arrangeRecord(reg Registry, mainPath string, stale []string) ([]ExtensionChange, error) {
	// Stale suffixes are treated as declared extensions that hold no field,
	// so everything in them moves back and the file is deleted.
	if len(stale) > 0 {
		cfg := ExtensionConfig{}
		for k, v := range reg.Extensions {
			cfg[k] = v
		}
		for _, s := range stale {
			cfg[s] = nil
		}
		reg.Extensions = cfg
	}
	rf, err := loadRecordFiles(reg, mainPath)
	if err != nil {
		return nil, err
	}
	original := rf.main
	if err := rf.arrange(); err != nil {
		return nil, err
	}
	return rf.changes(original)
}

func applyChange(c ExtensionChange) error {
	if c.Action == "deleted" {
		return os.Remove(c.Path)
	}
	return writeFileAtomic(c.Path, c.content)
}

// WriteRecordField writes one top-level field of a record to the file the
// configuration places it in. block is the complete YAML text of the field,
// starting with "key:" at column zero, or empty to remove the field. A copy
// left in any other file of the record is removed, so the field ends up in
// exactly one place.
func WriteRecordField(reg Registry, mainPath, key, block string) error {
	rf, err := loadRecordFiles(reg, mainPath)
	if err != nil {
		return err
	}
	original := rf.main
	if err := rf.arrange(); err != nil {
		return err
	}
	target := reg.Extensions.Placement(FieldPath{Name: key})
	newBlock := textBlock{key: key, column: 0, lines: yamlLines([]byte(block))}
	if target == "" {
		rf.main = spliceTopLevelBlock(rf.main, key, block)
		if block == "" {
			rf.main = removeTopLevelBlock(rf.main, key)
		}
	} else {
		ext := rf.exts[target]
		replaced := false
		for i, b := range ext.top {
			if b.key == key {
				if block == "" {
					ext.top = append(ext.top[:i], ext.top[i+1:]...)
				} else {
					ext.top[i] = newBlock
				}
				replaced = true
				break
			}
		}
		if !replaced && block != "" {
			ext.top = append(ext.top, newBlock)
		}
	}
	changes, err := rf.changes(original)
	if err != nil {
		return err
	}
	return applyChanges(changes)
}

// removeTopLevelBlock deletes a top-level key and its block from a document.
func removeTopLevelBlock(src []byte, key string) []byte {
	root, err := parseDoc(src)
	if err != nil {
		return src
	}
	lines := yamlLines(src)
	for i := 0; i+1 < len(root.Content); i += 2 {
		if k := root.Content[i]; k.Value == key {
			from, to := blockRange(lines, k.Line, k.Column)
			return []byte(strings.Join(removeRanges(lines, []cut{{from, to}}), ""))
		}
	}
	return src
}
