package lint

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var misreadsFamily = family{
	codes: map[finding.Code]rule.Spec{
		1007: {Severity: finding.SeverityWarning, Summary: "A space after = ends the assignment, so the variable is set to empty for the next command only."},
		1008: {Severity: finding.SeverityError, Summary: "The shebang names an interpreter that is not a shell this linter recognises."},
		1010: {Severity: finding.SeverityWarning, Summary: "A keyword is read as a plain word because no ; or line break comes before it."},
		1037: {Severity: finding.SeverityError, Summary: "$ followed by several digits expands only the first digit as a positional parameter."},
		1064: {Severity: finding.SeverityError, Summary: "A function body is not a compound command."},
	},
	nodes: []nodeRule{
		onNode(checkSpaceAfterEquals),
		onNode(checkKeywordAsWord),
		onNode(checkKeywordDeclared),
		onNode(checkKeywordAfterTest),
		onNode(checkPositionalAboveNine),
		onNode(checkFunctionBody),
	},
	finish: []func(*pass){checkUnknownInterpreter, checkRejectedFunctionBody},
}

type closingKeyword struct {
	role  string
	opens func(syntax.Node) bool
}

var closingKeywords = map[string]closingKeyword{
	"do":   {role: "the start of a loop body", opens: isLoop},
	"done": {role: "the end of a loop", opens: isLoop},
	"then": {role: "the start of an if branch", opens: isIf},
	"fi":   {role: "the end of an if", opens: isIf},
	"esac": {role: "the end of a case", opens: isCase},
}

func isIf(n syntax.Node) bool {
	_, ok := n.(*syntax.IfClause)
	return ok
}

func isCase(n syntax.Node) bool {
	_, ok := n.(*syntax.CaseClause)
	return ok
}

func checkSpaceAfterEquals(p *pass, as *syntax.Assign) {
	if as.Naked || as.Value != nil || as.Array != nil || as.Name == nil || as.Name.Value == "IFS" {
		return
	}
	switch p.parent().(type) {
	case *syntax.CallExpr, *syntax.DeclClause:
	default:
		return
	}
	target := as.Name.End()
	if as.Index != nil {
		target = as.Index.End()
	}
	equals := strings.IndexByte(p.text[parser.Offset(target):], char.Equals)
	if equals < 0 {
		return
	}
	start := parser.Offset(target) + equals + 1
	end := start
	for end < len(p.text) {
		switch {
		case p.text[end] == char.Space || p.text[end] == char.Tab:
			end++
			continue
		case strings.HasPrefix(p.text[end:], "\\\n"):
			end += 2
			continue
		}
		break
	}
	if end == start || end == len(p.text) || strings.IndexByte("\n\r;&|)#", p.text[end]) >= 0 {
		return
	}
	name := p.text[parser.Offset(as.Pos()):start]
	p.report(1007, textspan.Span{Start: start, End: end}, "The space after "+name+" ends the assignment, so "+as.Name.Value+" is set to empty only for what follows; remove the space to assign the value, or write "+name+"'' if empty is intended.")
}

func checkKeywordAsWord(p *pass, lit *syntax.Lit) {
	keyword, ok := closingKeywords[lit.Value]
	if !ok {
		return
	}
	word, ok := p.enclosingShellWord()
	if !ok || len(word.Parts) != 1 {
		return
	}
	switch p.ancestor(1).(type) {
	case *syntax.CaseItem:
		if lit.Value != "esac" {
			return
		}
	case *syntax.WordIter:
		if lit.Value == "do" {
			return
		}
	}
	span, ok := p.span(lit)
	if !ok || p.spanText(span) != lit.Value {
		return
	}
	p.reportKeywordAsWord(span, lit.Value, keyword)
}

func checkKeywordDeclared(p *pass, as *syntax.Assign) {
	if !as.Naked || as.Name == nil {
		return
	}
	keyword, ok := closingKeywords[as.Name.Value]
	if _, declared := p.parent().(*syntax.DeclClause); !ok || !declared {
		return
	}
	if span, ok := p.span(as.Name); ok {
		p.reportKeywordAsWord(span, as.Name.Value, keyword)
	}
}

func checkKeywordAfterTest(p *pass, tc *syntax.TestClause) {
	if !tc.Right.IsValid() {
		return
	}
	start := parser.Offset(tc.Right) + len("]]")
	for start < len(p.text) && (p.text[start] == char.Space || p.text[start] == char.Tab) {
		start++
	}
	end := start
	for end < len(p.text) && char.Lower(p.text[end]) {
		end++
	}
	if keyword, ok := closingKeywords[p.text[start:end]]; ok {
		p.reportKeywordAsWord(textspan.Span{Start: start, End: end}, p.text[start:end], keyword)
	}
}

func (p *pass) reportKeywordAsWord(span textspan.Span, word string, keyword closingKeyword) {
	if !slices.ContainsFunc(p.stack, keyword.opens) {
		return
	}
	p.report(1010, span, "Here "+word+" is read as a plain word, not as "+keyword.role+"; put a ; or line break before it, or quote it if it is meant literally.")
}

func checkPositionalAboveNine(p *pass, pe *syntax.ParamExp) {
	if !pe.Short || !pe.Dollar.IsValid() || pe.Index != nil || pe.Param == nil || len(pe.Param.Value) != 1 || !char.Digit(pe.Param.Value[0]) {
		return
	}
	start, end := parser.Offset(pe.Dollar), parser.Offset(pe.Param.End())
	digits := end
	for digits < len(p.text) && char.Digit(p.text[digits]) {
		digits++
	}
	if digits == end {
		return
	}
	number := p.text[start+1 : digits]
	p.report(1037, textspan.Span{Start: start, End: digits}, "$"+number+" is $"+pe.Param.Value+" followed by the literal "+p.text[end:digits]+"; write ${"+number+"} for positional parameter "+number+".")
}

func checkFunctionBody(p *pass, fn *syntax.FuncDecl) {
	if fn.Name == nil || fn.Body == nil || p.dialect == dialect.Zsh || strings.HasSuffix(fn.Name.Value, "{") {
		return
	}
	if syntax.IsCompound(fn.Body.Cmd) && !fn.Body.Negated {
		return
	}
	span, ok := p.span(fn.Body)
	if !ok {
		return
	}
	p.reportFunctionBody(span.Start, fn.Name.Value)
}

// checkRejectedFunctionBody reports the bodies which the parser rejects. After
// `function f{` the braces are there, but the first one is part of the name.
func checkRejectedFunctionBody(p *pass) {
	for _, e := range p.tree.Errors {
		if e.Message == syntax.MsgFunctionBody && !strings.HasSuffix(strings.TrimRight(p.text[:e.Span.Start], " \t\n"), "{") {
			p.reportFunctionBody(e.Span.Start, "a function")
		}
	}
}

func (p *pass) reportFunctionBody(at int, function string) {
	p.report(1064, textspan.Span{Start: at, End: at}, "The body of "+function+" must be a compound command; wrap it in { ...; }.")
}

func checkUnknownInterpreter(p *pass) {
	if p.shellChosen {
		return
	}
	name, ok := dialect.Interpreter(p.text)
	if !ok {
		return
	}
	if _, known := dialect.FromInterpreter(name); known {
		return
	}
	first, _, _ := strings.Cut(p.text, "\n")
	p.report(1008, textspan.Span{Start: 0, End: len(first)}, "The shebang names "+name+", which is not a shell this linter recognises; add a directive such as # shellcheck shell=bash to choose the dialect.")
}
