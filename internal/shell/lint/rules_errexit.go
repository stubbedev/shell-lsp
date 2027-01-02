package lint

import (
	"path"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

var errexitFamily = family{
	codes: map[finding.Code]rule.Spec{
		2251: {Severity: finding.SeverityInfo, Bug: true, Summary: "A negated command never triggers set -e."},
		2310: {Severity: finding.SeverityInfo, Optional: rule.OptionalSetESuppressed, Summary: "set -e has no effect inside a function invoked as a condition."},
		2311: {Severity: finding.SeverityInfo, Optional: rule.OptionalSetESuppressed, Summary: "set -e has no effect inside a command substitution that does not inherit it."},
		2312: {Severity: finding.SeverityInfo, Optional: rule.OptionalMaskedReturns, Summary: "A command's exit status is masked by its context."},
	},
	nodes: []nodeRule{
		onNode(checkNegationUnderErrexit),
		onNode(checkSuppressedErrexit),
		onNodes(checkMaskedReturns, &syntax.ArithmCmd{}, &syntax.TestClause{}, &syntax.ProcSubst{}, &syntax.ArrayExpr{}, &syntax.DblQuoted{}, &syntax.Word{}, &syntax.Redirect{}, &syntax.BinaryCmd{}, &syntax.CallExpr{}, &syntax.DeclClause{}),
	},
}

func checkNegationUnderErrexit(p *pass, stmt *syntax.Stmt) {
	if !stmt.Negated || !p.statusIgnored(stmt) || p.inCondition(stmt) || !p.optionsAt(stmt).Errexit {
		return
	}
	start := parser.Offset(stmt.Pos())
	command := parser.Offset(stmt.Cmd.Pos())
	end := commandEnd(stmt)
	p.report(2251, posSpan(stmt.Pos(), 1), "A negated command never triggers set -e, so this check has no effect; make it fail explicitly, e.g. with && exit 1.",
		finding.ReviewFix("Replace the ! with && exit 1", textedit.Edit{Start: start, End: command}, textedit.Edit{Start: end, End: end, NewText: " && exit 1"}))
}

func commandEnd(stmt *syntax.Stmt) int {
	end := parser.Offset(stmt.Cmd.End())
	for _, r := range stmt.Redirs {
		end = max(end, parser.Offset(r.End()))
	}
	return end
}

func (sc *script) statusIgnored(stmt *syntax.Stmt) bool {
	switch owner := sc.parent().(type) {
	case *syntax.File:
		return !isLast(owner.Stmts, stmt)
	case *syntax.Block:
		_, function := sc.ancestor(2).(*syntax.FuncDecl)
		return !function || !isLast(owner.Stmts, stmt)
	case *syntax.Subshell:
		return !isLast(owner.Stmts, stmt)
	case *syntax.WhileClause:
		return !isLast(owner.Cond, stmt)
	case *syntax.IfClause:
		return !isLast(owner.Cond, stmt)
	case *syntax.ForClause, *syntax.RepeatClause:
		return true
	}
	return false
}

func isLast(list []*syntax.Stmt, stmt *syntax.Stmt) bool {
	return len(list) > 0 && list[len(list)-1] == stmt
}

// inCondition tells whether the status of stmt, which is the innermost open node
// or right below it, is one that a command tests.
func (sc *script) inCondition(stmt *syntax.Stmt) bool {
	return sc.conditions.along(sc.stack, testedStatus) || testsStatusOf(sc.parent(), stmt)
}

func testedStatus(outer bool, path []syntax.Node) bool {
	n := above(path, 0)
	if _, test := n.(*syntax.TestDecl); test {
		return true
	}
	return outer || testsStatusOf(above(path, 1), n)
}

func testsStatusOf(owner, child syntax.Node) bool {
	switch owner := owner.(type) {
	case *syntax.BinaryCmd:
		return (owner.Op == syntax.AndStmt || owner.Op == syntax.OrStmt) && owner.X == child
	case *syntax.IfClause:
		return isLastNode(owner.Cond, child)
	case *syntax.WhileClause:
		return isLastNode(owner.Cond, child)
	}
	return false
}

func isLastNode(list []*syntax.Stmt, n syntax.Node) bool {
	stmt, ok := n.(*syntax.Stmt)
	return ok && isLast(list, stmt)
}

func containsNode(list []*syntax.Stmt, n syntax.Node) bool {
	stmt, ok := n.(*syntax.Stmt)
	return ok && stmtIndex(list, stmt) >= 0
}

func checkSuppressedErrexit(p *pass, call *syntax.CallExpr) {
	if len(call.Args) == 0 || !p.settings.enabled(rule.OptionalSetESuppressed) {
		return
	}
	name := call.Args[0]
	lit, ok := name.Parts[0].(*syntax.Lit)
	if !ok || len(name.Parts) != 1 || !p.optionsAt(call).Errexit {
		return
	}
	if _, defined := p.tree.FunctionNamed(lit.Value); !defined {
		return
	}
	suppressed := p.errexitLosses.along(p.stack, p.errexitLoss)
	if context, ok := errexitSuppression(p.parent(), call); ok {
		suppressed.context = context
	}
	if suppressed.context != "" {
		p.reportNode(2310, name, "set -e has no effect inside "+lit.Value+" because it is invoked as "+suppressed.context+"; check its status explicitly if that matters.")
	}
	if suppressed.substituted {
		p.reportNode(2311, name, "set -e has no effect inside "+lit.Value+" because command substitutions do not inherit it; "+p.errexitInheritance()+".")
	}
}

// errexitLoss says why set -e has no effect on a node: the innermost context
// which tests its status, and whether it is in a command substitution which
// clears the option.
type errexitLoss struct {
	context     string
	substituted bool
}

func (sc *script) errexitLoss(outer errexitLoss, path []syntax.Node) errexitLoss {
	if context, ok := errexitSuppression(above(path, 1), above(path, 0)); ok {
		outer.context = context
	}
	if cs, ok := above(path, 0).(*syntax.CmdSubst); ok && !outer.substituted {
		outer.substituted = sc.losesErrexit(cs)
	}
	return outer
}

func errexitSuppression(owner, child syntax.Node) (string, bool) {
	switch owner := owner.(type) {
	case *syntax.Stmt:
		return "a negated command", owner.Negated
	case *syntax.BinaryCmd:
		switch {
		case owner.X != child:
		case owner.Op == syntax.AndStmt:
			return "the left side of &&", true
		case owner.Op == syntax.OrStmt:
			return "the left side of ||", true
		}
	case *syntax.IfClause:
		return "an if condition", containsNode(owner.Cond, child)
	case *syntax.WhileClause:
		if owner.Until {
			return "an until condition", containsNode(owner.Cond, child)
		}
		return "a while condition", containsNode(owner.Cond, child)
	}
	return "", false
}

func (sc *script) errexitInheritance() string {
	if sc.dialect == dialect.Bash {
		return "enable shopt -s inherit_errexit or call set -e inside"
	}
	return "call set -e inside"
}

func (sc *script) losesErrexit(cs *syntax.CmdSubst) bool {
	if !sc.tree.Features().ClearsErrexitInSubstitutions || cs.TempFile || cs.ReplyVar || sc.optionsAt(cs).InheritErrexit {
		return false
	}
	return !sc.errexitSetters.any(cs, func(n syntax.Node) bool {
		call, ok := n.(*syntax.CallExpr)
		if !ok {
			return false
		}
		c, ok := commandOf(call)
		return ok && shelloptions.StrictModeSetBy(c.name, c.args, sc.tree.Shell).Errexit
	})
}

var harmlessCommands = setOf("echo", "basename", "dirname", "printf", "set", "shopt")

func checkMaskedReturns(p *pass, n syntax.Node) {
	if !p.settings.enabled(rule.OptionalMaskedReturns) {
		return
	}
	units := slices.DeleteFunc(p.maskedUnits(n), func(unit syntax.Node) bool { return p.maskWalked[unit] })
	if len(units) == 0 {
		return
	}
	context := p.maskGuards.along(p.stack, func(outer maskGuard, path []syntax.Node) maskGuard { return outer.within(above(path, 0)) }).within(n)
	for _, unit := range units {
		p.reportMaskedIn(context, unit)
	}
}

func (sc *script) maskedUnits(n syntax.Node) []syntax.Node {
	switch n := n.(type) {
	case *syntax.ArithmCmd:
		return []syntax.Node{n.X}
	case *syntax.TestClause:
		return []syntax.Node{n.X}
	case *syntax.ProcSubst:
		units := make([]syntax.Node, 0, len(n.Stmts))
		for _, s := range n.Stmts {
			units = append(units, s)
		}
		return units
	case *syntax.ArrayExpr:
		return sc.allButLastWithCommand(n.Elems, func(e *syntax.ArrayElem) syntax.Node { return e })
	case *syntax.DblQuoted:
		return sc.allButLastWithCommand(n.Parts, func(part syntax.WordPart) syntax.Node { return part })
	case *syntax.Word:
		return sc.allButLastWithCommand(n.Parts, func(part syntax.WordPart) syntax.Node { return part })
	case *syntax.Redirect:
		switch {
		case n.Hdoc != nil:
			return []syntax.Node{n.Hdoc}
		case n.Op == syntax.WordHdoc:
			return []syntax.Node{n.Word}
		}
	case *syntax.BinaryCmd:
		if pipes(n.Op) && !sc.optionsAt(n).Pipefail && !sc.insidePipeline() {
			return sc.allButLastWithCommand(pipelineStages(&syntax.Stmt{Cmd: n}, nil), func(s *syntax.Stmt) syntax.Node { return s })
		}
	case *syntax.CallExpr:
		return sc.commandOperands(n)
	case *syntax.DeclClause:
		units := make([]syntax.Node, 0, len(n.Args))
		for _, a := range n.Args {
			units = append(units, a)
		}
		return units
	}
	return nil
}

func (sc *script) insidePipeline() bool {
	bin, ok := sc.ancestor(1).(*syntax.BinaryCmd)
	return ok && pipes(bin.Op)
}

func (sc *script) commandOperands(call *syntax.CallExpr) []syntax.Node {
	words := timelessWords(call)
	if len(words) == 0 {
		return sc.allButLastWithCommand(call.Assigns, func(a *syntax.Assign) syntax.Node { return a })
	}
	units := make([]syntax.Node, 0, len(call.Assigns)+len(words)-1)
	for _, a := range call.Assigns {
		units = append(units, a)
	}
	for _, w := range words[1:] {
		units = append(units, w)
	}
	return units
}

func timelessWords(call *syntax.CallExpr) []*syntax.Word {
	if name, ok := parser.CallName(call); ok && path.Base(name) == "time" {
		return call.Args[1:]
	}
	return call.Args
}

func (sc *script) allButLastWithCommand[T any](items []T, node func(T) syntax.Node) []syntax.Node {
	var out []syntax.Node
	for _, item := range items {
		if n := node(item); sc.commandHolders.any(n, runsCommand) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out[:len(out)-1]
}

func runsCommand(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.CallExpr:
		return len(n.Args) > 0
	case *syntax.TestClause:
		return true
	}
	return false
}

func (p *pass) reportMaskedIn(context maskGuard, unit syntax.Node) {
	if p.maskWalked == nil {
		p.maskWalked = map[syntax.Node]bool{}
	}
	guards := []maskGuard{context}
	parser.Walk(unit, func(n syntax.Node) bool {
		if n == nil {
			guards = guards[:len(guards)-1]
			return true
		}
		p.maskWalked[n] = true
		guard := guards[len(guards)-1]
		if isMaskableCommand(n) && !guard.declaring && !guard.ignoring && !ignoresFailure(n) {
			p.reportNode(2312, n, "This command's exit status is masked by its context; run it separately or append || true if failure does not matter.")
		}
		guards = append(guards, guard.within(n))
		return true
	})
}

// maskGuard tells whether a node is below one which keeps the masked failures
// under it from being reported.
type maskGuard struct{ declaring, ignoring bool }

func (g maskGuard) within(n syntax.Node) maskGuard {
	return maskGuard{declaring: g.declaring || isDeclaringCommand(n), ignoring: g.ignoring || ignoresFailure(n)}
}

func isMaskableCommand(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.TestClause:
		return true
	case *syntax.TimeClause:
		return n.Stmt != nil && !isHarmless(n.Stmt.Cmd)
	case *syntax.CallExpr:
		return !isHarmless(n)
	}
	return false
}

func isHarmless(cmd syntax.Command) bool {
	call, ok := cmd.(*syntax.CallExpr)
	if !ok {
		return false
	}
	words := timelessWords(call)
	if len(words) == 0 {
		return true
	}
	lit, ok := parser.Literal(words[0])
	return ok && harmlessCommands[path.Base(lit)]
}

func isDeclaringCommand(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.DeclClause:
		if n.Variant.Value != "local" {
			return declaringOrLet[n.Variant.Value]
		}
		return !slices.ContainsFunc(n.Args, func(a *syntax.Assign) bool {
			lit, ok := parser.Literal(a.Value)
			return a.Naked && ok && len(lit) > 1 && lit[0] == char.Minus && slices.Contains([]byte(lit[1:]), 'r')
		})
	case *syntax.LetClause:
		return true
	case *syntax.CallExpr:
		c, ok := commandOf(n)
		return ok && declaringOrLet[path.Base(c.name)] && c.name != "local"
	}
	return false
}

func ignoresFailure(n syntax.Node) bool {
	bin, ok := n.(*syntax.BinaryCmd)
	if !ok || bin.Op != syntax.OrStmt {
		return false
	}
	call, ok := bin.Y.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	name, _ := parser.CallName(call)
	return name == "true" || name == ":"
}
