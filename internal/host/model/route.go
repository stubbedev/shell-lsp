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

type route struct {
	module   *Module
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
	for _, r := range rt.readings {
		ix := rt.module.Files[r.from.file]
		for _, i := range rt.module.listed(r.from) {
			if s := &ix.Symbols[i]; r.admits.admits(s, r.horizon) && !visit(Target{Module: rt.module, File: int(r.from.file), Symbol: int(i)}, s) {
				return
			}
		}
	}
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
	overlapping := false
	for i, r := range rt.readings {
		overlapping = overlapping || slices.ContainsFunc(rt.readings[:i], func(prior reading) bool { return prior.from == r.from })
	}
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
)

func (ix *Index) parents(l lineage) map[Scope][]Scope {
	if l == extending {
		return ix.Extends
	}
	return ix.Inherits
}

type finder interface {
	holdsBefore(d definitions, horizon int32) bool
	nearest(file int, l lineage, key nameKey, scope Scope) (Scope, bool)
	global(key nameKey) []reading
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

func (f directFinder) nearest(file int, l lineage, key nameKey, scope Scope) (Scope, bool) {
	ix := f.module.Files[file]
	parentsOf := ix.parents(l)
	seen := map[Scope]bool{scope: true}
	parents := slices.Clone(parentsOf[scope])
	for len(parents) > 0 {
		parent := parents[0]
		parents = parents[1:]
		if seen[parent] {
			continue
		}
		seen[parent] = true
		if ix.bequeaths(key, parent) {
			return parent, true
		}
		parents = append(parents, parentsOf[parent]...)
	}
	return Global, false
}

func (ix *Index) bequeaths(key nameKey, scope Scope) bool {
	return slices.ContainsFunc(ix.namedIn(key.namespace, key.name, scope), func(i int32) bool { return admitInherited.admits(&ix.Symbols[i], anytime) })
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
		return route{module: module, readings: by.global(nameKey{namespace: NamespaceModules, name: ref.Name})}
	}
	out := route{module: module}
	if ref.Qualified() {
		out.readings = by.global(ref.key())
	} else {
		out.readings = module.lookup(file, ref.key(), ref.Scope, cmp.Or(ref.Horizon, anytime), by)
	}
	if len(out.readings) > 0 {
		return out
	}
	if b, ok := m.Builtins.Lookup(ref.Kind, ref.Name); ok {
		out.builtin = &b
	}
	return out
}

func (m *Module) lookup(file int, key nameKey, scope Scope, horizon int32, by finder) []reading {
	if scope == Global {
		return by.global(key)
	}
	ix := m.Files[file]
	if members := ix.Members[scope]; len(members) > 0 {
		if !ix.scopedName(key.namespace, key.name) {
			return by.global(key)
		}
		var out []reading
		seen := map[reading]bool{}
		for _, member := range members {
			for _, r := range m.lookup(file, key, member, horizon, by) {
				if !seen[r] {
					seen[r] = true
					out = append(out, r)
				}
			}
		}
		return out
	}
	if local := m.definitionsIn(file, key, scope); by.holdsBefore(local, horizon) {
		return []reading{{from: local, admits: admitLocal, horizon: horizon}}
	}
	if len(ix.named(key.namespace, key.name)) == 0 {
		return by.global(key)
	}
	if near, found := by.nearest(file, extending, key, scope); found {
		return []reading{{from: m.definitionsIn(file, key, near), admits: admitInherited}}
	}
	if !ix.scopedName(key.namespace, key.name) {
		return by.global(key)
	}
	if near, found := by.nearest(file, inheriting, key, scope); found {
		return append(slices.Clip(by.global(key)), reading{from: m.definitionsIn(file, key, near), admits: admitInherited})
	}
	return by.global(key)
}
