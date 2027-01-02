package textspan

import (
	"iter"
	"sort"
)

// Among returns which of the sorted offsets the span touches, as a range of
// their positions.
func (s Span) Among(offsets []int) Span {
	return Span{Start: sort.SearchInts(offsets, s.Start), End: sort.SearchInts(offsets, s.End+1)}
}

// Uncovered marks a slot which no range covers.
const Uncovered = -1

// FirstCovering gives for each slot the key of the first range which has it.
func FirstCovering(slots int, ranges iter.Seq2[int, Span]) []int {
	first := make([]int, slots)
	open := make([]int, slots+1)
	for i := range first {
		first[i] = Uncovered
	}
	for i := range open {
		open[i] = i
	}
	nextOpen := func(slot int) int {
		for open[slot] != slot {
			open[slot] = open[open[slot]]
			slot = open[slot]
		}
		return slot
	}
	for key, r := range ranges {
		for slot := nextOpen(r.Start); slot < r.End; slot = nextOpen(slot) {
			first[slot] = key
			open[slot] = slot + 1
		}
	}
	return first
}
