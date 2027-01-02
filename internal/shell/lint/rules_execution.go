package lint

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var executionFamily = family{
	codes: map[finding.Code]rule.Spec{
		2032: {Severity: finding.SeverityInfo, Bug: true, Summary: "A command that runs external programs is given a function this script defines."},
		2033: {Severity: finding.SeverityWarning, Summary: "A command that runs external programs cannot see a shell function or alias."},
		2083: {Severity: finding.SeverityError, Summary: "A space after ./ runs the current directory instead of the intended file."},
		2084: {Severity: finding.SeverityError, Summary: "The result of an arithmetic expansion is run as a command."},
		2087: {Severity: finding.SeverityWarning, Summary: "A here-document sent to ssh is expanded locally before it is sent."},
		2091: {Severity: finding.SeverityWarning, Summary: "The output of a $( ) command substitution is run as a command."},
		2092: {Severity: finding.SeverityWarning, Summary: "The output of a backtick command substitution is run as a command."},
		2093: {Severity: finding.SeverityWarning, Summary: "exec replaces the shell, so the commands after it only run if exec fails."},
		2116: {Severity: finding.SeverityStyle, Summary: "echo only passes its arguments through to a command substitution."},
	},
	commands: []commandRule{
		{match: matchBase, names: []string{"ssh"}, check: checkRemoteHeredoc},
	},
	nodes: []nodeRule{
		onNode(checkExpansionAsCommand),
		onNode(checkSpacedDotSlash),
		onNode(checkFunctionViaExternal),
		onNodes(checkExecNotLast, &syntax.File{}, &syntax.Block{}, &syntax.IfClause{}, &syntax.WhileClause{}, &syntax.ForClause{}, &syntax.RepeatClause{}),
		onNode(checkEchoSubstitution),
	},
}

func checkExpansionAsCommand(p *pass, call *syntax.CallExpr) {
	if len(call.Args) == 0 {
		return
	}
	last := len(call.Args) - 1
	word := call.Args[last]
	if len(word.Parts) != 1 || slices.ContainsFunc(call.Args[:last], func(w *syntax.Word) bool { return w.Lit() != "time" }) {
		return
	}
	part := word.Parts[0]
	span, ok := p.span(part)
	if !ok {
		return
	}
	switch part := part.(type) {
	case *syntax.CmdSubst:
		switch {
		case part.TempFile, part.ReplyVar:
		case part.Backquotes:
			p.report(2092, span, "The output of this backtick substitution is run as a command; drop the backticks to run the command itself, or capture its output in a variable.")
		default:
			p.report(2091, span, "The output of "+p.spanText(span)+" is run as a command; drop the $( ) to run the command itself, or capture its output in a variable.")
		}
	case *syntax.ArithmExp:
		p.report(2084, span, "The result of "+p.spanText(span)+" is run as a command; use (( )) to only evaluate it, or assign it to a variable.")
	}
}

func checkSpacedDotSlash(p *pass, call *syntax.CallExpr) {
	if name, _ := parser.CallName(call); len(call.Args) < 2 || name != "./" {
		return
	}
	if span, ok := p.span(call); ok {
		p.report(2083, span, "There is a space after ./, so this runs the current directory instead of "+p.nodeText(call.Args[1])+"; remove the space.")
	}
}

var externalRunners = setOf("chroot", "screen", "sudo", "doas", "run0", "xargs", "tmux")

func checkFunctionViaExternal(p *pass, call *syntax.CallExpr) {
	command, ok := p.resolved(call)
	if !ok || !command.literal {
		return
	}
	runner, args := path.Base(command.name), command.args
	candidate := runnerOperand(runner, args)
	if candidate == nil {
		return
	}
	target := candidate.Lit()
	if target == "" || strings.ContainsRune(target, char.Backslash) {
		return
	}
	definition, ok := p.shellOnlyCommand(target)
	if !ok {
		return
	}
	at, ok := p.span(candidate)
	if !ok {
		return
	}
	line := strconv.Itoa(p.tree.SourceLine(at.Start))
	p.report(2032, definition, target+" is defined by this script, so "+runner+" (used on line "+line+") cannot run it.")
	p.report(2033, at, runner+" runs external programs and cannot see the shell function or alias "+target+"; put it in a separate script or call it through sh -c.")
}

func runnerOperand(runner string, args []*syntax.Word) *syntax.Word {
	switch {
	case externalRunners[runner]:
		for _, a := range args {
			if lit, ok := parser.Literal(a); !ok || !strings.HasPrefix(lit, "-") {
				return a
			}
		}
	case runner == "ssh":
		i := 0
		for i < len(args) && strings.HasPrefix(args[i].Lit(), "-") {
			i++
		}
		if i+1 < len(args) {
			return args[i+1]
		}
	case runner == "timeout":
		if operands := parseOptions(runner, args).Operands; len(operands) > 1 {
			return operands[1]
		}
	case runner == "find":
		for i, a := range args {
			if findExecActions[a.Lit()] && i+1 < len(args) {
				return args[i+1]
			}
		}
	}
	return nil
}

func (sc *script) shellOnlyCommand(name string) (textspan.Span, bool) {
	if fn, ok := sc.tree.FunctionNamed(name); ok {
		return fn.Span, true
	}
	if def, ok := sc.alias(name); ok {
		return sc.span(def.word)
	}
	return textspan.Span{}, false
}

func checkRemoteHeredoc(p *pass, _ command) {
	stmt, ok := p.parent().(*syntax.Stmt)
	if !ok {
		return
	}
	for _, r := range stmt.Redirs {
		if !parser.IsHeredoc(r.Op) || r.Hdoc == nil || !expandsLocally(r.Hdoc) {
			continue
		}
		delimiter, quoted := parser.HeredocDelimiter(r.Word)
		if quoted {
			continue
		}
		if span, ok := p.span(r.Word); ok {
			p.report(2087, span, "The here-document is expanded locally before ssh sends it; quote the delimiter ('"+delimiter+"') to expand on the remote side, or escape the expansions meant for it.")
		}
	}
}

func expandsLocally(body *syntax.Word) bool {
	return slices.ContainsFunc(body.Parts, func(part syntax.WordPart) bool {
		switch part.(type) {
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
			return true
		}
		return false
	})
}

var cleanupCommands = setOf(":", "echo", "exit", "printf", "return")

func checkExecNotLast(p *pass, n syntax.Node) {
	var list []*syntax.Stmt
	inLoop := false
	switch n := n.(type) {
	case *syntax.File:
		list = n.Stmts
	case *syntax.Block:
		list = n.Stmts
	case *syntax.IfClause:
		list = n.Then
	case *syntax.WhileClause:
		list, inLoop = n.Do, true
	case *syntax.ForClause:
		list, inLoop = n.Do, true
	case *syntax.RepeatClause:
		list, inLoop = n.Do, true
	default:
		return
	}
	for len(list) > 0 && isCleanupStmt(list[len(list)-1]) {
		list = list[:len(list)-1]
	}
	if !inLoop && len(list) > 0 {
		list = list[:len(list)-1]
	}
	for _, stmt := range list {
		call, ok := stmt.Cmd.(*syntax.CallExpr)
		if !ok || len(call.Args) < 2 || p.honoursExecfail(call) {
			continue
		}
		if name, _ := parser.CallName(call); name != "exec" || opensLongDescriptor(stmt, call) {
			continue
		}
		if span, ok := p.span(call); ok {
			p.report(2093, span, "exec replaces the shell, so the commands after it only run if exec fails; remove exec, or handle that failure explicitly.")
		}
	}
}

// opensLongDescriptor reports whether the command exec is given is the number of
// a descriptor, as in `exec 20>f`, which a shell without longer ones runs.
func opensLongDescriptor(stmt *syntax.Stmt, call *syntax.CallExpr) bool {
	return len(call.Args) == 2 && slices.ContainsFunc(stmt.Redirs, func(r *syntax.Redirect) bool {
		_, ok := numberBefore(stmt, r)
		return ok
	})
}

func isCleanupStmt(stmt *syntax.Stmt) bool {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok {
		return false
	}
	name, named := parser.CallName(call)
	return len(call.Args) == 0 || named && cleanupCommands[name]
}

func (sc *script) honoursExecfail(call *syntax.CallExpr) bool {
	return sc.dialect == dialect.Bash && sc.optionsAt(call).Execfail
}

func checkEchoSubstitution(p *pass, cs *syntax.CmdSubst) {
	if cs.TempFile || cs.ReplyVar || len(cs.Stmts) != 1 {
		return
	}
	stmt := cs.Stmts[0]
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || stmt.Negated || stmt.Background || stmt.Coprocess || len(call.Args) < 2 {
		return
	}
	if name, _ := parser.CallName(call); name != "echo" {
		return
	}
	args := call.Args[1:]
	var first strings.Builder
	flattenLiteral(&first, args[0].Parts)
	if strings.HasPrefix(first.String(), "-") || slices.ContainsFunc(args, p.expandsToMany) {
		return
	}
	if len(args) == 1 && soleCommandOutput(args[0]) {
		return
	}
	if span, ok := p.span(cs); ok {
		p.report(2116, span, "This echo only passes its arguments through; use them directly instead of capturing echo's output.")
	}
}

func (sc *script) expandsToMany(w *syntax.Word) bool {
	return sc.isGlob(w) || hasBraceExpansion(w)
}
