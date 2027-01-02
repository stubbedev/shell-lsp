package hcl

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestEnclosingTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct{ name, head, unit, tail string }{
		{"a sum", "a = ", "1 + ", "1\n"},
		{"a traversal", "a = b", ".c", "\n"},
		{"indices", "a = b", "[0]", "\n"},
		{"negations", "a = ", "!", "b\n"},
		{"conditions", "a = ", "b ? 1 : ", "2\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "finding what encloses a point of "+tc.name, 200, func(n int) func() {
				src := tc.head + strings.Repeat(tc.unit, n) + tc.tail
				d := Analyze("main.tf", src).Document
				return func() { d.Enclosing(len(tc.head)) }
			})
		})
	}
}
