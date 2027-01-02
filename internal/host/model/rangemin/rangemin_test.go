package rangemin

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func TestMinimaAgreeWithAScan(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewPCG(1, 1))
	for range 400 {
		values := make([]int32, random.IntN(20))
		for i := range values {
			values[i] = int32(random.IntN(9))
		}
		m := New(len(values), func(i int) int32 { return values[i] })
		for range 20 {
			if len(values) > 0 {
				i := random.IntN(len(values))
				values[i] = int32(random.IntN(9))
				m.Set(i, values[i])
			}
			from := random.IntN(len(values) + 1)
			until := from + random.IntN(len(values)-from+1)
			least := int32(None)
			for _, v := range values[from:until] {
				least = min(least, v)
			}
			if got := m.Least(from, until); got != least {
				t.Fatalf("Least(%d, %d) of %v = %d, want %d", from, until, values, got, least)
			}
			bound := int32(random.IntN(10))
			want := slices.IndexFunc(values[from:], func(v int32) bool { return v < bound })
			if got, found := m.FirstBelow(from, bound); found != (want >= 0) || found && got != from+want {
				t.Fatalf("FirstBelow(%d, %d) of %v = %d, %v, want %d past it", from, bound, values, got, found, want)
			}
		}
	}
}

func TestEnclosuresFindTheLowestRankAround(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		items := make([]Enclosure, random.IntN(12))
		for i := range items {
			start := random.IntN(20)
			items[i] = Enclosure{Span: textspan.Span{Start: start, End: start + random.IntN(20)}, Rank: int32(i)}
		}
		all := slices.Clone(items)
		e := NewEnclosures(items)
		for start := range 20 {
			within := textspan.Span{Start: start, End: start + random.IntN(8)}
			want := slices.IndexFunc(all, func(i Enclosure) bool { return i.Span.Start <= within.Start && within.End <= i.Span.End })
			if got, found := e.Lowest(within); found != (want >= 0) || found && int(got) != want {
				t.Fatalf("Lowest(%v) of %v = %d, %v, want %d", within, all, got, found, want)
			}
		}
	}
}
