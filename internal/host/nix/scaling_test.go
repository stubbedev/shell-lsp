package nix

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestExpectTimeGrowsLinearlyWithNestedWiths(t *testing.T) {
	scalingtest.Linear(t, "reading a name in nested withs", 10, func(n int) func() {
		src := strings.Repeat("with a; ", n) + "b"
		a := Analyze(src)
		return func() { a.Expect(len(src)) }
	})
}
