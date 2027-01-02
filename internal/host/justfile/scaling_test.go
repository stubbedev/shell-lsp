package justfile

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

type growing struct {
	name   string
	base   int
	head   string
	unit   func(i int) string
	tail   string
	closer string
}

func (g growing) source(n int) string {
	var sb strings.Builder
	sb.WriteString(g.head)
	for i := range n {
		sb.WriteString(g.unit(i))
	}
	sb.WriteString(g.tail + strings.Repeat(g.closer, n))
	return sb.String()
}

func always(unit string) func(int) string { return func(int) string { return unit } }

func TestAnalysisTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []growing{
		{"variables made of the one before", 100, "v0 := 'a'\n", func(i int) string { return fmt.Sprintf("v%d := v%d\n", i+1, i) }, "", ""},
		{"exported variables and recipes", 50, "", func(i int) string { return fmt.Sprintf("export V%d := 'a'\nr%d:\n  echo $V%d\n", i, i, i) }, "", ""},
		{"recipes", 50, "", func(i int) string { return fmt.Sprintf("r%d:\n  echo a\n", i) }, "", ""},
		{"lines of one recipe", 100, "r:\n", always("  echo {{ 'a' }}\n"), "", ""},
		{"lines with an unclosed string", 100, "", func(i int) string { return fmt.Sprintf("v%d := 'a\n", i) }, "", ""},
		{"nested comparisons", 20, "a := b\nv := ", always("("), "a == '1'", ") == '2'"},
		{"parts of a path to a recipe", 500, "alias a := ", always("b::"), "b\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "analysing "+tc.name, tc.base, func(n int) func() {
				src := tc.source(n)
				return func() { Analyze(src) }
			})
		})
	}
}

func TestVariablesWhichHoldOneLongTextAreAnalysedInLinearTime(t *testing.T) {
	variables := growing{unit: func(i int) string { return fmt.Sprintf("v%d := text\n", i) }}
	scalingtest.Linear(t, "analysing variables which hold one long text", 50, func(n int) func() {
		src := "text := '" + strings.Repeat("a long text ", 10*n) + "'\n" + variables.source(n)
		return func() { Analyze(src) }
	})
}

func TestFormatTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []growing{
		{"a sum", 500, "v := ", always("'a' + "), "'a'\n", ""},
		{"a path", 500, "v := ", always("'a' / "), "'a'\n", ""},
		{"nested calls", 500, "v := ", always("trim("), "'a'", ")"},
		{"nested interpolations", 500, "v := ", always("f'{{"), "'a'", "}}'"},
		{"a chain of conditions", 200, "v := ", always("if 'a' == 'b' { 'c' } else "), "{ 'd' }\n", ""},
		{"nested conditions", 200, "v := ", always("if 'a' == 'b' { "), "'c'", " } else { 'd' }"},
		{"documented recipes", 200, "", func(i int) string { return fmt.Sprintf("# recipe %d\nr%d:\n  echo a\n", i, i) }, "", ""},
		{"comments after assignments", 200, "", func(i int) string { return fmt.Sprintf("v%d := 'a' # text\n", i) }, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "formatting "+tc.name, tc.base, func(n int) func() {
				f := Parse(tc.source(n))
				if _, err := Format(f); err != nil {
					t.Fatal(err)
				}
				return func() { _, _ = Format(f) }
			})
		})
	}
}
