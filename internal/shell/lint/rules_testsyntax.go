package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var testSyntaxFamily = family{
	codes: map[finding.Code]rule.Spec{
		1076: {Severity: finding.SeverityError, Summary: "[ ] does not evaluate arithmetic, so an operator there is part of a word."},
		1080: {Severity: finding.SeverityError, Summary: "A [ test continues on the next line without a backslash before the line break."},
		1100: {Severity: finding.SeverityError, Summary: "A Unicode dash is used where a hyphen-minus test operator was meant."},
		1108: {Severity: finding.SeverityError, Summary: "A test operator glued to its operand is part of the word, not a comparison."},
		1139: {Severity: finding.SeverityError, Summary: "-a or -o joins test commands outside [ ], where it is just another word."},
		1140: {Severity: finding.SeverityError, Summary: "Words after the closing ] become arguments of the test."},
	},
	nodes: []nodeRule{onNode(checkTestCommandSyntax)},
}

var (
	testBinaryOperators = setOf(testBinarySpellings...)
	testConnectives     = setOf("!", "(", ")", `\(`, `\)`, testAnd, testOr)
	testConjunctions    = []struct{ prefix, replacement string }{{testOr, "||"}, {testAnd, "&&"}, {"or", "||"}, {"and", "&&"}}
)

func checkTestCommandSyntax(p *pass, call *syntax.CallExpr) {
	test, ok := testCommandOf(call)
	if !ok {
		return
	}
	args := test.args
	if closing := closingBracket(args); test.style == singleBracket && closing >= 0 {
		p.checkAfterClosingBracket(args[closing+1:])
		args = args[:closing]
	} else if test.unterminated {
		p.checkUnclosedBracket(call)
	}
	for i, arg := range args {
		p.checkTestArgument(args, i, arg)
	}
}

func closingBracket(args []*syntax.Word) int {
	for i, arg := range args {
		if arg.Lit() == "]" {
			return i
		}
	}
	return -1
}

func (p *pass) checkAfterClosingBracket(extra []*syntax.Word) {
	if len(extra) == 0 {
		return
	}
	span, ok := p.span(extra[0])
	if !ok {
		return
	}
	text := p.spanText(span)
	for _, c := range testConjunctions {
		if strings.HasPrefix(text, c.prefix) {
			p.report(1139, textspan.Span{Start: span.Start, End: span.Start + len(c.prefix)}, "Join test commands with "+c.replacement+", not "+c.prefix+"; outside [ ] it is just another word.")
			return
		}
	}
	p.report(1140, textspan.Span{Start: span.Start, End: span.Start}, "These words follow the closing ] and become arguments of the test; add && or || or a line break before them.")
}

func (p *pass) checkUnclosedBracket(call *syntax.CallExpr) {
	end := parser.Offset(call.End())
	rest := strings.TrimLeft(p.text[end:], " \t")
	if !strings.HasPrefix(rest, "\n") {
		return
	}
	at := len(p.text) - len(rest)
	p.report(1080, textspan.Span{Start: at, End: at + 1}, "A [ test cannot continue on the next line without a backslash before the line break; add one or close the test with ] on this line.")
}

func (p *pass) checkTestArgument(args []*syntax.Word, i int, arg *syntax.Word) {
	span, ok := p.span(arg)
	if !ok {
		return
	}
	lit := arg.Lit()
	if startsArithmetic(arg) && i > 0 && isTestOperand(args[i-1]) {
		p.report(1076, textspan.Span{Start: span.Start, End: span.Start + 1}, "[ ] does not do arithmetic, so "+p.text[span.Start:span.Start+1]+" is just part of a word here; compute the value with $(( )) instead.")
		return
	}
	if size := leadingUnicodeDash(lit); size > 0 && size < len(lit) && char.Letter(lit[size]) {
		p.report(1100, textspan.Span{Start: span.Start, End: span.Start + size}, "This is a Unicode dash, not a hyphen-minus; retype it as - so the test operator is recognised.")
		return
	}
	operandBefore := i == 0 || !testBinaryOperators[args[i-1].Lit()]
	operandAfter := i+1 < len(args) && !testBinaryOperators[args[i+1].Lit()]
	if operandBefore && operandAfter {
		p.checkGluedOperator(arg)
	}
}

func startsArithmetic(w *syntax.Word) bool {
	lit, ok := w.Parts[0].(*syntax.Lit)
	if !ok || lit.Value == "" {
		return false
	}
	return strings.IndexByte("+*/%", lit.Value[0]) >= 0 || (lit.Value == "-" && len(w.Parts) == 1)
}

func isTestOperand(w *syntax.Word) bool {
	lit := w.Lit()
	if testBinaryOperators[lit] || testConnectives[lit] || strings.HasPrefix(lit, "!-") {
		return false
	}
	return !strings.HasPrefix(lit, "-") || len(lit) == 1
}

func (p *pass) checkGluedOperator(arg *syntax.Word) {
	last, ok := arg.Parts[len(arg.Parts)-1].(*syntax.Lit)
	if !ok || testBinaryOperators[arg.Lit()] || testConnectives[arg.Lit()] {
		return
	}
	for _, op := range testBinarySpellings {
		before, found := strings.CutSuffix(last.Value, op)
		if !found {
			continue
		}
		if len(arg.Parts) == 1 && (before == "" || !char.NameChar(before[len(before)-1])) {
			return
		}
		if span, ok := p.span(last); ok {
			p.report(1108, span, "Put spaces around "+op+"; glued to its operand it is part of the word, not a comparison.")
		}
		return
	}
}
