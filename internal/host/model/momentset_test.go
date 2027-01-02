package model

import (
	"maps"
	"testing"
)

func TestMomentSetsCombineLikeSets(t *testing.T) {
	t.Parallel()

	const count = 300
	s := newMomentSets(count)
	members := func(holds func(i int) bool) momentSet {
		var sorted []int32
		for i := range count {
			if holds(i) {
				sorted = append(sorted, Narrow(i))
			}
		}
		return s.of(sorted)
	}
	within := func(from, until int) func(int) bool { return func(i int) bool { return from <= i && i < until } }
	every := func(n int) func(int) bool { return func(i int) bool { return i%n == 0 } }
	shapes := []func(int) bool{within(0, 0), within(0, count), within(0, 64), within(63, 65), within(10, 290), within(128, 256), every(2), every(3), every(64), every(299)}
	for _, a := range shapes {
		for _, b := range shapes {
			x, y := members(a), members(b)
			for _, c := range []struct {
				name string
				got  momentSet
				want func(i int) bool
			}{
				{"union", s.union(x, y), func(i int) bool { return a(i) || b(i) }},
				{"common", s.common(x, y), func(i int) bool { return a(i) && b(i) }},
				{"without", s.without(x, y), func(i int) bool { return a(i) && !b(i) }},
			} {
				if want := members(c.want); c.got != want {
					t.Errorf("%s = %v, want %v", c.name, maps.Collect(s.runs(c.got)), maps.Collect(s.runs(want)))
				}
			}
		}
	}
	for _, r := range []Span{{Start: 0, End: 0}, {Start: 5, End: 6}, {Start: 60, End: 200}, {Start: 0, End: count}} {
		set := s.between(r.Start, r.End)
		if set != members(within(r.Start, r.End)) {
			t.Errorf("between(%d, %d) differs from the set of its members", r.Start, r.End)
		}
		runs := maps.Collect(s.runs(set))
		if r.Start < r.End && (len(runs) != 1 || runs[r.Start] != r.End) {
			t.Errorf("runs of %v = %v", r, runs)
		}
	}
}
