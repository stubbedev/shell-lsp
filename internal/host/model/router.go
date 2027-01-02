package model

import (
	"maps"
	"slices"
	"sort"
)

type routeKey struct {
	name        string
	file        int32
	horizon     int32
	scope       Scope
	kind        Kind
	moduleFirst bool
}

type lineageKey struct {
	file int32
	line lineage
}

type ancestorKey struct {
	lineageKey
	nameKey
	scope Scope
}

type ancestor struct {
	scope Scope
	found bool
}

type router struct {
	direct   directFinder
	routes   map[routeKey]*route
	earliest map[definitions]int64
	globals  map[nameKey][]reading
	families map[lineageKey]*family
	holders  map[ancestorKey]heirs
	beyond   map[ancestorKey]ancestor
}

func newRouter(m *Module) *router {
	return &router{
		direct:   directFinder{m},
		routes:   map[routeKey]*route{},
		earliest: map[definitions]int64{},
		globals:  map[nameKey][]reading{},
		families: map[lineageKey]*family{},
		holders:  map[ancestorKey]heirs{},
		beyond:   map[ancestorKey]ancestor{},
	}
}

func (r *router) route(file int, ref *Ref) *route {
	if ref.Qualified() {
		rt := r.direct.module.route(file, *ref, r)
		return &rt
	}
	key := routeKey{name: ref.Name, file: Narrow(file), horizon: ref.Horizon, scope: ref.Scope, kind: ref.Kind, moduleFirst: ref.ModuleFirst}
	known := r.routes[key]
	if known == nil {
		rt := r.direct.module.route(file, *ref, r)
		known = &rt
		r.routes[key] = known
	}
	return known
}

func (r *router) holdsBefore(d definitions, horizon int32) bool {
	if d.first == d.end {
		return false
	}
	earliest, known := r.earliest[d]
	if !known {
		earliest = anytime + 1
		ix := r.direct.module.Files[d.file]
		for _, i := range r.direct.module.listed(d) {
			if s := &ix.Symbols[i]; !s.Inert {
				earliest = min(earliest, int64(s.Span.End))
			}
		}
		r.earliest[d] = earliest
	}
	return earliest <= int64(horizon)
}

func (r *router) global(key nameKey) []reading {
	known, seen := r.globals[key]
	if !seen {
		known = r.direct.global(key)
		r.globals[key] = known
	}
	return known
}

func (r *router) nearest(file int, l lineage, key nameKey, scope Scope) (Scope, bool) {
	ix := r.direct.module.Files[file]
	parentsOf := ix.parents(l)
	if len(parentsOf[scope]) == 0 {
		return Global, false
	}
	line := lineageKey{file: Narrow(file), line: l}
	kin := r.families[line]
	if kin == nil {
		kin = newFamily(parentsOf)
		r.families[line] = kin
	}
	top := kin.top[scope]
	if top != scope {
		at := ancestorKey{lineageKey: line, nameKey: key}
		holders, known := r.holders[at]
		if !known {
			holders = kin.heirs(ix, key)
			r.holders[at] = holders
		}
		if near, found := holders.of(kin.life[parentsOf[scope][0]].Start); found {
			return near, true
		}
	}
	at := ancestorKey{lineageKey: line, nameKey: key, scope: top}
	past, known := r.beyond[at]
	if !known {
		past.scope, past.found = r.direct.nearest(file, l, key, top)
		r.beyond[at] = past
	}
	if past.found && past.scope == scope {
		return r.direct.nearest(file, l, key, scope)
	}
	return past.scope, past.found
}

// A family numbers the scopes with one parent as the trees they form.
// A scope with no parent, several parents or itself as an ancestor is a top.
type family struct {
	top  map[Scope]Scope
	life map[Scope]Span
}

func newFamily(parentsOf map[Scope][]Scope) *family {
	f := &family{top: map[Scope]Scope{}, life: map[Scope]Span{}}
	scopes := slices.Sorted(maps.Keys(parentsOf))
	children := map[Scope][]Scope{}
	var tops []Scope
	for _, start := range scopes {
		at := map[Scope]int{}
		var path []Scope
		scope := start
		for {
			if _, known := f.top[scope]; known {
				break
			}
			if first, looped := at[scope]; looped {
				for _, s := range path[first:] {
					f.top[s] = s
					tops = append(tops, s)
				}
				path = path[:first]
				break
			}
			if len(parentsOf[scope]) != 1 {
				f.top[scope] = scope
				tops = append(tops, scope)
				break
			}
			at[scope] = len(path)
			path = append(path, scope)
			scope = parentsOf[scope][0]
		}
		for _, s := range path {
			f.top[s] = f.top[scope]
			children[parentsOf[s][0]] = append(children[parentsOf[s][0]], s)
		}
	}
	clock := 0
	var live func(s Scope)
	live = func(s Scope) {
		start := clock
		clock++
		for _, child := range children[s] {
			live(child)
		}
		f.life[s] = Span{Start: start, End: clock}
		clock++
	}
	for _, s := range tops {
		live(s)
	}
	return f
}

type succession struct {
	from int
	heir ancestor
}

type heirs []succession

func (f *family) heirs(ix *Index, key nameKey) heirs {
	type holder struct {
		life  Span
		scope Scope
	}
	var holders []holder
	last := Global
	for _, i := range ix.named(key.namespace, key.name) {
		scope := ix.Symbols[i].Scope
		if life, born := f.life[scope]; born && scope != last && ix.bequeaths(key, scope) {
			holders = append(holders, holder{life, scope})
		}
		last = scope
	}
	slices.SortFunc(holders, func(a, b holder) int { return a.life.Start - b.life.Start })
	out := make(heirs, 0, 2*len(holders))
	var open []holder
	closeUntil := func(at int) {
		for len(open) > 0 && open[len(open)-1].life.End < at {
			end := open[len(open)-1].life.End
			open = open[:len(open)-1]
			var outer ancestor
			if len(open) > 0 {
				outer = ancestor{open[len(open)-1].scope, true}
			}
			out = append(out, succession{end, outer})
		}
	}
	for _, h := range holders {
		closeUntil(h.life.Start)
		open = append(open, h)
		out = append(out, succession{h.life.Start, ancestor{h.scope, true}})
	}
	closeUntil(anytime)
	return out
}

func (h heirs) of(at int) (Scope, bool) {
	i := sort.Search(len(h), func(i int) bool { return h[i].from > at })
	if i == 0 {
		return Global, false
	}
	return h[i-1].heir.scope, h[i-1].heir.found
}
