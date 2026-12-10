package remote

import "unicode/utf8"

// ResponseBytes is the documented ceiling of one REST response body.
const ResponseBytes = 1 << 20

// mcpWireBytes is the ceiling of one MCP tool result on the wire. A result
// carries its JSON twice, once structured and once as escaped text, so the
// value it is built from is bounded to a third of the wire ceiling.
const mcpWireBytes = ResponseBytes - 16<<10
const mcpBudget = mcpWireBytes / 3

// envelopeBytes covers the field names, separators and fixed-size values
// (snapshot digests, cursors, counts) around the variable content a response
// is assembled from.
const envelopeBytes = 4 << 10

// budget counts the encoded size of a response while it is assembled, so a
// response that would exceed its ceiling is refused before it is built.
type budget struct{ left int }

func newBudget(limit int) *budget {
	if limit <= 0 {
		limit = ResponseBytes
	}
	return &budget{left: limit - envelopeBytes}
}

// take reserves n bytes and reports whether they fit.
func (b *budget) take(n int) bool {
	if n > b.left {
		return false
	}
	b.left -= n
	return true
}

// jsonStringSize is the length encoding/json gives s as a quoted JSON string,
// computed without building it.
func jsonStringSize(s string) int {
	n := 2
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch {
			case c == '"' || c == '\\' || c == '\n' || c == '\r' || c == '\t':
				n += 2
			case c < 0x20 || c == '<' || c == '>' || c == '&':
				n += 6
			default:
				n++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			n += 6
		case r == ' ' || r == ' ':
			n += 6
		default:
			n += size
		}
		i += size
	}
	return n
}

// fieldSize is the encoded size of one "key":"value" member with its comma.
func fieldSize(key, value string) int {
	return len(key) + 4 + jsonStringSize(value)
}
