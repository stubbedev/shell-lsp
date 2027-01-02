package model

import (
	"container/heap"
	"fmt"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
)

type blocker struct {
	via    string
	module string
}

// A blockage is a dependency that turns out not to run in one sweep over the
// dependencies of every file in order.
type blockage struct {
	sweep, place int
}

type blockages []blockage

func (b blockages) Len() int { return len(b) }
func (b blockages) Less(i, j int) bool {
	return b[i].sweep < b[j].sweep || b[i].sweep == b[j].sweep && b[i].place < b[j].place
}
func (b blockages) Swap(i, j int) { b[i], b[j] = b[j], b[i] }
func (b *blockages) Push(x any)   { *b = append(*b, x.(blockage)) } //nolint:errcheck,forcetypeassert // only blockages are pushed

func (b *blockages) Pop() any {
	last := len(*b) - 1
	out := (*b)[last]
	*b = (*b)[:last]
	return out
}

type dependency struct {
	owner node
	ref   *Ref
	route *route
}

func (m *Module) blocked() map[node]blocker {
	out := map[node]blocker{}
	absent := false
	for _, sub := range m.Submodules {
		absent = absent || sub == nil
	}
	if !absent {
		return out
	}
	by := newRouter(m)
	var dependencies []dependency
	waiting := map[node][]int{}
	pending := &blockages{}
	for f, ix := range m.Files {
		for i := range ix.Refs {
			r := &ix.Refs[i]
			if !r.Edge || r.Owner < 0 || ix.Symbols[r.Owner].Kind.Namespace() != r.Kind.Namespace() {
				continue
			}
			d := dependency{owner: node{f, int(r.Owner)}, ref: r, route: by.route(f, r)}
			place := len(dependencies)
			dependencies = append(dependencies, d)
			if sub, declared := m.Submodules[r.FirstQualifier()]; d.route.missing && declared && sub == nil {
				*pending = append(*pending, blockage{1, place})
				continue
			}
			if d.route.module != m {
				continue
			}
			d.route.each(func(t Target, _ *Symbol) bool {
				n := node{t.File, t.Symbol}
				waiting[n] = append(waiting[n], place)
				return true
			})
		}
	}
	for pending.Len() > 0 {
		now := heap.Pop(pending).(blockage) //nolint:errcheck,forcetypeassert // only blockages are pushed
		d := dependencies[now.place]
		if _, done := out[d.owner]; done {
			continue
		}
		if d.route.missing {
			out[d.owner] = blocker{via: qualified(*d.ref), module: d.ref.FirstQualifier()}
		} else {
			d.route.each(func(t Target, s *Symbol) bool {
				b, stuck := out[node{t.File, t.Symbol}]
				if stuck {
					out[d.owner] = blocker{via: s.Name, module: b.module}
				}
				return !stuck
			})
		}
		for _, place := range waiting[d.owner] {
			sweep := now.sweep
			if place <= now.place {
				sweep++
			}
			heap.Push(pending, blockage{sweep, place})
		}
	}
	return out
}

func (m *Module) absent(file int, code finding.Code) []finding.Finding {
	blocked := m.blocked()
	if len(blocked) == 0 {
		return nil
	}
	var out []finding.Finding
	for i := range m.Files[file].Symbols {
		b, ok := blocked[node{file, i}]
		if !ok {
			continue
		}
		s := &m.Files[file].Symbols[i]
		message := fmt.Sprintf("%s `%s` cannot run: it depends on `%s` of the absent module `%s`", s.Kind, s.Name, b.via, b.module)
		if !strings.Contains(b.via, "::") {
			message = fmt.Sprintf("%s `%s` cannot run: it depends on `%s`, which needs the absent module `%s`", s.Kind, s.Name, b.via, b.module)
		}
		out = append(out, hostcheck.Finding(code, s.Selection, message))
	}
	return out
}
