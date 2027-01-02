package nix

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
)

func TestSelectingFromUpdatesAgainFindsTheSame(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewPCG(3, 4))
	var operand func(size int) string
	operand = func(size int) string {
		if size > 1 {
			left := 1 + random.IntN(size-1)
			return "(" + operand(left) + " // " + operand(size-left) + ")"
		}
		switch random.IntN(12) {
		case 0:
			return "(if c then { a1 = 1; } else { a2 = { }; })"
		case 1:
			return "(mapAttrs (n: v: { inherit v; }) { a3 = { }; })"
		case 2:
			return "{ inherit (s) a1 a4; }"
		case 3:
			return "{ a5.b = 1; a5.c = 2; }"
		default:
			return fmt.Sprintf("{ a%d = { b = %d; }; }", random.IntN(40), random.IntN(40))
		}
	}
	leaning := func(size int) string {
		out := operand(1)
		for range size {
			out = "(" + out + " // " + operand(1) + ")"
		}
		return out
	}
	for _, value := range []string{operand(2), operand(9), operand(300), leaning(3 * updateRunHeight), strings.Repeat(operand(1)+" // ", 3*updateRunHeight) + operand(1)} {
		analysis := Analyze("{ c, mapAttrs }: let s = { a1 = { }; a4 = { }; }; in " + value)
		p := Unlinked(analysis.Index, "", "")
		u := p.units[0]
		lambda, _ := analysis.tree.Root.(*syntax.Lambda)
		let, _ := lambda.Body.(*syntax.Let)
		selected := func(name string) []flowValue { return p.selectAll(p.eval(u, let.Body), name) }
		names := make([]string, 42)
		want := make([][]flowValue, len(names))
		for i := range names {
			names[i] = fmt.Sprintf("a%d", i)
			p.forgetValues()
			want[i] = selected(names[i])
		}
		for range 3 {
			for i, name := range names {
				if got := selected(name); !slices.Equal(got, want[i]) {
					t.Fatalf("%s of %s has %d values, want %d", name, value, len(got), len(want[i]))
				}
			}
		}
	}
}
