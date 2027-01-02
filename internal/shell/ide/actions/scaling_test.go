package actions

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestActionsTimeGrowsLinearlyWithTheDiagnostics(t *testing.T) {
	cases := []struct {
		name string
		head string
		unit string
		tail string
	}{
		{"on a line each", "", "echo $x\n", ""},
		{"in one command", "echo", " $x", "\n"},
		{"in commands on one line", "", "echo $x; ", "\n"},
		{"in nested groups", "", "(echo $x\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "offering actions for findings "+tc.name, 200, func(n int) func() {
				tree := parser.Parse(tc.head+strings.Repeat(tc.unit, n)+tc.tail, dialect.Bash)
				diags := lintDiagnostics(tree)
				return func() { Actions(Input{Tree: tree, Diagnostics: diags, AllDiagnostics: diags}) }
			})
		})
	}
}
