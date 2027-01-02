package model

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func randomConditionals(random *rand.Rand, from, until, depth int) []Branches {
	var out []Branches
	for from+4 < until && random.IntN(4) > 0 {
		start := from + random.IntN(until-from-3)
		end := start + 3 + random.IntN(until-start-3)
		middle := start + 1 + random.IntN(end-start-1)
		out = append(out, Branches{{Start: start, End: middle}, {Start: middle, End: end}})
		if depth > 0 {
			out = append(out, randomConditionals(random, start, middle, depth-1)...)
			out = append(out, randomConditionals(random, middle, end, depth-1)...)
		}
		from = end
	}
	return out
}

func TestArmsTellWhatIsNeverReadTogether(t *testing.T) {
	t.Parallel()

	const length = 60
	holds := func(s Span, offset int) bool { return s.Start <= offset && offset < s.End }
	for seed := range uint64(300) {
		conditionals := randomConditionals(rand.New(rand.NewPCG(seed, 2)), 0, length, 3)
		arms := NewArms(conditionals)
		for x := range length {
			together := arms.Together(x)
			for y := range length {
				want := slices.ContainsFunc(conditionals, func(branches Branches) bool {
					a := slices.IndexFunc(branches, func(s Span) bool { return holds(s, x) })
					b := slices.IndexFunc(branches, func(s Span) bool { return holds(s, y) })
					return a >= 0 && b >= 0 && a != b
				})
				if got := arms.Exclusive(x, y); got != want {
					t.Fatalf("seed %d: Exclusive(%d, %d) = %v, want %v for %v", seed, x, y, got, want, conditionals)
				}
				times := 0
				for _, s := range together {
					if holds(s, y) {
						times++
					}
				}
				if want == (times == 1) || times > 1 {
					t.Fatalf("seed %d: Together(%d) holds %d %d times and Exclusive is %v for %v", seed, x, y, times, want, conditionals)
				}
			}
		}
	}
}
