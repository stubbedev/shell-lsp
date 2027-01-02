package lint

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/namemap"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

var controlFamily = family{
	codes: map[finding.Code]rule.Spec{
		2095: {Severity: finding.SeverityWarning, Summary: "A command inside a while read loop reads stdin and may consume the loop's input."},
		2103: {Severity: finding.SeverityInfo, Summary: "Changing back with cd after commands can leave the script in the wrong directory if a cd fails."},
		2104: {Severity: finding.SeverityError, Summary: "break or continue in a function does not leave the function."},
		2105: {Severity: finding.SeverityError, Summary: "break or continue is used outside a loop."},
		2106: {Severity: finding.SeverityWarning, Summary: "break or continue in a subshell only exits the subshell, not the surrounding loop."},
		2119: {Severity: finding.SeverityInfo, Bug: true, Summary: "A function reads positional parameters, but this call passes none."},
		2120: {Severity: finding.SeverityWarning, Summary: "A function reads positional parameters, but no call passes any arguments."},
		2129: {Severity: finding.SeverityStyle, Summary: "Several commands in a row append to the same file, opening it each time."},
		2164: {Severity: finding.SeverityWarning, Summary: "The commands after a failed cd run in the wrong directory."},
		2165: {Severity: finding.SeverityWarning, Summary: "A nested loop reuses the outer loop's variable."},
		2167: {Severity: finding.SeverityWarning, Summary: "A nested loop overwrites the outer loop's variable."},
		2188: {Severity: finding.SeverityWarning, Summary: "A redirection stands alone without a command."},
		2189: {Severity: finding.SeverityError, Summary: "A pipeline element is only a redirection, with no command to feed."},
	},
	nodes: []nodeRule{
		onNodes(checkStatementLists, &syntax.File{}, &syntax.Block{}, &syntax.Subshell{}, &syntax.IfClause{}, &syntax.WhileClause{}, &syntax.ForClause{}, &syntax.RepeatClause{}, &syntax.CaseItem{}, &syntax.CmdSubst{}, &syntax.ProcSubst{}),
		onNode(checkLoopJump),
		onNode(checkUncheckedDirectoryChange),
		onNode(checkReusedLoopVariable),
		onNode(checkEmptyRedirection),
		onNode(checkStdinConsumers),
	},
	finish: []func(*pass){checkFunctionArguments},
}

func checkStatementLists(p *pass, n syntax.Node) {
	for _, list := range stmtLists(n) {
		if len(list) > 0 && !p.optionsAt(list[0]).Errexit {
			p.checkDirectoryRevert(list)
		}
		p.checkRepeatedAppends(list)
	}
}

func (p *pass) checkDirectoryRevert(list []*syntax.Stmt) {
	var previous *syntax.CallExpr
	for _, stmt := range list {
		call, ok := stmt.Cmd.(*syntax.CallExpr)
		if !ok {
			continue
		}
		if name, named := parser.CallName(call); !named || path.Base(name) != "cd" {
			continue
		}
		if previous != nil && !isDirectoryRevert(previous) && isDirectoryRevert(call) {
			if span, ok := p.span(call); ok {
				p.report(2103, span, "Run the commands in a subshell, ( cd dir && cmd ), instead of changing back afterwards; then a failed cd cannot leave you in the wrong directory.")
			}
			return
		}
		previous = call
	}
}

func isDirectoryRevert(call *syntax.CallExpr) bool {
	if len(call.Args) != 2 {
		return false
	}
	target, _ := parser.Literal(call.Args[1])
	return target == ".." || target == "-"
}

func (p *pass) checkRepeatedAppends(list []*syntax.Stmt) {
	run, first := 0, (*syntax.Stmt)(nil)
	var target string
	flush := func() {
		if run >= 3 {
			if span, ok := p.span(first); ok {
				p.report(2129, span, "Several commands in a row append to "+target+"; group them with { cmd1; cmd2; } >> "+target+" to open it once.")
			}
		}
	}
	for _, stmt := range list {
		last, file := p.appendTarget(stmt)
		switch {
		case file == "":
			flush()
			run = 0
		case run > 0 && file == target:
			run++
		default:
			flush()
			run, first, target = 1, last, file
		}
	}
	flush()
}

func (sc *script) appendTarget(stmt *syntax.Stmt) (*syntax.Stmt, string) {
	if list, ok := stmt.Cmd.(*syntax.BinaryCmd); ok && !pipes(list.Op) {
		return nil, ""
	}
	stages := pipelineStages(stmt, nil)
	last := stages[len(stages)-1]
	for _, r := range last.Redirs {
		if r.Op != syntax.AppOut || r.Word == nil {
			continue
		}
		if span, ok := sc.span(r.Word); ok {
			return last, sc.spanText(span)
		}
	}
	return nil, ""
}

func checkLoopJump(p *pass, call *syntax.CallExpr) {
	command, ok := p.resolved(call)
	if !ok {
		return
	}
	name := command.name
	if name != "break" && name != "continue" {
		return
	}
	span, ok := p.span(call)
	if !ok {
		return
	}
	scope := p.jumps.along(p.stack, p.jumpScope)
	switch {
	case !scope.looped && scope.inFunction:
		p.report(2104, span, "In a function, "+name+" does not leave the function; use return instead.")
	case !scope.looped:
		p.report(2105, span, name+" is only valid inside a loop.")
	case scope.subshell != notSubshell:
		p.report(2106, span, name+" only exits the subshell created by this "+scope.subshell.label()+", not the loop around it.")
	}
}

// jumpScope says what lies around a break or continue: whether the innermost
// function, loop or subshell is a function, which subshell the innermost loop
// or subshell is, and whether there is any loop.
type jumpScope struct {
	inFunction bool
	subshell   subshellKind
	looped     bool
}

func (sc *script) jumpScope(outer jumpScope, path []syntax.Node) jumpScope {
	n := above(path, 0)
	if _, function := n.(*syntax.FuncDecl); function {
		outer.inFunction = true
		return outer
	}
	loop, kind := isLoop(n), sc.subshellKind(path)
	if !loop && kind == notSubshell {
		return outer
	}
	return jumpScope{subshell: kind, looped: outer.looped || loop}
}

var loopKinds = nodes(&syntax.WhileClause{}, &syntax.ForClause{}, &syntax.RepeatClause{})

func isLoop(n syntax.Node) bool { return slices.Contains(loopKinds, nodeKindOf(n)) }

func (sc *script) subshellKind(path []syntax.Node) subshellKind {
	switch n := above(path, 0).(type) {
	case *syntax.CmdSubst:
		if n.Backquotes {
			return subshellBackticks
		}
		return subshellSubstitution
	case *syntax.Subshell:
		return subshellGroup
	case *syntax.TestDecl:
		return subshellBats
	case *syntax.CoprocClause:
		return subshellCoproc
	case *syntax.Stmt:
		if n.Background {
			return subshellBackground
		}
		if sc.pipedStatement(path) {
			return subshellPipeline
		}
	}
	return notSubshell
}

func (sc *script) pipedStatement(path []syntax.Node) bool {
	stmt, _ := above(path, 0).(*syntax.Stmt)
	pipe, ok := above(path, 1).(*syntax.BinaryCmd)
	if !ok || !pipes(pipe.Op) {
		return false
	}
	if pipe.X == stmt || !runsLastPipeInShell(sc.tree.Shell, sc.optionsAt(pipe)) {
		return true
	}
	outer, ok := above(path, 3).(*syntax.BinaryCmd)
	return ok && pipes(outer.Op) && outer.X == above(path, 2)
}

func safeDirectory(path string) bool {
	for segment := range strings.SplitSeq(path, "/") {
		if segment != "" && segment != "." && segment != ".." {
			return false
		}
	}
	return true
}

func checkUncheckedDirectoryChange(p *pass, call *syntax.CallExpr) {
	command, ok := p.resolved(call)
	if !ok {
		return
	}
	name, args := command.name, command.args
	if name != "cd" && name != "pushd" && name != "popd" {
		return
	}
	stmt, ok := p.parent().(*syntax.Stmt)
	if !ok || p.optionsAt(stmt).Errexit || p.inCondition(stmt) || p.inSourcedFragment(stmt) && p.followers.along(p.stack, p.follower).none || p.returnedStatuses.along(p.stack, returnsItsStatus) {
		return
	}
	if name != "cd" && parseOptions(name, args).Has("-n") {
		return
	}
	if name != "popd" && len(args) == 1 {
		if target, ok := parser.Literal(args[0]); ok && safeDirectory(target) {
			return
		}
	}
	if span, ok := p.span(call); ok {
		p.report(2164, span, "If "+name+" fails, the following commands run in the wrong directory; add || exit (or || return in a function).", p.leaveOnFailure(stmt)...)
	}
}

// returnsItsStatus tells whether the statement of a function body which holds a
// node gives the function its status.
func returnsItsStatus(outer bool, path []syntax.Node) bool {
	decl, ok := above(path, 3).(*syntax.FuncDecl)
	if !ok || above(path, 2) != syntax.Node(decl.Body) {
		return outer
	}
	body, ok := above(path, 1).(*syntax.Block)
	if !ok {
		return outer
	}
	child, ok := above(path, 0).(*syntax.Stmt)
	if !ok {
		return false
	}
	switch i := stmtIndex(body.Stmts, child); {
	case i < 0:
		return false
	case i == len(body.Stmts)-1:
		return true
	case i == len(body.Stmts)-2:
		return passesStatusOn(body.Stmts[i+1])
	}
	return false
}

func passesStatusOn(stmt *syntax.Stmt) bool {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown || len(stmt.Redirs) > 0 || len(call.Assigns) > 0 || len(call.Args) == 0 || len(call.Args) > 2 {
		return false
	}
	if name, ok := parser.Literal(call.Args[0]); !ok || name != "return" && name != "exit" {
		return false
	}
	if len(call.Args) == 1 {
		return true
	}
	pe, ok := parser.SolePart(call.Args[1]).(*syntax.ParamExp)
	return ok && pe.Short && pe.Param.Value == "?"
}

// follower tells whether nothing runs after a node before the function around
// it, which nothing in the script calls, or the script itself ends.
type follower struct {
	none     bool
	function *syntax.FuncDecl
}

func (sc *script) follower(outer follower, path []syntax.Node) follower {
	child := above(path, 0)
	out := follower{function: outer.function}
	if fn, ok := child.(*syntax.FuncDecl); ok {
		out.function = fn
	}
	ends := func(list []*syntax.Stmt) bool {
		returns, ends := functionEnds(list, child)
		if returns && ends {
			return !sc.invoked(outer.function)
		}
		return ends && outer.none
	}
	switch owner := above(path, 1).(type) {
	case *syntax.FuncDecl:
		out.none = !sc.invoked(owner)
	case *syntax.Stmt, *syntax.CaseClause:
		out.none = outer.none
	case *syntax.BinaryCmd:
		out.none = owner.Y == child && outer.none
	case *syntax.Block:
		out.none = ends(owner.Stmts)
	case *syntax.IfClause:
		if child == syntax.Node(owner.Else) {
			out.none = outer.none
			break
		}
		out.none = ends(owner.Then)
	case *syntax.CaseItem:
		out.none = ends(owner.Stmts)
	}
	return out
}

func (sc *script) invoked(decl *syntax.FuncDecl) bool {
	return decl == nil || decl.Name == nil || sc.hasCommand(decl.Name.Value)
}

func functionEnds(list []*syntax.Stmt, child syntax.Node) (bool, bool) {
	stmt, ok := child.(*syntax.Stmt)
	if !ok {
		return false, false
	}
	i := stmtIndex(list, stmt)
	switch {
	case i < 0:
		return false, false
	case i == len(list)-1:
		return false, true
	}
	return true, plainReturn(list[i+1])
}

func plainReturn(stmt *syntax.Stmt) bool {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) != 1 || len(call.Assigns) > 0 {
		return false
	}
	name, ok := parser.Literal(call.Args[0])
	return ok && name == "return"
}

func (sc *script) leaveOnFailure(stmt *syntax.Stmt) []finding.Fix {
	if stmt.Negated || stmt.Background || stmt.Coprocess || stmt.Disown {
		return nil
	}
	at := commandEnd(stmt)
	leave := func(keyword string) finding.Fix {
		return finding.ReviewFix("Add || "+keyword, textedit.Edit{Start: at, End: at, NewText: " || " + keyword})
	}
	if sc.bats || sc.inside(kindFuncDecl) {
		return []finding.Fix{leave("return"), leave("exit")}
	}
	return []finding.Fix{leave("exit")}
}

func loopVariable(f *syntax.ForClause) (string, bool) {
	if f.Select {
		return "", false
	}
	switch loop := f.Loop.(type) {
	case *syntax.WordIter:
		if loop.Name != nil {
			return loop.Name.Value, true
		}
	case *syntax.CStyleLoop:
		if init, ok := loop.Init.(*syntax.BinaryArithm); ok && init.Op == syntax.Assgn {
			return parser.ArithmeticName(init.X)
		}
	}
	return "", false
}

func checkReusedLoopVariable(p *pass, inner *syntax.ForClause) {
	name, ok := loopVariable(inner)
	if !ok || name == "_" || !p.inside(kindForClause) {
		return
	}
	outer, ok := p.loopVariables.along(p.stack, withLoopVariable).Get(name)
	if !ok {
		return
	}
	innerSpan, ok := p.span(inner)
	if !ok {
		return
	}
	outerSpan, ok := p.span(outer)
	if !ok {
		return
	}
	p.report(2165, innerSpan, "This nested loop reuses the outer loop's variable "+name+"; give it its own name.")
	p.report(2167, outerSpan, "A nested loop overwrites this loop's variable "+name+"; give one of them another name.")
}

func withLoopVariable(outer namemap.Map[*syntax.ForClause], path []syntax.Node) namemap.Map[*syntax.ForClause] {
	if loop, ok := above(path, 0).(*syntax.ForClause); ok {
		if name, ok := loopVariable(loop); ok {
			return outer.Set(name, loop)
		}
	}
	return outer
}

func checkEmptyRedirection(p *pass, stmt *syntax.Stmt) {
	if stmt.Cmd != nil || len(stmt.Redirs) == 0 {
		return
	}
	span, ok := p.span(stmt.Redirs[0])
	if !ok {
		return
	}
	if pipe, ok := p.parent().(*syntax.BinaryCmd); ok && pipes(pipe.Op) {
		p.report(2189, span, "This pipeline element is only a redirection; the pipe cannot feed a command that is not there. Attach the redirection to a command.")
		return
	}
	if cs, ok := p.parent().(*syntax.CmdSubst); ok && len(cs.Stmts) == 1 {
		return
	}
	at := parser.Offset(stmt.Pos())
	fix := finding.SafeFix("Redirect the output of :", textedit.Edit{Start: at, End: at, NewText: ": "})
	if p.dialect == dialect.Zsh || stmt.Negated {
		fix.Safety = finding.Review
	}
	p.report(2188, span, "This redirection has no command; use : > file or true > file to make the intent explicit.", fix)
}

var stdinConsumers = map[string]string{"ssh": " -n", "ffmpeg": " -nostdin", "mplayer": " -noconsolecontrols", "HandBrakeCLI": " < /dev/null"}

func checkStdinConsumers(p *pass, loop *syntax.WhileClause) {
	if loop.Until || len(loop.Cond) != 1 || !readsStdin(loop.Cond[0]) {
		return
	}
	loopSpan, ok := p.span(loop)
	if !ok {
		return
	}
	var first string
	for _, stmt := range loop.Do {
		first = cmp.Or(first, p.findStdinConsumer(stmt))
	}
	if first != "" {
		p.reportWithSeverity(2095, finding.SeverityInfo, loopSpan, "This loop reads its input from stdin, and "+first+" inside it can swallow that input; see the command below.")
	}
}

func readsStdin(stmt *syntax.Stmt) bool {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || hasStdinRedirect(stmt) {
		return false
	}
	if name, _ := parser.CallName(call); name != "read" {
		return false
	}
	return !slices.ContainsFunc(call.Args, func(w *syntax.Word) bool { return w.Lit() == "-u" })
}

func hasStdinRedirect(stmt *syntax.Stmt) bool {
	return slices.ContainsFunc(stmt.Redirs, func(r *syntax.Redirect) bool {
		if r.N != nil {
			return r.N.Value == "0"
		}
		switch r.Op {
		case syntax.RdrIn, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.HashHdoc, syntax.WordHdoc:
			return true
		}
		return false
	})
}

// findStdinConsumer reports the commands in stmt which read stdin and gives the
// name of the first one. It remembers the answer for each statement, as loops
// may be nested.
func (p *pass) findStdinConsumer(stmt *syntax.Stmt) string {
	if first, known := p.stdinConsumers[stmt]; known {
		return first
	}
	stage := pipelineStages(stmt, nil)[0]
	first := p.substitutionConsumer(stage)
	if !hasStdinRedirect(stage) {
		if call, ok := stage.Cmd.(*syntax.CallExpr); ok {
			first = cmp.Or(first, p.stdinConsumer(call))
		} else {
			eachNestedStatement(stage.Cmd, func(inner *syntax.Stmt) { first = cmp.Or(first, p.findStdinConsumer(inner)) })
		}
	}
	if p.stdinConsumers == nil {
		p.stdinConsumers = map[*syntax.Stmt]string{}
	}
	p.stdinConsumers[stmt] = first
	return first
}

func eachNestedStatement(cmd syntax.Command, visit func(*syntax.Stmt)) {
	each := func(list []*syntax.Stmt) {
		for _, stmt := range list {
			visit(stmt)
		}
	}
	switch cmd := cmd.(type) {
	case *syntax.BinaryCmd:
		visit(cmd.X)
		visit(cmd.Y)
	case *syntax.IfClause:
		for clause := cmd; clause != nil; clause = clause.Else {
			each(clause.Cond)
			each(clause.Then)
		}
	case *syntax.CaseClause:
		for _, item := range cmd.Items {
			each(item.Stmts)
		}
	default:
		for _, list := range stmtLists(cmd) {
			each(list)
		}
	}
}

func (p *pass) substitutionConsumer(stmt *syntax.Stmt) string {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok {
		return ""
	}
	first := ""
	visit := func(n syntax.Node) bool {
		if cs, ok := n.(*syntax.CmdSubst); ok {
			for _, inner := range cs.Stmts {
				first = cmp.Or(first, p.findStdinConsumer(inner))
			}
			return false
		}
		return true
	}
	for _, a := range call.Assigns {
		parser.Walk(a, visit)
	}
	for _, w := range call.Args {
		parser.Walk(w, visit)
	}
	return first
}

func (p *pass) stdinConsumer(call *syntax.CallExpr) string {
	c, ok := commandOf(call)
	if !ok {
		return ""
	}
	name := path.Base(c.name)
	insert, known := stdinConsumers[name]
	if !known || c.builtin {
		return ""
	}
	switch name {
	case "ssh":
		if c.options().Has("-n") {
			return ""
		}
	case "ffmpeg", "mplayer":
		if slices.ContainsFunc(c.args, func(w *syntax.Word) bool { return w.Lit() == strings.TrimSpace(insert) }) {
			return ""
		}
	}
	span, ok := p.span(call)
	if !ok {
		return ""
	}
	at := parser.Offset(c.word.End())
	if name == "HandBrakeCLI" {
		at = span.End
	}
	p.report(2095, span, name+" reads stdin and may consume the input of the surrounding while read loop; add "+strings.TrimSpace(insert)+".", finding.ReviewFix("Add "+strings.TrimSpace(insert), textedit.Edit{Start: at, End: at, NewText: insert}))
	return name
}

func checkFunctionArguments(p *pass) {
	latest := map[string]parser.Function{}
	for _, fn := range p.tree.Functions {
		latest[fn.Name] = fn
	}
	calls := map[string][]parser.Command{}
	for _, cmd := range p.tree.Commands {
		if _, ok := latest[cmd.Name]; ok {
			calls[cmd.Name] = append(calls[cmd.Name], cmd)
		}
	}
	suppressed := sync.OnceValue(p.suppressions)
	for _, fn := range p.tree.Functions {
		uses := calls[fn.Name]
		if latest[fn.Name].Decl != fn.Decl || len(uses) == 0 || !p.readsPositionals(fn.Decl) {
			continue
		}
		if slices.ContainsFunc(uses, func(cmd parser.Command) bool { return len(cmd.Args) > 0 }) {
			continue
		}
		if p.silenced(suppressed(), finding.Finding{Code: 2120, Span: fn.Span}) {
			continue
		}
		p.report(2120, fn.Span, fn.Name+" reads positional parameters, but no call passes any arguments.")
		for _, call := range uses {
			p.report(2119, call.Span, "Pass the script's arguments with "+fn.Name+" \"$@\" if "+fn.Name+" should see them; it reads positional parameters.")
		}
	}
}

func (sc *script) readsPositionals(fn *syntax.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	reads, assigns := false, false
	parser.Walk(fn.Body, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.FuncDecl:
			return false
		case *syntax.ParamExp:
			reads = reads || readsPositional(n)
		case *syntax.Lit:
			e, ok := unparsedExpansionOf(sc.tree, n)
			reads = reads || ok && e.readsPositional()
		case *syntax.CallExpr:
			assigns = assigns || setsPositionals(n)
		}
		return true
	})
	return reads && !assigns
}

func readsPositional(pe *syntax.ParamExp) bool {
	return pe.Param != nil && pe.Names == 0 && !guarded(pe) && !isAlternativeExpansion(pe) && positional(pe.Param.Value)
}

func positional(name string) bool {
	kind, ok := parser.ParamKindOf(name)
	return ok && (kind == parser.ParamAll || kind == parser.ParamCount || kind == parser.ParamPositional)
}

func setsPositionals(call *syntax.CallExpr) bool {
	if name, _ := parser.CallName(call); len(call.Args) < 2 || name != "set" {
		return false
	}
	return slices.ContainsFunc(call.Args[1:], func(w *syntax.Word) bool {
		lit, ok := parser.Literal(w)
		return !ok || lit == "--" || !strings.HasPrefix(lit, "-") && !strings.HasPrefix(lit, "+")
	})
}
