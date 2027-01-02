package model

import (
	"cmp"
	"slices"
	"sort"
)

// Whenever is after every file is read.
const whenever = Never - 1

type period struct{ from, until int32 }

func (p period) holds(at int32) bool { return p.from <= at && at < p.until }

// A timeline holds the definitions of one name in one scope in the order they
// are written, and for each the period in which nothing hides it.
type timeline struct {
	symbols  []int32
	periods  []period
	earliest []int32
	hides    []bool
	hiding   []int32
	rivals   *rivals
}

func newTimeline(ix *Index, items []int32, tick func(offset int) int32, by *rivals) *timeline {
	t := &timeline{rivals: by}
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
		end := tick(s.Span.End)
		until := hidden
		if by != nil {
			until = by.until(s, end)
		}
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
		if s.Appends || by != nil {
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
	t.hiding = make([]int32, len(t.symbols))
	last := int32(0)
	for at, hides := range t.hides {
		if hides {
			last = Narrow(at)
		}
		t.hiding[at] = last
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

func (t *timeline) position(ix *Index, symbol int) int {
	i, _ := slices.BinarySearchFunc(t.symbols, Narrow(symbol), ix.written)
	return i
}

// Around is the range of positions outside which nothing is visible.
func (t *timeline) around(tick int32) (first, end int) {
	end = sort.Search(len(t.symbols), func(i int) bool { return t.earliest[i] > tick })
	if t.rivals != nil {
		cleared := t.rivals.cleared(tick)
		return sort.Search(end, func(i int) bool { return t.periods[i].from >= cleared }), end
	}
	for first = end - 1; first > 0; first-- {
		first = int(t.hiding[first])
		if t.hides[first] && t.periods[first].from <= tick {
			break
		}
	}
	return max(first, 0), end
}

type timelines struct {
	module    *Module
	known     map[definitions]*timeline
	local     map[nameKey]bool
	rivalries map[rivalry]*rivals
}

func newTimelines(m *Module) *timelines {
	return &timelines{module: m, known: map[definitions]*timeline{}, local: map[nameKey]bool{}, rivalries: map[rivalry]*rivals{}}
}

func (t *timelines) of(d definitions) *timeline {
	known := t.known[d]
	if known == nil {
		ix, items := t.module.Files[d.file], t.module.listed(d)
		var by *rivals
		if len(items) > 0 {
			by = t.rivalsOf(int(d.file), &ix.Symbols[items[0]])
		}
		known = newTimeline(ix, items, func(offset int) int32 { return t.tick(d.file, Narrow(offset)) }, by)
		t.known[d] = known
	}
	return known
}

// RivalsOf gives none where the order of the definitions is not known or does
// not matter.
func (t *timelines) rivalsOf(file int, s *Symbol) *rivals {
	if len(t.module.Inclusions) == 0 || !t.module.clock().once[file] {
		return nil
	}
	home := Home{Scope: Global}
	if s.Scope != Global {
		home = t.module.Home(file, s.Scope)
	}
	return t.rivals(nameKey{s.Kind.Namespace(), s.Name}, home)
}

// Edges are the references that a definition expands when it is expanded.
func (t *timelines) edges(n node) []int32 {
	if t.immediate(n) {
		return nil
	}
	return t.module.Files[n.file].edgesOf(n.symbol)
}

// Immediate tells whether what a definition appends is expanded at once, as the
// value it is appended to was.
func (t *timelines) immediate(n node) bool {
	s := &t.module.Files[n.file].Symbols[n.symbol]
	if !s.Appends {
		return false
	}
	by := t.rivalsOf(n.file, s)
	return by != nil && by.at(t.tick(Narrow(n.file), Narrow(s.Span.End))).immediate
}

func (t *timelines) tick(file, offset int32) int32 { return t.module.clock().tick(file, offset) }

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
	scope  Home
	manner manner
}

func (t *timelines) bound(key nameKey, scope Home) bool {
	for part := range t.module.partsOf(scope) {
		if t.of(t.module.definitionsIn(part.File, key, part.Scope)).begins() != Never {
			return true
		}
	}
	return false
}

func (t *timelines) bindsLocally(key nameKey) bool {
	local, known := t.local[key]
	if !known {
		local = t.module.scopedName(key)
		t.local[key] = local
	}
	return local
}

func (t *timelines) demanded(file, from int, r *Ref) (demand, bool) {
	m := t.module
	if r.Qualified() {
		return demand{}, false
	}
	if m.namesModule(*r) {
		sub, declared := m.Submodules[r.Name]
		return demand{nameKey: nameKey{NamespaceModules, r.Name}, manner: globally}, !declared || sub != nil
	}
	d := demand{nameKey: r.key()}
	switch {
	case !t.bindsLocally(d.nameKey):
		d.manner = globally
	case r.Base:
		d.manner, d.scope = pastScope, m.Home(file, m.Files[file].Symbols[from].Scope)
	case r.Scope != Global && len(m.Files[file].Members[r.Scope]) == 0 && t.bound(d.nameKey, m.Home(file, r.Scope)):
		d.manner, d.scope = scopeFirst, m.Home(file, r.Scope)
	}
	return d, true
}
