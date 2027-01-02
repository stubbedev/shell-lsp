package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var constructsFamily = family{
	codes: map[finding.Code]rule.Spec{
		2111: {Severity: finding.SeverityError, Summary: "ksh does not accept both the function keyword and () in one definition."},
		2112: {Severity: finding.SeverityWarning, Summary: "The function keyword is not POSIX."},
		2113: {Severity: finding.SeverityWarning, Summary: "The function keyword is not POSIX."},
		2118: {Severity: finding.SeverityError, Summary: "ksh reads |& as starting a coprocess, not as a pipe of stdout and stderr."},
		2127: {Severity: finding.SeverityError, Summary: "A construct is used that only bash or ksh supports."},
	},
	nodes: []nodeRule{onNodes(checkShellConstructs, &syntax.FuncDecl{}, &syntax.Stmt{}, &syntax.CaseClause{}, &syntax.CmdSubst{})},
}

func checkShellConstructs(p *pass, n syntax.Node) {
	switch n := n.(type) {
	case *syntax.FuncDecl:
		p.checkFunctionKeyword(n)
	case *syntax.Stmt:
		p.checkKshPipeStderr(n)
	case *syntax.CaseClause:
		p.checkCaseTerminators(n)
	case *syntax.CmdSubst:
		if (n.TempFile || n.ReplyVar) && strictShells.Has(p.dialect) {
			if span, ok := p.span(n); ok {
				p.report(2127, span, "${ cmd; } command substitution needs bash or ksh; use $(cmd) or a bash or ksh shebang.")
			}
		}
	}
}

func (p *pass) checkFunctionKeyword(fn *syntax.FuncDecl) {
	if !fn.RsrvWord {
		return
	}
	span, ok := p.span(fn)
	if !ok {
		return
	}
	switch {
	case p.dialect == dialect.Ksh && fn.Parens:
		p.report(2111, span, "ksh does not accept both the function keyword and (); use either 'function name' or 'name()'.")
	case strictShells.Has(p.dialect) && fn.Parens:
		p.report(2112, span, "The function keyword is not POSIX; drop it and keep 'name()'.", finding.SafeFix("Drop the function keyword", FunctionKeywordRemoval(fn)...))
	case strictShells.Has(p.dialect):
		p.report(2113, span, "The function keyword is not POSIX; write 'name()' instead.", finding.SafeFix("Write "+fn.Name.Value+"()", FunctionKeywordRemoval(fn)...))
	}
}

func FunctionKeywordRemoval(fn *syntax.FuncDecl) []textedit.Edit {
	edits := []textedit.Edit{{Start: parser.Offset(fn.Position), End: parser.Offset(fn.Name.ValuePos)}}
	if !fn.Parens {
		end := parser.Offset(fn.Name.ValueEnd)
		edits = append(edits, textedit.Edit{Start: end, End: end, NewText: "()"})
	}
	return edits
}

func (p *pass) checkKshPipeStderr(stmt *syntax.Stmt) {
	if p.dialect != dialect.Ksh || !stmt.Coprocess || stmt.Cmd == nil {
		return
	}
	end := parser.Offset(stmt.Cmd.End())
	rest := p.text[end:]
	at := end + len(rest) - len(strings.TrimLeft(rest, " \t"))
	if !strings.HasPrefix(p.text[at:], "|&") {
		return
	}
	line, _, _ := strings.Cut(p.text[at+2:], "\n")
	if next := strings.TrimSpace(line); next == "" || strings.HasPrefix(next, "#") {
		return
	}
	p.report(2118, textspan.Span{Start: at, End: at + 2}, "ksh reads |& as starting a coprocess, not as a pipe of stdout and stderr; use 2>&1 |.")
}

func (p *pass) checkCaseTerminators(c *syntax.CaseClause) {
	resume, falls := false, false
	for _, item := range c.Items {
		resume = resume || item.Op == syntax.Resume
		falls = falls || item.Op == syntax.Fallthrough
	}
	span, ok := p.span(c)
	if !ok {
		return
	}
	switch {
	case resume && strictShells.Has(p.dialect):
		p.report(2127, span, "The ;;& case terminator needs bash; use a bash shebang or restructure the branches.")
	case falls && strictShells.Has(p.dialect):
		p.report(2127, span, "The ;& case terminator needs bash or ksh; use a bash or ksh shebang or restructure the branches.")
	}
}
