// @facet: registry/layout/surface-references
// @facet-role: primary
package facet

import (
	"bufio"
	"bytes"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// SurfaceKind names the anchor kind a data-facet-ref attribute produces. A
// surface reference says which feature a UI element presents; it never says
// where the feature is implemented, so it is kept apart from the comment
// anchors every primary-anchor check counts.
const SurfaceKind = "surface"

// surfaceAttrRe finds a data-facet-ref attribute whose value is static: double-
// or single-quoted as in HTML and Vue templates, unquoted as HTML allows, or a
// quoted literal or a template literal in braces as JSX allows. The name is
// matched without regard to case, as HTML does. The character in front of the
// name must not continue it, so a Vue binding (:data-facet-ref,
// v-bind:data-facet-ref), an Angular binding ([attr.data-facet-ref]), a CSS
// attribute selector ([data-facet-ref="…"]) or a longer attribute name ending
// in the same letters never matches. The pattern also serves the markup scanner
// after it has identified the start of an attribute.
const surfaceAttrPattern = `(?i:data-facet-ref)[ \t\r\n\f]*=[ \t\r\n\f]*(?:` +
	`"([^"\n]*)"|'([^'\n]*)'|` +
	`\{[ \t\r\n\f]*"([^"\n]*)"[ \t\r\n\f]*\}|\{[ \t\r\n\f]*'([^'\n]*)'[ \t\r\n\f]*\}|` +
	"\\{[ \\t\\r\\n\\f]*`([^`\\n]*)`[ \\t\\r\\n\\f]*\\}|" +
	"([^\\s\"'=<>\x60{}\\[\\]]+))"

var surfaceAttrRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9_:.\-\[])` + surfaceAttrPattern)
var markupSurfaceAttrRe = regexp.MustCompile(`^` + surfaceAttrPattern)

// surfaceValueRe is the value grammar: [registry:]feature-id[#scenario[,scenario…]].
// The feature id and the registry prefix follow the @facet: tag; the scenario
// ids follow the schema's scenario id pattern.
var surfaceValueRe = regexp.MustCompile(`^(?:([a-z][a-z0-9-]*):)?([a-z][a-z0-9-]*/[a-z][a-z0-9-]*/[a-z][a-z0-9-]+)(?:#([a-z][a-z0-9-]*(?:[ \t]*,[ \t]*[a-z][a-z0-9-]*)*))?$`)

// surfaceMarkupExts are the files whose markup an element is declared in. A
// value there that breaks the grammar is an error. In surfaceScriptExts the
// attribute also appears in strings that are no element — a test asserting
// on rendered HTML, a fixture — so a malformed value there is only a
// warning. No other file is read for surfaces: a Go, Python or YAML string
// holding the attribute is data, not a UI element.
var surfaceMarkupExts = map[string]bool{
	".html": true, ".htm": true, ".xhtml": true, ".vue": true, ".svelte": true,
	".astro": true, ".jsx": true, ".tsx": true, ".hbs": true, ".handlebars": true,
	".mustache": true, ".ejs": true, ".erb": true, ".njk": true, ".liquid": true,
	".twig": true, ".php": true, ".cshtml": true, ".razor": true, ".gohtml": true,
	".tmpl": true, ".jinja": true, ".j2": true, ".eex": true, ".heex": true,
	".leex": true,
}

var surfaceScriptExts = map[string]bool{
	".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".mts": true, ".cts": true,
}

// surfaceFileKind reports whether a file is read for surfaces, and whether
// it is a markup file.
func surfaceFileKind(path string) (read, markup bool) {
	ext := strings.ToLower(filepath.Ext(path))
	if surfaceMarkupExts[ext] {
		return true, true
	}
	return surfaceScriptExts[ext], false
}

// surfaceDynamicChars mark a quoted value that a template engine fills in at
// render time (Svelte "{x}", Vue/Angular "{{x}}", "${x}", ERB "<%= x %>").
// Such a value is not the reference a reader will see, so the scanner cannot
// judge it and leaves it alone instead of reporting it as malformed.
const surfaceDynamicChars = "{}$<>%`"

// SurfaceRef is one data-facet-ref attribute found in markup: a UI element
// naming the feature, and optionally the scenarios, it presents.
type SurfaceRef struct {
	// Repository and Reference identify the selected source independently of
	// its checkout, as for Anchor.
	Repository string `json:"repository,omitempty"`
	Reference  string `json:"reference,omitempty"`
	// Registry is the prefix written in front of the id, empty when the value
	// was unqualified.
	Registry string
	// ID is the feature id. Empty for an unresolved token or malformed value.
	ID string
	// Token is the well-formed opaque identifier written in the source.
	Token string `json:"token,omitempty"`
	// Scenarios lists the scenario ids after '#', in written order. Empty for
	// a reference to the feature as a whole.
	Scenarios []string
	// Raw is the attribute value as written, trimmed.
	Raw  string
	Path string
	Line int
	// Markup is true when the file is a markup file; see surfaceMarkupExts.
	Markup bool
	// Excerpt is the line carrying the attribute, trimmed and bounded, taken
	// in the same pass so no consumer reads the file again.
	Excerpt string
}

// Malformed reports a value that does not follow the reference grammar.
func (s SurfaceRef) Malformed() bool { return s.ID == "" && s.Token == "" }

// Qualified renders the resolved feature id or the opaque token if unresolved.
func (s SurfaceRef) Qualified() string {
	if s.ID == "" {
		return s.Token
	}
	if s.Registry == "" {
		return s.ID
	}
	return s.Registry + ":" + s.ID
}

// BelongsTo reports whether the named registry judges this reference. The
// rule is the anchor's: unqualified belongs to every registry scanning the
// file, qualified only to the one it names. A malformed value has no prefix
// and therefore belongs to every scanning registry.
func (s SurfaceRef) BelongsTo(registry string) bool {
	return s.Registry == "" || s.Registry == registry
}

// ScanSurfaceContent extracts the data-facet-ref attributes of a file whose
// bytes the caller already holds. Only markup and script files are read;
// prose and opted-out files carry none, as for anchors. Values written as
// expressions are skipped: they are resolved at render time, and no static
// scan can say what they will name. So is an attribute inside an HTML comment
// or a JSX comment, and one used as a CSS attribute selector.
func ScanSurfaceContent(path string, data []byte) []SurfaceRef {
	read, markup := surfaceFileKind(path)
	if !read || isProse(path) {
		return nil
	}
	if !containsFold(data, surfaceMarker) {
		return nil
	}
	if optsOut(data) {
		return nil
	}
	if markup {
		text := string(data)
		var refs []SurfaceRef
		line, offset := 1, 0
		for _, match := range markupSurfaceMatches(path, text) {
			line += strings.Count(text[offset:match.start], "\n")
			offset = match.start
			start := strings.LastIndexByte(text[:offset], '\n') + 1
			end := len(text)
			if next := strings.IndexByte(text[offset:], '\n'); next >= 0 {
				end = offset + next
			}
			ref := parseSurfaceRef(path, line, match.raw)
			ref.Markup = true
			ref.Excerpt = boundedLine(text[start:end])
			refs = append(refs, ref)
		}
		return refs
	}
	var out []SurfaceRef
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		text := scanner.Text()
		// An unclosed "<!--" inside a script string ends with its line.
		var comments commentState
		masked := comments.mask(text)
		if !containsFold([]byte(text), surfaceMarker) {
			continue
		}
		for _, m := range surfaceMatches(text) {
			if inSpans(masked, m.start) {
				continue
			}
			ref := parseSurfaceRef(path, line, m.raw)
			ref.Excerpt = boundedLine(text)
			out = append(out, ref)
		}
	}
	return out
}

// surfaceMatch is one static attribute on a line: where its name starts,
// where the whole attribute ends, and its trimmed value.
type surfaceMatch struct {
	start, end int
	raw        string
}

// surfaceMatches lists the static attributes on one line, skipping
// expressions and CSS attribute selectors.
func surfaceMatches(text string) []surfaceMatch {
	var out []surfaceMatch
	for _, loc := range surfaceAttrRe.FindAllStringSubmatchIndex(text, -1) {
		start := loc[0]
		// The leading class consumed one character in front of the name.
		if start < len(text) && !strings.HasPrefix(strings.ToLower(text[start:]), string(surfaceMarker)) {
			start++
		}
		raw := surfaceMatchValue(text, loc)
		// A selector such as [ data-facet-ref="…" ] is closed by a bracket.
		if rest := strings.TrimLeft(text[loc[1]:], " \t"); strings.HasPrefix(rest, "]") {
			continue
		}
		if strings.ContainsAny(raw, surfaceDynamicChars) {
			continue
		}
		out = append(out, surfaceMatch{start: start, end: loc[1], raw: raw})
	}
	return out
}

func surfaceMatchValue(text string, loc []int) string {
	for i := 2; i < len(loc); i += 2 {
		if loc[i] >= 0 {
			return strings.TrimSpace(text[loc[i]:loc[i+1]])
		}
	}
	return ""
}

// commentState carries an HTML or JSX comment that is still open at the end
// of a line into the next one.
type commentState struct{ closer string }

// mask returns the byte spans of text that lie inside an HTML comment
// (<!-- … -->) or a JSX comment ({/* … */}), and updates the state for the
// next line.
func (c *commentState) mask(text string) [][2]int {
	var spans [][2]int
	i := 0
	for i <= len(text) {
		if c.closer == "" {
			html := strings.Index(text[i:], "<!--")
			jsx := strings.Index(text[i:], "{/*")
			switch {
			case html < 0 && jsx < 0:
				return spans
			case jsx < 0 || (html >= 0 && html < jsx):
				i += html
				c.closer = "-->"
			default:
				i += jsx
				c.closer = "*/}"
			}
		}
		end := strings.Index(text[i:], c.closer)
		if end < 0 {
			spans = append(spans, [2]int{i, len(text)})
			return spans
		}
		stop := i + end + len(c.closer)
		spans = append(spans, [2]int{i, stop})
		c.closer = ""
		i = stop
	}
	return spans
}

func inSpans(spans [][2]int, at int) bool {
	for _, s := range spans {
		if at >= s[0] && at < s[1] {
			return true
		}
	}
	return false
}

// boundedLine is an excerpt: the line trimmed, at most 120 bytes.
func boundedLine(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > 120 {
		text = text[:120]
	}
	return text
}

// containsFold reports whether data contains the ASCII needle in any case.
// The exact-case search runs first, since it is the common hit and the
// fastest; the fold search only runs on files without it.
func containsFold(data, needle []byte) bool {
	if bytes.Contains(data, needle) {
		return true
	}
	first := needle[0]
	upper := first - 'a' + 'A'
	for i := 0; i+len(needle) <= len(data); {
		j := bytes.IndexAny(data[i:], string([]byte{first, upper}))
		if j < 0 || i+j+len(needle) > len(data) {
			return false
		}
		if bytes.EqualFold(data[i+j:i+j+len(needle)], needle) {
			return true
		}
		i += j + 1
	}
	return false
}

// ScanSurfaces finds every data-facet-ref attribute under root, in the files
// the anchor scan selects.
func ScanSurfaces(root string, opts ScanOptions) ([]SurfaceRef, error) {
	_, surfaces, _, err := ScanWithSurfaces(root, opts)
	return surfaces, err
}

// ScanWithSurfaces is ScanWithFiles that also returns the surface references
// of the files it read, from the same single read of each file.
func ScanWithSurfaces(root string, opts ScanOptions) ([]Anchor, []SurfaceRef, []SourceFile, error) {
	var surfaces []SurfaceRef
	opts.surfaces = &surfaces
	anchors, files, err := ScanWithFiles(root, opts)
	if err != nil {
		return nil, nil, nil, err
	}
	// The walk delivers files in no fixed order; sort as ScanWithFiles sorts
	// anchors, so findings and lists do not change between runs.
	sort.SliceStable(surfaces, func(i, j int) bool {
		if surfaces[i].Path != surfaces[j].Path {
			return surfaces[i].Path < surfaces[j].Path
		}
		return surfaces[i].Line < surfaces[j].Line
	})
	return anchors, surfaces, files, nil
}

// SurfaceIDInDocument returns the feature id or opaque token under a
// zero-based line and byte column. Markup shares the project scanner.
func SurfaceIDInDocument(path, text string, line, column int) (string, bool) {
	read, markup := surfaceFileKind(path)
	if !read || line < 0 || column < 0 || optsOut([]byte(text)) {
		return "", false
	}
	start := 0
	for range line {
		newline := strings.IndexByte(text[start:], '\n')
		if newline < 0 {
			return "", false
		}
		start += newline + 1
	}
	current, _, _ := strings.Cut(text[start:], "\n")
	if column > len(current) {
		return "", false
	}
	if !markup {
		return SurfaceIDAt(current, column)
	}
	for _, m := range markupSurfaceMatches(path, text) {
		if cursor := start + column; m.start <= cursor && cursor < m.end {
			ref := parseSurfaceRef("", 0, m.raw)
			return ref.Qualified(), !ref.Malformed()
		}
	}
	return "", false
}

// SurfaceIDAt returns the qualified feature id or opaque token of the
// data-facet-ref attribute covering col in one line. It returns false when
// no static, well-formed reference covers that byte column.
func SurfaceIDAt(line string, col int) (string, bool) {
	var comments commentState
	masked := comments.mask(line)
	for _, m := range surfaceMatches(line) {
		if col < m.start || col > m.end || inSpans(masked, m.start) {
			continue
		}
		ref := parseSurfaceRef("", 0, m.raw)
		if ref.Malformed() {
			return "", false
		}
		return ref.Qualified(), true
	}
	return "", false
}

// parseSurfaceRef splits a readable value or keeps an opaque identifier.
// Invalid source values are retained as written so lint can name them.
func parseSurfaceRef(path string, line int, raw string) SurfaceRef {
	ref := SurfaceRef{Raw: raw, Path: path, Line: line, Scenarios: []string{}}
	if IsSurfaceToken(raw) {
		ref.Token = raw
		return ref
	}
	m := surfaceValueRe.FindStringSubmatch(raw)
	if m == nil {
		return ref
	}
	ref.Registry = m[1]
	ref.ID = m[2]
	if m[3] != "" {
		ref.Scenarios = splitProves(m[3])
	}
	return ref
}
