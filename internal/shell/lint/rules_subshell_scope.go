package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/getopt"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

const (
	codeSubshellTrap   = finding.NativeBase + 2004
	codeSubshellExit   = finding.NativeBase + 2005
	codeUnbalancedPush = finding.NativeBase + 2007
)

var subshellScopeFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeSubshellTrap:   {Severity: finding.SeverityWarning},
		codeSubshellExit:   {Severity: finding.SeverityWarning},
		codeUnbalancedPush: {Severity: finding.SeverityInfo, Bug: true},
	},
	commands: []commandRule{
		{match: matchExact, names: []string{"trap"}, check: checkSubshellTrap},
		{match: matchExact, names: []string{"exit"}, check: checkSubshellExit},
		{match: matchExact, names: []string{"pushd"}, check: checkUnbalancedPush},
	},
}

func checkUnbalancedPush(p *pass, c command) {
	if !changesDirectory(c.args) {
		return
	}
	at, ok := p.enclosure()
	if !ok || at.subshell != notSubshell {
		return
	}
	fn, ok := at.node.(*syntax.FuncDecl)
	if !ok || p.directories().pops[fn] || p.directories().popsElsewhere {
		return
	}
	name := "This function"
	for _, known := range parser.FunctionNames(fn) {
		name = known
		break
	}
	p.reportNode(codeUnbalancedPush, c.word, name+" runs pushd but never popd, so every call leaves its caller in another directory with one more entry on the directory stack.")
}

func changesDirectory(args []*syntax.Word) bool {
	for _, arg := range args {
		lit, ok := parser.Literal(arg)
		switch {
		case !ok:
			return true
		case lit == "-n" || ((strings.HasPrefix(lit, "+") || strings.HasPrefix(lit, "-")) && len(lit) > 1 && parser.IsDigits(lit[1:])):
			return false
		case lit == getopt.EndOfOptions:
		default:
			return true
		}
	}
	return false
}

// directoryStack says which functions run pushd or popd, in their own body or
// that of one they define, and whether popd runs outside of those which push.
type directoryStack struct {
	pops          map[*syntax.FuncDecl]bool
	popsElsewhere bool
}

type directoryCalls struct {
	decl                     *syntax.FuncDecl
	pushes, pops, popsSpared bool
}

func (sc *script) directories() *directoryStack {
	if sc.directoryStack != nil {
		return sc.directoryStack
	}
	sc.directoryStack = &directoryStack{pops: map[*syntax.FuncDecl]bool{}}
	open := []directoryCalls{{}}
	var path []syntax.Node
	sc.tree.WalkExpanding(sc.tree.File, func(n syntax.Node) bool {
		if n != nil {
			path = append(path, n)
		}
		inner := &open[len(open)-1]
		switch n := n.(type) {
		case nil:
			left := path[len(path)-1]
			path = path[:len(path)-1]
			if left != syntax.Node(inner.decl) || inner.decl == nil {
				break
			}
			sc.directoryStack.pops[inner.decl] = inner.pops
			outer := &open[len(open)-2]
			outer.pushes, outer.pops = outer.pushes || inner.pushes, outer.pops || inner.pops
			outer.popsSpared = outer.popsSpared || inner.popsSpared && !inner.pushes
			open = open[:len(open)-1]
		case *syntax.FuncDecl:
			open = append(open, directoryCalls{decl: n})
		case *syntax.CallExpr:
			if command, ok := sc.runs(n.Args); ok {
				inner.pushes = inner.pushes || command.name == "pushd"
				inner.pops = inner.pops || command.name == "popd"
				inner.popsSpared = inner.popsSpared || command.name == "popd"
			}
		}
		return true
	})
	sc.directoryStack.popsElsewhere = open[0].popsSpared
	return sc.directoryStack
}

var (
	trapQueries      = setOf("-p", "-l", "-P")
	statusParameters = setOf("?", "PIPESTATUS", "pipestatus")
)

func checkSubshellTrap(p *pass, c command) {
	handler, signals, ok := trapOperands(c.args)
	if !ok || len(signals) == 0 {
		return
	}
	if lit, literal := parser.Literal(handler); literal && lit == "-" {
		return
	}
	at, ok := p.enclosure()
	if !ok || !at.subshell.implicit() {
		return
	}
	p.reportNode(codeSubshellTrap, c.word, "This trap is set inside a "+at.subshell.label()+", which runs in a subshell, so the handler only applies until that subshell ends and never to the rest of the script.")
}

func trapOperands(args []*syntax.Word) (*syntax.Word, []*syntax.Word, bool) {
	for i, arg := range args {
		lit, literal := parser.Literal(arg)
		switch {
		case literal && lit == getopt.EndOfOptions:
			if i+1 >= len(args) {
				return nil, nil, false
			}
			return args[i+1], args[i+2:], true
		case literal && trapQueries[lit]:
			return nil, nil, false
		case literal && strings.HasPrefix(lit, "-") && len(lit) > 1:
			return nil, nil, false
		default:
			return arg, args[i+1:], true
		}
	}
	return nil, nil, false
}

func checkSubshellExit(p *pass, c command) {
	at, ok := p.enclosure()
	if !ok || !at.subshell.implicit() {
		return
	}
	var lost bool
	switch n := at.node.(type) {
	case *syntax.CmdSubst:
		lost = p.exitLosses.along(p.stack[:at.height-1], p.exitLoss).unassigned
	case *syntax.Stmt:
		lost = p.pipelineExitLost(n, at.height)
	}
	if lost {
		kind := at.subshell.label()
		p.reportNode(codeSubshellExit, c.word, "exit only leaves the subshell this "+kind+" runs in, and nothing checks the status it leaves behind, so the script keeps running; check the status where the "+kind+" ends or avoid the subshell.")
	}
}

// exitLoss says whether the status a substitution right below a node ends with
// is lost, depending on whether an assignment is between them.
type exitLoss struct{ unassigned, assigned bool }

func (sc *script) exitLoss(outer exitLoss, path []syntax.Node) exitLoss {
	switch n := above(path, 0).(type) {
	case *syntax.Word, *syntax.DblQuoted, *syntax.ParamExp:
		return outer
	case *syntax.Assign:
		return exitLoss{unassigned: outer.assigned, assigned: outer.assigned}
	case *syntax.CallExpr:
		return exitLoss{unassigned: true, assigned: len(n.Args) > 0 || outer.assigned}
	case *syntax.Stmt:
		lost := !sc.statusChecked(n, above(path, 1))
		return exitLoss{unassigned: lost, assigned: lost}
	}
	return exitLoss{unassigned: true, assigned: true}
}

func (sc *script) pipelineExitLost(stage *syntax.Stmt, height int) bool {
	pipeline := sc.pipelines.along(sc.stack[:height], outermostPipeline)
	if lastStage(pipeline.top) != stage && !sc.optionsAt(pipeline.top).Pipefail {
		return true
	}
	return !sc.statusChecked(pipeline.top, pipeline.owner)
}

func (sc *script) statusChecked(stmt *syntax.Stmt, owner syntax.Node) bool {
	if stmt.Negated || sc.optionsAt(stmt).Errexit {
		return true
	}
	switch owner := owner.(type) {
	case *syntax.BinaryCmd:
		return true
	case *syntax.IfClause:
		if stmtIndex(owner.Cond, stmt) >= 0 {
			return true
		}
	case *syntax.WhileClause:
		if stmtIndex(owner.Cond, stmt) >= 0 {
			return true
		}
	}
	for _, list := range stmtLists(owner) {
		i := stmtIndex(list, stmt)
		if i < 0 {
			continue
		}
		return i == len(list)-1 || sc.statusReads.any(list[i+1], readsStatusParameter)
	}
	return true
}

func readsStatusParameter(n syntax.Node) bool {
	pe, ok := n.(*syntax.ParamExp)
	return ok && pe.Param != nil && statusParameters[pe.Param.Value]
}

// enclosure is the innermost function or subshell around the walk, and how many
// open nodes there are up to it.
type enclosure struct {
	subshell subshellKind
	node     syntax.Node
	height   int
}

func (sc *script) enclosure() (enclosure, bool) {
	found := sc.enclosures.along(sc.stack, sc.encloses)
	return found, found.node != nil
}

func (sc *script) encloses(outer enclosure, path []syntax.Node) enclosure {
	n := above(path, 0)
	if _, function := n.(*syntax.FuncDecl); function {
		return enclosure{subshell: notSubshell, node: n, height: len(path)}
	}
	if kind := sc.subshellKind(path); kind != notSubshell {
		return enclosure{subshell: kind, node: n, height: len(path)}
	}
	return outer
}
