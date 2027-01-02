package model

import "slices"

const maxChains = 32

const noChain = 0

type chainStep struct {
	prefix int32
	scope  Home
}

// A chainTree holds the ways in which scopes inherit, each as the scopes that
// bind a name from the innermost one out. A chain is the node of its last
// scope, and the chains it starts with are the nodes above.
type chainTree struct {
	module  *Module
	sets    *momentSets
	steps   []chainStep
	number  map[chainStep]int32
	parents map[Home][]Home
	ending  map[Home][]int32
	within  []momentSet
}

func newChainTree(m *Module) *chainTree {
	return &chainTree{module: m, steps: make([]chainStep, 1), number: map[chainStep]int32{}, parents: map[Home][]Home{}, ending: map[Home][]int32{}}
}

func (t *chainTree) parentsOf(home Home) []Home {
	known, seen := t.parents[home]
	if !seen {
		known = t.module.parentsOf(inheriting, home)
		t.parents[home] = known
	}
	return known
}

func (t *chainTree) extended(prefix int32, scope Home) int32 {
	step := chainStep{prefix, scope}
	chain, known := t.number[step]
	if !known {
		chain = Narrow(len(t.steps))
		t.steps = append(t.steps, step)
		t.number[step] = chain
		t.ending[scope] = append(t.ending[scope], chain)
	}
	return chain
}

// Of lists the chains of a scope.
func (t *chainTree) of(file int, scope Scope) []int32 {
	if scope == Global {
		return []int32{noChain}
	}
	var out []int32
	for _, start := range t.module.startsOf(file, scope) {
		if len(out) >= maxChains {
			break
		}
		walked := 0
		var path []Home
		var walk func(home Home, chain int32)
		walk = func(home Home, chain int32) {
			walked++
			path = append(path, home)
			if t.module.bindsAny(home) {
				chain = t.extended(chain, home)
			}
			if !slices.Contains(out, chain) {
				out = append(out, chain)
			}
			for _, parent := range t.parentsOf(home) {
				if walked >= maxChains || len(out) >= maxChains {
					break
				}
				if !slices.Contains(path, parent) {
					walk(parent, chain)
				}
			}
			path = path[:len(path)-1]
		}
		walk(start, noChain)
	}
	return out
}

// Place tells at which moments each chain is the one of the moment.
func (t *chainTree) place(sets *momentSets, moments []momentSet) {
	t.sets, t.within = sets, moments
	for chain := len(t.steps) - 1; chain > noChain; chain-- {
		if prefix := t.steps[chain].prefix; prefix != noChain {
			t.within[prefix] = sets.union(t.within[prefix], t.within[chain])
		}
	}
}

// Reached tells where lookups of one name end, for those that start with a
// scope of their own and for those that go on past a scope that binds it.
type reached struct {
	first map[Home]momentSet
	past  map[Home]map[Home]momentSet
}

func (t *chainTree) reached(binders map[Home]momentSet) reached {
	out := reached{first: map[Home]momentSet{}, past: map[Home]map[Home]momentSet{}}
	for scope, binds := range binders {
		for _, chain := range t.ending[scope] {
			left := t.sets.common(t.within[chain], binds)
			for before := t.steps[chain].prefix; before != noChain && left != noMoments; before = t.steps[before].prefix {
				inner := t.steps[before].scope
				nearer, binding := binders[inner]
				if !binding {
					continue
				}
				if out.past[inner] == nil {
					out.past[inner] = map[Home]momentSet{}
				}
				out.past[inner][scope] = t.sets.union(out.past[inner][scope], left)
				left = t.sets.without(left, nearer)
			}
			if left != noMoments {
				out.first[scope] = t.sets.union(out.first[scope], left)
			}
		}
	}
	return out
}
