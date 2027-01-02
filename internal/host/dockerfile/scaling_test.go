package dockerfile

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestAnalysisTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name string
		base int
		head string
		unit func(i int) string
		tail string
	}{
		{"stages", 50, "", func(i int) string { return fmt.Sprintf("FROM a AS s%d\n", i) }, ""},
		{"stages made of the one before", 250, "FROM a AS s0\n", func(i int) string { return fmt.Sprintf("FROM s%d AS s%d\nENV V%d=1\nRUN echo $V%d\n", i, i+1, i, i) }, ""},
		{"variables and runs which read them", 50, "FROM a\n", func(i int) string { return fmt.Sprintf("ENV A%d=1\nRUN echo $A%d\n", i, i) }, ""},
		{"variables made of the one before", 50, "FROM a\n", func(i int) string { return fmt.Sprintf("ENV A%d=$A%d\n", i+1, i) }, ""},
		{"continued lines", 200, "FROM a\nRUN a", func(int) string { return " && \\\n  a" }, "\n"},
		{"nested expansions", 200, "FROM a\nWORKDIR /", func(int) string { return "${A:-" }, "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "analysing "+tc.name, tc.base, func(n int) func() {
				var sb strings.Builder
				sb.WriteString(tc.head)
				for i := range n {
					sb.WriteString(tc.unit(i))
				}
				sb.WriteString(tc.tail)
				src := sb.String()
				return func() { Analyze(src) }
			})
		})
	}
}
