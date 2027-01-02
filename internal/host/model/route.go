package model

import (
	"cmp"
	"math"
	"slices"
)

type nameKey struct {
	namespace Namespace
	name      string
}

func (r Ref) key() nameKey { return nameKey{namespace: r.Kind.Namespace(), name: r.Name} }

type definitions struct {
	file int32
	nameRun
}

func (m *Module) definitionsIn(file int, key nameKey, scope Scope) definitions {
	ix := m.Files[file]
	return definitions{file: Narrow(file), nameRun: ix.scoped(ix.runOf(key.namespace, key.name), scope)}
}

func (m *Module) listed(d definitions) []int32 { return m.Files[d.file].listed(d.nameRun) }

type admission uint8

const (
	admitAll admission = iota
	admitLocal
	admitInherited
)

const anytime = math.MaxInt32

func (a admission) admits(s *Symbol, horizon int32) bool {
	switch a {
	case admitLocal:
		return !s.Inert && s.Span.End <= int(horizon)
	case admitInherited:
		return !s.Inert && !s.Local
	case admitAll:
	}
	return true
}

type reading struct {
	from    definitions
	admits  admission
	horizon int32
}

// A route holds what a reference can find: the readings that every scope
// shares, and then those of its own.
type route struct {
	module   *Module
	shared   []reading
	readings []reading
	homes    []Target
	builtin  *Builtin
	missing  bool
}

func (rt *route) each(visit func(t Target, s *Symbol) bool) {
	for _, t := range rt.homes {
		if !visit(t, &t.Module.Files[t.File].Symbols[t.Symbol]) {
			return
		}
	}
	for _, readings := range [...][]reading{rt.shared, rt.readings} {
		for _, r := range readings {
			if !rt.module.read(r, visit) {
				return
			}
		}
	}
}

func (m *Module) read(r reading, visit func(t Target, s *Symbol) bool) bool {
	ix := m.Files[r.from.file]
	for _, i := range m.listed(r.from) {
		if s := &ix.Symbols[i]; r.admits.admits(s, r.horizon) && !visit(Target{Module: m, File: int(r.from.file), Symbol: int(i)}, s) {
			return false
		}
	}
	return true
}

func (rt *route) overlaps() bool {
	for i, r := range rt.readings {
		if slices.ContainsFunc(rt.readings[:i], func(prior reading) bool { return prior.from == r.from }) {
			return true
		}
	}
	return false
}

func (rt *route) first(accepts func(s *Symbol) bool) *Symbol {
	var found *Symbol
	rt.each(func(_ Target, s *Symbol) bool {
		if accepts(s) {
			found = s
		}
		return found == nil
	})
	return found
}

func (rt *route) targets() []Target {
	var out []Target
	overlapping := rt.overlaps()
	seen := map[Target]bool{}
	rt.each(func(t Target, _ *Symbol) bool {
		if !overlapping || !seen[t] {
			out = append(out, t)
		}
		if overlapping {
			seen[t] = true
		}
		return true
	})
	return out
}

type lineage uint8

const (
	extending lineage = iota
	inheriting
	lineages
)

type finder interface {
	holdsBefore(d definitions, horizon int32) bool
	nearest(l lineage, key nameKey, scope Home) (Home, bool)
	global(key nameKey) []reading
	scoped(key nameKey) bool
}

type directFinder struct{ module *Module }

func (f directFinder) holdsBefore(d definitions, horizon int32) bool {
	ix := f.module.Files[d.file]
	return slices.ContainsFunc(f.module.listed(d), func(i int32) bool { return admitLocal.admits(&ix.Symbols[i], horizon) })
}

func (f directFinder) global(key nameKey) []reading {
	var out []reading
	for file := range f.module.Files {
		if d := f.module.definitionsIn(file, key, Global); d.end > d.first {
			out = append(out, reading{from: d})
		}
	}
	return out
}

func (f directFinder) scoped(key nameKey) bool { return f.module.scopedName(key) }

func (f directFinder) nearest(l lineage, key nameKey, scope Home) (Home, bool) {
	near, found, _ := f.nearestWithin(l, key, scope, Never)
	return near, found
}

// NearestWithin gives up, and is not sure, after a number of scopes.
func (f directFinder) nearestWithin(l lineage, key nameKey, scope Home, scopes int) (near Home, found, sure bool) {
	seen := map[Home]bool{scope: true}
	parents := f.module.parentsOf(l, scope)
	for len(parents) > 0 {
		parent := parents[0]
		parents = parents[1:]
		if seen[parent] {
			continue
		}
		if len(seen) > scopes {
			return Home{}, false, false
		}
		seen[parent] = true
		if f.module.bequeaths(key, parent) {
			return parent, true, true
		}
		parents = append(parents, f.module.parentsOf(l, parent)...)
	}
	return Home{}, false, true
}

func (m *Module) bequeaths(key nameKey, scope Home) bool {
	for part := range m.partsOf(scope) {
		ix := m.Files[part.File]
		if slices.ContainsFunc(ix.namedIn(key.namespace, key.name, part.Scope), func(i int32) bool { return admitInherited.admits(&ix.Symbols[i], anytime) }) {
			return true
		}
	}
	return false
}

func (m *Module) scopedName(key nameKey) bool {
	return slices.ContainsFunc(m.Files, func(ix *Index) bool { return ix.scopedName(key.namespace, key.name) })
}

func (m *Module) bequest(key nameKey, scope Home) []reading {
	var out []reading
	for part := range m.partsOf(scope) {
		if d := m.definitionsIn(part.File, key, part.Scope); d.end > d.first {
			out = append(out, reading{from: d, admits: admitInherited})
		}
	}
	return out
}

func (m *Module) Resolve(file int, ref Ref) Resolution {
	rt := m.route(file, ref, directFinder{m})
	return Resolution{Targets: rt.targets(), Builtin: rt.builtin, Missing: rt.missing}
}

func (m *Module) namesModule(r Ref) bool {
	_, declared := m.Submodules[r.Name]
	return r.Kind == KindModule || r.ModuleFirst && declared
}

func (m *Module) route(file int, ref Ref, by finder) route {
	if links := m.Links(); links != nil {
		if homes, linked := links.Homes(file, ref.Scope, ref.Name); linked {
			return route{module: m, homes: m.AtHomes(homes, ref.Name)}
		}
	}
	module := m
	for _, name := range ref.Qualifier() {
		sub := module.Submodules[name]
		if sub == nil {
			return route{module: m, missing: true}
		}
		module = sub
	}
	if module != m {
		by = directFinder{module}
	}
	if module.namesModule(ref) {
		if sub, declared := module.Submodules[ref.Name]; declared && sub == nil {
			return route{module: m, missing: true}
		}
		return route{module: module, shared: by.global(nameKey{namespace: NamespaceModules, name: ref.Name})}
	}
	out := route{module: module}
	if ref.Qualified() {
		out.shared = by.global(ref.key())
	} else {
		out.shared, out.readings = module.lookup(file, ref.key(), ref.Scope, cmp.Or(ref.Horizon, anytime), by)
	}
	if len(out.shared)+len(out.readings) > 0 {
		return out
	}
	if b, ok := m.Builtins.Lookup(ref.Kind, ref.Name); ok {
		out.builtin = &b
	}
	return out
}

func (m *Module) lookup(file int, key nameKey, scope Scope, horizon int32, by finder) (shared, own []reading) {
	if scope == Global || !by.scoped(key) {
		return by.global(key), nil
	}
	if members := m.Files[file].Members[scope]; len(members) > 0 {
		return nil, m.lookupAll(file, key, members, horizon, by)
	}
	home := m.Home(file, scope)
	var local []reading
	for part := range m.partsOf(home) {
		until := horizon
		if part.File != file && horizon != anytime {
			until = m.clock().horizon(Narrow(part.File), m.clock().tick(Narrow(file), horizon))
		}
		if d := m.definitionsIn(part.File, key, part.Scope); by.holdsBefore(d, until) {
			local = append(local, reading{from: d, admits: admitLocal, horizon: until})
		}
	}
	if len(local) > 0 {
		return nil, local
	}
	if near, found := by.nearest(extending, key, home); found {
		return nil, m.bequest(key, near)
	}
	if near, found := by.nearest(inheriting, key, home); found {
		return by.global(key), m.bequest(key, near)
	}
	return by.global(key), nil
}

func (m *Module) lookupAll(file int, key nameKey, scopes []Scope, horizon int32, by finder) []reading {
	var out []reading
	seen := map[reading]bool{}
	for _, scope := range scopes {
		shared, own := m.lookup(file, key, scope, horizon, by)
		for _, readings := range [...][]reading{shared, own} {
			for _, r := range readings {
				if !seen[r] {
					seen[r] = true
					out = append(out, r)
				}
			}
		}
	}
	return out
}
