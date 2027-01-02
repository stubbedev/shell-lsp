package model

import (
	"cmp"
	"slices"
	"sort"
)

// A moment is an offset in one file. To every other file it lies past the end.
type moment struct {
	file   int32
	offset int32
}

const (
	nowhere   = -1
	elsewhere = Never - 1
)

var whenever = moment{file: nowhere}

func (at moment) in(file int32) int32 {
	if at.file != file {
		return elsewhere
	}
	return at.offset
}

type period struct{ from, until int32 }

func (p period) holds(at int32) bool { return p.from <= at && at < p.until }

// A timeline holds the definitions of one name in one scope in the order they
// are written, and for each the period in which nothing hides it.
type timeline struct {
	symbols  []int32
	periods  []period
	earliest []int32
	hides    []bool
}

func newTimeline(ix *Index, items []int32) *timeline {
	t := &timeline{}
	for _, i := range items {
		if !ix.Symbols[i].Inert {
			t.symbols = append(t.symbols, i)
		}
	}
	slices.SortFunc(t.symbols, ix.written)
	t.periods = make([]period, len(t.symbols))
	t.earliest = make([]int32, len(t.symbols))
	t.hides = make([]bool, len(t.symbols))
	earliest, hidden := int32(Never), int32(Never)
	onSystem := map[string]int32{}
	for at, i := range slices.Backward(t.symbols) {
		s := &ix.Symbols[i]
		end := Narrow(s.Span.End)
		until := hidden
		if len(s.Systems) > 0 {
			covered := int32(0)
			for _, system := range s.Systems {
				from, ok := onSystem[system]
				if !ok {
					from = Never
				}
				covered = max(covered, from)
			}
			until = min(until, covered)
		}
		earliest = min(earliest, end)
		t.periods[at], t.earliest[at] = period{end, until}, earliest
		if s.Appends {
			continue
		}
		if t.hides[at] = len(s.Systems) == 0; t.hides[at] {
			hidden = min(hidden, end)
			continue
		}
		for _, system := range s.Systems {
			if from, ok := onSystem[system]; !ok || end < from {
				onSystem[system] = end
			}
		}
	}
	return t
}

func (ix *Index) written(a, b int32) int {
	return cmp.Or(cmp.Compare(ix.Symbols[a].Span.Start, ix.Symbols[b].Span.Start), cmp.Compare(a, b))
}

func (t *timeline) begins() int32 {
	if len(t.symbols) == 0 {
		return Never
	}
	return t.earliest[0]
}

func (t *timeline) period(ix *Index, symbol int) period {
	i, _ := slices.BinarySearchFunc(t.symbols, Narrow(symbol), ix.written)
	return t.periods[i]
}

func (t *timeline) at(offset int32) []int32 {
	var out []int32
	for i := sort.Search(len(t.symbols), func(i int) bool { return t.earliest[i] > offset }) - 1; i >= 0; i-- {
		if t.periods[i].holds(offset) {
			out = append(out, t.symbols[i])
		}
		if t.hides[i] && t.periods[i].from <= offset {
			break
		}
	}
	slices.Reverse(out)
	return out
}

type timelines struct {
	module *Module
	known  map[definitions]*timeline
}

func newTimelines(m *Module) *timelines {
	return &timelines{module: m, known: map[definitions]*timeline{}}
}

func (t *timelines) of(d definitions) *timeline {
	known := t.known[d]
	if known == nil {
		known = newTimeline(t.module.Files[d.file], t.module.listed(d))
		t.known[d] = known
	}
	return known
}

type manner uint8

const (
	byChain manner = iota
	scopeFirst
	pastScope
	globally
)

// A demand is what an expansion looks up: a name along the scopes of the
// moment, which start at a scope of their own or past the one being appended to.
type demand struct {
	nameKey
	file   int32
	scope  Scope
	manner manner
}

func (t *timelines) demanded(file, from int, r *Ref) (demand, bool) {
	m := t.module
	if r.Qualified() {
		return demand{}, false
	}
	if m.namesModule(*r) {
		sub, declared := m.Submodules[r.Name]
		return demand{nameKey: nameKey{NamespaceModules, r.Name}, file: nowhere, manner: globally}, !declared || sub != nil
	}
	d := demand{nameKey: r.key(), file: Narrow(file)}
	switch {
	case r.Base:
		d.manner, d.scope = pastScope, m.Files[file].Symbols[from].Scope
	case r.Scope != Global && len(m.Files[file].Members[r.Scope]) == 0 && t.of(m.definitionsIn(file, d.nameKey, r.Scope)).begins() != Never:
		d.manner, d.scope = scopeFirst, r.Scope
	case !m.Files[file].bindsLocally(d.nameKey):
		d.manner, d.file = globally, nowhere
	}
	return d, true
}

func (d demand) scopes(chain []Scope) []Scope {
	switch d.manner {
	case scopeFirst:
		return slices.Concat([]Scope{d.scope}, chain)
	case pastScope:
		if at := slices.Index(chain, d.scope); at >= 0 {
			return chain[at+1:]
		}
		return nil
	case globally:
		return nil
	case byChain:
	}
	return chain
}

func (t *timelines) met(d demand, at moment, chain []Scope) []node {
	collect := func(file int, scope Scope) []node {
		visible := t.of(t.module.definitionsIn(file, d.nameKey, scope)).at(at.in(Narrow(file)))
		out := make([]node, len(visible))
		for i, symbol := range visible {
			out[i] = node{file, int(symbol)}
		}
		return out
	}
	for _, scope := range d.scopes(chain) {
		if found := collect(int(d.file), scope); len(found) > 0 {
			return found
		}
	}
	var out []node
	for file := range t.module.Files {
		out = append(out, collect(file, Global)...)
	}
	return out
}

func (r *Ref) expandedAt(offset int32) bool { return r.Since <= offset }
