package model

import (
	"math/rand/v2"
	"testing"
)

func TestACycleGraphFindsTheMomentsOfEveryCycle(t *testing.T) {
	t.Parallel()

	for seed := range uint64(600) {
		random := rand.New(rand.NewPCG(seed, 4))
		count, nodes := 1+random.IntN(150), 1+random.IntN(9)
		sets := newMomentSets(count)
		g := &cycleGraph{sets: sets, known: map[[2]int32]int32{}}
		for range nodes {
			g.node()
		}
		for range 1 + random.IntN(3*nodes) {
			when := sets.all
			if random.IntN(3) > 0 {
				from := random.IntN(count)
				when = sets.between(from, from+1+random.IntN(count))
				when = sets.common(when, sets.all)
				if random.IntN(2) == 0 {
					when = sets.without(sets.all, when)
				}
			}
			g.connect(int32(random.IntN(nodes)), int32(random.IntN(nodes)), when)
		}
		g.solve(count)
		for moment := range count {
			reach := make([][]bool, nodes)
			for v := range reach {
				reach[v] = make([]bool, nodes)
				reach[v][v] = true
			}
			for range nodes {
				for _, e := range g.edges {
					if sets.has(e.when, moment) {
						for v := range reach {
							reach[v][e.to] = reach[v][e.to] || reach[v][e.from]
						}
					}
				}
			}
			for i, e := range g.edges {
				want := sets.has(e.when, moment) && reach[e.to][e.from]
				if got := g.cyclicAt(int32(i), moment); got != want {
					t.Fatalf("seed %d: the edge from %d to %d is on a cycle at %d = %v, want %v", seed, e.from, e.to, moment, got, want)
				}
			}
		}
	}
}
