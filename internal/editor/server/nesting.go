package server

import (
	"cmp"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
)

func comparePositions(a, b lsp.Position) int {
	return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Character, b.Character))
}

func compareStarts(a, b lsp.DocumentSymbol) int {
	return comparePositions(a.Range.Start, b.Range.Start)
}

// symbolRun is a list of siblings sorted by their start. reach holds the
// furthest end up to each of them, which finds the first one around a range.
type symbolRun struct {
	symbols []lsp.DocumentSymbol
	reach   []lsp.Position
	inner   []*symbolLevel
}

func (r *symbolRun) place(sym lsp.DocumentSymbol) {
	at := len(r.symbols)
	if at > 0 && compareStarts(r.symbols[at-1], sym) > 0 {
		at, _ = slices.BinarySearchFunc(r.symbols, sym, func(have, sym lsp.DocumentSymbol) int {
			return cmp.Or(compareStarts(have, sym), -1)
		})
	}
	r.symbols = slices.Insert(r.symbols, at, sym)
	r.inner = slices.Insert(r.inner, at, nil)
	r.reach = r.reach[:at]
	r.extendReach()
}

func (r *symbolRun) extendReach() {
	for at := len(r.reach); at < len(r.symbols); at++ {
		end := r.symbols[at].Range.End
		if at > 0 && comparePositions(r.reach[at-1], end) > 0 {
			end = r.reach[at-1]
		}
		r.reach = append(r.reach, end)
	}
}

func (r *symbolRun) around(inner lsp.Range) (int, bool) {
	at, _ := slices.BinarySearchFunc(r.reach, inner.End, comparePositions)
	return at, at < len(r.symbols) && comparePositions(r.symbols[at].Range.Start, inner.Start) <= 0
}

func (r *symbolRun) nest(at int, sym lsp.DocumentSymbol) {
	if r.inner[at] == nil {
		r.inner[at] = newSymbolLevel(r.symbols[at].Children)
	}
	r.inner[at].nest(sym)
}

func (r *symbolRun) nested() []lsp.DocumentSymbol {
	for i, level := range r.inner {
		if level != nil {
			r.symbols[i].Children = level.nested()
		}
	}
	return r.symbols
}

// symbolLevel is the children of one symbol. order says where each of the
// given ones was listed, unless they were listed by their start.
type symbolLevel struct {
	given, added symbolRun
	order        []int
}

func newSymbolLevel(given []lsp.DocumentSymbol) *symbolLevel {
	level := &symbolLevel{}
	if !slices.IsSortedFunc(given, compareStarts) {
		level.order = make([]int, len(given))
		for i := range level.order {
			level.order[i] = i
		}
		slices.SortStableFunc(level.order, func(a, b int) int { return compareStarts(given[a], given[b]) })
		sorted := make([]lsp.DocumentSymbol, len(given))
		for i, at := range level.order {
			sorted[i] = given[at]
		}
		given = sorted
	}
	level.given = symbolRun{symbols: given, reach: make([]lsp.Position, 0, len(given)), inner: make([]*symbolLevel, len(given))}
	level.given.extendReach()
	return level
}

func (l *symbolLevel) nest(sym lsp.DocumentSymbol) {
	given, inGiven := l.given.around(sym.Range)
	added, inAdded := l.added.around(sym.Range)
	switch {
	case inGiven && (!inAdded || compareStarts(l.given.symbols[given], l.added.symbols[added]) <= 0):
		l.given.nest(given, sym)
	case inAdded:
		l.added.nest(added, sym)
	default:
		l.added.place(sym)
	}
}

func (l *symbolLevel) nested() []lsp.DocumentSymbol {
	given, added := l.given.nested(), l.added.nested()
	if len(added) == 0 {
		return l.asListed(given)
	}
	out := slices.Concat(given, added)
	slices.SortStableFunc(out, compareStarts)
	return out
}

func (l *symbolLevel) asListed(given []lsp.DocumentSymbol) []lsp.DocumentSymbol {
	if l.order == nil {
		return given
	}
	listed := make([]lsp.DocumentSymbol, len(given))
	for i, at := range l.order {
		listed[at] = given[i]
	}
	return listed
}

func nestShellSymbols(native, shell []lsp.DocumentSymbol) []lsp.DocumentSymbol {
	level := newSymbolLevel(native)
	for _, sym := range shell {
		level.nest(sym)
	}
	return level.nested()
}
