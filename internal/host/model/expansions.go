package model

import (
	"cmp"
	"iter"
	"math"
	"slices"
	"sort"
)

type occurrence struct {
	moment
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
	demand  demand
	defines definitions
	arrived momentSet
	passed  momentSet
	next    []passage
}

func (s *station) isList() bool { return s.defines.end > s.defines.first }

type expansions struct {
	*timelines
	sets       *momentSets
	moments    []occurrence
	chains     *chainTable
	stations   []station
	demands    map[demand]int32
	lists      map[definitions]int32
	bound      map[binding]map[Scope]momentSet
	recipes    bool
	exported   []node
	byExport   momentSet
	components components
}

func (m *Module) expansions() *expansions {
	x := &expansions{timelines: newTimelines(m), demands: map[demand]int32{}, lists: map[definitions]int32{}, bound: map[binding]map[Scope]momentSet{}}
	chains := x.occur()
	byChain := make([][]int32, len(chains))
	byStation := make([][]int32, len(x.stations))
	for i, o := range x.moments {
		byChain[o.chain] = append(byChain[o.chain], Narrow(i))
		if o.station != byExport {
			byStation[o.station] = append(byStation[o.station], Narrow(i))
		}
	}
	x.sets = newMomentSets(len(x.moments))
	x.chains = newChainTable(x.sets, chains, byChain)
	for i, moments := range byStation {
		x.stations[i].arrived = x.sets.of(moments)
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
	return x
}

func (x *expansions) occur() [][]Scope {
	m := x.module
	chains := [][]Scope{nil}
	numbered := map[string]int32{"": 0}
	add := func(at moment, chain, station int32) {
		x.moments = append(x.moments, occurrence{moment: at, order: Narrow(len(x.moments)), chain: chain, station: station})
	}
	for f, ix := range m.Files {
		ofScope := map[Scope][]int32{}
		for i := range ix.Refs {
			r := &ix.Refs[i]
			if r.Edge || r.Inert || r.Declares {
				continue
			}
			d, known := x.demanded(f, int(r.Owner), r)
			if !known {
				continue
			}
			at := moment{file: Narrow(f), offset: Narrow(ix.settled(r.Span.Start))}
			if r.Late {
				at = whenever
			}
			of, seen := ofScope[r.Scope]
			if !seen {
				for _, chain := range m.chains(f, r.Scope) {
					key := chainKey(chain)
					number, met := numbered[key]
					if !met {
						number = Narrow(len(chains))
						numbered[key] = number
						chains = append(chains, chain)
					}
					of = append(of, number)
				}
				ofScope[r.Scope] = of
			}
			for _, chain := range of {
				add(at, chain, x.asked(d))
			}
		}
	}
	x.recipes = slices.ContainsFunc(m.Files, func(ix *Index) bool { return ix.Recipes })
	for f, ix := range m.Files {
		for i := range ix.Symbols {
			if n := (node{f, i}); x.exports(n) {
				x.exported = append(x.exported, n)
			}
		}
	}
	if len(x.exported) > 0 {
		add(whenever, 0, byExport)
	}
	slices.SortFunc(x.moments, func(a, b occurrence) int {
		return cmp.Or(cmp.Compare(a.file, b.file), cmp.Compare(a.offset, b.offset), cmp.Compare(a.order, b.order))
	})
	return chains
}

func (x *expansions) exports(n node) bool {
	ix := x.module.Files[n.file]
	s := &ix.Symbols[n.symbol]
	return x.recipes && !s.Inert && (s.Exported || ix.ExportAll && s.Kind == KindVariable)
}

func (x *expansions) export() {
	if len(x.exported) == 0 {
		return
	}
	for i, o := range x.moments {
		if o.station == byExport {
			x.byExport = x.sets.between(i, i+1)
		}
	}
	for _, n := range x.exported {
		for _, p := range x.uses(n, x.byExport) {
			to := &x.stations[p.to]
			to.arrived = x.sets.union(to.arrived, x.byExport)
		}
	}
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

func (x *expansions) position(file, offset int32) int {
	return sort.Search(len(x.moments), func(i int) bool {
		o := &x.moments[i]
		return o.file > file || o.file == file && o.offset >= offset
	})
}

func (x *expansions) during(file int32, p period) momentSet {
	if p.from >= p.until {
		return noMoments
	}
	if p.until == Never {
		return x.sets.without(x.sets.all, x.sets.between(x.position(file, math.MinInt32), x.position(file, p.from)))
	}
	return x.sets.between(x.position(file, p.from), x.position(file, p.until))
}

func (x *expansions) uses(n node, when momentSet) []passage {
	ix := x.module.Files[n.file]
	var out []passage
	for _, i := range ix.edgesOf(n.symbol) {
		r := &ix.Refs[i]
		if r.Inert {
			continue
		}
		expanded := x.sets.common(when, x.during(Narrow(n.file), period{r.Since, Never}))
		if expanded == noMoments {
			continue
		}
		if d, known := x.demanded(n.file, n.symbol, r); known {
			out = append(out, passage{x.asked(d), expanded})
		}
	}
	return out
}

func (x *expansions) passages(s station) []passage {
	if !s.isList() {
		return x.finds(s.demand)
	}
	var out []passage
	t := x.of(s.defines)
	for i, symbol := range t.symbols {
		if when := x.during(s.defines.file, t.periods[i]); when != noMoments {
			out = append(out, x.uses(node{int(s.defines.file), int(symbol)}, when)...)
		}
	}
	return out
}

func (x *expansions) finds(d demand) []passage {
	var out []passage
	lead := func(to func() int32, when momentSet) {
		if when != noMoments {
			out = append(out, passage{to(), when})
		}
	}
	list := func(file int, scope Scope, when momentSet) {
		lead(func() int32 { return x.listStation(x.module.definitionsIn(file, d.nameKey, scope)) }, when)
	}
	switch d.manner {
	case globally:
		for file := range x.module.Files {
			if x.of(x.module.definitionsIn(file, d.nameKey, Global)).begins() != Never {
				list(file, Global, x.sets.all)
			}
		}
	case scopeFirst:
		bound := x.binders(d)[d.scope]
		list(int(d.file), d.scope, bound)
		lead(func() int32 { return x.asked(demand{nameKey: d.nameKey, file: d.file}) }, x.sets.without(x.sets.all, bound))
	case byChain, pastScope:
		rest := x.along(d, func(scope Scope, when momentSet) { list(int(d.file), scope, when) })
		lead(func() int32 { return x.asked(demand{nameKey: d.nameKey, file: nowhere, manner: globally}) }, rest)
	}
	return out
}

func (x *expansions) along(d demand, found func(scope Scope, when momentSet)) momentSet {
	binders := x.binders(d)
	reached := func(scope Scope) momentSet {
		if d.manner == pastScope {
			return x.chains.before(d.scope, scope)
		}
		return x.chains.holding(scope)
	}
	rest := x.sets.all
	bind := func(scope Scope) {
		bound := x.sets.common(reached(scope), binders[scope])
		rest = x.sets.without(rest, bound)
		eachShared(binders, x.chains.inner[scope], func(inner Scope) {
			if bound != noMoments {
				nearer := x.sets.common(x.sets.common(reached(inner), binders[inner]), x.chains.before(inner, scope))
				bound = x.sets.without(bound, nearer)
			}
		})
		found(scope, bound)
	}
	if d.manner == pastScope {
		eachShared(binders, x.chains.outer[d.scope], bind)
		return rest
	}
	for scope := range binders {
		bind(scope)
	}
	return rest
}

type binding struct {
	nameKey
	file int32
}

func (x *expansions) binders(d demand) map[Scope]momentSet {
	key := binding{d.nameKey, d.file}
	known := x.bound[key]
	if known != nil {
		return known
	}
	known = map[Scope]momentSet{}
	ix := x.module.Files[d.file]
	last := Global
	for _, i := range ix.named(d.namespace, d.name) {
		scope := ix.Symbols[i].Scope
		if scope == last {
			continue
		}
		last = scope
		if begins := x.of(x.module.definitionsIn(int(d.file), d.nameKey, scope)).begins(); begins != Never {
			known[scope] = x.during(d.file, period{begins, Never})
		}
	}
	x.bound[key] = known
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
	return x.sets.union(out, x.sets.common(x.stations[list].arrived, x.during(Narrow(n.file), period)))
}

func (x *expansions) listOf(n node) (int32, period, bool) {
	s := &x.module.Files[n.file].Symbols[n.symbol]
	defines := x.module.definitionsIn(n.file, nameKey{s.Kind.Namespace(), s.Name}, s.Scope)
	list, known := x.lists[defines]
	if !known || s.Inert {
		return 0, period{}, false
	}
	return list, x.of(defines).period(x.module.Files[n.file], n.symbol), true
}

func (x *expansions) expandsSince(n node, since int32) bool {
	return x.sets.common(x.at(n), x.during(Narrow(n.file), period{since, Never})) != noMoments
}

func (x *expansions) expandsDuring(n node, windows []Window) bool {
	at := x.at(n)
	return slices.ContainsFunc(windows, func(w Window) bool {
		until := int32(Never)
		if w.Until != 0 {
			until = Narrow(w.Until)
		}
		return x.sets.common(at, x.during(Narrow(n.file), period{Narrow(w.Since), until})) != noMoments
	})
}
