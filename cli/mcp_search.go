// @facet: navigation/interfaces/mcp-server
// @facet-role: related
package cli

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/facet-framework/core/registry"
)

// findHit is one place in a record where the query matched, so an agent knows
// which section to read instead of reading the whole record.
type findHit struct {
	Field   string `json:"field"`
	Ref     string `json:"ref,omitempty"`
	Snippet string `json:"snippet"`
}

// Field weights for the lexical ranking. The id, the record's label and the
// intent say what a record is about, and a scenario's label names it as its
// statement does; a word that only turns up in an example cell is weak
// evidence that the record is the one the caller means.
const (
	weightID           = 10
	weightLabel        = 10
	weightIntent       = 8
	weightScenario     = 4
	weightKnowledge    = 2
	weightVerification = 2
	weightAnchor       = 2
	weightExample      = 1
)

// maxHits caps the locations reported per result; more would bring back the
// size problem the hits exist to avoid.
const maxHits = 3

// snippetWidth is the longest snippet a hit carries, in runes.
const snippetWidth = 120

// searchText is one searchable string of a record together with where it sits.
type searchText struct {
	field  string
	ref    string
	weight int
	text   string
	lower  string
}

// queryToken is one word of a query: lower-cased for matching, and as typed
// when it carries capitals, since a word typed as a class or function name
// ("Mod") is better evidence where the text spells it the same way.
type queryToken struct {
	lower string
	exact string
}

// queryTokens splits a query into words. Whitespace and punctuation separate
// words; '-', '_' and '/' do not, so an id, a path or a snake_case name stays
// one token that matches as a whole.
func queryTokens(q string) []queryToken {
	fields := strings.FieldsFunc(q, func(r rune) bool {
		if r == '-' || r == '_' || r == '/' {
			return false
		}
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	seen := map[string]bool{}
	var out []queryToken
	for _, f := range fields {
		f = strings.Trim(f, "-_/")
		lower := strings.ToLower(f)
		if lower == "" || seen[lower] {
			continue
		}
		seen[lower] = true
		tok := queryToken{lower: lower}
		if f != lower {
			tok.exact = f
		}
		out = append(out, tok)
	}
	return out
}

// splitQueryRegistry separates a 'registry:' prefix, lower-cased, from the
// search text, which keeps its case. Only a prefix naming a declared registry
// is one; anything else, such as "latex: pretty" in a project with one
// registry or "tests::test_mode", a test id, is searched as text in full.
func splitQueryRegistry(set facet.RegistrySet, q string) (string, string) {
	wanted, rest := facet.SplitID(q)
	wanted = strings.ToLower(wanted)
	if wanted == "" || strings.HasPrefix(rest, ":") {
		return "", q
	}
	for _, reg := range set {
		if reg.Name != "" && reg.Name == wanted {
			return wanted, rest
		}
	}
	return "", q
}

// recordTexts collects every searchable string of a record: id, label,
// intent, scenario ids, labels and statements, example cells, knowledge answers,
// verification ids, and the paths of the anchors naming it.
func recordTexts(rec facet.Record, anchorPaths []string) []searchText {
	var out []searchText
	add := func(field, ref string, weight int, text string) {
		// Text is kept on one line so a snippet cut from it reads as one.
		text = strings.Join(strings.Fields(text), " ")
		if text == "" {
			return
		}
		out = append(out, searchText{field: field, ref: ref, weight: weight, text: text, lower: strings.ToLower(text)})
	}
	add("id", rec.ID, weightID, rec.ID)
	add("label", "", weightLabel, rec.Label())
	add("intent", "", weightIntent, rec.Intent())

	if contract, ok := rec.Fields["contract"].(map[string]any); ok {
		scenarios, _ := contract["scenarios"].([]any)
		for _, raw := range scenarios {
			sc, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id, _ := sc["id"].(string)
			statement, _ := sc["statement"].(string)
			add("scenario", id, weightScenario, id+": "+statement)
			if label, _ := sc["label"].(string); label != "" {
				add("label", id, weightScenario, label)
			}
			blocks, _ := sc["examples"].([]any)
			for _, rawBlock := range blocks {
				block, ok := rawBlock.(map[string]any)
				if !ok {
					continue
				}
				name, _ := block["name"].(string)
				var cells []string
				if name != "" {
					cells = append(cells, name)
				}
				rows, _ := block["rows"].([]any)
				for _, rawRow := range rows {
					row, _ := rawRow.([]any)
					for _, cell := range row {
						if s := scalarText(cell); s != "" {
							cells = append(cells, s)
						}
					}
				}
				add("example", id, weightExample, strings.Join(cells, " | "))
			}
		}
	}

	if knowledge, ok := rec.Fields["knowledge"].(map[string]any); ok {
		for _, slot := range sortedKeys(knowledge) {
			entry, ok := knowledge[slot].(map[string]any)
			if !ok {
				continue
			}
			answer, _ := entry["answer"].(string)
			add("knowledge", slot, weightKnowledge, answer)
		}
	}

	if verification, ok := rec.Fields["verification"].(map[string]any); ok {
		for _, kind := range sortedKeys(verification) {
			entries, _ := verification[kind].([]any)
			for _, raw := range entries {
				entry, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				id, _ := entry["id"].(string)
				add("verification", id, weightVerification, id)
			}
		}
	}

	for _, p := range anchorPaths {
		add("anchor", p, weightAnchor, p)
	}
	return out
}

func scalarText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case map[string]any, []any:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// isWordByte reports whether a byte belongs to a word for the purpose of
// telling a whole-word match from a match inside a longer word. '_' ends a
// word, so "latex" is whole in test_latex.
func isWordByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

// tokenMatch counts the occurrences of token in text and reports the offset
// of the best one: the first whole-word occurrence, else the first at all.
func tokenMatch(text, token string) (count int, at int, whole bool) {
	at = -1
	for i := 0; ; {
		j := strings.Index(text[i:], token)
		if j < 0 {
			break
		}
		pos := i + j
		count++
		end := pos + len(token)
		w := (pos == 0 || !isWordByte(text[pos-1])) && (end == len(text) || !isWordByte(text[end]))
		if at < 0 || (w && !whole) {
			at, whole = pos, w
		}
		i = pos + 1
	}
	return count, at, whole
}

// shortToken is the length below which a query word counts towards the
// all-words-matched group only as a whole word: "x" or "is" turn up inside
// almost any longer word, and a fragment of them proves nothing.
const shortToken = 3

// recordScore ranks one record against the query tokens. It returns how many
// tokens matched (a token shorter than shortToken only as a whole word), a
// score weighting where and how often any token matched, fragments included,
// and up to maxHits locations.
func recordScore(texts []searchText, tokens []queryToken) (matched int, score float64, hits []findHit) {
	type candidate struct {
		text   searchText
		tokens int
		at     int
		whole  bool
	}
	var cands []candidate
	tokenSeen := make([]bool, len(tokens))
	for _, st := range texts {
		c := candidate{text: st, at: -1}
		for ti, tok := range tokens {
			count, at, whole := tokenMatch(st.lower, tok.lower)
			if count == 0 {
				continue
			}
			if whole || utf8.RuneCountInString(tok.lower) >= shortToken {
				tokenSeen[ti] = true
			}
			c.tokens++
			// A whole word counts more than a fragment of a longer one, and
			// a whole word spelt as typed more again.
			quality := 0.5
			if whole {
				quality = 2.0
				if tok.exact != "" {
					if n, _, exactWhole := tokenMatch(st.text, tok.exact); n > 0 && exactWhole {
						quality = 3.0
					}
				}
			}
			// Repeated mentions add evidence, with diminishing returns so a
			// long example table cannot outrank the record that is about it.
			score += float64(st.weight) * quality * (1 + math.Log2(float64(min(count, 4))))
			if c.at < 0 || (whole && !c.whole) {
				c.at, c.whole = at, whole
			}
		}
		if c.tokens > 0 {
			cands = append(cands, c)
		}
	}
	for _, seen := range tokenSeen {
		if seen {
			matched++
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].tokens != cands[j].tokens {
			return cands[i].tokens > cands[j].tokens
		}
		return cands[i].text.weight > cands[j].text.weight
	})
	for _, c := range cands {
		if len(hits) == maxHits {
			break
		}
		// The result already carries the id and the intent's first line;
		// hits point at the sections beyond them.
		if c.text.field == "id" || c.text.field == "intent" {
			continue
		}
		hits = append(hits, findHit{Field: c.text.field, Ref: c.text.ref, Snippet: snippetAround(c.text.text, c.at)})
	}
	return matched, score, hits
}

// snippetAround returns at most snippetWidth runes of a one-line text around
// the byte offset at, marking cuts with an ellipsis.
func snippetAround(text string, at int) string {
	runes := []rune(text)
	if len(runes) <= snippetWidth {
		return text
	}
	if at < 0 || at > len(text) {
		at = 0
	}
	// Lower-casing can change a rune's width; back off to a rune boundary.
	for at > 0 && at < len(text) && !utf8.RuneStart(text[at]) {
		at--
	}
	pos := utf8.RuneCountInString(text[:at])
	start := max(0, pos-snippetWidth/3)
	end := min(len(runes), start+snippetWidth-2)
	if end == len(runes) {
		start = max(0, end-(snippetWidth-2))
	}
	// Start and end on a word boundary where one is near, so the snippet
	// does not open or close on half a word.
	if start > 0 {
		for i := start; i < min(start+15, end); i++ {
			if runes[i] == ' ' {
				start = i + 1
				break
			}
		}
	}
	if end < len(runes) {
		for i := end - 1; i > max(start, end-15); i-- {
			if runes[i] == ' ' {
				end = i
				break
			}
		}
	}
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}

// rankedMatch is one record's place in a lexical search.
type rankedMatch struct {
	result  findResult
	matched int
	score   float64
}

// rankMatches orders lexical matches: records matching every token before
// partial ones, then by score, then by id so equal scores list stably.
func rankMatches(m []rankedMatch) {
	sort.SliceStable(m, func(i, j int) bool {
		if m[i].matched != m[j].matched {
			return m[i].matched > m[j].matched
		}
		if m[i].score != m[j].score {
			return m[i].score > m[j].score
		}
		return m[i].result.ID < m[j].result.ID
	})
}
