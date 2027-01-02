package model

import (
	"cmp"
	"iter"
	"maps"
	"slices"
	"strings"
)

// A kinship joins the scopes that several files hold for one target. The first
// of them, its home, stands for all.
type kinship struct {
	homes   map[Home]Home
	parts   map[Home][]Home
	matched map[Home][]Home
}

func (m *Module) kinship() *kinship {
	m.joining.Do(func() {
		if len(m.Files) > 1 && slices.ContainsFunc(m.Files, func(ix *Index) bool { return len(ix.Targets) > 0 }) {
			m.joined = newKinship(m)
		}
	})
	return m.joined
}

func newKinship(m *Module) *kinship {
	k := &kinship{homes: map[Home]Home{}, parts: map[Home][]Home{}, matched: map[Home][]Home{}}
	byName := map[string]Home{}
	patterned := false
	for f, ix := range m.Files {
		for name, target := range ix.Targets {
			own := Home{f, target.Scope}
			home, known := byName[name]
			if !known {
				home = own
				byName[name] = home
			}
			k.homes[own] = home
			k.parts[home] = append(k.parts[home], own)
			patterned = patterned || strings.Contains(name, "%")
		}
	}
	if !patterned {
		return k
	}
	names := NewTargetNames(slices.DeleteFunc(slices.Collect(maps.Keys(byName)), func(name string) bool { return strings.Contains(name, "%") }))
	for f, ix := range m.Files {
		patterns := slices.DeleteFunc(slices.Collect(maps.Keys(ix.Targets)), func(name string) bool { return !strings.Contains(name, "%") })
		slices.Sort(patterns)
		for _, pattern := range patterns {
			own := Home{f, ix.Targets[pattern].Scope}
			for name := range names.Matching(pattern) {
				if !ix.Targets[name].Ruled {
					home := byName[name]
					k.parts[home] = append(k.parts[home], own)
					k.matched[own] = append(k.matched[own], home)
				}
			}
		}
	}
	for _, parts := range k.parts {
		slices.SortStableFunc(parts, func(a, b Home) int { return cmp.Compare(a.File, b.File) })
	}
	return k
}

func (m *Module) Home(file int, scope Scope) Home {
	own := Home{file, scope}
	if k := m.kinship(); k != nil {
		if home, named := k.homes[own]; named {
			return home
		}
	}
	return own
}

func (m *Module) partsOf(home Home) iter.Seq[Home] {
	return func(yield func(Home) bool) {
		if k := m.kinship(); k != nil {
			if parts, named := k.parts[home]; named {
				for _, part := range parts {
					if !yield(part) {
						return
					}
				}
				return
			}
		}
		yield(home)
	}
}

// Holds tells whether a file has a scope that is a part of a home.
func (m *Module) Holds(home Home, file int) bool {
	for part := range m.partsOf(home) {
		if part.File == file {
			return true
		}
	}
	return false
}

// HomesWith lists the homes that one scope of a file is a part of.
func (m *Module) homesWith(file int, scope Scope) iter.Seq[Home] {
	return func(yield func(Home) bool) {
		if !yield(m.Home(file, scope)) {
			return
		}
		if k := m.kinship(); k != nil {
			for _, home := range k.matched[Home{file, scope}] {
				if !yield(home) {
					return
				}
			}
		}
	}
}

func (m *Module) bindsAny(home Home) bool {
	for part := range m.partsOf(home) {
		if m.Files[part.File].bindsAny(part.Scope) {
			return true
		}
	}
	return false
}

func (m *Module) parentsOf(l lineage, home Home) []Home {
	if l == extending {
		scopes := m.Files[home.File].Extends[home.Scope]
		out := make([]Home, len(scopes))
		for i, scope := range scopes {
			out[i] = Home{home.File, scope}
		}
		return out
	}
	var out []Home
	seen := map[Home]bool{}
	for part := range m.partsOf(home) {
		for _, scope := range m.Files[part.File].Inherits[part.Scope] {
			if parent := m.Home(part.File, scope); !seen[parent] {
				seen[parent] = true
				out = append(out, parent)
			}
		}
	}
	return out
}

func (m *Module) startsOf(file int, scope Scope) []Home {
	members := m.Files[file].Members[scope]
	if len(members) == 0 {
		return []Home{m.Home(file, scope)}
	}
	out := make([]Home, len(members))
	for i, member := range members {
		out[i] = m.Home(file, member)
	}
	return out
}
