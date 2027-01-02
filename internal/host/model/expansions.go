package model

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
	"slices"
	"sort"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/host/model/rangemin"
)

// An occurrence is an expansion at a tick, with the scopes it is made in.
type occurrence struct {
	tick    int32
	order   int32
	chain   int32
	station int32
}

// Exported definitions are expanded for the recipes without being named.
const byExport = -1

type passage struct {
	to   int32
	when momentSet
}

// A station is a lookup or the definitions it can find. What arrives at it is
// the set of moments at which it is asked.
type station struct {
	demand   demand
	defines  definitions
	asked    momentSet
	exported momentSet
	arrived  momentSet
	passed   momentSet
	next     []passage
}

func (s *station) isList() bool { return s.defines.end > s.defines.first }

type expansions struct {
	*timelines
	sets       *momentSets
	moments    []occurrence
	chains     *chainTree
	stations   []station
	demands    map[demand]int32
	lists      map[definitions]int32
	lookups    map[nameKey]*lookup
	recipes    bool
	exported   []node
	byExport   momentSet
	components components
	reversed   func() [][]passage
	soonest    func() *rangemin.Minima
}

func newExpansions(m *Module) *expansions {
	x := &expansions{timelines: newTimelines(m), chains: newChainTree(m), demands: map[demand]int32{}, lists: map[definitions]int32{}, lookups: map[nameKey]*lookup{}}
	x.reversed = sync.OnceValue(x.reverse)
	x.soonest = sync.OnceValue(func() *rangemin.Minima {
		return rangemin.New(len(x.moments), func(i int) int32 { return x.moments[i].order })
	})
	return x
}

func (m *Module) expansions() *expansions {
	x := newExpansions(m)
	x.occur()
	x.recipes = slices.ContainsFunc(m.Files, func(ix *Index) bool { return ix.Recipes })
	for f, ix := range m.Files {
		for i := range ix.Symbols {
			if n := (node{f, i}); x.exports(n) {
				x.exported = append(x.exported, n)
			}
		}
	}
	x.follow()
	return x
}

// ExpansionsOf follows some definitions as if all were expanded once every file
// is read.
func (m *Module) expansionsOf(definitions []node) *expansions {
	x := newExpansions(m)
	x.exported = definitions
	x.follow()
	return x
}

func (x *expansions) follow() {
	if len(x.exported) > 0 {
		x.add(whenever, noChain, byExport)
	}
	slices.SortFunc(x.moments, func(a, b occurrence) int {
		return cmp.Or(cmp.Compare(a.tick, b.tick), cmp.Compare(a.order, b.order))
	})
	byChain := make([][]int32, len(x.chains.steps))
	byStation := make([][]int32, len(x.stations))
	x.sets = newMomentSets(len(x.moments))
	for i, o := range x.moments {
		byChain[o.chain] = append(byChain[o.chain], Narrow(i))
		if o.station == byExport {
			x.byExport = x.sets.between(i, i+1)
			continue
		}
		byStation[o.station] = append(byStation[o.station], Narrow(i))
	}
	held := make([]momentSet, len(byChain))
	for chain, moments := range byChain {
		held[chain] = x.sets.of(moments)
	}
	x.chains.place(x.sets, held)
	for i, moments := range byStation {
		x.stations[i].asked = x.sets.of(moments)
		x.stations[i].arrived = x.stations[i].asked
	}
	x.export()
	for i := 0; i < len(x.stations); i++ { //nolint:intrange // passages appends to x.stations; a range would freeze the length and miss them
		next := x.passages(x.stations[i])
		x.stations[i].next = next
	}
	x.components = newComponents(len(x.stations), func(v int32) iter.Seq[int32] {
		return func(yield func(int32) bool) {
			for _, p := range x.stations[v].next {
				if !yield(p.to) {
					return
				}
			}
		}
	})
	for c, members := range slices.Backward(x.components.members) {
		x.settle(Narrow(c), members)
	}
}

func (x *expansions) add(tick int32, chain, station int32) {
	x.moments = append(x.moments, occurrence{tick: tick, order: Narrow(len(x.moments)), chain: chain, station: station})
}

func (x *expansions) occur() {
	for f, ix := range x.module.Files {
		ofScope := map[Scope][]int32{}
		for i := range ix.Refs {
			r := &ix.Refs[i]
			if r.Inert || r.Declares || r.Edge && (r.Owner < 0 || !x.immediate(node{f, int(r.Owner)})) {
				continue
			}
			d, known := x.demanded(f, int(r.Owner), r)
			if !known {
				continue
			}
			at := int32(whenever)
			if !r.Late {
				at = x.tick(Narrow(f), Narrow(ix.settled(r.Span.Start)))
			}
			of, seen := ofScope[r.Scope]
			if !seen {
				of = x.chains.of(f, r.Scope)
				ofScope[r.Scope] = of
			}
			station := x.asked(d)
			for _, chain := range of {
				x.add(at, chain, station)
			}
		}
	}
}

func (x *expansions) exports(n node) bool {
	ix := x.module.Files[n.file]
	s := &ix.Symbols[n.symbol]
	return x.recipes && !s.Inert && (s.Exported || ix.ExportAll && s.Kind == KindVariable)
}

func (x *expansions) export() {
	for _, n := range x.exported {
		x.uses(n, x.byExport, func(sets *momentSets, _ *Ref, station int32, when momentSet) {
			to := &x.stations[station]
			to.exported, to.arrived = sets.union(to.exported, when), sets.union(to.arrived, when)
		})
	}
}

// Passages to one station are kept as one.
type passages struct {
	list []passage
	at   map[int32]int
}

func (p *passages) add(sets *momentSets, _ *Ref, to int32, when momentSet) {
	at, known := p.at[to]
	if known {
		p.list[at].when = sets.union(p.list[at].when, when)
		return
	}
	if p.at == nil {
		p.at = map[int32]int{}
	}
	p.at[to] = len(p.list)
	p.list = append(p.list, passage{to, when})
}

func (x *expansions) asked(d demand) int32 {
	at, known := x.demands[d]
	if !known {
		at = Narrow(len(x.stations))
		x.demands[d] = at
		x.stations = append(x.stations, station{demand: d})
	}
	return at
}

func (x *expansions) listStation(d definitions) int32 {
	at, known := x.lists[d]
	if !known {
		at = Narrow(len(x.stations))
		x.lists[d] = at
		x.stations = append(x.stations, station{defines: d})
	}
	return at
}

func (x *expansions) position(tick int32) int {
	return sort.Search(len(x.moments), func(i int) bool { return x.moments[i].tick >= tick })
}

func (x *expansions) during(p period) momentSet {
	if p.from >= p.until {
		return noMoments
	}
	return x.sets.between(x.position(p.from), x.position(p.until))
}

func (x *expansions) uses(n node, when momentSet, visit func(sets *momentSets, r *Ref, to int32, when momentSet)) {
	ix := x.module.Files[n.file]
	for _, i := range x.edges(n) {
		r := &ix.Refs[i]
		if r.Inert {
			continue
		}
		expanded := x.sets.common(when, x.during(period{x.tick(Narrow(n.file), r.Since), Never}))
		if expanded == noMoments {
			continue
		}
		if d, known := x.demanded(n.file, n.symbol, r); known {
			visit(x.sets, r, x.asked(d), expanded)
		}
	}
}

func (x *expansions) passages(s station) []passage {
	if !s.isList() {
		return x.finds(s.demand)
	}
	var merged passages
	t := x.of(s.defines)
	for i, symbol := range t.symbols {
		if when := x.during(t.periods[i]); when != noMoments {
			x.uses(node{int(s.defines.file), int(symbol)}, when, merged.add)
		}
	}
	return merged.list
}

func (x *expansions) finds(d demand) []passage {
	var out []passage
	lead := func(to func() int32, when momentSet) {
		if when != noMoments {
			out = append(out, passage{to(), when})
		}
	}
	list := func(home, part Home, when momentSet) {
		from := x.module.definitionsIn(part.File, d.nameKey, part.Scope)
		begins := x.of(from).begins()
		if begins == Never {
			return
		}
		until := int32(Never)
		if x.module.Home(part.File, part.Scope) != home {
			until = x.rivals(d.nameKey, home).begins()
		}
		lead(func() int32 { return x.listStation(from) }, x.sets.common(when, x.during(period{begins, until})))
	}
	along := func(ends map[Home]momentSet) {
		rest := x.sets.all
		for _, scope := range slices.SortedFunc(maps.Keys(ends), Home.compare) {
			rest = x.sets.without(rest, ends[scope])
			for part := range x.module.partsOf(scope) {
				list(scope, part, ends[scope])
			}
		}
		lead(func() int32 { return x.asked(demand{nameKey: d.nameKey, manner: globally}) }, rest)
	}
	switch d.manner {
	case globally:
		for file := range x.module.Files {
			if from := x.module.definitionsIn(file, d.nameKey, Global); x.of(from).begins() != Never {
				lead(func() int32 { return x.listStation(from) }, x.sets.all)
			}
		}
	case scopeFirst:
		for part := range x.module.partsOf(d.scope) {
			list(d.scope, part, x.sets.all)
		}
		lead(func() int32 { return x.asked(demand{nameKey: d.nameKey}) }, x.sets.without(x.sets.all, x.lookup(d.nameKey).binders[d.scope]))
	case byChain:
		along(x.lookup(d.nameKey).reached().first)
	case pastScope:
		along(x.lookup(d.nameKey).reached().past[d.scope])
	}
	return out
}

func (h Home) compare(other Home) int {
	return cmp.Or(cmp.Compare(h.File, other.File), cmp.Compare(h.Scope, other.Scope))
}

// A lookup holds the scopes that bind a name, each with the moments at which it
// does.
type lookup struct {
	binders map[Home]momentSet
	reached func() reached
}

func (x *expansions) lookup(key nameKey) *lookup {
	known := x.lookups[key]
	if known != nil {
		return known
	}
	known = &lookup{binders: map[Home]momentSet{}}
	known.reached = sync.OnceValue(func() reached { return x.chains.reached(known.binders) })
	x.lookups[key] = known
	for file, ix := range x.module.Files {
		last := Global
		for _, i := range ix.named(key.namespace, key.name) {
			scope := ix.Symbols[i].Scope
			if scope == last {
				continue
			}
			last = scope
			if begins := x.of(x.module.definitionsIn(file, key, scope)).begins(); begins != Never {
				when := x.during(period{begins, Never})
				for home := range x.module.homesWith(file, scope) {
					known.binders[home] = x.sets.union(known.binders[home], when)
				}
			}
		}
	}
	return known
}

func (x *expansions) settle(component int32, members []int32) {
	for pending := true; pending; {
		pending = false
		for _, v := range members {
			s := &x.stations[v]
			fresh := x.sets.without(s.arrived, s.passed)
			if fresh == noMoments {
				continue
			}
			s.passed = s.arrived
			for _, p := range s.next {
				to := &x.stations[p.to]
				to.arrived = x.sets.union(to.arrived, x.sets.common(fresh, p.when))
				pending = pending || x.components.of[p.to] == component && to.arrived != to.passed
			}
		}
	}
}

// At is the set of moments at which a definition is expanded.
func (x *expansions) at(n node) momentSet {
	out := noMoments
	if x.exports(n) {
		out = x.byExport
	}
	list, period, listed := x.listOf(n)
	if !listed {
		return out
	}
	return x.sets.union(out, x.sets.common(x.stations[list].arrived, x.during(period)))
}

func (x *expansions) listOf(n node) (int32, period, bool) {
	s := &x.module.Files[n.file].Symbols[n.symbol]
	defines := x.module.definitionsIn(n.file, nameKey{s.Kind.Namespace(), s.Name}, s.Scope)
	list, known := x.lists[defines]
	if !known || s.Inert {
		return 0, period{}, false
	}
	t := x.of(defines)
	return list, t.periods[t.position(x.module.Files[n.file], n.symbol)], true
}

func (x *expansions) expandsSince(n node, since int32) bool {
	return x.sets.common(x.at(n), x.during(period{x.tick(Narrow(n.file), since), Never})) != noMoments
}

func (x *expansions) expandsDuring(n node, windows []Window) bool {
	at := x.at(n)
	return slices.ContainsFunc(windows, func(w Window) bool {
		until := int32(Never)
		if w.Until != 0 {
			until = x.tick(Narrow(n.file), Narrow(w.Until))
		}
		return x.sets.common(at, x.during(period{x.tick(Narrow(n.file), Narrow(w.Since)), until})) != noMoments
	})
}

func (x *expansions) reverse() [][]passage {
	out := make([][]passage, len(x.stations))
	for from := range x.stations {
		for _, p := range x.stations[from].next {
			out[p.to] = append(out[p.to], passage{Narrow(from), p.when})
		}
	}
	return out
}

// FirstExpansion is the one of some moments at which a definition is reached
// over the fewest definitions, and of those the one written first.
func (x *expansions) firstExpansion(n node, among momentSet) int {
	hit := noMoments
	if x.exports(n) {
		hit = x.sets.common(among, x.byExport)
	}
	from, _, _ := x.listOf(n)
	seen := map[int32]momentSet{}
	lists := []passage{{from, among}}
	for len(lists) > 0 {
		exported := noMoments
		var further []passage
		for len(lists) > 0 {
			p := lists[len(lists)-1]
			lists = lists[:len(lists)-1]
			for _, before := range x.reversed()[p.to] {
				s := &x.stations[before.to]
				when := x.sets.without(x.sets.common(p.when, before.when), seen[before.to])
				if when == noMoments {
					continue
				}
				seen[before.to] = x.sets.union(seen[before.to], when)
				if s.isList() {
					further = append(further, passage{before.to, when})
					continue
				}
				hit = x.sets.union(hit, x.sets.common(when, s.asked))
				exported = x.sets.union(exported, x.sets.common(when, s.exported))
				lists = append(lists, passage{before.to, when})
			}
		}
		if hit != noMoments {
			return x.earliestWritten(hit)
		}
		lists, hit = further, exported
	}
	if hit != noMoments {
		return x.earliestWritten(hit)
	}
	panic(fmt.Sprintf("model: definition %d of file %d is expanded but never reached", n.symbol, n.file))
}

func (x *expansions) earliestWritten(set momentSet) int {
	least, best := int32(Never), -1
	for from, until := range x.sets.runs(set) {
		if order := x.soonest().Least(from, until); order < least {
			least, best = order, from
		}
	}
	at, _ := x.soonest().FirstBelow(best, least+1)
	return at
}
