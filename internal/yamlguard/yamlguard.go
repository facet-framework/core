// @facet: registry/integrity/record-validation
// @facet-role: related

// Package yamlguard decodes YAML that arrives from a checkout with bounds on
// what the document may make the decoder, and every consumer of the decoded
// value, do. Two shapes are refused:
//
//   - Nesting deeper than MaxDepth. It is bounded on the token stream, before
//     the parser builds a tree, because the parser's cost on deep nesting
//     grows far faster than its input.
//   - An alias expansion larger than MaxNodes. Anchors, aliases and merge
//     keys stay usable, but a few hundred bytes of aliases to aliases expand
//     to gigabytes once the decoded value is walked, marshalled or validated,
//     so the document is measured as if every alias were written out.
//
// The caller bounds the input size.
package yamlguard

import (
	"errors"
	"fmt"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// MaxDepth is the deepest nesting of mappings and sequences a guarded
// document may have, with every alias written out. Records nest well below
// ten levels.
const MaxDepth = 64

// MaxNodes is how many nodes a guarded document may hold with every alias
// written out. A large record holds a few thousand.
const MaxNodes = 1_000_000

// ErrRejected is a document the guard refuses. The wrapped message names why.
var ErrRejected = errors.New("YAML document exceeds the decoding limits")

// Unmarshal decodes the first document of data into v, as yaml.Unmarshal
// does, after refusing a document deeper than MaxDepth or larger than
// MaxNodes once its aliases are expanded.
func Unmarshal(data []byte, v any) error { return UnmarshalWithOptions(data, v) }

// UnmarshalWithOptions is Unmarshal with decode options, such as yaml.Strict.
func UnmarshalWithOptions(data []byte, v any, opts ...yaml.DecodeOption) error {
	tokens := lexer.Tokenize(string(data))
	if err := checkTokens(tokens); err != nil {
		return err
	}
	file, err := parser.Parse(tokens, 0)
	if err != nil {
		return err
	}
	if len(file.Docs) == 0 || file.Docs[0] == nil || file.Docs[0].Body == nil {
		return nil
	}
	if err := Check(file.Docs[0]); err != nil {
		return err
	}
	return yaml.NodeToValue(file.Docs[0].Body, v, opts...)
}

// Check refuses a parsed document deeper than MaxDepth or larger than
// MaxNodes with its aliases expanded.
func Check(doc ast.Node) error {
	m := &measurer{anchors: map[string]size{}}
	got := m.measure(doc, 0)
	if m.err != nil {
		return m.err
	}
	if got.depth > MaxDepth {
		return fmt.Errorf("%w: nesting deeper than %d levels once aliases are expanded", ErrRejected, MaxDepth)
	}
	if got.nodes > MaxNodes {
		return fmt.Errorf("%w: more than %d nodes once aliases are expanded", ErrRejected, MaxNodes)
	}
	return nil
}

// checkTokens bounds literal nesting before parsing: open flow collections,
// plus the block collections whose indentation column is still open.
func checkTokens(tokens token.Tokens) error {
	flow := 0
	// columns holds the column of every open block collection: a sequence
	// entry's dash, or a mapping key. An entry at or left of a column closes it.
	var columns []int
	var key *token.Token
	for _, tk := range tokens {
		switch tk.Type {
		case token.SequenceStartType, token.MappingStartType:
			flow++
		case token.SequenceEndType, token.MappingEndType:
			if flow > 0 {
				flow--
			}
		case token.SequenceEntryType, token.MappingValueType:
			if flow > 0 {
				break
			}
			column := tk.Position.Column
			if tk.Type == token.MappingValueType && key != nil {
				column = key.Position.Column
			}
			for len(columns) > 0 && columns[len(columns)-1] >= column {
				columns = columns[:len(columns)-1]
			}
			columns = append(columns, column)
		}
		if len(columns)+flow > MaxDepth {
			return fmt.Errorf("%w: nesting deeper than %d levels at line %d", ErrRejected, MaxDepth, tk.Position.Line)
		}
		if tk.Type != token.CommentType && tk.Type != token.SpaceType {
			key = tk
		}
	}
	return nil
}

type size struct {
	nodes int64
	depth int
}

func (s size) plus(o size) size {
	return size{nodes: min(s.nodes+o.nodes, MaxNodes+1), depth: max(s.depth, o.depth)}
}

// measurer sizes a tree as if every alias were replaced by its anchor's
// value. Each anchor is measured once, where it is defined, so the walk is
// linear in the tree as written however large the expansion is.
type measurer struct {
	anchors map[string]size
	err     error
}

func (m *measurer) measure(node ast.Node, level int) size {
	if node == nil || m.err != nil {
		return size{}
	}
	// The token check bounds the tree as written; this bounds the recursion
	// even for a tree the token check could not see.
	if level > 4*MaxDepth {
		m.err = fmt.Errorf("%w: nesting deeper than %d levels", ErrRejected, MaxDepth)
		return size{}
	}
	switch n := node.(type) {
	case *ast.DocumentNode:
		return m.measure(n.Body, level+1)
	case *ast.AnchorNode:
		got := m.measure(n.Value, level+1)
		if n.Name != nil {
			m.anchors[n.Name.GetToken().Value] = got
		}
		return got
	case *ast.AliasNode:
		if n.Value != nil {
			if got, ok := m.anchors[n.Value.GetToken().Value]; ok {
				return got
			}
		}
		return size{nodes: 1}
	case *ast.TagNode:
		return m.measure(n.Value, level+1)
	case *ast.MappingKeyNode:
		return m.measure(n.Value, level+1)
	case *ast.MappingValueNode:
		return m.measure(n.Key, level+1).plus(m.measure(n.Value, level+1))
	case *ast.MappingNode:
		total := size{}
		for _, value := range n.Values {
			total = total.plus(m.measure(value, level+1))
		}
		return size{nodes: min(total.nodes+1, MaxNodes+1), depth: total.depth + 1}
	case *ast.SequenceNode:
		total := size{}
		for _, value := range n.Values {
			total = total.plus(m.measure(value, level+1))
		}
		return size{nodes: min(total.nodes+1, MaxNodes+1), depth: total.depth + 1}
	case *ast.CommentGroupNode:
		return size{}
	default:
		return size{nodes: 1}
	}
}
