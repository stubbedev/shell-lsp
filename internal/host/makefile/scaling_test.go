package makefile

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestAnalysisTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name string
		base int
		head string
		unit string
		tail string
	}{
		{"appends to one variable", 200, "", "V += a\n", ""},
		{"nested references", 1000, "V = ", "$(A", ""},
		{"nested calls", 200, "V = ", "$(or a,", ""},
		{"unclosed shell calls", 200, "V = ", "$(shell ", ""},
		{"shells of targets", 500, "", "t: SHELL := /bin/bash\nt:\n\techo a\n", ""},
		{"targets of one rule", 100, "", "t ", ": a\n\techo $@\n"},
		{"unclosed references in recipe lines", 500, "all:\n", "\techo $(A\n", ""},
		{"targets with an open parenthesis", 200, "", "a( ", ": b\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "analysing "+tc.name, tc.base, func(n int) func() {
				src := tc.head + strings.Repeat(tc.unit, n) + tc.tail
				return func() { Analyze(src) }
			})
		})
	}
}
