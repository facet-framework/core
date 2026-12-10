// @facet: navigation/retrieval/registry-index
// @facet-role: related
package rag

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/facet-framework/core/internal/safepath"
	"github.com/facet-framework/core/registry"
	"github.com/goccy/go-yaml"
)

// RecordFacets are the top-level facets chunked out of a record, in the order
// they are indexed.
var RecordFacets = []string{
	"intent",
	"contract",
	"verification",
	"observation",
	"observability",
	"knowledge",
	"lineage",
	"flags",
	"variants",
	"metadata",
}

// MaxChunkChars is the size budget for one chunk, in bytes. No chunk exceeds
// it: a line longer than the budget is cut into pieces, because the budget is
// what bounds every embedding request.
const MaxChunkChars = 1400

// maxHeaderBytes caps a chunk's header, so the body always keeps at least half
// of the budget.
const maxHeaderBytes = MaxChunkChars / 2

// maxSummaryBytes caps the summary line repeated in every chunk's header.
const maxSummaryBytes = 300

// MaxDocumentBytes is the largest generated document that is indexed. A larger
// file named by the manifest is skipped like a missing one.
const MaxDocumentBytes = 4 << 20

// overlapLines is how many lines the next part repeats from the previous one,
// so a promise that straddles a split is whole in at least one chunk.
const overlapLines = 2

// ConfigHint names the configuration file in error messages.
const ConfigHint = facet.ConfigName

// Chunks builds every chunk for one registry: its records, then the generated
// documents its manifest claims.
func Chunks(reg facet.Registry, multi bool) ([]Chunk, error) {
	var out []Chunk

	for _, category := range facet.Categories {
		records, err := reg.LoadCategory(category)
		if err != nil {
			return nil, err
		}
		for _, rec := range records {
			out = append(out, recordChunks(reg, rec, multi)...)
		}
	}

	docs, err := documentChunks(reg)
	if err != nil {
		return nil, err
	}
	return append(out, docs...), nil
}

// recordChunks slices one record into its facets.
func recordChunks(reg facet.Registry, rec facet.Record, multi bool) []Chunk {
	name := rec.ID
	if multi && reg.Name != "" {
		name = reg.Name + ":" + rec.ID
	}
	summary := firstLine(rec.Intent())
	path := reg.Rel(rec.Path)

	// Each facet is indexed from the file that holds it: the main record, or
	// the extension the project's configuration places it in. Per-scenario
	// fields an extension adds are indexed as that extension's contract.
	type source struct {
		suffix, path string
		fields       map[string]any
	}
	sources := []source{{"", path, rec.MainFields()}}
	for _, ext := range rec.Extensions {
		sources = append(sources, source{ext.Suffix, reg.Rel(ext.Path), ext.Fields})
	}
	var out []Chunk
	for _, src := range sources {
		out = append(out, facetChunks(reg, rec, name, summary, src.suffix, src.path, src.fields)...)
	}
	return out
}

// facetChunks slices the facets one file of a record holds.
func facetChunks(reg facet.Registry, rec facet.Record, name, summary, suffix, path string, fields map[string]any) []Chunk {
	var out []Chunk
	for _, facetName := range RecordFacets {
		value, ok := fields[facetName]
		if !ok || value == nil {
			continue
		}
		body := renderFacet(value)
		if strings.TrimSpace(body) == "" {
			continue
		}

		head := chunkHeader(name, rec.Lifecycle, summary, facetName)
		title := fmt.Sprintf("%s · %s", name, facetName)

		for part, text := range split(head, body) {
			id := fmt.Sprintf("%s#%s", name, facetName)
			if suffix != "" {
				id = fmt.Sprintf("%s#%s.%s", name, suffix, facetName)
			}
			if part > 0 {
				id = fmt.Sprintf("%s/%d", id, part)
			}
			out = append(out, Chunk{
				ID:        id,
				Registry:  reg.Name,
				Feature:   rec.ID,
				Kind:      "record",
				Facet:     facetName,
				Extension: suffix,
				Path:      path,
				Part:      part,
				Title:     title,
				Text:      text,
			})
		}
	}
	return out
}

// chunkHeader is what every chunk starts with.
func chunkHeader(id, lifecycle, summary, facetName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "feature: %s\n", id)
	if lifecycle != "" {
		fmt.Fprintf(&b, "lifecycle: %s\n", lifecycle)
	}
	if summary != "" && facetName != "intent" {
		fmt.Fprintf(&b, "about: %s\n", clip(summary, maxSummaryBytes))
	}
	fmt.Fprintf(&b, "facet: %s\n\n", facetName)
	return b.String()
}

// renderFacet writes a facet's subtree back out as YAML.
func renderFacet(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	data, err := yaml.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(data)
}

// split cuts a body into parts within the size budget, each carrying the
// header. Consecutive parts repeat up to overlapLines lines where the budget
// leaves room for them.
func split(head, body string) []string {
	if len(head) > maxHeaderBytes {
		head = clip(head, maxHeaderBytes-1) + "\n"
	}
	body = strings.TrimRight(body, "\n")
	budget := MaxChunkChars - len(head)
	if len(body) <= budget {
		return []string{head + body}
	}

	// Every piece plus its newline fits the budget on its own.
	var lines []string
	for _, line := range strings.Split(body, "\n") {
		lines = append(lines, cutLine(line, budget-1)...)
	}

	var parts []string
	var current []string
	size := 0

	flush := func() {
		parts = append(parts, head+strings.Join(current, "\n"))
		keep := overlapLines
		if keep > len(current) {
			keep = len(current)
		}
		current = append([]string(nil), current[len(current)-keep:]...)
		size = 0
		for _, l := range current {
			size += len(l) + 1
		}
	}

	for _, line := range lines {
		if size+len(line)+1 > budget && len(current) > 0 {
			flush()
			// The repeated lines give way to the new one rather than push
			// the part past the budget.
			for len(current) > 0 && size+len(line)+1 > budget {
				size -= len(current[0]) + 1
				current = current[1:]
			}
		}
		current = append(current, line)
		size += len(line) + 1
	}
	if len(current) > 0 {
		parts = append(parts, head+strings.Join(current, "\n"))
	}
	return parts
}

// cutLine splits a line into pieces of at most max bytes, preferring to cut
// after a space and never inside a UTF-8 sequence.
func cutLine(line string, max int) []string {
	var out []string
	for len(line) > max {
		cut := max
		for cut > 0 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		if space := strings.LastIndexByte(line[:cut], ' '); space >= max/2 {
			cut = space + 1
		}
		if cut == 0 {
			cut = max
		}
		out = append(out, line[:cut])
		line = line[cut:]
	}
	return append(out, line)
}

// clip shortens s to at most max bytes without cutting a UTF-8 sequence.
func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// documentChunks indexes the generated articles the manifest claims.
func documentChunks(reg facet.Registry) ([]Chunk, error) {
	manifest, err := facet.LoadManifest(reg.ManifestPath())
	if err != nil {
		return nil, err
	}
	artifacts := append([]facet.Artifact(nil), manifest.Artifacts...)
	sort.Slice(artifacts, func(i, j int) bool {
		return artifacts[i].Subject.Path < artifacts[j].Subject.Path
	})

	if len(artifacts) == 0 {
		return nil, nil
	}

	// The manifest is committed, so its paths are repository input. Every
	// document is opened through a handle confined to the repository: a path
	// that leaves it, directly or through a symlink, is skipped like a missing
	// file and never read.
	root, err := os.OpenRoot(reg.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	var out []Chunk
	for _, artifact := range artifacts {
		rel := filepath.ToSlash(artifact.Subject.Path)
		data, ok := readDocument(root, rel)
		if !ok {
			continue
		}
		body := strings.TrimSpace(string(data))
		if body == "" {
			continue
		}

		var head strings.Builder
		fmt.Fprintf(&head, "document: %s\n", rel)
		if artifact.Feature != "" {
			fmt.Fprintf(&head, "generated from feature: %s\n", artifact.Feature)
		}
		if len(artifact.Slots) > 0 {
			fmt.Fprintf(&head, "knowledge slots: %s\n", strings.Join(artifact.Slots, ", "))
		}
		head.WriteString("facet: article\n\n")

		for part, text := range split(head.String(), body) {
			id := "doc:" + rel
			if part > 0 {
				id = fmt.Sprintf("%s/%d", id, part)
			}
			out = append(out, Chunk{
				ID:       id,
				Registry: reg.Name,
				Feature:  artifact.Feature,
				Kind:     "doc",
				Facet:    "article",
				Path:     rel,
				Part:     part,
				Title:    rel,
				Text:     text,
			})
		}
	}
	return out, nil
}

// readDocument reads one generated document named by the manifest. It refuses
// a path that is not repository-relative or contains "..", anything that is
// not a regular file, and a file larger than MaxDocumentBytes.
func readDocument(root *os.Root, rel string) ([]byte, bool) {
	if !safepath.LocalRel(rel) {
		return nil, false
	}
	data, err := safepath.ReadRootFile(root, rel, MaxDocumentBytes)
	return data, err == nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}
