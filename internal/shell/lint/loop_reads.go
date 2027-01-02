package lint

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

// loopReads says what each loop depends on. It numbers the places which read a
// variable or run a command, and the loops, in the order of the walk.
type loopReads struct {
	count     int
	variables map[string][]int
	commands  map[string][]int
	loops     []int
	// jumps holds the places which leave more than the loop they are in.
	jumps []int
	// extents and tests hold the numbers in each loop and in its condition.
	extents map[syntax.Node]textspan.Span
	tests   map[syntax.Node]textspan.Span
}

func (r *loopReads) next() int {
	r.count++
	return r.count - 1
}

func anyWithin(places []int, extent textspan.Span) bool {
	i, _ := slices.BinarySearch(places, extent.Start)
	return i < len(places) && places[i] < extent.End
}

func indexLoopReads(tree *parser.Tree) *loopReads {
	r := &loopReads{
		variables: map[string][]int{}, commands: map[string][]int{},
		extents: map[syntax.Node]textspan.Span{}, tests: map[syntax.Node]textspan.Span{},
	}
	writes := indexWrites(tree)
	var path []syntax.Node
	tree.WalkExpanding(tree.File, func(n syntax.Node) bool {
		if n == nil {
			left := path[len(path)-1]
			path = path[:len(path)-1]
			if extent, loop := r.extents[left]; loop {
				r.extents[left] = textspan.Span{Start: extent.Start, End: r.count}
			}
			if loop := above(path, 0); left == lastTest(loop) {
				r.tests[loop] = textspan.Span{Start: r.extents[loop].Start, End: r.count}
			}
			return true
		}
		r.addReads(tree, above(path, 0), n)
		for _, def := range writes.of(n) {
			if dependsOnPrevious(def) {
				r.addVariable(def.Name)
			}
		}
		path = append(path, n)
		return true
	})
	return r
}

func (r *loopReads) addVariable(name string) {
	r.variables[name] = append(r.variables[name], r.next())
}

func (r *loopReads) addReads(tree *parser.Tree, parent, n syntax.Node) {
	switch n := n.(type) {
	case *syntax.ForClause, *syntax.WhileClause, *syntax.RepeatClause:
		r.loops = append(r.loops, r.next())
		r.extents[n] = textspan.Span{Start: r.count}
	case *syntax.ParamExp:
		if n.Param != nil {
			r.addVariable(n.Param.Value)
		}
	case *syntax.Word:
		if name, ok := parser.ArithmeticRead(parent, n); ok {
			r.addVariable(name)
		}
	case *syntax.Lit:
		if e, ok := unparsedExpansionOf(tree, n); ok {
			r.addVariable(e.name)
		}
	case *syntax.Assign:
		if n.Append {
			if name, ok := parser.Literal(n.Value); ok {
				r.addVariable(name)
			}
		}
	case *syntax.CallExpr:
		name, ok := parser.CallName(n)
		if !ok {
			return
		}
		r.commands[name] = append(r.commands[name], r.next())
		if name == "return" || (name == "break" || name == "continue") && len(n.Args) > 1 {
			r.jumps = append(r.jumps, r.next())
		}
	}
}

// dependsOnPrevious tells whether what a definition sets depends on what the
// variable held or was declared as, rather than only keeping it.
func dependsOnPrevious(def *parser.Definition) bool {
	assign, ok := def.Node.(*syntax.Assign)
	return def.Kind == parser.DefDeclare || ok && assign.Append
}

func lastTest(loop syntax.Node) syntax.Node {
	switch loop := loop.(type) {
	case *syntax.WhileClause:
		if len(loop.Cond) > 0 {
			return loop.Cond[len(loop.Cond)-1]
		}
	case *syntax.ForClause:
		if c, ok := loop.Loop.(*syntax.CStyleLoop); ok && c.Cond != nil {
			return c.Cond
		}
	}
	return nil
}

// settles reports whether another round of a loop which starts from next rather
// than from head would bring out nothing new, as the loop reads nothing that
// differs between them: what it does not read it either sets or keeps. The
// states of nested loops then need not be worked out again for each loop around
// them.
func (in *interpreter) settles(loop syntax.Node, head, next *state) bool {
	r := in.readsOfLoops()
	extent := r.extents[loop]
	if !head.live || anyWithin(r.jumps, extent) || anyWithin(r.loops, r.tests[loop]) || !head.readonly.Equal(next.readonly) {
		return false
	}
	if !slices.Equal(head.status, next.status) && anyWithin(r.variables["?"], extent) {
		return false
	}
	settled := true
	head.vars.Diff(next.vars, func(name string) { settled = settled && !anyWithin(r.variables[name], extent) })
	head.lost.Diff(next.lost, func(name string) { settled = settled && !anyWithin(r.variables[name], extent) })
	head.funcs.Diff(next.funcs, func(name string) {
		settled = settled && !anyWithin(r.commands[name], extent) && !anyWithin(r.commands["trap"], extent)
	})
	return settled && (!in.mayExit(extent) || samePending(head.pending, next.pending))
}

func (in *interpreter) readsOfLoops() *loopReads {
	if in.loopReads == nil {
		in.loopReads = indexLoopReads(in.tree)
	}
	return in.loopReads
}

func (in *interpreter) mayExit(extent textspan.Span) bool {
	return in.functionsExit || anyWithin(in.loopReads.commands["exit"], extent)
}

// loopRun is what came of a loop when it last ran: the state it left if it was
// entered in the given one, and the variables it wrote in the subshell around it.
type loopRun struct {
	entry, exit *state
	writes      []subshellWrite
	frame       *funcFrame
	recorded    bool
	unreachable bool
}

func (in *interpreter) frame() *funcFrame {
	if len(in.frames) == 0 {
		return nil
	}
	return in.frames[len(in.frames)-1]
}

func (in *interpreter) subshellWrites() int {
	if len(in.subshells) == 0 {
		return 0
	}
	return len(in.subshells[len(in.subshells)-1])
}

// recall gives the state a loop leaves if it last ran from the same one, and so
// has nothing more to record.
func (in *interpreter) recall(loop syntax.Node, s *state) (*state, bool) {
	run, ran := in.loopRuns[loop]
	if !ran || run.frame != in.frame() || run.recorded != in.record || run.unreachable != in.unreachable ||
		run.entry.symbolic != s.symbolic || !run.entry.equal(s) {
		return nil, false
	}
	if top := len(in.subshells) - 1; top >= 0 {
		in.subshells[top] = append(in.subshells[top], run.writes...)
	}
	return run.exit.clone(), true
}

// remember keeps what came of a loop, unless it hands a state to something
// around it other than through its exit.
func (in *interpreter) remember(loop syntax.Node, entry, exit *state, before int) {
	var writes []subshellWrite
	if top := len(in.subshells) - 1; top >= 0 {
		in.subshells[top] = append(in.subshells[top][:before], latestWrites(in.subshells[top][before:])...)
		writes = slices.Clone(in.subshells[top][before:])
	}
	r := in.readsOfLoops()
	extent := r.extents[loop]
	if anyWithin(r.jumps, extent) || in.trackCalls && in.mayExit(extent) {
		return
	}
	if in.loopRuns == nil {
		in.loopRuns = map[syntax.Node]loopRun{}
	}
	in.loopRuns[loop] = loopRun{
		entry: entry.clone(), exit: exit.clone(), writes: writes,
		frame: in.frame(), recorded: in.record, unreachable: in.unreachable,
	}
}

// latestWrites gives the last write of each variable in the text.
func latestWrites(writes []subshellWrite) []subshellWrite {
	latest := make([]subshellWrite, 0, 1)
	places := map[string]int{}
	for _, w := range writes {
		place, seen := places[w.name]
		switch {
		case !seen:
			places[w.name] = len(latest)
			latest = append(latest, w)
		case w.site.Start > latest[place].site.Start:
			latest[place] = w
		}
	}
	return latest
}
