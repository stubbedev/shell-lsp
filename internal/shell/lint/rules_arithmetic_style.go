package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

var arithmeticStyleFamily = family{
	codes: map[finding.Code]rule.Spec{
		2004: {Severity: finding.SeverityStyle, Summary: "The $ on a variable inside arithmetic is unnecessary."},
		2007: {Severity: finding.SeverityStyle, Tag: finding.TagDeprecated, Summary: "$[ ] is an obsolete arithmetic form."},
		2080: {Severity: finding.SeverityError, Summary: "A leading 0 makes a number octal, where 8 and 9 are not valid digits."},
	},
	nodes: []nodeRule{
		onNode(checkArithmeticDollar),
		onNode(checkBracketArithmetic),
		onNode(checkOctalLiteral),
	},
}

const dollarExemptChars = "/.:#%?*@$-!+=^,"

func checkArithmeticDollar(p *pass, pe *syntax.ParamExp) {
	if !pe.Dollar.IsValid() {
		return
	}
	word, ok := p.parent().(*syntax.Word)
	if !ok || len(word.Parts) != 1 || readsCharCode(p.ancestor(1)) || !isArithmeticOperandOf(p.ancestor(1), word) || !p.inArithmetic(p.stack[:len(p.stack)-1]) {
		return
	}
	span, ok := p.span(pe)
	if !ok {
		return
	}
	text := p.spanText(span)
	inner := strings.TrimPrefix(text, "$")
	if !pe.Short {
		inner = strings.TrimSuffix(strings.TrimPrefix(inner, "{"), "}")
	}
	if inner == "" || strings.ContainsAny(inner, dollarExemptChars) || parser.IsDigits(inner[:1]) {
		return
	}
	p.report(2004, span, "Arithmetic already expands variable names, so the $ in "+text+" is unnecessary; write "+inner+" instead.",
		finding.ReviewFix("Write "+inner, textedit.Edit{Start: span.Start, End: span.End, NewText: inner}))
}

// readsCharCode reports whether n is the # or ## of zsh, which applies to the
// text its operand expands to, so that ##$c is not ##c.
func readsCharCode(n syntax.Node) bool {
	unary, ok := n.(*syntax.UnaryArithm)
	return ok && (unary.Op == syntax.CharCode || unary.Op == syntax.LitCharCode)
}

func (sc *script) inArithmetic(path []syntax.Node) bool {
	return sc.arithmetic.along(path, sc.opensArithmetic)
}

func (sc *script) opensArithmetic(outer bool, path []syntax.Node) bool {
	switch n := above(path, 0).(type) {
	case *syntax.LetClause, *syntax.CallExpr:
		return false
	case *syntax.ParamExp:
		if n.Dollar.IsValid() || n.Param != nil && n.Index != nil && sc.associativeArray(n.Param.Value) {
			return false
		}
	case *syntax.Assign:
		return n.Name == nil || !sc.associativeArray(n.Name.Value)
	case *syntax.ArithmCmd, *syntax.ArithmExp, *syntax.CStyleLoop:
		return true
	}
	return outer
}

func checkBracketArithmetic(p *pass, exp *syntax.ArithmExp) {
	if !exp.Bracket {
		return
	}
	span, ok := p.span(exp)
	if !ok {
		return
	}
	var fixes []finding.Fix
	if strings.HasPrefix(p.text[span.Start:], "$[") && strings.HasSuffix(p.text[:span.End], "]") {
		fixes = append(fixes, finding.SafeFix("Rewrite as $(( ))", textedit.Edit{Start: span.Start, End: span.Start + len("$["), NewText: "$(("}, textedit.Edit{Start: span.End - 1, End: span.End, NewText: "))"}))
	}
	p.report(2007, span, "$[ ] is an obsolete arithmetic form; use $(( )) instead.", fixes...)
}

func checkOctalLiteral(p *pass, word *syntax.Word) {
	if !parser.IsArithmetic(p.parent()) {
		return
	}
	lit := word.Lit()
	digits := strings.TrimLeft(strings.TrimPrefix(lit, "0"), "01234567")
	if !strings.HasPrefix(lit, "0") || digits == "" || (digits[0] != '8' && digits[0] != '9') {
		return
	}
	if span, ok := p.span(word); ok {
		p.report(2080, span, "A leading 0 makes "+lit+" an octal number, where "+digits[:1]+" is not a valid digit; drop the leading zeros or write 10#"+lit+".")
	}
}
