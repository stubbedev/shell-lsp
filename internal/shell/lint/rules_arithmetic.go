package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var arithmeticFamily = family{
	codes: map[finding.Code]rule.Spec{
		2017: {Severity: finding.SeverityInfo, Bug: true, Summary: "Integer division truncates before a later multiplication, losing precision."},
		2079: {Severity: finding.SeverityError, Summary: "Shell arithmetic is integer only, so a decimal is not a valid number."},
	},
	nodes:  []nodeRule{onNode(checkDivisionBeforeMultiplication)},
	finish: []func(*pass){checkDecimalArithmetic},
}

func checkDivisionBeforeMultiplication(p *pass, mul *syntax.BinaryArithm) {
	if mul.Op != syntax.Mul || p.dialect == dialect.Ksh {
		return
	}
	div, ok := mul.X.(*syntax.BinaryArithm)
	if !ok || div.Op != syntax.Quo {
		return
	}
	divisor, okDivisor := p.span(div.Y)
	multiplier, okMultiplier := p.span(mul.Y)
	if !okDivisor || !okMultiplier || p.spanText(divisor) == p.spanText(multiplier) {
		return
	}
	p.report(2017, opAt(div.OpPos, "/").span, "Integer division truncates before the multiplication; multiply first, as in a * 100 / b, to keep precision.")
}

func checkDecimalArithmetic(p *pass) {
	if p.dialect == dialect.Ksh {
		return
	}
	e, ok := p.rootParseError()
	if !ok {
		return
	}
	if number, ok := p.decimalAt(e.Span.Start); ok {
		p.report(2079, number, "Shell arithmetic is integer only, so "+p.spanText(number)+" is not a valid number; use bc or awk for decimals.")
	}
}

func (sc *script) decimalAt(dot int) (textspan.Span, bool) {
	text := sc.text
	if dot >= len(text) || text[dot] != char.Dot {
		return textspan.Span{}, false
	}
	start := dot
	for start > 0 && char.Digit(text[start-1]) {
		start--
	}
	if start == dot || (start > 0 && char.NameChar(text[start-1])) || sc.indexesTextKeys(start) {
		return textspan.Span{}, false
	}
	end := dot + 1
	for end < len(text) && char.Digit(text[end]) {
		end++
	}
	return textspan.Span{Start: start, End: end}, true
}

func (sc *script) indexesTextKeys(number int) bool {
	if number == 0 || sc.text[number-1] != char.LeftBracket {
		return false
	}
	nameEnd := number - 1
	nameStart := nameEnd
	for nameStart > 0 && char.NameChar(sc.text[nameStart-1]) {
		nameStart--
	}
	if strings.HasSuffix(sc.text[:nameStart], "${") {
		return true
	}
	name := sc.text[nameStart:nameEnd]
	return parser.IsName(name) && sc.tree.VisibleAttrs(name, sc.tree.ScopeAt(nameStart)).Has(parser.AttrAssoc)
}
