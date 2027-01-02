package model

import (
	"cmp"
	"iter"
	"math/rand/v2"
	"slices"
	"sort"
)

// A group is a lookup as one arm of a file's conditionals makes it, which does
// not find what the arms that exclude it define.
type groupKey struct {
	station int32
	file    int32
	arm     int32
}

type group struct {
	groupKey
	node int32
}

// A use is a reference of a definition to a group of its own component.
type use struct {
	ref   int32
	group int32
	edge  int32
	since int32
	when  momentSet
}

// A list holds the definitions of a list station that have uses. Those of one
// class use the same groups from the same arm.
type list struct {
	*timeline
	ix        *Index
	file      int32
	station   int32
	arms      *Arms
	node      int32
	tree      *armNodes
	uses      [][]use
	arm       []int32
	used      []int
	holders   []int32
	sequences []sequence
	irregular bool
	entry     []int32
	rank      []int32
}

const noClass = 0

func (l *list) name() string { return l.ix.Symbols[l.symbols[0]].pathName() }

// A ring is a component of stations, in which definitions may be circular.
type ring struct {
	*expansions
	component int32
	members   []int32
	graph     *cycleGraph
	nodes     map[int32]int32
	groups    []group
	numbers   map[groupKey]int32
	used      []bool
	lists     map[int32]*list
	classes   interned
	sequence  interned
	states    []momentSet
	stateAt   []int32
	tours     map[int]*tour
	found     map[int32][]lead
	entries   map[[2]int32]definition
}

type lead struct {
	list *list
	when momentSet
}

// An interned numbers sequences by what comes before the last item.
type interned struct {
	known map[[2]int32]int32
	items [][2]int32
}

func (n *interned) after(before, item int32) int32 {
	if n.known == nil {
		n.known, n.items = map[[2]int32]int32{}, make([][2]int32, 1)
	}
	key := [2]int32{before, item}
	at, known := n.known[key]
	if !known {
		at = Narrow(len(n.items))
		n.items = append(n.items, key)
		n.known[key] = at
	}
	return at
}

func (n *interned) all(at int32) []int32 {
	var out []int32
	for ; at != 0; at = n.items[at][0] {
		out = append(out, n.items[at][1])
	}
	slices.Reverse(out)
	return out
}

func (x *expansions) circular(file int) []circle {
	var out []circle
	for c, members := range x.components.members {
		if len(members) < 2 || !slices.ContainsFunc(members, func(v int32) bool {
			return x.stations[v].isList() && int(x.stations[v].defines.file) == file
		}) {
			continue
		}
		r := newRing(x, Narrow(c), members)
		for _, v := range members {
			if l := r.lists[v]; l != nil && int(l.file) == file {
				for at := range l.symbols {
					if circle, found := r.circle(l, at); found {
						out = append(out, circle)
					}
				}
			}
		}
	}
	return out
}

func newRing(x *expansions, component int32, members []int32) *ring {
	r := &ring{
		expansions: x, component: component, members: members, graph: &cycleGraph{sets: x.sets, known: map[[2]int32]int32{}},
		nodes: map[int32]int32{}, numbers: map[groupKey]int32{}, lists: map[int32]*list{}, tours: map[int]*tour{}, found: map[int32][]lead{}, entries: map[[2]int32]definition{},
	}
	for _, v := range members {
		r.nodes[v] = r.graph.node()
	}
	for _, v := range members {
		if x.stations[v].isList() {
			r.lists[v] = r.newList(v)
		}
	}
	r.connect()
	r.used = make([]bool, r.graph.nodes)
	for i := range r.groups {
		r.used[r.groups[i].node] = true
	}
	r.graph.solve(len(x.moments))
	for _, v := range members {
		if l := r.lists[v]; l != nil {
			r.arrange(l)
		}
	}
	r.enumerate()
	return r
}

func (r *ring) inside(station int32) bool { return r.components.of[station] == r.component }

func (r *ring) newList(v int32) *list {
	from := r.stations[v].defines
	t := r.of(from)
	ix := r.module.Files[from.file]
	l := &list{timeline: t, ix: ix, file: from.file, station: v, arms: ix.Arms, node: r.nodes[v]}
	l.uses = make([][]use, len(t.symbols))
	l.arm = make([]int32, len(t.symbols))
	for at, symbol := range t.symbols {
		l.arm[at] = l.arms.innermost(ix.Symbols[symbol].Span.Start)
		for _, i := range r.edges(node{int(from.file), int(symbol)}) {
			ref := &ix.Refs[i]
			since := r.tick(from.file, ref.Since)
			when := r.during(period{max(since, t.periods[at].from), t.periods[at].until})
			if ref.Inert || when == noMoments {
				continue
			}
			d, known := r.demanded(int(from.file), int(symbol), ref)
			if !known {
				continue
			}
			if station := r.asked(d); r.inside(station) {
				l.uses[at] = append(l.uses[at], use{ref: i, group: r.group(station, from.file, l.arms.innermost(ref.Span.Start)), since: since, when: when})
			}
		}
		if len(l.uses[at]) > 0 {
			l.used = append(l.used, at)
		}
	}
	return l
}

func (r *ring) group(station, file, arm int32) int32 {
	key := groupKey{station, file, arm}
	g, known := r.numbers[key]
	if !known {
		g = Narrow(len(r.groups))
		r.groups = append(r.groups, group{groupKey: key, node: r.graph.node()})
		r.numbers[key] = g
	}
	return g
}

// Leads lists the definitions a lookup leads to, over the lookups between.
func (r *ring) leads(station int32) []lead {
	known, seen := r.found[station]
	if seen {
		return known
	}
	for _, p := range r.stations[station].next {
		if !r.inside(p.to) {
			continue
		}
		if l := r.lists[p.to]; l != nil {
			known = append(known, lead{l, p.when})
			continue
		}
		for _, f := range r.leads(p.to) {
			if when := r.sets.common(f.when, p.when); when != noMoments {
				known = append(known, lead{f.list, when})
			}
		}
	}
	r.found[station] = known
	return known
}

func (r *ring) excluded(g *group, l *list, at int) bool {
	return g.file == l.file && l.arms.exclusive(g.arm, l.arm[at])
}

func (r *ring) connect() {
	for i := range r.groups {
		g := &r.groups[i]
		for _, f := range r.leads(g.station) {
			if !slices.Contains(f.list.holders, Narrow(i)) {
				f.list.holders = append(f.list.holders, Narrow(i))
			}
			if g.file == f.list.file && g.arm != noArm && f.list.tree == nil && f.list.divided(g.arm) {
				f.list.tree = newArmNodes(r.graph, f.list)
			}
		}
	}
	for _, v := range r.members {
		if r.stations[v].isList() {
			continue
		}
		for _, p := range r.stations[v].next {
			if r.inside(p.to) {
				r.graph.connect(r.nodes[v], r.nodes[p.to], p.when)
			}
		}
	}
	for i := range r.groups {
		g := &r.groups[i]
		found := r.leads(g.station)
		if g.arm == noArm || !slices.ContainsFunc(found, func(f lead) bool { return f.list.tree != nil && f.list.file == g.file }) {
			r.graph.connect(g.node, r.nodes[g.station], r.sets.all)
			continue
		}
		for _, f := range found {
			to := f.list.node
			if f.list.tree != nil && f.list.file == g.file {
				to = f.list.tree.allowed(g.arm)
			}
			r.graph.connect(g.node, to, f.when)
		}
	}
	for _, v := range r.members {
		l := r.lists[v]
		if l == nil {
			continue
		}
		for at, uses := range l.uses {
			from := l.node
			if l.tree != nil {
				from = l.tree.leaf(at)
			}
			for i := range uses {
				uses[i].edge = r.graph.connect(from, r.groups[uses[i].group].node, uses[i].when)
			}
		}
	}
}

// Divided tells whether an arm excludes any of the definitions.
func (l *list) divided(arm int32) bool {
	for ; arm != noArm; arm = l.arms.outer(arm) {
		whole, own := l.arms.spans[l.arms.parent[arm]], l.arms.spans[arm]
		if l.startingAt(whole.Start) < l.startingAt(own.Start) || l.startingAt(own.End) < l.startingAt(whole.End) {
			return true
		}
	}
	return false
}

func (l *list) startingAt(offset int) int {
	return sort.Search(len(l.symbols), func(i int) bool { return l.ix.Symbols[l.symbols[i]].Span.Start >= offset })
}

// An armNodes gives a graph one node per definition and nodes for ranges of
// them, so that an arm leads to all it does not exclude over few edges.
type armNodes struct {
	graph   *cycleGraph
	list    *list
	size    int
	first   int32
	outside map[int32]int32
	inside  map[int32]int32
}

func newArmNodes(g *cycleGraph, l *list) *armNodes {
	t := &armNodes{graph: g, list: l, size: 1, outside: map[int32]int32{}, inside: map[int32]int32{}}
	for t.size < len(l.symbols) {
		t.size *= 2
	}
	t.first = g.nodes
	for range 2 * t.size {
		g.node()
	}
	for i := 1; i < t.size; i++ {
		for child := 2 * i; child <= 2*i+1; child++ {
			g.connect(t.first+Narrow(i), t.first+Narrow(child), g.sets.all)
		}
	}
	g.connect(l.node, t.first+1, g.sets.all)
	return t
}

func (t *armNodes) leaf(at int) int32 { return t.first + Narrow(t.size+at) }

func (t *armNodes) reach(from int32, span Span) {
	for a, b := t.size+t.list.startingAt(span.Start), t.size+t.list.startingAt(span.End); a < b; a, b = a/2, b/2 {
		if a&1 == 1 {
			t.graph.connect(from, t.first+Narrow(a), t.graph.sets.all)
			a++
		}
		if b&1 == 1 {
			b--
			t.graph.connect(from, t.first+Narrow(b), t.graph.sets.all)
		}
	}
}

func (t *armNodes) allowed(arm int32) int32 {
	node, known := t.inside[arm]
	if !known {
		node = t.graph.node()
		t.inside[arm] = node
		t.reach(node, t.list.arms.spans[arm])
		t.graph.connect(node, t.beyond(arm), t.graph.sets.all)
	}
	return node
}

// Beyond leads to all that lies around the conditional of an arm and is not
// excluded there.
func (t *armNodes) beyond(arm int32) int32 {
	node, known := t.outside[arm]
	if known {
		return node
	}
	node = t.graph.node()
	t.outside[arm] = node
	for _, span := range t.list.arms.around(arm) {
		t.reach(node, span)
	}
	if outer := t.list.arms.outer(arm); outer != noArm {
		t.graph.connect(node, t.beyond(outer), t.graph.sets.all)
	}
	return node
}

// A sequence is what a lookup sees of a list from an offset on: the classes of
// the visible definitions in order, each up to twice. More of one class lead
// nowhere new.
type sequence struct {
	from    int32
	classes int32
}

// Candidates are the visible definitions that have uses.
func (l *list) candidates(tick int32) iter.Seq[int] {
	return func(yield func(int) bool) {
		first, end := l.around(tick)
		i, _ := slices.BinarySearch(l.used, first)
		for ; i < len(l.used) && l.used[i] < end; i++ {
			if l.periods[l.used[i]].holds(tick) && !yield(l.used[i]) {
				return
			}
		}
	}
}

func (r *ring) classAt(l *list, at int, tick int32) int32 {
	class := int32(noClass)
	for _, u := range l.uses[at] {
		if u.since <= tick {
			class = r.classes.after(class, u.group+1)
		}
	}
	if class != noClass && l.arm[at] != noArm {
		class = r.classes.after(class, -l.arm[at])
	}
	return class
}

func (r *ring) arrange(l *list) {
	count := len(l.symbols)
	l.entry, l.rank = make([]int32, count), make([]int32, count)
	var cuts []int32
	for at := range l.symbols {
		p := l.periods[at]
		cuts = append(cuts, p.from)
		if p.until != Never {
			cuts = append(cuts, p.until)
		}
		l.irregular = l.irregular || len(l.ix.Symbols[l.symbols[at]].Systems) > 0 || at > 0 && p.from < l.periods[at-1].from
		for _, u := range l.uses[at] {
			if since := u.since; since > p.from {
				l.irregular = true
				cuts = append(cuts, since)
			}
		}
	}
	slices.Sort(cuts)
	seen := scene{first: -1}
	for _, tick := range slices.Compact(cuts) {
		if tick >= Never {
			break
		}
		first, end := l.around(tick)
		if l.irregular || first != seen.first {
			seen = scene{first: first, end: first, counts: map[int32]int{}}
		}
		for at := seen.end; at < end; at++ {
			r.see(&seen, l, at, tick)
		}
		seen.end = max(seen.end, end)
		if n := len(l.sequences); n == 0 || l.sequences[n-1].classes != seen.classes {
			l.sequences = append(l.sequences, sequence{tick, seen.classes})
		}
	}
}

type scene struct {
	first, end int
	counts     map[int32]int
	classes    int32
	length     int32
}

const noEntry = -1

func (r *ring) see(seen *scene, l *list, at int, tick int32) {
	l.entry[at], l.rank[at] = noEntry, seen.length
	class := r.classAt(l, at, tick)
	if class == noClass || !l.periods[at].holds(tick) || seen.counts[class] == 2 {
		return
	}
	l.entry[at] = seen.length
	seen.counts[class]++
	seen.classes = r.sequence.after(seen.classes, class)
	seen.length++
}

// Place gives the entry of a definition in the sequence of a moment, and how
// many entries come before it.
func (r *ring) place(l *list, at int, tick int32) (entry, rank int32) {
	if l.irregular {
		first, _ := l.around(tick)
		seen := scene{counts: map[int32]int{}}
		for i := first; i <= at; i++ {
			r.see(&seen, l, i, tick)
		}
	}
	return l.entry[at], l.rank[at]
}

func (l *list) sequenceAt(tick int32) int32 {
	i := sort.Search(len(l.sequences), func(i int) bool { return l.sequences[i].from > tick })
	if i == 0 {
		return 0
	}
	return l.sequences[i-1].classes
}

// Enumerate numbers the states of a ring. Its lookups lead to the same at all
// moments of one state.
func (r *ring) enumerate() {
	type change struct {
		at int
		of uint64
	}
	var changes []change
	marks := rand.New(rand.NewPCG(0, 0)) //nolint:gosec // the marks tell lookups apart and keep no secret
	mark := func(when momentSet, of uint64) {
		for from, until := range r.sets.runs(when) {
			changes = append(changes, change{from, of}, change{until, of})
		}
	}
	marked := map[momentSet]bool{r.sets.all: true}
	arrived := noMoments
	for _, v := range r.members {
		arrived = r.sets.union(arrived, r.stations[v].arrived)
		if l := r.lists[v]; l != nil {
			of := map[int32]uint64{}
			for i, s := range l.sequences {
				until := int32(Never)
				if i+1 < len(l.sequences) {
					until = l.sequences[i+1].from
				}
				if of[s.classes] == 0 {
					of[s.classes] = marks.Uint64()
				}
				mark(r.during(period{s.from, until}), of[s.classes])
			}
			continue
		}
		for _, p := range r.stations[v].next {
			if r.inside(p.to) && !marked[p.when] {
				marked[p.when] = true
				mark(p.when, marks.Uint64())
			}
		}
	}
	changes = append(changes, change{len(r.moments), 0})
	slices.SortFunc(changes, func(a, b change) int { return cmp.Compare(a.at, b.at) })
	known := map[uint64]int32{}
	r.stateAt = make([]int32, len(r.moments))
	from, now := 0, uint64(0)
	for _, c := range changes {
		if until := min(c.at, len(r.moments)); until > from {
			during := r.sets.common(arrived, r.sets.between(from, until))
			s, seen := known[now]
			if !seen {
				s = Narrow(len(r.states))
				known[now] = s
				r.states = append(r.states, noMoments)
			}
			r.states[s] = r.sets.union(r.states[s], during)
			for at := from; at < until; at++ {
				r.stateAt[at] = s
			}
			from = until
		}
		now ^= c.of
	}
}

// Circle is the circle of a definition at the first moment at which it is
// expanded and on one.
func (r *ring) circle(l *list, at int) (circle, bool) {
	when := noMoments
	for _, u := range l.uses[at] {
		when = r.sets.union(when, r.sets.common(u.when, r.graph.edges[u.edge].cyclic))
	}
	when = r.sets.common(when, r.stations[l.station].arrived)
	if when == noMoments {
		return circle{}, false
	}
	n := node{int(l.file), int(l.symbols[at])}
	moment := r.sets.first(when)
	if r.sets.without(when, r.states[r.stateAt[moment]]) != noMoments {
		moment = r.firstExpansion(n, when)
	}
	for _, u := range l.uses[at] {
		if r.sets.has(u.when, moment) && r.graph.cyclicAt(u.edge, moment) {
			return circle{symbol: n.symbol, ref: u.ref, trail: r.trail(definition{l, at}, u.group, moment)}, true
		}
	}
	panic("model: a definition is on a cycle without a reference that leads to it")
}

func (r *ring) listsAt(g *group, moment int) []*list {
	var out []*list
	for _, f := range r.leads(g.station) {
		if r.sets.has(f.when, moment) {
			out = append(out, f.list)
		}
	}
	return out
}
