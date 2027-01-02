package model

import (
	"math/rand/v2"
	"testing"
)

func TestRoutedLookupsFindTheNearestAncestor(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		parents map[Scope][]Scope
		binders []Scope
	}{
		{"a line", map[Scope][]Scope{2: {1}, 3: {2}, 4: {3}, 5: {4}}, []Scope{1, 3}},
		{"a tree", map[Scope][]Scope{2: {1}, 3: {1}, 4: {2}, 5: {2}, 6: {3}, 7: {6}}, []Scope{1, 2, 6}},
		{"a loop", map[Scope][]Scope{1: {3}, 2: {1}, 3: {2}, 4: {3}, 5: {4}}, []Scope{2, 5}},
		{"two parents", map[Scope][]Scope{2: {1}, 3: {1}, 4: {2, 3}, 5: {4}, 6: {5}, 7: {6}}, []Scope{3, 6}},
		{"a loop through two parents", map[Scope][]Scope{1: {4, 5}, 2: {1}, 3: {2}, 4: {3}, 5: {6}}, []Scope{4, 6}},
		{"itself", map[Scope][]Scope{1: {1}, 2: {1}}, []Scope{2}},
		{"nothing bound", map[Scope][]Scope{2: {1}, 3: {2}}, nil},
	} {
		ix := &Index{Extends: tt.parents}
		for _, scope := range tt.binders {
			ix.Symbols = append(ix.Symbols, Symbol{Name: "x", Kind: KindVariable, Scope: scope})
		}
		m := &Module{Files: []*Index{ix}}
		routed, key := newRouter(m), nameKey{NamespaceValues, "x"}
		for scope := range Scope(8) {
			got, found := routed.nearest(extending, key, Home{Scope: scope})
			want, exists := directFinder{m}.nearest(extending, key, Home{Scope: scope})
			if got != want || found != exists {
				t.Errorf("%s: from scope %d = %v, %v, want %v, %v", tt.name, scope, got, found, want, exists)
			}
		}
	}
}

func TestAnEstateHoldsTheNearestAncestorOfEveryName(t *testing.T) {
	t.Parallel()

	for seed := range uint64(400) {
		random := rand.New(rand.NewPCG(seed, 1))
		scopes, names := 2+random.IntN(12), 1+random.IntN(5)
		ix := &Index{Inherits: map[Scope][]Scope{}}
		for scope := 1; scope <= scopes; scope++ {
			for range random.IntN(4) {
				ix.Inherits[Scope(scope)] = append(ix.Inherits[Scope(scope)], Scope(1+random.IntN(scopes)))
			}
			if random.IntN(3) == 0 {
				ix.Symbols = append(ix.Symbols, Symbol{Name: string(rune('a' + random.IntN(names))), Kind: KindVariable, Scope: Scope(scope)})
			}
		}
		m := &Module{Files: []*Index{ix}}
		held := newEstate(m, inheriting)
		for scope := 1; scope <= scopes; scope++ {
			for name := range names {
				key, from := nameKey{NamespaceValues, string(rune('a' + name))}, Home{Scope: Scope(scope)}
				got, found := held.nearest(key, from)
				want, exists := directFinder{m}.nearest(inheriting, key, from)
				if (!found || got != from) && (got != want || found != exists) {
					t.Fatalf("seed %d: %s from scope %d = %v, %v, want %v, %v", seed, key.name, scope, got, found, want, exists)
				}
			}
		}
	}
}
