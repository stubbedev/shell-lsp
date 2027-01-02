package awk

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestParseTimeGrowsLinearlyWithParameters(t *testing.T) {
	scalingtest.Linear(t, "parsing a function which reads its parameters", 200, func(n int) func() {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("p%d", i)
		}
		src := "function f(" + strings.Join(names, ", ") + ") { return " + strings.Join(names, " + ") + " }"
		return func() { Parse(src) }
	})
}
