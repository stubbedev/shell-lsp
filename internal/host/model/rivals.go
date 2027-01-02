package model

import (
	"cmp"
	"slices"
	"sort"
)

// A Binding is how a definition deals with one of the same name before it, and
// whether its value is expanded at once. Without any it replaces the other.
type Binding uint8

const (
	Yields Binding = 1 << iota
	Overrides
	Immediate
)

// Rivals tell what the definitions of one name in one scope do to each other, in
// the order in which make reads them over all files. What stands on a condition
// replaces nothing for certain. Once a definition overrides, only such a one
// replaces it, and all others are ignored.
type rivals struct {
	replaced   []int32
	overridden []int32
	states     []state
	overriding int32
	protected  int32
}

// A state is what a name is from a tick on.
type state struct {
	tick      int32
	defined   bool
	immediate bool
}

// An assertion is a definition at the tick at which it is read, or the removal
// of all before it, which has no symbol.
type assertion struct {
	tick    int32
	symbol  *Symbol
	certain bool
}

type rivalry struct {
	nameKey
	home Home
}

func (t *timelines) rivals(key nameKey, home Home) *rivals {
	at := rivalry{key, home}
	known, seen := t.rivalries[at]
	if !seen {
		known = t.module.rivals(key, home)
		t.rivalries[at] = known
	}
	return known
}

func (m *Module) rivals(key nameKey, home Home) *rivals {
	var all []assertion
	for part := range m.partsOf(home) {
		if part.Scope == Global {
			for file := range m.Files {
				all = m.assertions(all, key, Home{file, Global})
			}
			break
		}
		if m.Home(part.File, part.Scope) == home {
			all = m.assertions(all, key, part)
		}
	}
	slices.SortStableFunc(all, func(a, b assertion) int { return cmp.Compare(a.tick, b.tick) })
	r := &rivals{overriding: Never, protected: Never}
	now := state{}
	for _, a := range all {
		if s := a.symbol; s == nil {
			now.defined, now.immediate = false, false
		} else {
			if r.protected < a.tick && s.Binding&Overrides == 0 {
				continue
			}
			if s.Binding&Overrides != 0 {
				r.overriding = min(r.overriding, a.tick)
				if a.certain {
					r.protected = min(r.protected, a.tick)
				}
			}
			now.defined = now.defined || a.certain
			if immediate := s.Binding&Immediate != 0; !s.Appends && (a.certain || !immediate) {
				now.immediate = immediate
			}
		}
		now.tick = a.tick
		r.states = append(r.states, now)
		if !a.certain || a.symbol != nil && a.symbol.Appends {
			continue
		}
		r.replaced = append(r.replaced, a.tick)
		if a.symbol != nil && a.symbol.Binding&Overrides != 0 {
			r.overridden = append(r.overridden, a.tick)
		}
	}
	return r
}

func (m *Module) assertions(out []assertion, key nameKey, part Home) []assertion {
	ix := m.Files[part.File]
	certain := func(offset int) bool { return m.clock().certain[part.File] && !ix.conditional(offset) }
	for _, i := range ix.namedIn(key.namespace, key.name, part.Scope) {
		if s := &ix.Symbols[i]; !s.Inert {
			out = append(out, assertion{m.clock().tick(Narrow(part.File), Narrow(s.Span.End)), s, s.Binding&Yields == 0 && certain(s.Span.Start)})
		}
	}
	if part.Scope == Global && key.namespace == NamespaceValues {
		for _, offset := range ix.Removed[key.name] {
			out = append(out, assertion{m.clock().tick(Narrow(part.File), offset), nil, certain(int(offset))})
		}
	}
	return out
}

func (r *rivals) at(tick int32) state {
	i := sort.Search(len(r.states), func(i int) bool { return r.states[i].tick >= tick })
	if i == 0 {
		return state{}
	}
	return r.states[i-1]
}

// Until is the tick from which a definition is replaced, and zero if it never
// takes effect.
func (r *rivals) until(s *Symbol, end int32) int32 {
	by := r.replaced
	switch {
	case s.Binding&Yields != 0 && r.at(end).defined:
		return 0
	case s.Binding&Overrides != 0:
		by = r.overridden
	case r.protected < end:
		return 0
	}
	if i := sort.Search(len(by), func(i int) bool { return by[i] > end }); i < len(by) {
		return by[i]
	}
	return Never
}

// Cleared is the last tick up to one at which all definitions were replaced.
func (r *rivals) cleared(tick int32) int32 {
	by := r.replaced
	if r.overriding <= tick {
		by = r.overridden
	}
	if i := sort.Search(len(by), func(i int) bool { return by[i] > tick }); i > 0 {
		return by[i-1]
	}
	return 0
}

func (r *rivals) begins() int32 {
	if len(r.replaced) == 0 {
		return Never
	}
	return r.replaced[0]
}
