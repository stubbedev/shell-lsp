package nix

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
)

const updateRunHeight = 64

// flowUpdates remembers how high the trees of `//` are and, for each one a
// second name is looked for in, which operands can have a name. An operand that
// is itself a tree whose height divides by updateRunHeight is not taken apart,
// so that a long chain is passed in runs which the trees around it share.
type flowUpdates struct {
	heights map[flowUpdate]int
	runs    map[flowUpdate]*updateRun
}

// updateRun lists its operands from the right, which is the side that wins.
// Any name has to be looked for in the open ones.
type updateRun struct {
	operands [][]flowValue
	holding  map[string][]int
	open     []int
}

func (r *updateRun) add(values []flowValue) {
	at := len(r.operands)
	r.operands = append(r.operands, values)
	for _, v := range values {
		if _, isSet := v.(flowSet); !isSet {
			r.open = append(r.open, at)
			return
		}
	}
	for _, v := range values {
		set, _ := v.(flowSet)
		for _, name := range set.set.sources.keys {
			r.hold(name, at)
		}
		for name := range set.set.kids {
			r.hold(name, at)
		}
	}
}

func (r *updateRun) hold(name string, at int) {
	if held := r.holding[name]; len(held) == 0 || held[len(held)-1] != at {
		r.holding[name] = append(held, at)
	}
}

func (r *updateRun) asked(name string, ask func(values []flowValue) (more bool)) {
	holding, open := r.holding[name], r.open
	for len(holding) > 0 || len(open) > 0 {
		next := &open
		if len(open) == 0 || len(holding) > 0 && holding[0] < open[0] {
			next = &holding
		}
		at := (*next)[0]
		*next = (*next)[1:]
		if !ask(r.operands[at]) {
			return
		}
	}
}

func (p *Project) selectUpdated(v flowUpdate, name string) []flowValue {
	run, repeated := p.updates.runs[v]
	if repeated && run == nil {
		run = p.updateRun(v)
		p.updates.runs[v] = run
	}
	if !repeated {
		p.updates.runs[v] = nil
	}
	if run == nil {
		right := p.selectAll(p.eval(v.unit, v.node.Right), name)
		if slices.ContainsFunc(right, concrete) {
			return right
		}
		return union(p.selectAll(p.eval(v.unit, v.node.Left), name), right)
	}
	var out []flowValue
	run.asked(name, func(values []flowValue) bool {
		found := p.selectAll(values, name)
		out = union(found, out)
		return !slices.ContainsFunc(found, concrete)
	})
	return out
}

// updateRun is nil while an operand is still being evaluated.
func (p *Project) updateRun(v flowUpdate) *updateRun {
	run := &updateRun{holding: map[string][]int{}}
	opened := map[flowUpdate]bool{}
	pending := [][]flowValue{{v}}
	for len(pending) > 0 {
		values := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		inner, ok := singleUpdate(values)
		switch {
		case len(values) == 0:
			return nil
		case !ok || opened[inner] || inner != v && p.updateHeight(inner)%updateRunHeight == 0:
			run.add(values)
		default:
			opened[inner] = true
			pending = append(pending, p.eval(inner.unit, inner.node.Left), p.eval(inner.unit, inner.node.Right))
		}
	}
	return run
}

func singleUpdate(values []flowValue) (flowUpdate, bool) {
	if len(values) != 1 {
		return flowUpdate{}, false
	}
	update, ok := values[0].(flowUpdate)
	return update, ok
}

func (p *Project) updateHeight(v flowUpdate) int {
	if height, known := p.updates.heights[v]; known {
		return height
	}
	p.updates.heights[v] = 0
	height := 0
	for _, side := range []syntax.Expr{v.node.Left, v.node.Right} {
		if inner, ok := singleUpdate(p.eval(v.unit, side)); ok {
			height = max(height, p.updateHeight(inner))
		}
	}
	p.updates.heights[v] = height + 1
	return height + 1
}
