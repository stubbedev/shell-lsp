package regex

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestCheckTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct{ name, unit string }{
		{"open intervals", "a{"},
		{"brackets with an unclosed class", "[[:a]]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "checking "+tc.name, 1000, func(n int) func() {
				src := strings.Repeat(tc.unit, n)
				return func() { _, _ = Check(src, Oniguruma) }
			})
		})
	}
}
