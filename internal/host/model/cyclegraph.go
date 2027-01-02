package model

import (
	"cmp"
	"iter"
	"slices"
)

type graphEdge struct {
	from, to int32
	when     momentSet
	cyclic   momentSet
}

// A cycleGraph has edges which are there at some moments. Solve finds the
// moments at which each of them lies on a cycle.
type cycleGraph struct {
	sets  *momentSets
	nodes int32
	edges []graphEdge
	known map[[2]int32]int32
	out   [][]int32
}

func (g *cycleGraph) node() int32 {
	g.nodes++
	g.out = append(g.out, nil)
	return g.nodes - 1
}

func (g *cycleGraph) connect(from, to int32, when momentSet) int32 {
	ends := [2]int32{from, to}
	edge, known := g.known[ends]
	if !known {
		edge = Narrow(len(g.edges))
		g.edges = append(g.edges, graphEdge{from: from, to: to})
		g.known[ends] = edge
		g.out[from] = append(g.out[from], edge)
	}
	g.edges[edge].when = g.sets.union(g.edges[edge].when, when)
	return edge
}

func (g *cycleGraph) cyclicAt(edge int32, at int) bool { return g.sets.has(g.edges[edge].cyclic, at) }

// A lasting is an edge during one run of moments.
type lasting struct {
	edge, from, to int32
	since, until   int32
}

func (g *cycleGraph) solve(count int) {
	runs := map[momentSet][]period{}
	var all []lasting
	for i, e := range g.edges {
		during, known := runs[e.when]
		if !known {
			for from, until := range g.sets.runs(e.when) {
				during = append(during, period{Narrow(from), Narrow(min(until, count))})
			}
			runs[e.when] = during
		}
		for _, p := range during {
			all = append(all, lasting{Narrow(i), e.from, e.to, p.from, p.until})
		}
	}
	g.within(period{0, Narrow(count)}, g.nodes, all)
}

func (g *cycleGraph) record(l lasting) {
	e := &g.edges[l.edge]
	e.cyclic = g.sets.union(e.cyclic, g.sets.between(int(l.since), int(l.until)))
}

// A through is an edge that is the only way on from a node, so that it lies on
// a cycle whenever one of the edges to the node does.
type through struct {
	edge  int32
	depth int32
	into  []int32
}

// Within halves the time. What lasts for all of it is settled before, which
// leaves each half with the edges that matter to it.
func (g *cycleGraph) within(time period, nodes int32, edges []lasting) {
	if len(edges) > 0 {
		edges = inComponents(edges, connected(nodes, edges, func(lasting) bool { return true }))
	}
	if len(edges) == 0 {
		return
	}
	lasts := func(l lasting) bool { return l.since <= time.from && time.until <= l.until }
	if !slices.ContainsFunc(edges, func(l lasting) bool { return !lasts(l) }) {
		for _, l := range edges {
			g.record(l)
		}
		return
	}
	permanent := connected(nodes, edges, lasts)
	edges = g.contracted(edges, permanent)
	edges, threads := g.threaded(Narrow(len(permanent.members)), edges, lasts)
	nodes = renumbered(edges, len(permanent.members))
	middle := time.from + (time.until-time.from)/2
	for _, half := range [...]period{{time.from, middle}, {middle, time.until}} {
		var part []lasting
		for _, l := range edges {
			if l.since, l.until = max(l.since, half.from), min(l.until, half.until); l.since < l.until {
				part = append(part, l)
			}
		}
		g.within(half, nodes, part)
	}
	now := g.sets.between(int(time.from), int(time.until))
	for _, t := range threads {
		cyclic := noMoments
		for _, edge := range t.into {
			cyclic = g.sets.union(cyclic, g.edges[edge].cyclic)
		}
		g.edges[t.edge].cyclic = g.sets.union(g.edges[t.edge].cyclic, g.sets.common(cyclic, now))
	}
}

// Renumbered counts the nodes that edges join, and numbers only those.
func renumbered(edges []lasting, nodes int) int32 {
	numbers := make([]int32, nodes)
	count := int32(0)
	number := func(v int32) int32 {
		if numbers[v] == 0 {
			count++
			numbers[v] = count
		}
		return numbers[v] - 1
	}
	for i := range edges {
		edges[i].from, edges[i].to = number(edges[i].from), number(edges[i].to)
	}
	return count
}

func connected(nodes int32, edges []lasting, among func(lasting) bool) components {
	first := make([]int32, nodes+1)
	for _, l := range edges {
		if among(l) {
			first[l.from+1]++
		}
	}
	for v := range nodes {
		first[v+1] += first[v]
	}
	next, at := make([]int32, first[nodes]), slices.Clone(first)
	for _, l := range edges {
		if among(l) {
			next[at[l.from]] = l.to
			at[l.from]++
		}
	}
	return newComponents(int(nodes), func(v int32) iter.Seq[int32] { return slices.Values(next[first[v]:first[v+1]]) })
}

func inComponents(edges []lasting, c components) []lasting {
	kept := edges[:0:0]
	for _, l := range edges {
		if c.of[l.from] == c.of[l.to] {
			kept = append(kept, l)
		}
	}
	return kept
}

func (g *cycleGraph) contracted(edges []lasting, c components) []lasting {
	kept := edges[:0:0]
	for _, l := range edges {
		if l.from, l.to = c.of[l.from], c.of[l.to]; l.from == l.to {
			g.record(l)
			continue
		}
		kept = append(kept, l)
	}
	return kept
}

func (g *cycleGraph) threaded(nodes int32, edges []lasting, lasts func(lasting) bool) ([]lasting, []through) {
	const several, none = -2, -1
	only := slices.Repeat([]int32{none}, int(nodes))
	for i, l := range edges {
		if only[l.from] != none || !lasts(l) {
			only[l.from] = several
			continue
		}
		only[l.from] = Narrow(i)
	}
	ends, depths := make([]int32, nodes), make([]int32, nodes)
	var endOf func(v int32) (int32, int32)
	endOf = func(v int32) (int32, int32) {
		if only[v] < 0 {
			return v, 0
		}
		if depths[v] == 0 {
			end, depth := endOf(edges[only[v]].to)
			ends[v], depths[v] = end, depth+1
		}
		return ends[v], depths[v]
	}
	into := make([][]int32, nodes)
	kept := edges[:0:0]
	for i, l := range edges {
		if only[l.to] >= 0 {
			into[l.to] = append(into[l.to], l.edge)
		}
		if only[l.from] == Narrow(i) {
			continue
		}
		l.to, _ = endOf(l.to)
		if l.from == l.to {
			g.record(l)
			continue
		}
		kept = append(kept, l)
	}
	var threads []through
	for v := range nodes {
		if only[v] >= 0 {
			_, depth := endOf(v)
			threads = append(threads, through{edge: edges[only[v]].edge, depth: depth, into: into[v]})
		}
	}
	slices.SortStableFunc(threads, func(a, b through) int { return cmp.Compare(b.depth, a.depth) })
	return kept, threads
}
