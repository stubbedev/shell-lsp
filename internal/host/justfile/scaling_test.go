package justfile

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestAnalysisTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name   string
		base   int
		head   string
		unit   func(i int) string
		tail   string
		closer string
	}{
		{"variables made of the one before", 100, "v0 := 'a'\n", func(i int) string { return fmt.Sprintf("v%d := v%d\n", i+1, i) }, "", ""},
		{"exported variables and recipes", 50, "", func(i int) string { return fmt.Sprintf("export V%d := 'a'\nr%d:\n  echo $V%d\n", i, i, i) }, "", ""},
		{"recipes", 50, "", func(i int) string { return fmt.Sprintf("r%d:\n  echo a\n", i) }, "", ""},
		{"lines of one recipe", 100, "r:\n", func(int) string { return "  echo {{ 'a' }}\n" }, "", ""},
		{"lines with an unclosed string", 100, "", func(i int) string { return fmt.Sprintf("v%d := 'a\n", i) }, "", ""},
		{"nested comparisons", 20, "a := b\nv := ", func(int) string { return "(" }, "a == '1'", ") == '2'"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "analysing "+tc.name, tc.base, func(n int) func() {
				var sb strings.Builder
				sb.WriteString(tc.head)
				for i := range n {
					sb.WriteString(tc.unit(i))
				}
				sb.WriteString(tc.tail + strings.Repeat(tc.closer, n))
				src := sb.String()
				return func() { Analyze(src) }
			})
		})
	}
}
