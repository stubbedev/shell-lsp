package rangemin

import (
	"cmp"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

// An Enclosure is an item that holds all within its span.
type Enclosure struct {
	Span textspan.Span
	Rank int32
}

// Enclosures find the item of the lowest rank that holds a span. They are
// asked in the order in which the spans start.
type Enclosures struct {
	items  []Enclosure
	ends   []int
	opened int
	open   *Minima
}

func NewEnclosures(items []Enclosure) *Enclosures {
	slices.SortFunc(items, func(a, b Enclosure) int { return cmp.Compare(a.Span.Start, b.Span.Start) })
	e := &Enclosures{items: items, ends: make([]int, len(items))}
	for i, item := range items {
		e.ends[i] = item.Span.End
	}
	slices.Sort(e.ends)
	e.ends = slices.Compact(e.ends)
	e.open = New(len(e.ends), func(int) int32 { return None })
	return e
}

func (e *Enclosures) Lowest(within textspan.Span) (int32, bool) {
	for ; e.opened < len(e.items) && e.items[e.opened].Span.Start <= within.Start; e.opened++ {
		item := e.items[e.opened]
		end, _ := slices.BinarySearch(e.ends, item.Span.End)
		e.open.Set(end, min(item.Rank, e.open.Least(end, end+1)))
	}
	from, _ := slices.BinarySearch(e.ends, within.End)
	rank := e.open.Least(from, len(e.ends))
	return rank, rank != None
}
