package model

import "testing"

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
			got, found := routed.nearest(0, extending, key, scope)
			want, exists := directFinder{m}.nearest(0, extending, key, scope)
			if got != want || found != exists {
				t.Errorf("%s: from scope %d = %d, %v, want %d, %v", tt.name, scope, got, found, want, exists)
			}
		}
	}
}
