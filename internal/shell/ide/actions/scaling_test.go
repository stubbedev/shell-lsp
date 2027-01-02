package actions

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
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

func TestOfferingMovesTakesTimeLinearInTheSourcedFiles(t *testing.T) {
	scalingtest.Linear(t, "offering to move a function", 100, func(n int) func() {
		text := strings.Repeat(". ./lib.sh\n", n) + "f() {\n  :\n}\n"
		tree := parser.Parse(text, dialect.Bash)
		lib := parser.Parse("x=1\n", dialect.Bash)
		var sources []Source
		for _, cmd := range tree.Commands[:n] {
			sources = append(sources, Source{Command: cmd, URI: strconv.Itoa(len(sources)), Name: "lib.sh", Tree: lib})
		}
		at := strings.Index(text, "f()")
		in := Input{Tree: tree, Selection: textspan.Span{Start: at, End: at}, Sources: func() []Source { return sources }}
		if offered := len(Actions(in)); offered < n {
			t.Fatalf("%d actions for %d sourced files", offered, n)
		}
		return func() { Actions(in) }
	})
}
