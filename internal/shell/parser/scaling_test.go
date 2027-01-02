package parser

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestParseTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name    string
		dialect dialect.Dialect
		base    int
		head    string
		unit    string
		tail    string
	}{
		{"a long name expanded after an unfinished if", dialect.Bash, 1_000, "if $", "x0", "=(1)\n"},
		{"nested short loops before a stray done", dialect.Zsh, 150, "", "for x (a) ", "b\ndone\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "parsing "+tc.name, tc.base, func(n int) func() {
				src := tc.head + strings.Repeat(tc.unit, n) + tc.tail
				return func() { Parse(src, tc.dialect) }
			})
		})
	}
}
