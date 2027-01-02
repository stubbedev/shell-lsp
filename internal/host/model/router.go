package model

type routeKey struct {
	name        string
	file        int32
	horizon     int32
	scope       Scope
	kind        Kind
	moduleFirst bool
}

type router struct {
	direct   directFinder
	routes   map[routeKey]*route
	earliest map[definitions]int64
	globals  map[nameKey][]reading
	locals   map[nameKey]bool
	estates  [lineages]*estate
}

func newRouter(m *Module) *router {
	return &router{
		direct:   directFinder{m},
		routes:   map[routeKey]*route{},
		earliest: map[definitions]int64{},
		globals:  map[nameKey][]reading{},
		locals:   map[nameKey]bool{},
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

func (r *router) scoped(key nameKey) bool {
	scoped, known := r.locals[key]
	if !known {
		scoped = r.direct.scoped(key)
		r.locals[key] = scoped
	}
	return scoped
}

func (r *router) nearest(l lineage, key nameKey, scope Home) (Home, bool) {
	const nearby = 16
	if near, found, sure := r.direct.nearestWithin(l, key, scope, nearby); sure {
		return near, found
	}
	if r.estates[l] == nil {
		r.estates[l] = newEstate(r.direct.module, l)
	}
	near, found := r.estates[l].nearest(key, scope)
	if found && near == scope {
		return r.direct.nearest(l, key, scope)
	}
	return near, found
}
