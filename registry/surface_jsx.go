// @facet: registry/layout/surface-references
// @facet-role: related

package facet

import "strings"

// scanJSXCode walks JavaScript tokens that can hide markup. A braced walk
// returns at the closing brace of an attribute or a JSX child expression.
func scanJSXCode(text string, start int, braced bool) ([]surfaceMatch, int) {
	var matches []surfaceMatch
	depth := 0
	wantValue := true
	for i := start; i < len(text); {
		switch c := text[i]; {
		case markupSpace(c):
			i++
			continue
		case strings.HasPrefix(text[i:], "//"):
			i = pastMarkupDelimiter(text, i+2, "\n")
			continue
		case strings.HasPrefix(text[i:], "/*"):
			i = pastMarkupDelimiter(text, i+2, "*/")
			continue
		case c == '\'' || c == '"':
			i = pastMarkupQuote(text, i, true)
			wantValue = false
		case c == '`':
			var nested []surfaceMatch
			nested, i = scanJSXTemplate(text, i+1)
			matches = append(matches, nested...)
			wantValue = false
		case c == '/' && wantValue:
			if end := jsxRegExpEnd(text, i+1); end > i {
				i = end
				wantValue = false
			} else {
				i++
			}
		case c == '{':
			depth++
			i++
			wantValue = true
		case c == '}':
			if braced && depth == 0 {
				return matches, i + 1
			}
			depth--
			i++
			wantValue = !braced && depth == 0
		case c == '<' && wantValue:
			if nested, end := scanJSXElement(text, i); end > i {
				matches = append(matches, nested...)
				i = end
				wantValue = false
			} else {
				i++
			}
		case jsxWord(c):
			end := i + 1
			for end < len(text) && jsxWord(text[end]) {
				end++
			}
			switch text[i:end] {
			case "return", "default", "yield", "throw", "await", "case", "void", "typeof", "delete", "new", "in", "of", "instanceof":
				wantValue = true
			default:
				wantValue = false
			}
			i = end
		default:
			wantValue = strings.ContainsRune("([=,:;?!~+-*/%&|^<>", rune(c))
			i++
		}
	}
	return matches, len(text)
}

func scanJSXTemplate(text string, start int) ([]surfaceMatch, int) {
	var matches []surfaceMatch
	for i := start; i < len(text); {
		switch {
		case text[i] == '`':
			return matches, i + 1
		case text[i] == '\\':
			i += 2
		case strings.HasPrefix(text[i:], "${"):
			var nested []surfaceMatch
			nested, i = scanJSXCode(text, i+2, true)
			matches = append(matches, nested...)
		default:
			i++
		}
	}
	return matches, len(text)
}

func jsxRegExpEnd(text string, start int) int {
	inClass := false
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '\n', '\r':
			return 0
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				for i++; i < len(text) && jsxWord(text[i]); i++ {
				}
				return i
			}
		}
	}
	return 0
}

func scanJSXElement(text string, start int) ([]surfaceMatch, int) {
	nameStart := start + 1
	i := nameStart
	for i < len(text) && (jsxWord(text[i]) || strings.ContainsRune(".:-", rune(text[i]))) {
		i++
	}
	if i == len(text) || (i == nameStart && text[i] != '>') ||
		(i > nameStart && !markupTagStart(text[nameStart]) && text[nameStart] != '_' && text[nameStart] != '$') {
		return nil, start
	}

	name := text[nameStart:i]
	if text[i] == '<' {
		i = jsxTypeArgumentsEnd(text, i)
		if i == len(text) {
			return nil, start
		}
	}
	matches, i := scanMarkupTag(text, i, true)
	if text[i-1] != '>' {
		return nil, start
	}
	if text[i-2] == '/' {
		return matches, i
	}
	close := "</" + name
	for i < len(text) {
		switch text[i] {
		case '<':
			if strings.HasPrefix(text[i:], close) {
				end := i + len(close)
				for end < len(text) && markupSpace(text[end]) {
					end++
				}
				if end < len(text) && text[end] == '>' {
					return matches, end + 1
				}
			}
			nested, end := scanJSXElement(text, i)
			if end <= i {
				return nil, start
			}
			matches = append(matches, nested...)
			i = end
		case '{':
			var nested []surfaceMatch
			nested, i = scanJSXCode(text, i+1, true)
			matches = append(matches, nested...)
		default:
			i++
		}
	}
	return nil, start
}

// Type arguments immediately after a TSX component name can nest. Arrows
// in function types do not close a type argument list.
func jsxTypeArgumentsEnd(text string, start int) int {
	depth := 1
	for i := start + 1; i < len(text); {
		switch {
		case strings.HasPrefix(text[i:], "/*"):
			i = pastMarkupDelimiter(text, i+2, "*/")
			continue
		case strings.HasPrefix(text[i:], "//"):
			i = pastMarkupDelimiter(text, i+2, "\n")
			continue
		case text[i] == '\'' || text[i] == '"' || text[i] == '`':
			i = pastMarkupQuote(text, i, true)
			continue
		case text[i] == '<':
			depth++
		case text[i] == '>' && text[i-1] != '=':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
		i++
	}
	return len(text)
}

func jsxWord(c byte) bool {
	return markupTagStart(c) || c == '_' || c == '$' || c >= '0' && c <= '9'
}
