package model

import (
	"iter"
	"math/bits"
	"slices"
)

// A share is a tree of names, each with the scope nearest by that bequeaths it
// and the distance to there. Equal trees are one, whatever they are added to,
// so scopes with the same parents hold the same tree.
type share struct {
	node     int32
	distance int32
}

type shareNode struct{ early, late share }

type sharePair struct {
	a, b  int32
	apart int32
}

// A portion is what a scope inherits, and that with its own names added.
type portion struct{ inherited, bequeathed share }

// An estate is what every scope inherits over one lineage.
type estate struct {
	module   *Module
	line     lineage
	names    map[nameKey]int32
	levels   int
	nodes    []shareNode
	known    map[shareNode]int32
	merged   map[sharePair]share
	holders  []Home
	portions map[Home]portion
}

func newEstate(m *Module, l lineage) *estate {
	symbols := 0
	for _, ix := range m.Files {
		symbols += len(ix.Symbols)
	}
	return &estate{module: m, line: l, names: map[nameKey]int32{}, levels: bits.Len(uint(symbols)), nodes: make([]shareNode, 1), known: map[shareNode]int32{}, merged: map[sharePair]share{}, portions: map[Home]portion{}}
}

func (e *estate) node(n shareNode) int32 {
	at, known := e.known[n]
	if !known {
		at = Narrow(len(e.nodes))
		e.nodes = append(e.nodes, n)
		e.known[n] = at
	}
	return at
}

func (e *estate) joined(early, late share) share {
	var nearest int32
	switch {
	case early.node == 0 && late.node == 0:
		return share{}
	case early.node == 0:
		nearest, late.distance = late.distance, 0
	case late.node == 0:
		nearest, early.distance = early.distance, 0
	default:
		nearest = min(early.distance, late.distance)
		early.distance -= nearest
		late.distance -= nearest
	}
	return share{e.node(shareNode{early, late}), nearest}
}

// Merge keeps the nearer holder of each name, and that of a when both are as
// near.
func (e *estate) merge(level int, a, b share) share {
	switch {
	case b.node == 0, a.node == b.node && a.distance <= b.distance:
		return a
	case a.node == 0, a.node == b.node:
		return b
	case level == 0:
		if a.distance <= b.distance {
			return a
		}
		return b
	}
	pair := sharePair{a.node, b.node, b.distance - a.distance}
	out, known := e.merged[pair]
	if !known {
		x, y := e.nodes[a.node], e.nodes[b.node]
		out = e.joined(e.merge(level-1, x.early, y.early.further(pair.apart)), e.merge(level-1, x.late, y.late.further(pair.apart)))
		e.merged[pair] = out
	}
	return out.further(a.distance)
}

func (s share) further(by int32) share {
	if s.node != 0 {
		s.distance += by
	}
	return s
}

func (e *estate) own(scope Home) share {
	var names []int32
	for part := range e.module.partsOf(scope) {
		ix := e.module.Files[part.File]
		for _, i := range ix.declaredIn(part.Scope) {
			if s := &ix.Symbols[i]; admitInherited.admits(s, anytime) {
				key := nameKey{s.Kind.Namespace(), s.Name}
				name, known := e.names[key]
				if !known {
					name = Narrow(len(e.names))
					e.names[key] = name
				}
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return share{}
	}
	slices.Sort(names)
	e.holders = append(e.holders, scope)
	holder := e.node(shareNode{early: share{node: -Narrow(len(e.holders))}})
	return e.gathered(e.levels, slices.Compact(names), 0, holder)
}

func (e *estate) gathered(level int, names []int32, base, holder int32) share {
	if len(names) == 0 {
		return share{}
	}
	if level == 0 {
		return share{node: holder}
	}
	middle := base + 1<<(level-1)
	cut, _ := slices.BinarySearch(names, middle)
	return e.joined(e.gathered(level-1, names[:cut], base, holder), e.gathered(level-1, names[cut:], middle, holder))
}

func (e *estate) nearest(key nameKey, scope Home) (Home, bool) {
	s := e.of(scope)
	name, known := e.names[key]
	if !known {
		return Home{}, false
	}
	for level := e.levels; level > 0 && s.node != 0; level-- {
		n := e.nodes[s.node]
		if name>>(level-1)&1 == 0 {
			s = n.early
		} else {
			s = n.late
		}
	}
	if s.node == 0 {
		return Home{}, false
	}
	return e.holders[-e.nodes[s.node].early.node-1], true
}

func (e *estate) of(scope Home) share {
	if known, seen := e.portions[scope]; seen {
		return known.inherited
	}
	numbers := map[Home]int32{scope: 0}
	scopes := []Home{scope}
	var parents [][]Home
	var unsettled [][]int32
	for v := 0; v < len(scopes); v++ {
		parents = append(parents, e.module.parentsOf(e.line, scopes[v]))
		unsettled = append(unsettled, nil)
		for _, parent := range parents[v] {
			if _, settled := e.portions[parent]; settled {
				continue
			}
			number, met := numbers[parent]
			if !met {
				number = Narrow(len(scopes))
				numbers[parent] = number
				scopes = append(scopes, parent)
			}
			unsettled[v] = append(unsettled[v], number)
		}
	}
	own := make([]share, len(scopes))
	for v := range scopes {
		own[v] = e.own(scopes[v])
	}
	settle := func(v int32) bool {
		var out portion
		for _, parent := range parents[v] {
			out.inherited = e.merge(e.levels, out.inherited, e.portions[parent].bequeathed)
		}
		out.inherited = out.inherited.further(1)
		out.bequeathed = e.merge(e.levels, own[v], out.inherited)
		before := e.portions[scopes[v]]
		e.portions[scopes[v]] = out
		return out != before
	}
	components := newComponents(len(scopes), func(v int32) iter.Seq[int32] { return slices.Values(unsettled[v]) })
	for _, members := range components.members {
		for changed := true; changed; {
			changed = false
			for _, v := range slices.Backward(members) {
				changed = settle(v) || changed
			}
			changed = changed && len(members) > 1
		}
	}
	return e.portions[scope].inherited
}
