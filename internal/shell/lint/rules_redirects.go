package lint

import (
	"path"
	"slices"
	"strconv"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var redirectsFamily = family{
	codes: map[finding.Code]rule.Spec{
		2210: {Severity: finding.SeverityWarning, Summary: "A redirection to a number writes to or reads from a file with that name."},
		2216: {Severity: finding.SeverityWarning, Summary: "A command that does not read standard input is piped data."},
		2217: {Severity: finding.SeverityWarning, Summary: "A command that does not read standard input is given redirected input."},
		2238: {Severity: finding.SeverityWarning, Summary: "A redirection names a file that is also a command, which suggests a pipe was meant."},
		2257: {Severity: finding.SeverityWarning, Summary: "Arithmetic that modifies a variable in a redirection may run in a subshell or not at all."},
		2259: {Severity: finding.SeverityError, Summary: "An input redirection replaces the piped input, discarding the previous command's output."},
		2260: {Severity: finding.SeverityError, Summary: "An output redirection takes the output away from the pipe, so the next command reads nothing."},
		2261: {Severity: finding.SeverityError, Summary: "Several redirections compete for the same file descriptor, and only the last takes effect."},
		2327: {Severity: finding.SeverityWarning, Summary: "A command substitution is always empty because the command's output is redirected elsewhere."},
		2328: {Severity: finding.SeverityError, Summary: "A redirection takes the output away from the command substitution it is in."},
	},
	nodes: []nodeRule{
		onNode(checkRedirectTargets),
		onNode(checkPipedRedirections),
		onNode(checkCompetingRedirections),
		onNode(checkRedirectedInput),
		onNode(checkDiscardedSubstitution),
		onNode(checkRedirectSideEffects),
	},
}

var nonReadingCommands = setOf(
	"alias", "basename", "bg", "cal", "cd", "chgrp", "chmod", "chown", "cp", "du", "echo", "export", "fg", "fuser",
	"getconf", "getopt", "getopts", "ipcrm", "ipcs", "jobs", "kill", "ln", "ls", "locale", "mv", "printf", "ps", "pwd",
	"readlink", "realpath", "renice", "rm", "rmdir", "set", "sleep", "touch", "trap", "ulimit", "unalias", "uname",
)

func isFileRedirect(op syntax.RedirOperator) bool {
	switch op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrIn, syntax.RdrInOut, syntax.RdrClob, syntax.AppClob,
		syntax.RdrAll, syntax.RdrAllClob, syntax.AppAll, syntax.AppAllClob:
		return true
	}
	return false
}

func checkRedirectTargets(p *pass, r *syntax.Redirect) {
	if r.Word == nil || !isFileRedirect(r.Op) || len(r.Word.Parts) != 1 {
		return
	}
	lit, ok := r.Word.Parts[0].(*syntax.Lit)
	if !ok {
		return
	}
	switch {
	case parser.IsDigits(lit.Value) && !p.insideBrackets(r):
		span, ok := p.span(r.Word)
		if !ok {
			return
		}
		span.Start = parser.Offset(r.OpPos)
		p.report(2210, span, "This writes to or reads from a file named "+lit.Value+"; use -gt and friends to compare numbers, or >&"+lit.Value+" to duplicate a file descriptor.")
	case posixUtilities[lit.Value] && lit.Value != "file":
		p.reportNode(2238, r.Word, "This redirects to or from a file named "+lit.Value+", which is also a command name; did you mean to pipe to it instead?")
	}
}

func (sc *script) insideBrackets(r *syntax.Redirect) bool {
	stmt, ok := sc.parent().(*syntax.Stmt)
	if !ok {
		return false
	}
	call, ok := bracketCall(stmt.Cmd)
	return ok && endsWithBracket(call) && isWithin(call, r)
}

type descriptors struct {
	fds   []int
	known bool
}

func redirectDescriptors(r *syntax.Redirect) descriptors {
	var fds []int
	switch r.Op {
	case syntax.RdrIn, syntax.Hdoc, syntax.DashHdoc, syntax.HashHdoc, syntax.WordHdoc:
		fds = []int{0}
	case syntax.RdrOut, syntax.AppOut, syntax.RdrClob:
		fds = []int{1}
	case syntax.RdrAll, syntax.AppAll:
		fds = []int{1, 2}
	case syntax.DplOut:
		if target := r.Word.Lit(); target == "" || target == "-" || parser.IsDigits(target) {
			return descriptors{}
		}
		fds = []int{1, 2}
	default:
		return descriptors{}
	}
	if r.N == nil {
		return descriptors{fds: fds, known: true}
	}
	fd, err := strconv.Atoi(r.N.Value)
	if err != nil {
		return descriptors{}
	}
	return descriptors{fds: []int{fd}, known: true}
}

type redirectTarget struct {
	redirect *syntax.Redirect
	fds      []int
}

func determinableRedirects(stmt *syntax.Stmt) ([]redirectTarget, bool) {
	out := make([]redirectTarget, 0, len(stmt.Redirs))
	for _, r := range stmt.Redirs {
		d := redirectDescriptors(r)
		if !d.known {
			return nil, false
		}
		out = append(out, redirectTarget{redirect: r, fds: d.fds})
	}
	return out, true
}

func lastTargeting(targets []redirectTarget, fd int) (*syntax.Redirect, bool) {
	for _, t := range slices.Backward(targets) {
		if slices.Contains(t.fds, fd) {
			return t.redirect, true
		}
	}
	return nil, false
}

func checkPipedRedirections(p *pass, bin *syntax.BinaryCmd) {
	if !pipes(bin.Op) {
		return
	}
	receiver := leftmost(bin.Y)
	consumer := p.consumers.any(receiver, isConsumer)
	if targets, ok := determinableRedirects(receiver); ok && !consumer {
		if r, found := lastTargeting(targets, 0); found {
			p.report(2259, p.inputOverrideSpan(r), "This input redirection replaces the piped input, so the output of the previous command is discarded.")
		}
	}
	if call, ok := receiver.Cmd.(*syntax.CallExpr); ok && !consumer {
		p.checkPipedIntoNonReader(call)
	}
	sender := rightmost(bin.X)
	if bin.Op != syntax.Pipe || p.outputSubstitutions.any(sender, isOutputSubstitution) {
		return
	}
	if targets, ok := determinableRedirects(sender); ok {
		if r, found := lastTargeting(targets, 1); found {
			p.report(2260, operatorSpan(r), "This output redirection takes the output away from the pipe, so the next command reads nothing.")
		}
	}
}

func (sc *script) inputOverrideSpan(r *syntax.Redirect) textspan.Span {
	if parser.IsHeredoc(r.Op) {
		if span, ok := sc.span(r.Word); ok {
			return span
		}
	}
	return operatorSpan(r)
}

func operatorSpan(r *syntax.Redirect) textspan.Span {
	start := parser.Offset(r.OpPos)
	end := start + len(r.Op.String())
	if r.Op == syntax.RdrAll || r.Op == syntax.AppAll {
		start++
	}
	return textspan.Span{Start: start, End: end}
}

func checkCompetingRedirections(p *pass, stmt *syntax.Stmt) {
	if len(stmt.Redirs) < 2 {
		return
	}
	targets, ok := determinableRedirects(stmt)
	if !ok {
		return
	}
	users := map[int][]int{}
	for i, t := range targets {
		for _, fd := range t.fds {
			users[fd] = append(users[fd], i)
		}
	}
	for i, t := range targets {
		if fd, clash := sharedDescriptor(t, i, users); clash {
			p.report(2261, operatorSpan(t.redirect), "Several redirections compete for "+descriptorName(fd)+"; only the last one takes effect.")
		}
	}
}

// sharedDescriptor gives the descriptor which t shares with the earliest other
// redirection that has one in common with it. users lists the redirections of
// each descriptor in order.
func sharedDescriptor(t redirectTarget, self int, users map[int][]int) (int, bool) {
	earliest, shared := noWrite, 0
	for _, fd := range t.fds {
		other := users[fd][0]
		if other == self {
			if len(users[fd]) == 1 {
				continue
			}
			other = users[fd][1]
		}
		if other < earliest {
			earliest, shared = other, fd
		}
	}
	return shared, earliest != noWrite
}

func descriptorName(fd int) string {
	switch fd {
	case 0:
		return "stdin"
	case 1:
		return "stdout"
	case 2:
		return "stderr"
	}
	return "FD " + strconv.Itoa(fd)
}

func isConsumer(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.CmdSubst:
		return !n.TempFile && !n.ReplyVar
	case *syntax.ProcSubst:
		return n.Op == syntax.CmdIn
	}
	return false
}

func isOutputSubstitution(n syntax.Node) bool {
	ps, ok := n.(*syntax.ProcSubst)
	return ok && ps.Op == syntax.CmdOut
}

type nonReader struct {
	name string
	args []*syntax.Word
}

func (sc *script) nonReaderOf(call *syntax.CallExpr) (nonReader, bool) {
	command, ok := sc.resolved(call)
	if !ok || !command.literal {
		return nonReader{}, false
	}
	name := path.Base(command.name)
	if !nonReadingCommands[name] {
		return nonReader{}, false
	}
	return nonReader{name: name, args: command.args}, true
}

func (c nonReader) interactive() bool {
	if c.name != "cp" && c.name != "mv" && c.name != "rm" {
		return false
	}
	return parseOptions(c.name, c.args).Has("-i", "--interactive")
}

func (c nonReader) readsFileList() bool {
	return c.name == "du" && parseOptions(c.name, c.args).Has("--exclude-from", "--files0-from")
}

func (c nonReader) advice() string {
	if c.name == "echo" {
		return "did you mean cat?"
	}
	return "check for a wrong command, bad quoting or a missing xargs."
}

func (p *pass) checkPipedIntoNonReader(call *syntax.CallExpr) {
	c, ok := p.nonReaderOf(call)
	if !ok || c.interactive() || c.readsFileList() {
		return
	}
	p.reportNode(2216, call, c.name+" does not read standard input, so the piped data is ignored; "+c.advice())
}

func checkRedirectedInput(p *pass, stmt *syntax.Stmt) {
	if !slices.ContainsFunc(stmt.Redirs, readsIntoStdin) {
		return
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || p.consumers.any(call, isConsumer) {
		return
	}
	c, ok := p.nonReaderOf(call)
	if !ok || c.interactive() {
		return
	}
	p.reportNode(2217, call, c.name+" does not read standard input, so the redirected input is ignored; "+c.advice())
}

func readsIntoStdin(r *syntax.Redirect) bool {
	switch r.Op {
	case syntax.RdrIn, syntax.Hdoc, syntax.DashHdoc, syntax.HashHdoc, syntax.WordHdoc:
		return r.N == nil || r.N.Value == "0"
	}
	return false
}

func checkDiscardedSubstitution(p *pass, cs *syntax.CmdSubst) {
	if cs.ReplyVar || len(cs.Stmts) != 1 {
		return
	}
	stmt := cs.Stmts[0]
	if stmt.Negated || stmt.Background || stmt.Coprocess {
		return
	}
	if bin, ok := stmt.Cmd.(*syntax.BinaryCmd); ok && (bin.Op == syntax.AndStmt || bin.Op == syntax.OrStmt) {
		return
	}
	r, ok := stdoutDiversion(rightmost(stmt).Redirs)
	if !ok {
		return
	}
	p.reportNode(2327, cs, "This command substitution is always empty because the command's output is redirected elsewhere.")
	advice := "remove the redirection, or use tee to both save and capture the output."
	if r.Word != nil && r.Word.Lit() == "/dev/null" {
		advice = "remove the redirection to capture the output."
	}
	p.reportNode(2328, r, "This redirection takes the output away from the command substitution; "+advice)
}

func stdoutDiversion(redirs []*syntax.Redirect) (*syntax.Redirect, bool) {
	for _, r := range redirs {
		fromStdout := r.N == nil || r.N.Value == "1"
		switch r.Op {
		case syntax.DplOut:
			switch {
			case r.Word.Lit() == "1", r.N != nil && r.N.Value == "1":
				return nil, false
			case r.N == nil:
				return r, true
			}
		case syntax.RdrOut, syntax.AppOut:
			if fromStdout {
				return r, true
			}
		}
	}
	return nil, false
}

func checkRedirectSideEffects(p *pass, stmt *syntax.Stmt) {
	if len(stmt.Redirs) == 0 || p.dialect == dialect.Dash || p.dialect == dialect.Busybox {
		return
	}
	if call, ok := stmt.Cmd.(*syntax.CallExpr); !ok || len(call.Args) == 0 {
		return
	}
	for _, r := range stmt.Redirs {
		for _, part := range redirectParts(r) {
			if arith, ok := part.(*syntax.ArithmExp); ok {
				p.reportArithmeticModifications(arith.X)
			}
		}
	}
}

func redirectParts(r *syntax.Redirect) []syntax.WordPart {
	if r.Hdoc != nil {
		return r.Hdoc.Parts
	}
	if r.Word == nil {
		return nil
	}
	return flattenQuotes(r.Word.Parts)
}

func (p *pass) reportArithmeticModifications(expr syntax.ArithmExpr) {
	switch e := expr.(type) {
	case *syntax.UnaryArithm:
		if e.Op == syntax.Inc || e.Op == syntax.Dec {
			p.reportArithmeticModification(e.OpPos, e)
		}
	case *syntax.BinaryArithm:
		if parser.IsArithmeticAssignment(e.Op) {
			p.reportArithmeticModification(e.OpPos, e)
			return
		}
		p.reportArithmeticModifications(e.X)
		p.reportArithmeticModifications(e.Y)
	}
}

func (p *pass) reportArithmeticModification(op syntax.Pos, n syntax.Node) {
	span, ok := p.span(n)
	if !ok {
		return
	}
	span.Start = parser.Offset(op)
	p.report(2257, span, "This arithmetic modification happens in a redirection, which the shell may evaluate in a subshell or not at all; do it in a separate command.")
}
