package nix

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host/nix/scope"
	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
)

func TestWithSearchFindsWhatAWalkDoes(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewPCG(1, 2))
	for _, depth := range []int{1, 3, withRunLength - 1, withRunLength, withRunLength + 1, 5*withRunLength + 7} {
		var src strings.Builder
		for range depth {
			switch random.IntN(40) {
			case 0:
				src.WriteString("with p; ")
			case 1:
				src.WriteString("with builtins; ")
			case 2:
				src.WriteString("with { ${p} = 1; }; ")
			default:
				fmt.Fprintf(&src, "with { a%d = 1; b%d = 2; }; ", random.IntN(depth), random.IntN(depth))
			}
		}
		tree := syntax.Parse(src.String() + "x")
		table := scope.Resolve(tree)
		opened := map[*syntax.With]openedWith{}
		var withs []*syntax.With
		for e := tree.Root; ; {
			with, ok := e.(*syntax.With)
			if !ok {
				break
			}
			withs = append(withs, with)
			opened[with] = literalWith(with)
			e = with.Body
		}
		search := newWithSearch(table, func(with *syntax.With) openedWith { return opened[with] })
		walk := func(innermost *syntax.With, name string) *syntax.With {
			for with := range table.Withs(innermost) {
				if opened[with].ends || opened[with].has(name) {
					return with
				}
			}
			return nil
		}
		innermost := withs[len(withs)-1]
		for range 20 * depth {
			if random.IntN(4) == 0 {
				innermost = withs[random.IntN(len(withs))]
			}
			name := [...]string{fmt.Sprintf("a%d", random.IntN(depth)), fmt.Sprintf("b%d", random.IntN(depth)), "map", "absent"}[random.IntN(4)]
			if got, want := search.find(innermost, name), walk(innermost, name); got != want {
				t.Fatalf("%d withs: %q from depth %d is found at depth %d, want %d", depth, name, table.WithDepth(innermost), depthOf(table, got), depthOf(table, want))
			}
		}
	}
}

func depthOf(table *scope.Table, with *syntax.With) int {
	if with == nil {
		return 0
	}
	return table.WithDepth(with)
}

func literalWith(with *syntax.With) openedWith {
	set, literal := with.Scope.(*syntax.AttrSet)
	if !literal {
		id, _ := with.Scope.(*syntax.Ident)
		return openedWith{builtins: id.Name == builtinsName, ends: id.Name != builtinsName}
	}
	held := &attrs{}
	for _, b := range set.Bindings {
		assign, _ := b.(*syntax.Assign)
		name, static := syntax.AttrName(assign.Path[0])
		if !static {
			return openedWith{sets: []*attrs{held}, ends: true}
		}
		held.names.set(name, entry{})
	}
	return openedWith{sets: []*attrs{held}}
}
