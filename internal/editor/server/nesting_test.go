package server

import (
	"cmp"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func symbolOver(name string, start, end uint32) lsp.DocumentSymbol {
	return lsp.DocumentSymbol{Name: name, Range: lsp.Range{Start: lsp.Position{Line: start}, End: lsp.Position{Line: end}}}
}

func nestOneByOne(siblings []lsp.DocumentSymbol, sym lsp.DocumentSymbol) []lsp.DocumentSymbol {
	for i, n := range siblings {
		if n.Range.Start.Line <= sym.Range.Start.Line && sym.Range.End.Line <= n.Range.End.Line {
			siblings[i].Children = nestOneByOne(n.Children, sym)
			return siblings
		}
	}
	siblings = append(siblings, sym)
	slices.SortStableFunc(siblings, func(a, b lsp.DocumentSymbol) int { return cmp.Compare(a.Range.Start.Line, b.Range.Start.Line) })
	return siblings
}

func TestShellSymbolsNestInTheFirstSymbolAroundThem(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewPCG(1, 2))
	some := func(kind string, count int, sorted bool) []lsp.DocumentSymbol {
		symbols := make([]lsp.DocumentSymbol, count)
		for i := range symbols {
			start := random.Uint32N(30)
			symbols[i] = symbolOver(kind+strconv.Itoa(i), start, start+random.Uint32N(12))
		}
		if sorted {
			slices.SortStableFunc(symbols, compareStarts)
		}
		return symbols
	}
	for range 3000 {
		shell := some("shell", random.IntN(12), false)
		native := some("native", random.IntN(8), true)
		want := slices.Clone(native)
		for _, sym := range shell {
			want = nestOneByOne(want, sym)
		}
		if got := nestShellSymbols(slices.Clone(native), shell); len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Fatalf("native %+v and shell %+v nest as\n%+v\nwant\n%+v", native, shell, got, want)
		}
	}
}

func TestSymbolsKeepTheirOrderWhenNoneIsAddedBesideThem(t *testing.T) {
	t.Parallel()

	native := []lsp.DocumentSymbol{symbolOver("variable", 10, 10), symbolOver("target", 2, 5), symbolOver("last", 20, 25)}
	inside := symbolOver("inside", 3, 3)
	want := slices.Clone(native)
	want[1].Children = []lsp.DocumentSymbol{inside}
	if got := nestShellSymbols(slices.Clone(native), []lsp.DocumentSymbol{inside}); !reflect.DeepEqual(got, want) {
		t.Errorf("symbols are %+v, want %+v", got, want)
	}
	between := symbolOver("between", 7, 7)
	beside := []lsp.DocumentSymbol{native[1], between, native[0], native[2]}
	if got := nestShellSymbols(slices.Clone(native), []lsp.DocumentSymbol{between}); !reflect.DeepEqual(got, beside) {
		t.Errorf("symbols are %+v, want %+v", got, beside)
	}
}

func TestNestingShellSymbolsTakesTimeLinearInTheirNumber(t *testing.T) {
	scalingtest.Linear(t, "nesting shell symbols", 500, func(n int) func() {
		native := make([]lsp.DocumentSymbol, n)
		shell := make([]lsp.DocumentSymbol, 2*n)
		for i := range native {
			line := uint32(3 * i)
			native[i] = symbolOver("target", line, line+1)
			shell[2*i], shell[2*i+1] = symbolOver("inside", line, line), symbolOver("between", line+2, line+2)
		}
		return func() { nestShellSymbols(slices.Clone(native), shell) }
	})
}
