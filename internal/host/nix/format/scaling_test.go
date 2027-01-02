package format

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestFormattingGrowsLinearly(t *testing.T) {
	nested := func(before, inner, after string) func(n int) string {
		return func(n int) string { return strings.Repeat(before, n) + inner + strings.Repeat(after, n) }
	}
	for _, tt := range []struct {
		name string
		base int
		src  func(n int) string
	}{
		{"nested lambdas", 128, nested("x: ", "x", "")},
		{"nested lambdas of patterns", 64, nested("{ a, b }: ", "a", "")},
		{"an else if chain", 64, nested("if a then b else ", "c", "")},
		{"nested withs", 128, nested("with a; ", "b", "")},
		{"nested interpolations", 64, nested(`"a${`, "b", `}c"`)},
		{"rows of an indented string", 128, func(n int) string { return "''\n" + strings.Repeat("  line ${a} of text\n", n) + "''" }},
		{"interpolations in one row", 128, func(n int) string { return `"` + strings.Repeat("x${a} ", n) + `"` }},
		{"rows of a quoted string", 256, func(n int) string { return `"` + strings.Repeat("x\n", n) + `"` }},
		{"comments before nested operators", 64, func(n int) string { return strings.Repeat("# c\n", n) + "a" + strings.Repeat(" - b + c", n) }},
	} {
		scalingtest.Linear(t, tt.name, tt.base, func(n int) func() {
			src := tt.src(n)
			return func() {
				if _, err := Format(src); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
