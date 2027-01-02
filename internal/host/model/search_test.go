package model

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

func randomModule(random *rand.Rand) *Module {
	m := &Module{}
	const scopes = 5
	for range 1 + random.IntN(3) {
		ix := &Index{Inherits: map[Scope][]Scope{}, Members: map[Scope][]Scope{}, Targets: map[string]TargetScope{}}
		for scope := Scope(1); scope <= scopes; scope++ {
			if random.IntN(2) == 0 {
				ix.Targets[fmt.Sprint("t", scope)] = TargetScope{Scope: scope, Ruled: random.IntN(2) == 0}
			}
			for range random.IntN(3) {
				ix.Inherits[scope] = append(ix.Inherits[scope], Scope(1+random.IntN(scopes)))
			}
		}
		if random.IntN(2) == 0 {
			ix.Members[scopes+1] = []Scope{1, 2, 3}
		}
		for at := range random.IntN(8) {
			ix.Symbols = append(ix.Symbols, Symbol{Name: string(rune('a' + random.IntN(2))), Kind: KindVariable, Scope: Scope(random.IntN(scopes + 1)), Span: Span{Start: 10 * at, End: 10*at + 5}, Constant: random.IntN(2) == 0})
		}
		m.Files = append(m.Files, ix)
	}
	return m
}

func TestASearchCountsWhatAReferenceResolvesTo(t *testing.T) {
	t.Parallel()

	for seed := range uint64(500) {
		random := rand.New(rand.NewPCG(seed, 5))
		m := randomModule(random)
		wanted := func(t Target) bool { return t.Info().Constant }
		search := m.Search(wanted)
		for range 30 {
			file := random.IntN(len(m.Files))
			ref := Ref{Name: string(rune('a' + random.IntN(3))), Kind: KindVariable, Scope: Scope(random.IntN(7)), Horizon: int32(random.IntN(2) * random.IntN(80))}
			var want Matches
			for _, target := range m.Resolve(file, ref).Targets {
				if wanted(target) {
					want = want.and(Matches{First: target, Count: 1})
				}
			}
			if got := search.Of(file, ref); got != want {
				t.Fatalf("seed %d: a search for %+v in file %d = %+v, want %+v", seed, ref, file, got, want)
			}
		}
	}
}

func TestHitsAgreeWithAt(t *testing.T) {
	t.Parallel()

	for seed := range uint64(300) {
		random := rand.New(rand.NewPCG(seed, 6))
		ix := &Index{}
		span := func() Span {
			start := random.IntN(40)
			return Span{Start: start, End: start + random.IntN(6)}
		}
		for i := range random.IntN(10) {
			ix.Symbols = append(ix.Symbols, Symbol{Name: fmt.Sprint("s", i), Selection: span(), Passive: random.IntN(4) == 0})
			ix.Refs = append(ix.Refs, Ref{Name: fmt.Sprint("r", i), Span: span()})
		}
		offsets := make([]int, 50)
		for i := range offsets {
			offsets[i] = i
		}
		hits := ix.Hits(offsets)
		for _, offset := range offsets {
			want, exists := ix.At(offset)
			got, found := hits[offset]
			if found != exists || got.Name != want.Name || got.Symbol != want.Symbol || got.Declaration != want.Declaration {
				t.Fatalf("seed %d: the hit at %d = %+v, %v, want %+v, %v", seed, offset, got, found, want, exists)
			}
		}
	}
}
