package nix

import (
	"github.com/stubbedev/shell-lsp/internal/host/nix/scope"
	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
)

const withRunLength = 64

// openedWith is what a `with` offers to a name: the sets it opens, and whether
// it ends the search for a name that none of them has.
type openedWith struct {
	sets     []*attrs
	builtins bool
	ends     bool
}

func (w openedWith) has(name string) bool {
	if w.builtins && len(builtinMember(name)) > 0 {
		return true
	}
	for _, set := range w.sets {
		if set.names.has(name) {
			return true
		}
	}
	return false
}

// withRun knows, for `with`s in a row which do not end a search, the first one
// that has each name. It grows with the searches that go beyond it, up to the
// next depth that divides by withRunLength, so that a search passes it at once.
type withRun struct {
	names    map[string]*syntax.With
	merged   map[*attrs]struct{}
	builtins *syntax.With
	beyond   *syntax.With
}

func newWithRun(from *syntax.With) *withRun {
	return &withRun{names: map[string]*syntax.With{}, merged: map[*attrs]struct{}{}, beyond: from}
}

func (r *withRun) having(table *scope.Table, name string) *syntax.With {
	with := r.names[name]
	if r.builtins == nil || len(builtinMember(name)) == 0 {
		return with
	}
	if with == nil || table.WithDepth(r.builtins) > table.WithDepth(with) {
		return r.builtins
	}
	return with
}

func (r *withRun) add(with *syntax.With, opened openedWith) {
	if opened.builtins && r.builtins == nil {
		r.builtins = with
	}
	for _, set := range opened.sets {
		if _, known := r.merged[set]; known {
			continue
		}
		r.merged[set] = struct{}{}
		for _, name := range set.names.keys {
			if _, known := r.names[name]; !known {
				r.names[name] = with
			}
		}
	}
}

type withSearch struct {
	table *scope.Table
	open  func(*syntax.With) openedWith
	runs  map[*syntax.With]*withRun
	last  *syntax.With
}

func newWithSearch(table *scope.Table, open func(*syntax.With) openedWith) *withSearch {
	return &withSearch{table: table, open: open}
}

// find returns the innermost `with` that has the name or ends the search. It
// keeps the run from where it starts once a second name starts there.
func (s *withSearch) find(innermost *syntax.With, name string) *syntax.With {
	repeated := innermost == s.last
	s.last = innermost
	for at := innermost; at != nil; {
		run, from := s.runs[at], at
		if run == nil && (at == innermost && repeated || s.endsRun(at)) {
			run = newWithRun(at)
			if s.runs == nil {
				s.runs = map[*syntax.With]*withRun{}
			}
			s.runs[at] = run
		}
		if run != nil {
			if with := run.having(s.table, name); with != nil {
				return with
			}
			from = run.beyond
		}
		if from == nil || from != at && s.endsRun(from) {
			at = from
			continue
		}
		found, beyond := s.step(from, name, run)
		if found != nil {
			return found
		}
		at = beyond
	}
	return nil
}

func (s *withSearch) endsRun(with *syntax.With) bool {
	return s.table.WithDepth(with)%withRunLength == 0
}

func (s *withSearch) step(from *syntax.With, name string, run *withRun) (found, beyond *syntax.With) {
	for with := range s.table.Withs(from) {
		if run != nil {
			run.beyond = with
		}
		if with != from && s.endsRun(with) {
			return nil, with
		}
		opened := s.open(with)
		if opened.ends || opened.has(name) {
			return with, nil
		}
		if run != nil {
			run.add(with, opened)
		}
	}
	if run != nil {
		run.beyond = nil
	}
	return nil, nil
}
