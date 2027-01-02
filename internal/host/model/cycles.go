package model

import (
	"fmt"
	"iter"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
)

type node struct {
	file, symbol int
}

type groupKey struct {
	demand demand
	file   int
	arm    int
}

// A vertex is a definition, which leads to the groups it uses, or a group of
// definitions that one lookup finds, which leads to each of them.
type vertex struct {
	node node
	refs []int32
	next []int32
}

type cycleSearch struct {
	*timelines
	at         moment
	chain      []Scope
	vertices   []vertex
	nodes      map[node]int32
	groups     map[groupKey]int32
	components components
	entries    map[int32]int32
	root       int32
	via        []int32
	nextIn     []int32
}

const unvisited = -1

func newCycleSearch(t *timelines, at moment, chain []Scope, starts []node) *cycleSearch {
	s := &cycleSearch{timelines: t, at: at, chain: chain, nodes: map[node]int32{}, groups: map[groupKey]int32{}, entries: map[int32]int32{}, root: unvisited}
	for _, n := range starts {
		s.vertexOf(n)
	}
	for v := 0; v < len(s.vertices); v++ { //nolint:intrange // expand appends to s.vertices; a range would freeze the length and miss them
		if s.vertices[v].node != (node{nowhere, nowhere}) {
			s.expand(v)
		}
	}
	s.components = newComponents(len(s.vertices), func(v int32) iter.Seq[int32] { return slices.Values(s.vertices[v].next) })
	return s
}

func (s *cycleSearch) vertexOf(n node) int32 {
	v, known := s.nodes[n]
	if !known {
		v = Narrow(len(s.vertices))
		s.nodes[n] = v
		s.vertices = append(s.vertices, vertex{node: n})
	}
	return v
}

func (s *cycleSearch) expand(v int) {
	n := s.vertices[v].node
	ix := s.module.Files[n.file]
	for _, i := range ix.edgesOf(n.symbol) {
		r := &ix.Refs[i]
		if r.Inert || !r.expandedAt(s.at.in(Narrow(n.file))) {
			continue
		}
		d, known := s.demanded(n.file, n.symbol, r)
		if !known {
			continue
		}
		group := s.groupOf(d, n.file, r.Span.Start)
		s.vertices[v].refs = append(s.vertices[v].refs, i)
		s.vertices[v].next = append(s.vertices[v].next, group)
	}
}

func (s *cycleSearch) groupOf(d demand, file, offset int) int32 {
	branches := s.module.Files[file].Branches
	key := groupKey{demand: d, file: file, arm: branches.innermost(offset)}
	group, known := s.groups[key]
	if known {
		return group
	}
	group = Narrow(len(s.vertices))
	s.groups[key] = group
	s.vertices = append(s.vertices, vertex{node: node{nowhere, nowhere}})
	for _, found := range s.met(d, s.at, s.chain) {
		if found.file == file && branches.Exclusive(offset, s.module.Files[file].Symbols[found.symbol].Span.Start) {
			continue
		}
		v := s.vertexOf(found)
		s.vertices[group].next = append(s.vertices[group].next, v)
	}
	return group
}

func (s *cycleSearch) onCycle(n node) bool {
	return len(s.components.members[s.components.of[s.nodes[n]]]) > 1
}

// Entry is the first definition of a group that lies on the same cycles.
func (s *cycleSearch) entry(group int32) int32 {
	v, known := s.entries[group]
	if !known {
		next := s.vertices[group].next
		v = next[slices.IndexFunc(next, func(w int32) bool { return s.components.of[w] == s.components.of[group] })]
		s.entries[group] = v
	}
	return v
}

func (s *cycleSearch) cycle(n node) (Ref, []node) {
	start := s.nodes[n]
	component := s.components.of[start]
	use := slices.IndexFunc(s.vertices[start].next, func(group int32) bool { return s.components.of[group] == component })
	s.explore(s.entry(s.vertices[start].next[use]))
	path := []node{n}
	for v := start; v != s.root; {
		v = s.via[s.via[v]]
		path = append(path, s.vertices[v].node)
	}
	slices.Reverse(path)
	return s.module.Files[n.file].Refs[s.vertices[start].refs[use]], path
}

func (s *cycleSearch) explore(root int32) {
	if s.root == root {
		return
	}
	s.root = root
	s.via = slices.Repeat([]int32{unvisited}, len(s.vertices))
	s.nextIn = make([]int32, len(s.vertices))
	s.via[root] = root
	for v := root; ; {
		next := s.vertices[v].next
		at := s.nextIn[v]
		if int(at) == len(next) {
			if v == root {
				return
			}
			v = s.via[v]
			continue
		}
		s.nextIn[v]++
		if w := next[at]; s.via[w] == unvisited && s.components.of[w] == s.components.of[root] {
			s.via[w] = v
			v = w
		}
	}
}

func (m *Module) cycles(file int, checks Checks, expanded func() *expansions) []finding.Finding {
	type circle struct {
		ref  Ref
		path []node
	}
	ix := m.Files[file]
	var eager []node
	onUse := false
	for i := range ix.Symbols {
		switch rules := checks.Of(ix.Symbols[i].Kind); {
		case rules.Circular == 0:
		case rules.Expanded == OnUse:
			onUse = true
		default:
			eager = append(eager, node{file, i})
		}
	}
	circles := map[int]circle{}
	if len(eager) > 0 {
		search := newCycleSearch(newTimelines(m), whenever, nil, eager)
		for _, n := range eager {
			if search.onCycle(n) {
				ref, path := search.cycle(n)
				circles[n.symbol] = circle{ref, path}
			}
		}
	}
	if onUse {
		for n, search := range expanded().circular(file) {
			if rules := checks.Of(ix.Symbols[n.symbol].Kind); rules.Circular != 0 && rules.Expanded == OnUse {
				ref, path := search.cycle(n)
				circles[n.symbol] = circle{ref, path}
			}
		}
	}
	var out []finding.Finding
	for i := range ix.Symbols {
		c, found := circles[i]
		if !found {
			continue
		}
		s := &ix.Symbols[i]
		names := []string{s.Name}
		for _, n := range c.path {
			names = append(names, m.Files[n.file].Symbols[n.symbol].pathName())
		}
		message := fmt.Sprintf("%s `%s` depends on itself", s.Kind, s.Name)
		if len(names) > 2 {
			message = fmt.Sprintf("%s `%s` is circular: `%s`", s.Kind, s.Name, strings.Join(names, " -> "))
		}
		out = append(out, hostcheck.Finding(checks.Of(s.Kind).Circular, c.ref.Span, message))
	}
	return out
}

// An epoch is the moments at which the lookups of one component find the same.
type epoch struct {
	moments momentSet
	search  *cycleSearch
}

// Circular yields each definition of a file that is on a cycle when it is
// expanded, with the search of the first moment at which that is so.
func (x *expansions) circular(file int) iter.Seq2[node, *cycleSearch] {
	return func(yield func(node, *cycleSearch) bool) {
		for c, members := range x.components.members {
			if len(members) < 2 || !slices.ContainsFunc(members, func(v int32) bool {
				return x.stations[v].isList() && int(x.stations[v].defines.file) == file
			}) {
				continue
			}
			if !x.circularIn(file, Narrow(c), members, yield) {
				return
			}
		}
	}
}

func (x *expansions) circularIn(file int, component int32, members []int32, yield func(node, *cycleSearch) bool) bool {
	epochs := x.epochs(component, members)
	during := map[node][]int{}
	var order []node
	for e := range epochs {
		at := x.moments[x.first(epochs[e].moments)]
		var starts []node
		for _, v := range members {
			s := &x.stations[v]
			if !s.isList() || int(s.defines.file) != file || x.sets.common(s.arrived, epochs[e].moments) == noMoments {
				continue
			}
			for _, symbol := range x.of(s.defines).at(at.in(s.defines.file)) {
				starts = append(starts, node{file, int(symbol)})
			}
		}
		if len(starts) == 0 {
			continue
		}
		epochs[e].search = newCycleSearch(x.timelines, at.moment, x.chains.chains[at.chain], starts)
		for _, n := range starts {
			if epochs[e].search.onCycle(n) {
				if during[n] == nil {
					order = append(order, n)
				}
				during[n] = append(during[n], e)
			}
		}
	}
	for _, n := range order {
		of := during[n]
		if len(of) > 1 {
			among := noMoments
			for _, e := range of {
				among = x.sets.union(among, epochs[e].moments)
			}
			first := x.firstExpansion(n, x.sets.common(among, x.at(n)))
			of = of[slices.IndexFunc(of, func(e int) bool { return x.sets.common(epochs[e].moments, x.sets.between(first, first+1)) != noMoments }):]
		}
		if !yield(n, epochs[of[0]].search) {
			return false
		}
	}
	return true
}

func (x *expansions) first(set momentSet) int {
	for from := range x.sets.runs(set) {
		return from
	}
	panic("model: the first moment of an empty set")
}

func (x *expansions) epochs(component int32, members []int32) []epoch {
	type change struct {
		at int
		of uint64
	}
	var changes []change
	marks := rand.New(rand.NewPCG(0, 0)) //nolint:gosec // the marks tell lookups apart and keep no secret
	marked := map[momentSet]bool{x.sets.all: true}
	arrived := noMoments
	for _, v := range members {
		arrived = x.sets.union(arrived, x.stations[v].arrived)
		for _, p := range x.stations[v].next {
			if x.components.of[p.to] != component || marked[p.when] {
				continue
			}
			marked[p.when] = true
			mark := marks.Uint64()
			for from, until := range x.sets.runs(p.when) {
				changes = append(changes, change{from, mark}, change{until, mark})
			}
		}
	}
	changes = append(changes, change{len(x.moments), 0})
	slices.SortFunc(changes, func(a, b change) int { return a.at - b.at })
	var out []epoch
	known := map[uint64]int{}
	from, state := 0, uint64(0)
	for _, c := range changes {
		if c.at > from {
			if now := x.sets.common(arrived, x.sets.between(from, c.at)); now != noMoments {
				e, seen := known[state]
				if !seen {
					e = len(out)
					known[state] = e
					out = append(out, epoch{})
				}
				out[e].moments = x.sets.union(out[e].moments, now)
			}
			from = c.at
		}
		state ^= c.of
	}
	return out
}

type arrival struct {
	station int32
	when    momentSet
}

// FirstExpansion is the one of some moments at which a definition is reached
// over the fewest definitions, and of those the one written first.
func (x *expansions) firstExpansion(n node, among momentSet) int {
	var asked []arrival
	for from, until := range x.sets.runs(among) {
		for i := from; i < until; i++ {
			if station := x.moments[i].station; station != byExport {
				asked = append(asked, arrival{station, x.sets.between(i, i+1)})
			}
		}
	}
	byExport := x.sets.common(among, x.byExport)
	hit := noMoments
	if x.exports(n) {
		hit = byExport
	}
	list, period, _ := x.listOf(n)
	visible := x.during(Narrow(n.file), period)
	seen := map[int32]momentSet{}
	for depth := 0; ; depth++ {
		lists := x.reached(asked, seen)
		for _, a := range lists {
			if a.station == list {
				hit = x.sets.union(hit, x.sets.common(a.when, visible))
			}
		}
		if hit != noMoments {
			return x.earliestWritten(hit)
		}
		asked = asked[:0]
		if depth == 0 && byExport != noMoments {
			for _, exported := range x.exported {
				for _, p := range x.uses(exported, byExport) {
					asked = append(asked, arrival{p.to, p.when})
				}
			}
		}
		for _, a := range lists {
			for _, p := range x.stations[a.station].next {
				if when := x.sets.common(a.when, p.when); when != noMoments {
					asked = append(asked, arrival{p.to, when})
				}
			}
		}
		if len(asked) == 0 {
			panic(fmt.Sprintf("model: definition %d of file %d is expanded but never reached", n.symbol, n.file))
		}
	}
}

func (x *expansions) reached(asked []arrival, seen map[int32]momentSet) []arrival {
	fresh := map[int32]momentSet{}
	var order []int32
	for len(asked) > 0 {
		var further []arrival
		for _, a := range asked {
			when := x.sets.without(a.when, seen[a.station])
			if when == noMoments {
				continue
			}
			seen[a.station] = x.sets.union(seen[a.station], when)
			if x.stations[a.station].isList() {
				if fresh[a.station] == noMoments {
					order = append(order, a.station)
				}
				fresh[a.station] = x.sets.union(fresh[a.station], when)
				continue
			}
			for _, p := range x.stations[a.station].next {
				if on := x.sets.common(when, p.when); on != noMoments {
					further = append(further, arrival{p.to, on})
				}
			}
		}
		asked = further
	}
	out := make([]arrival, len(order))
	for i, station := range order {
		out[i] = arrival{station, fresh[station]}
	}
	return out
}

func (x *expansions) earliestWritten(set momentSet) int {
	best := x.first(set)
	for from, until := range x.sets.runs(set) {
		for i := from; i < until; i++ {
			if x.moments[i].order < x.moments[best].order {
				best = i
			}
		}
	}
	return best
}
