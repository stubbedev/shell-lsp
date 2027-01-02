package scope

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
)

type CaptureKind uint8

const (
	AlreadyBound CaptureKind = iota
	CapturedRead
	ShadowedRead
)

type Capture struct {
	Kind CaptureKind
	Node syntax.Node
}

func Reserved(name string) bool {
	return name == CurPos || name == overrides || slices.Contains(evaluatorReads, name)
}

func (s *Scope) binding(name string) *Def {
	i := slices.IndexFunc(s.Defs, func(d *Def) bool { return d.Name == name })
	if i < 0 {
		return nil
	}
	return s.Defs[i]
}

func (t *Table) Capture(d *Def, name string) (Capture, bool) {
	if other := d.Scope.binding(name); other != nil {
		return Capture{Kind: AlreadyBound, Node: other.Binders[0]}, true
	}
	captured := outwardSearch{decide: func(s *Scope) (bool, bool) {
		bound := s.binding(name) != nil
		return bound, bound || s == d.Scope
	}}
	binds := map[*Scope]bool{}
	sweep := t.sweep()
	for _, u := range d.uses {
		if binder, ok := t.Binder(u.Node); ok {
			bound, known := binds[binder.Scope]
			if !known {
				bound = binder.Scope.binding(name) != nil
				binds[binder.Scope] = bound
			}
			if bound {
				return Capture{Kind: CapturedRead, Node: u.Node}, true
			}
		}
		if captured.from(sweep.at(u.Node.Span().Start)) {
			return Capture{Kind: CapturedRead, Node: u.Node}, true
		}
	}
	seen := outwardSearch{decide: func(s *Scope) (bool, bool) {
		return s == d.Scope, s == d.Scope || s.binding(name) != nil
	}}
	sweep = t.sweep()
	for _, u := range t.uses {
		if u.Name == name && seen.from(sweep.at(u.Node.Span().Start)) {
			return Capture{Kind: ShadowedRead, Node: u.Node}, true
		}
	}
	return Capture{}, false
}

// outwardSearch asks each scope at most once, from the inside out, for all the
// scopes it starts from.
type outwardSearch struct {
	decide func(*Scope) (answer, decided bool)
	known  map[*Scope]bool
}

func (o *outwardSearch) from(innermost *Scope) bool {
	if o.known == nil {
		o.known = map[*Scope]bool{}
	}
	var passed []*Scope
	answer := false
	for s := innermost; s != nil; s = s.Parent {
		known, done := o.known[s]
		if done {
			answer = known
			break
		}
		passed = append(passed, s)
		if found, decided := o.decide(s); decided {
			answer = found
			break
		}
	}
	for _, s := range passed {
		o.known[s] = answer
	}
	return answer
}
