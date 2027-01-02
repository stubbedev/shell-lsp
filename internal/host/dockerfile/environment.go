package dockerfile

import (
	"math"
	"sort"
)

type binding struct {
	value string
	known bool
}

type assigned struct {
	binding

	at int
}

// variables holds what the instructions of one stage, or of the preamble,
// assign to each name in the order of the file.
type variables struct {
	parent   *variables
	assigned map[string][]assigned
	bare     map[string]int
}

type environment struct {
	vars     *variables
	before   int
	supplied bool
}

const (
	beforeAll  = -1
	wholeStage = math.MaxInt
)

func newVariables(parent *variables) *variables {
	for parent != nil && len(parent.assigned) == 0 {
		parent = parent.parent
	}
	return &variables{parent: parent, assigned: map[string][]assigned{}, bare: map[string]int{}}
}

func (v *variables) assign(name string, b binding, at int) {
	v.assigned[name] = append(v.assigned[name], assigned{binding: b, at: at})
}

func (e environment) lookup(name string) (binding, bool) {
	before := e.before
	for v := e.vars; v != nil; v = v.parent {
		history := v.assigned[name]
		if i := sort.Search(len(history), func(i int) bool { return history[i].at >= before }); i > 0 {
			return history[i-1].binding, true
		}
		before = wholeStage
	}
	if at, bare := e.vars.bare[name]; e.supplied && bare && at < e.before {
		return binding{}, true
	}
	return binding{}, false
}

func (f *File) environments() []*variables {
	f.evaluated.Do(func() {
		preamble := newVariables(nil)
		for _, name := range platformArgs {
			preamble.assign(name, binding{}, beforeAll)
		}
		for i, in := range f.preamble {
			if in.Name == "ARG" {
				f.declare(preamble, in, i, environment{vars: newVariables(nil)})
			}
		}
		base := newVariables(nil)
		base.assign("PATH", binding{value: defaultPath, known: true}, beforeAll)
		f.stageVariables = make([]*variables, len(f.stages), len(f.stages)+1)
		for i, s := range f.stages {
			parent := base
			if s.Parent >= 0 {
				parent = f.stageVariables[s.Parent]
			}
			f.stageVariables[i] = f.assignedIn(s, newVariables(parent), environment{vars: preamble, before: wholeStage})
		}
		f.stageVariables = append(f.stageVariables, preamble)
	})
	return f.stageVariables
}

func (f *File) assignedIn(s Stage, v *variables, preamble environment) *variables {
	for i, in := range s.Instructions {
		switch in.Name {
		case "ENV":
			f.export(v, in, i)
		case "ARG":
			f.declare(v, in, i, preamble)
		}
	}
	return v
}

func (f *File) export(v *variables, in *Instruction, at int) {
	env := environment{vars: v, before: at}
	for _, p := range f.Pairs(in) {
		var b binding
		if p.Value != nil {
			b.value, b.known = f.evaluate(p.Value.Text, env)
		}
		v.assign(p.Key.Text, b, at)
	}
}

func (f *File) declare(v *variables, in *Instruction, at int, fallback environment) {
	env := environment{vars: v, before: at + 1}
	for _, p := range f.Pairs(in) {
		if p.Value != nil {
			value, known := f.evaluate(p.Value.Text, env)
			v.assign(p.Key.Text, binding{value: value, known: known}, at)
			continue
		}
		if _, seen := v.bare[p.Key.Text]; !seen {
			v.bare[p.Key.Text] = at
		}
		if b, set := fallback.lookup(p.Key.Text); set {
			v.assign(p.Key.Text, b, at)
		}
	}
}

func (f *File) preambleEnvironment() environment {
	vars := f.environments()
	return environment{vars: vars[len(vars)-1], before: wholeStage}
}

func (f *File) stageEnvironment(s Stage, before int) environment {
	return environment{vars: f.environments()[s.Index], before: before}
}

func (f *File) environmentAt(at *Instruction) environment {
	env := f.preambleEnvironment()
	i := sort.Search(len(f.stages), func(i int) bool { return f.stages[i].Span.End > at.Span.Start })
	if i < len(f.stages) && f.stages[i].From != at && f.stages[i].Span.Start <= at.Span.Start {
		s := f.stages[i]
		env = f.stageEnvironment(s, sort.Search(len(s.Instructions), func(i int) bool { return s.Instructions[i].Span.End > at.Span.Start }))
	}
	env.supplied = true
	return env
}
