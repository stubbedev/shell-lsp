package lint

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var elevationFamily = family{
	codes: map[finding.Code]rule.Spec{
		2024: {Severity: finding.SeverityWarning, Summary: "sudo or doas does not apply to a redirection, which the shell opens with the caller's permissions."},
		2029: {Severity: finding.SeverityInfo, Bug: true, Summary: "An expansion in an ssh command runs on the client, not on the server."},
		2117: {Severity: finding.SeverityInfo, Bug: true, Summary: "su starts an interactive shell, so the rest of the script waits until it exits."},
		2232: {Severity: finding.SeverityWarning, Summary: "sudo or doas is given a shell builtin, which has no program to run."},
	},
	commands: []commandRule{
		{match: matchBase, names: elevationCommands, check: checkElevatedRedirection},
		{match: matchBase, names: elevationCommands, check: checkElevatedBuiltin},
		{match: matchBase, names: []string{"su"}, check: checkInteractiveSu},
		{match: matchBase, names: []string{"ssh"}, check: checkSSHExpansion},
	},
}

var elevationCommands = []string{"sudo", "doas", "run0"}

func checkElevatedRedirection(p *pass, c command) {
	stmt, ok := p.parent().(*syntax.Stmt)
	if !ok {
		return
	}
	for _, r := range stmt.Redirs {
		if r.N != nil || r.Word == nil || parser.LiteralIs(r.Word, "/dev/null") {
			continue
		}
		severity, advice := specOf(2024).Severity, ""
		switch r.Op {
		case syntax.RdrIn:
			severity, advice = finding.SeverityInfo, "read the file with '"+c.name+" cat file |' instead."
		case syntax.RdrOut, syntax.RdrAll:
			advice = "write through '| " + c.name + " tee file >/dev/null' instead."
		case syntax.AppOut, syntax.AppAll:
			advice = "append through '| " + c.name + " tee -a file >/dev/null' instead."
		default:
			continue
		}
		at := parser.Offset(r.OpPos)
		p.reportWithSeverity(2024, severity, textspan.Span{Start: at, End: at + len(r.Op.String())},
			c.name+" does not apply to this redirection; the shell opens the file with your own permissions. To "+advice)
	}
}

var (
	runsNothingDirectly = map[string][]string{
		"sudo": {"-i", "--login", "-s", "--shell", "-e", "--edit", "-l", "--list"},
		"doas": {"-s", "-C"},
		"run0": {"-i", "--via-shell"},
	}
	unelevatableNames = setOf("cd", "command", "declare", "eval", "exec", "exit", "export", "hash", "history", "local", "popd",
		"pushd", "read", "readonly", "return", "set", "source", "trap", "type", "typeset", "ulimit", "umask", "unset", "wait")
)

func checkElevatedBuiltin(p *pass, c command) {
	parsed := c.options()
	if !parsed.Complete || len(parsed.Operands) == 0 || parsed.Has(runsNothingDirectly[path.Base(c.name)]...) {
		return
	}
	if builtin, ok := parser.Literal(parsed.Operands[0]); ok && unelevatableNames[builtin] {
		p.reportNode(2232, c.call, c.name+" runs programs, but "+builtin+" is a shell builtin with no program to run; use "+c.name+" sh -c '...' if it must run elevated.")
	}
}

func checkInteractiveSu(p *pass, c command) {
	if len(c.args) > 1 {
		return
	}
	if p.redirected.along(p.stack, redirects) {
		return
	}
	p.reportNode(2117, c.call, "su starts an interactive shell and the rest of the script continues only after it exits; use su -c or sudo to run commands as another user.")
}

// redirects tells whether a node is part of a pipeline or below a redirection.
func redirects(outer bool, path []syntax.Node) bool {
	switch n := above(path, 0).(type) {
	case *syntax.BinaryCmd:
		return outer || pipes(n.Op)
	case *syntax.Stmt:
		return outer || len(n.Redirs) > 0
	}
	return outer
}

func (sc *script) localToSourcedFunction(part syntax.WordPart) bool {
	pe, ok := part.(*syntax.ParamExp)
	if !ok || pe.Param == nil || !sc.inSourcedFragment(part) {
		return false
	}
	decl := sc.enclosing[*syntax.FuncDecl]()
	if decl == nil {
		return false
	}
	body, spanned := sc.span(decl)
	return spanned && sc.declaresLocal(body, pe.Param.Value)
}

func (sc *script) declaresLocal(body textspan.Span, name string) bool {
	if sc.localsAt == nil {
		sc.localsAt = map[string][]int{}
		for i := range sc.tree.Definitions {
			if def := &sc.tree.Definitions[i]; def.Local {
				sc.localsAt[def.Name] = append(sc.localsAt[def.Name], def.NameSpan.Start)
			}
		}
		for _, starts := range sc.localsAt {
			slices.Sort(starts)
		}
	}
	starts := sc.localsAt[name]
	i, _ := slices.BinarySearch(starts, body.Start)
	return i < len(starts) && starts[i]+len(name) <= body.End
}

func checkSSHExpansion(p *pass, c command) {
	if len(c.args) < 2 {
		return
	}
	for _, arg := range c.args {
		if text, _ := parser.Text(arg, "_"); strings.HasPrefix(text, "-") {
			return
		}
	}
	last := c.args[len(c.args)-1]
	if len(last.Parts) != 1 {
		return
	}
	dq, ok := last.Parts[0].(*syntax.DblQuoted)
	if !ok {
		return
	}
	for _, part := range dq.Parts {
		if isExpansion(part) && !p.localToSourcedFunction(part) {
			p.reportNode(2029, part, "This expands on the client before ssh sends the command; escape it or single-quote the command to expand it on the server.")
			return
		}
	}
}
