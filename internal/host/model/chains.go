package model

import (
	"slices"
	"strconv"
	"strings"
)

const maxChains = 32

// Chains lists the ways a scope inherits, each as the scopes that bind a name.
func (m *Module) chains(file int, scope Scope) [][]Scope {
	if scope == Global {
		return [][]Scope{nil}
	}
	ix := m.Files[file]
	starts := []Scope{scope}
	if members := ix.Members[scope]; len(members) > 0 {
		starts = members
	}
	var out [][]Scope
	seen := map[string]bool{}
	for _, start := range starts {
		if len(out) >= maxChains {
			break
		}
		walked := 0
		var walk func(path []Scope)
		walk = func(path []Scope) {
			walked++
			chain := slices.DeleteFunc(slices.Clone(path), func(s Scope) bool { return !ix.bindsAny(s) })
			if key := chainKey(chain); !seen[key] {
				seen[key] = true
				out = append(out, chain)
			}
			for _, parent := range ix.Inherits[path[len(path)-1]] {
				if walked >= maxChains || len(out) >= maxChains {
					return
				}
				if !slices.Contains(path, parent) {
					walk(append(slices.Clone(path), parent))
				}
			}
		}
		walk([]Scope{start})
	}
	return out
}

func chainKey(chain []Scope) string {
	var sb strings.Builder
	for _, s := range chain {
		sb.WriteString(strconv.Itoa(int(s)) + ",")
	}
	return sb.String()
}

type scopePair struct{ inner, outer Scope }

// A chainTable answers at which moments a scope is in the chain and which
// scopes come before it there. Every prefix of a chain is a chain as well, so
// the last scope of each tells all pairs.
type chainTable struct {
	sets    *momentSets
	chains  [][]Scope
	moments [][]int32
	with    map[Scope][]int32
	within  map[Scope]momentSet
	ordered map[scopePair]momentSet
	inner   map[Scope]map[Scope]bool
	outer   map[Scope]map[Scope]bool
}

func newChainTable(sets *momentSets, chains [][]Scope, moments [][]int32) *chainTable {
	t := &chainTable{sets: sets, chains: chains, moments: moments, with: map[Scope][]int32{}, within: map[Scope]momentSet{}, ordered: map[scopePair]momentSet{}, inner: map[Scope]map[Scope]bool{}, outer: map[Scope]map[Scope]bool{}}
	relate := func(to map[Scope]map[Scope]bool, a, b Scope) {
		if to[a] == nil {
			to[a] = map[Scope]bool{}
		}
		to[a][b] = true
	}
	for c, chain := range chains {
		for _, scope := range chain {
			t.with[scope] = append(t.with[scope], Narrow(c))
		}
		if len(chain) == 0 {
			continue
		}
		outermost := len(chain) - 1
		for _, scope := range chain[:outermost] {
			relate(t.inner, chain[outermost], scope)
			relate(t.outer, scope, chain[outermost])
		}
	}
	return t
}

func (t *chainTable) momentsOf(chains []int32, accepts func(chain []Scope) bool) momentSet {
	var out []int32
	for _, c := range chains {
		if accepts(t.chains[c]) {
			out = append(out, t.moments[c]...)
		}
	}
	slices.Sort(out)
	return t.sets.of(out)
}

func (t *chainTable) holding(scope Scope) momentSet {
	set, known := t.within[scope]
	if !known {
		set = t.momentsOf(t.with[scope], func([]Scope) bool { return true })
		t.within[scope] = set
	}
	return set
}

func (t *chainTable) before(inner, outer Scope) momentSet {
	if !t.inner[outer][inner] {
		return noMoments
	}
	if !t.inner[inner][outer] {
		return t.sets.common(t.holding(inner), t.holding(outer))
	}
	pair := scopePair{inner, outer}
	set, known := t.ordered[pair]
	if !known {
		set = t.momentsOf(t.with[outer], func(chain []Scope) bool {
			at := slices.Index(chain, inner)
			return at >= 0 && at < slices.Index(chain, outer)
		})
		t.ordered[pair] = set
	}
	return set
}

func eachShared[V any](binders map[Scope]V, related map[Scope]bool, visit func(Scope)) {
	if len(binders) < len(related) {
		for s := range binders {
			if related[s] {
				visit(s)
			}
		}
		return
	}
	for s := range related {
		if _, binds := binders[s]; binds {
			visit(s)
		}
	}
}
