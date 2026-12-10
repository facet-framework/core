package yamlguard

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestUnmarshalDecodesPlainRecords(t *testing.T) {
	doc := `# comment
id: a/b/c
intent:
  summary: "quoted: [not a list"
contract:
  scenarios:
    - id: one
      statement: |
        Given a [bracket in prose
        When it's read
    - id: two
      examples: [[1, 2], {a: 3}]
tags: [x, 'y']
`
	var v map[string]any
	if err := Unmarshal([]byte(doc), &v); err != nil {
		t.Fatalf("plain record refused: %v", err)
	}
	if v["id"] != "a/b/c" {
		t.Fatalf("decoded %v", v)
	}
	scenarios := v["contract"].(map[string]any)["scenarios"].([]any)
	if len(scenarios) != 2 {
		t.Fatalf("scenarios = %v", scenarios)
	}
}

func TestUnmarshalEmptyDocumentLeavesValue(t *testing.T) {
	var v map[string]any
	if err := Unmarshal(nil, &v); err != nil || v != nil {
		t.Fatalf("empty document: %v, %v", v, err)
	}
}

func TestUnmarshalKeepsAnchorsAliasesAndMergeKeys(t *testing.T) {
	doc := "base: &base {x: 1, y: 2}\nother:\n  <<: *base\n  y: 3\nlist: &l [a, b]\ncopy: *l\ntagged: !!str 12\n"
	var v map[string]any
	if err := Unmarshal([]byte(doc), &v); err != nil {
		t.Fatalf("anchors refused: %v", err)
	}
	other := v["other"].(map[string]any)
	if other["x"] != uint64(1) || other["y"] != uint64(3) {
		t.Fatalf("merge key decoded as %v", other)
	}
	if len(v["copy"].([]any)) != 2 || v["tagged"] != "12" {
		t.Fatalf("decoded %v", v)
	}
}

func TestUnmarshalRefusesAliasExpansion(t *testing.T) {
	// Each level repeats the one before ten times: nine levels write out to
	// ten to the ninth nodes from a few hundred bytes.
	var b strings.Builder
	b.WriteString("l0: &l0 [x, x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < 9; i++ {
		fmt.Fprintf(&b, "l%d: &l%d [", i, i)
		for j := 0; j < 10; j++ {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "*l%d", i-1)
		}
		b.WriteString("]\n")
	}
	var v any
	err := Unmarshal([]byte(b.String()), &v)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("want ErrRejected, got %v", err)
	}
}

func TestUnmarshalRefusesDepthBuiltFromAliases(t *testing.T) {
	var b strings.Builder
	b.WriteString("a0: &a0 [x]\n")
	for i := 1; i <= MaxDepth+1; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [*a%d]\n", i, i, i-1)
	}
	var v any
	if err := Unmarshal([]byte(b.String()), &v); !errors.Is(err, ErrRejected) {
		t.Fatalf("want ErrRejected, got %v", err)
	}
}

func TestUnmarshalRefusesDeepNestingBeforeParsing(t *testing.T) {
	for name, doc := range map[string]string{
		"flow sequences":   "a: " + strings.Repeat("[", 200_000) + strings.Repeat("]", 200_000) + "\n",
		"flow mappings":    "a: " + strings.Repeat("{a: ", 200_000) + "1" + strings.Repeat("}", 200_000) + "\n",
		"compact entries":  strings.Repeat("- ", 200_000) + "x\n",
		"indented mapping": deepBlock(MaxDepth + 2),
	} {
		t.Run(name, func(t *testing.T) {
			var v any
			err := Unmarshal([]byte(doc), &v)
			if !errors.Is(err, ErrRejected) {
				t.Fatalf("want ErrRejected, got %v", err)
			}
		})
	}
}

func TestUnmarshalAcceptsNestingAtTheLimit(t *testing.T) {
	var v any
	if err := Unmarshal([]byte(deepBlock(MaxDepth-1)), &v); err != nil {
		t.Fatalf("nesting at the limit refused: %v", err)
	}
	if err := Unmarshal([]byte("a: "+strings.Repeat("[", MaxDepth-1)+strings.Repeat("]", MaxDepth-1)+"\n"), &v); err != nil {
		t.Fatalf("flow nesting at the limit refused: %v", err)
	}
}

func deepBlock(levels int) string {
	var b strings.Builder
	for i := 0; i < levels; i++ {
		b.WriteString(strings.Repeat(" ", i))
		b.WriteString("k:\n")
	}
	b.WriteString(strings.Repeat(" ", levels))
	b.WriteString("x: 1\n")
	return b.String()
}
