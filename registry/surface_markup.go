// @facet: registry/layout/surface-references
// @facet-role: related

package facet

import (
	"path/filepath"
	"strings"
)

// markupSurfaceMatches looks for attributes in opening tags. It skips comments,
// raw-text elements, quoted attribute values and JSX brace expressions before
// looking for the next attribute name.
func markupSurfaceMatches(path, text string) []surfaceMatch {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jsx", ".tsx":
		matches, _ := scanJSXCode(text, 0, false)
		return matches
	}

	var matches []surfaceMatch
	for i := 0; i < len(text); {
		switch {
		case strings.HasPrefix(text[i:], "<!--"):
			i = pastMarkupDelimiter(text, i+4, "-->")
		case strings.HasPrefix(text[i:], "{/*"):
			i = pastMarkupDelimiter(text, i+3, "*/}")
		case text[i] == '<' && i+1 < len(text) && markupTagStart(text[i+1]):
			nameStart := i + 1
			i = nameStart + 1
			for i < len(text) && !markupSpace(text[i]) && text[i] != '>' && text[i] != '/' {
				i++
			}
			name := strings.ToLower(text[nameStart:i])
			var tagMatches []surfaceMatch
			tagMatches, i = scanMarkupTag(text, i, false)
			matches = append(matches, tagMatches...)
			if i > 1 && text[i-2] == '/' {
				continue
			}
			switch name {
			case "script", "style", "textarea", "title", "xmp", "iframe", "noembed", "noframes":
				i = markupRawTextEnd(text, i, name)
			case "plaintext":
				return matches
			}
		default:
			i++
		}
	}
	return matches
}

func scanMarkupTag(text string, start int, jsx bool) ([]surfaceMatch, int) {
	var matches []surfaceMatch
	for i := start; i < len(text); {
		switch text[i] {
		case '>':
			return matches, i + 1
		case '<':
			// A new tag starts before this one closes.
			return nil, i
		case '\'', '"':
			i = pastMarkupQuote(text, i, false)
		case '{':
			if jsx {
				var nested []surfaceMatch
				nested, i = scanJSXCode(text, i+1, true)
				matches = append(matches, nested...)
			} else {
				i = pastMarkupExpression(text, i)
			}
		default:
			if i > start && markupSpace(text[i-1]) && len(text)-i >= len(surfaceMarker) &&
				strings.EqualFold(text[i:i+len(surfaceMarker)], string(surfaceMarker)) {
				if loc := markupSurfaceAttrRe.FindStringSubmatchIndex(text[i:]); loc != nil {
					raw := surfaceMatchValue(text[i:], loc)
					if !strings.ContainsAny(raw, surfaceDynamicChars) {
						matches = append(matches, surfaceMatch{start: i, end: i + loc[1], raw: raw})
					}
					i += loc[1]
					continue
				}
			}
			i++
		}
	}
	return nil, len(text)
}

func pastMarkupExpression(text string, start int) int {
	depth := 1
	for i := start + 1; i < len(text); {
		switch text[i] {
		case '\'', '"', '`':
			i = pastMarkupQuote(text, i, true)
			continue
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return len(text)
}

func pastMarkupQuote(text string, start int, escapes bool) int {
	for i := start + 1; i < len(text); i++ {
		if text[i] == text[start] {
			return i + 1
		}
		if escapes && text[i] == '\\' {
			i++
		}
	}
	return len(text)
}

func pastMarkupDelimiter(text string, start int, delimiter string) int {
	if offset := strings.Index(text[start:], delimiter); offset >= 0 {
		return start + offset + len(delimiter)
	}
	return len(text)
}

func markupRawTextEnd(text string, start int, name string) int {
	for start < len(text) {
		offset := strings.Index(text[start:], "</")
		if offset < 0 {
			break
		}
		tag := start + offset
		end := tag + 2 + len(name)
		if end < len(text) && strings.EqualFold(text[tag+2:end], name) &&
			(text[end] == '>' || text[end] == '/' || markupSpace(text[end])) {
			return pastMarkupDelimiter(text, end, ">")
		}
		start = tag + 2
	}
	return len(text)
}

func markupTagStart(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func markupSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f'
}
