package lint

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var comparisonsFamily = family{
	codes: map[finding.Code]rule.Spec{
		2049: {Severity: finding.SeverityWarning, Summary: "=~ is given a glob, but it takes a regex."},
		2050: {Severity: finding.SeverityWarning, Summary: "Both sides of a comparison are constant, so the test always has the same result."},
		2070: {Severity: finding.SeverityError, Summary: "-n with an unquoted operand inside [ ] is true even when the value is empty."},
		2071: {Severity: finding.SeverityError, Summary: "A string comparison operator is used to compare numbers."},
		2072: {Severity: finding.SeverityError, Summary: "Shell tests compare integers only, not decimals."},
		2073: {Severity: finding.SeverityError, Summary: "An unescaped < or > inside [ ] is a redirection, not a comparison."},
		2074: {Severity: finding.SeverityError, Summary: "=~ is used inside [ ], which has no regex matching."},
		2075: {Severity: finding.SeverityError, Summary: "< or > is escaped or quoted inside [[ ]], where it must not be."},
		2076: {Severity: finding.SeverityWarning, Summary: "A quoted right-hand side of =~ is matched literally instead of as a regex."},
		2077: {Severity: finding.SeverityError, Summary: "A comparison without spaces around its operator only tests that the word is non-empty."},
		2078: {Severity: finding.SeverityError, Summary: "A test of a constant string is always true."},
		2107: {Severity: finding.SeverityError, Summary: "&& is used inside [ ], where it cannot combine tests."},
		2108: {Severity: finding.SeverityError, Summary: "-a does not combine tests inside [[ ]]."},
		2109: {Severity: finding.SeverityError, Summary: "|| is used inside [ ], where it cannot combine tests."},
		2110: {Severity: finding.SeverityError, Summary: "-o does not combine tests inside [[ ]]."},
		2122: {Severity: finding.SeverityError, Summary: "<= and >= are not test operators."},
		2157: {Severity: finding.SeverityError, Summary: "A test operand always contains literal text, so the test always has the same result."},
		2158: {Severity: finding.SeverityError, Summary: "[ false ] only tests that the string false is non-empty, so it is always true."},
		2159: {Severity: finding.SeverityError, Summary: "[ 0 ] only tests that the string 0 is non-empty, so it is always true."},
		2160: {Severity: finding.SeverityStyle, Summary: "[ true ] does the same as running true."},
		2161: {Severity: finding.SeverityStyle, Summary: "[ 1 ] is always true."},
		2166: {Severity: finding.SeverityWarning, Summary: "-a or -o inside [ ] is ambiguous and obsolescent."},
		2170: {Severity: finding.SeverityError, Summary: "A numeric comparison operator is given an operand that is not a number."},
		2193: {Severity: finding.SeverityWarning, Summary: "No string can match both sides of a comparison, so it never succeeds."},
		2309: {Severity: finding.SeverityWarning, Summary: "A numeric operator inside [[ ]] evaluates its operand as arithmetic."},
	},
	nodes: []nodeRule{
		onNodes(checkComparisons, &syntax.CallExpr{}, &syntax.TestClause{}),
		onNode(checkSplitBracket),
	},
	finish: []func(*pass){checkRejectedTestOperators},
}

type testOp struct {
	name       string
	span       textspan.Span
	redirected bool
}

func opAt(pos syntax.Pos, name string) testOp {
	return testOp{name: name, span: posSpan(pos, len(name))}
}

func checkComparisons(p *pass, n syntax.Node) {
	cmd, ok := n.(syntax.Command)
	if !ok {
		return
	}
	t, ok := testCommandOf(cmd)
	if !ok || !t.bracketed() || t.unterminated {
		return
	}
	double := t.style == doubleBracket
	if !double {
		if orderings := p.bracketOrderings(t); len(orderings) > 0 {
			for _, o := range orderings {
				p.checkComparison(false, o.op, o.x, o.y)
			}
			return
		}
	}
	if t.malformed() {
		return
	}
	walkTest(t.expr, func(e syntax.TestExpr, _ *syntax.UnaryTest) { p.checkTestNode(t, e) })
}

type ordering struct {
	op   testOp
	x, y *syntax.Word
}

func (sc *script) bracketOrderings(t testCommand) []ordering {
	var out []ordering
	for _, o := range t.opaque {
		if testOperators[o.name].kind != inclusiveOrderTest {
			continue
		}
		if span, ok := sc.span(o.op); ok {
			out = append(out, ordering{op: testOp{name: o.name, span: span}, x: o.x, y: o.y})
		}
	}
	stmt, ok := sc.parent().(*syntax.Stmt)
	call, isCall := t.node.(*syntax.CallExpr)
	if !ok || !isCall || stmt.Cmd != t.node {
		return out
	}
	for _, r := range stmt.Redirs {
		if !isComparisonRedirect(r) || !isWithin(call, r) {
			continue
		}
		if o, ok := redirectedOrdering(t.args, r); ok {
			out = append(out, o)
		}
	}
	return out
}

func redirectedOrdering(args []*syntax.Word, r *syntax.Redirect) (ordering, bool) {
	op := opAt(r.OpPos, r.Op.String())
	op.redirected = true
	at := parser.Offset(r.OpPos)
	var x, y *syntax.Word
	for _, a := range args {
		switch {
		case parser.Offset(a.End()) <= at:
			x = a
		case y == nil && parser.Offset(a.Pos()) > parser.Offset(r.Word.End()):
			y = a
		}
	}
	if parser.LiteralIs(r.Word, "=") && parser.Offset(r.Word.Pos()) == op.span.End {
		op.name += "="
		op.span.End++
	} else {
		y = r.Word
	}
	return ordering{op: op, x: x, y: y}, x != nil && y != nil
}

func (p *pass) checkTestNode(t testCommand, e syntax.TestExpr) {
	double := t.style == doubleBracket
	switch e := e.(type) {
	case *syntax.Word:
		p.recordEmptinessTest(e)
		if !qualifiedGlob(e, !double) {
			p.checkNullaryTest(e)
		}
	case *syntax.UnaryTest:
		operand, ok := e.X.(*syntax.Word)
		if !ok {
			return
		}
		if e.Op == syntax.TsNempStr || e.Op == syntax.TsEmpStr {
			p.recordEmptinessTest(operand)
		}
		p.checkUnaryTest(double, opAt(e.OpPos, e.Op.String()), operand)
	case *syntax.BinaryTest:
		if e.Op == syntax.AndTest || e.Op == syntax.OrTest {
			if !double {
				p.checkLogicalTest(t, posSpan(e.OpPos, 2), e.Op)
			}
			return
		}
		x, xok := e.X.(*syntax.Word)
		y, yok := e.Y.(*syntax.Word)
		if xok && yok {
			p.checkComparison(double, opAt(e.OpPos, e.Op.String()), x, y)
		}
	}
}

func (p *pass) checkLogicalTest(t testCommand, at textspan.Span, op syntax.BinTestOperator) {
	if op == syntax.AndTest {
		p.report(2166, at, "-a inside [ ] is ambiguous and obsolescent; write [ p ] && [ q ] instead.", p.splitTestFixes(t)...)
		return
	}
	p.report(2166, at, "-o inside [ ] is ambiguous and obsolescent; write [ p ] || [ q ] instead.", p.splitTestFixes(t)...)
}

type testSplit struct {
	test  syntax.Command
	fixes []finding.Fix
}

func (p *pass) splitTestFixes(t testCommand) []finding.Fix {
	if p.lastSplit.test != t.node {
		p.lastSplit = testSplit{test: t.node, fixes: p.splitTestFix(t)}
	}
	return p.lastSplit.fixes
}

func (sc *script) splitTestFix(t testCommand) []finding.Fix {
	root, ok := t.expr.(*syntax.BinaryTest)
	if !ok || t.malformed() || !sc.standsAlone(t.node) {
		return nil
	}
	operands, ok := connectiveOperands(nil, root, root.Op)
	if !ok {
		return nil
	}
	span, ok := sc.span(t.node)
	if !ok {
		return nil
	}
	joiner := " && "
	if root.Op == syntax.OrTest {
		joiner = " || "
	}
	tests := make([]string, len(operands))
	safety := finding.Safe
	for i, operand := range operands {
		s, ok := sc.span(operand)
		if !ok {
			return nil
		}
		tests[i] = "[ " + sc.spanText(s) + " ]"
		walkTest(operand, func(e syntax.TestExpr, _ *syntax.UnaryTest) {
			if mayVanish(e) {
				safety = finding.Review
			}
		})
		syntax.Walk(operand, func(n syntax.Node) bool {
			if w, ok := n.(*syntax.Word); ok && mayVanish(w) {
				safety = finding.Review
			}
			return true
		})
	}
	return []finding.Fix{{Title: "Split into" + joiner + "joined tests", Safety: safety, Edits: []textedit.Edit{{Start: span.Start, End: span.End, NewText: strings.Join(tests, joiner)}}}}
}

func connectiveOperands(into []syntax.TestExpr, e syntax.TestExpr, op syntax.BinTestOperator) ([]syntax.TestExpr, bool) {
	switch e := e.(type) {
	case *syntax.ParenTest:
		return nil, false
	case *syntax.BinaryTest:
		if e.Op != syntax.AndTest && e.Op != syntax.OrTest {
			break
		}
		if e.Op != op {
			return nil, false
		}
		left, ok := connectiveOperands(into, e.X, op)
		if !ok {
			return nil, false
		}
		return connectiveOperands(left, e.Y, op)
	}
	return append(into, e), true
}

func (sc *script) standsAlone(cmd syntax.Command) bool {
	stmt, ok := sc.parent().(*syntax.Stmt)
	if !ok || stmt.Cmd != cmd || stmt.Negated || stmt.Background || stmt.Coprocess || len(stmt.Redirs) > 0 {
		return false
	}
	bin, ok := sc.ancestor(1).(*syntax.BinaryCmd)
	return !ok || (bin.X == stmt && (bin.Op == syntax.AndStmt || bin.Op == syntax.OrStmt))
}

var constantTestCodes = map[string]finding.Code{"false": 2158, "0": 2159, "true": 2160, "1": 2161}

func (p *pass) checkNullaryTest(w *syntax.Word) {
	span, ok := p.span(w)
	if !ok {
		return
	}
	if lit, ok := parser.Literal(w); ok && isUnaryTestOperator(lit) {
		return
	}
	if p.isConstantWord(w, false) {
		text, _ := parser.Literal(w)
		switch code := constantTestCodes[text]; code {
		case 2158, 2159:
			p.report(code, span, "[ "+text+" ] only tests that the string \""+text+"\" is non-empty, so it is always true; run the "+text+" command without brackets, or compare explicitly.")
		case 2160:
			p.report(code, span, "[ true ] is the same as running true; drop the brackets.")
		case 2161:
			p.report(code, span, "[ 1 ] is always true; write true instead.")
		default:
			p.report(2078, span, "This test only checks that the constant string "+strings.TrimSpace(p.spanText(span))+" is non-empty, so it is always true; did you mean to expand a variable or run a command?")
		}
		return
	}
	if at, ok := p.equalsWithoutSpaces(w); ok {
		p.report(2077, at, "A comparison needs spaces around its operator; as one word this only tests that the string is non-empty.", p.spaceOperatorFix(w, at)...)
		return
	}
	if at, ok := p.firstLiteralText(w); ok {
		p.report(2157, at, "This word always contains the literal text here, so the implicit non-empty test is always true; did you mean to compare it with something?")
	}
}

func (sc *script) spaceOperatorFix(w *syntax.Word, at textspan.Span) []finding.Fix {
	word, ok := sc.span(w)
	if !ok {
		return nil
	}
	start, op := at.Start, "="
	switch {
	case start > word.Start && sc.text[start-1] == char.Bang:
		start, op = start-1, "!="
	case strings.HasPrefix(sc.text[start:], "=="):
		op = "=="
	}
	end := start + len(op)
	if start <= word.Start || end >= word.End || sc.text[start:end] != op || strings.ContainsAny(sc.spanText(word), `"'\\`) {
		return nil
	}
	return []finding.Fix{finding.ReviewFix("Put spaces around "+op, textedit.Edit{Start: start, End: end, NewText: " " + op + " "})}
}

func (sc *script) equalsWithoutSpaces(w *syntax.Word) (textspan.Span, bool) {
	for _, part := range w.Parts {
		var text string
		switch part := part.(type) {
		case *syntax.Lit:
			text = part.Value
		case *syntax.SglQuoted:
			text = part.Value
		case *syntax.DblQuoted:
			text = literalText(&syntax.Word{Parts: []syntax.WordPart{part}})
		}
		eq := strings.IndexByte(text, char.Equals)
		if eq < 0 {
			continue
		}
		span, ok := sc.span(part)
		if !ok {
			return textspan.Span{}, false
		}
		if _, isLit := part.(*syntax.Lit); isLit {
			span.Start += strings.LastIndexByte(text[:eq], char.Bang) + 1
		}
		return span, true
	}
	return textspan.Span{}, false
}

func (sc *script) firstLiteralText(w *syntax.Word) (textspan.Span, bool) {
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			if sc.tree.Unexpandable(part) {
				continue
			}
			if runs := literalRuns(part.Value); len(runs) > 0 {
				return sc.within(part, runs[0])
			}
		case *syntax.SglQuoted:
			if part.Value != "" {
				return sc.span(part)
			}
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); ok && lit.Value != "" && !sc.tree.Unexpandable(lit) {
					return sc.span(lit)
				}
			}
		}
	}
	return textspan.Span{}, false
}

func (sc *script) within(lit *syntax.Lit, run textspan.Span) (textspan.Span, bool) {
	span, ok := sc.span(lit)
	return textspan.Span{Start: span.Start + run.Start, End: span.Start + run.End}, ok
}

func literalRuns(value string) []textspan.Span {
	var runs []textspan.Span
	start := 0
	cut := func(from, to int) {
		if from > start {
			runs = append(runs, textspan.Span{Start: start, End: from})
		}
		start = to
	}
	brackets, braces := bracketsOf(value), braceExpansionsOf(value)
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case char.Backslash:
			i++
		case char.Asterisk, char.Question:
			cut(i, i+1)
		case char.LeftBracket:
			if end, ok := brackets.endAt(i); ok {
				cut(i, end)
				i = end - 1
			}
		case char.LeftBrace:
			if end, ok := braces.endAt(i); ok {
				cut(i, end)
				i = end - 1
			}
		}
	}
	cut(len(value), len(value))
	return runs
}

func braceExpansionsOf(value string) groupCursor {
	if strings.IndexByte(value, char.LeftBrace) < 0 {
		return groupCursor{}
	}
	var groups []textspan.Span
	var open []int
	separator, escaped := -1, false
	for i := range len(value) {
		if value[i] == char.Comma || strings.HasPrefix(value[i:], "..") {
			separator = i
		}
		if escaped {
			escaped = false
			continue
		}
		switch value[i] {
		case char.Backslash:
			escaped = true
		case char.LeftBrace:
			open = append(open, len(groups))
			groups = append(groups, textspan.Span{Start: i})
		case char.RightBrace:
			if len(open) == 0 {
				continue
			}
			group := &groups[open[len(open)-1]]
			open = open[:len(open)-1]
			if separator > group.Start {
				group.End = i + 1
			}
		}
	}
	return groupCursor{rest: slices.DeleteFunc(groups, func(g textspan.Span) bool { return g.End == 0 })}
}

func unquotedParts(w *syntax.Word) iter.Seq[syntax.WordPart] {
	return func(yield func(syntax.WordPart) bool) {
		for _, part := range w.Parts {
			dq, ok := part.(*syntax.DblQuoted)
			if !ok {
				if !yield(part) {
					return
				}
				continue
			}
			for _, inner := range dq.Parts {
				if !yield(inner) {
					return
				}
			}
		}
	}
}

func (p *pass) checkUnaryTest(double bool, op testOp, w *syntax.Word) {
	if !double && op.name == "-n" && p.willSplit(w) && !hasArrayExpansion(w) {
		if span, ok := p.span(w); ok {
			p.report(2070, span, "-n with an unquoted operand inside [ ] is true even when the value is empty; quote the operand or use [[ ]].", p.soleExpansionQuoteFix(w, span)...)
		}
	}
	if op.name != "-n" && op.name != "-z" || qualifiedGlob(w, !double) {
		return
	}
	at, ok := p.firstLiteralText(w)
	if !ok {
		return
	}
	if op.name == "-n" {
		p.report(2157, at, "The operand of -n contains literal text, so it is never empty and the test is always true.")
		return
	}
	p.report(2157, at, "The operand of -z contains literal text, so it is never empty and the test is always false.")
}

func (sc *script) willSplit(w *syntax.Word) bool {
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.BraceExp, *syntax.ExtGlob:
			return true
		case *syntax.Lit:
			if sc.tree.Unexpandable(part) {
				return true
			}
		case *syntax.DblQuoted:
			if hasArrayExpansion(&syntax.Word{Parts: part.Parts}) {
				return true
			}
		}
	}
	return sc.isGlob(w)
}

func hasArrayExpansion(w *syntax.Word) bool {
	for part := range unquotedParts(w) {
		if pe, ok := part.(*syntax.ParamExp); ok && isArrayExpansion(pe) {
			return true
		}
	}
	return false
}

func isArrayExpansion(pe *syntax.ParamExp) bool {
	return !pe.Length && kindOf(pe) == expandsElements && !isAlternativeExpansion(pe)
}

func (sc *script) isConstantWord(w *syntax.Word, regex bool) bool {
	if !regex && isPattern(w) {
		return false
	}
	for i, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			if i == 0 && strings.HasPrefix(part.Value, "~") || sc.tree.Unexpandable(part) {
				return false
			}
		case *syntax.SglQuoted:
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); !ok || sc.tree.Unexpandable(lit) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func decimalNumber(s string) bool {
	if s != "" && (s[0] == char.Plus || s[0] == char.Minus) {
		s = s[1:]
	}
	whole, fraction, ok := strings.Cut(s, ".")
	return ok && parser.IsDigits(whole) && parser.IsDigits(fraction)
}

func (p *pass) checkComparison(double bool, op testOp, x, y *syntax.Word) {
	operator := testOperators[op.name]
	if operator.kind == regexTest && !double && p.tree.Features().DoubleBracket {
		p.report(2074, op.span, "=~ only works inside [[ ]]; [ ] has no regex matching.")
	}
	switch {
	case operator.isOrdering():
		p.withFlow(func(flow *flowResult) { p.checkOrdering(flow, double, op, x, y) })
	case operator.kind == arithmeticTest:
		p.checkArithmeticOperands(double, op, x, y)
	}
	if double && operator.kind == regexTest {
		p.checkRegexOperand(y)
	}
	if (double && operator.kind == arithmeticTest) || operator.kind == fileComparisonTest {
		return
	}
	if p.isConstantWord(x, false) && p.isConstantWord(y, operator.kind == regexTest) {
		p.report(2050, op.span, "Both sides of "+op.name+" are constant, so this test always has the same result; did you forget a $ on a variable?")
		return
	}
	if operator.kind == equalityTest && !overlaps(p.globOf(x), p.globOf(y)) {
		p.report(2193, op.span, "No string can match both sides of "+op.name+", so this comparison never succeeds.")
	}
}

func (p *pass) checkOrdering(flow *flowResult, double bool, op testOp, x, y *syntax.Word) {
	posix := p.dialect == dialect.Posix
	strict := testOperators[op.name].kind == strictOrderTest
	if (strict || !posix) && (isNumericOperand(flow, x) || isNumericOperand(flow, y)) {
		p.report(2071, op.span, op.name+" compares strings, not numbers; use "+numericOperator[op.name]+" (or (( )) arithmetic) for numbers.")
		return
	}
	p.checkDecimals(x, y)
	if !posix && !strict {
		p.report(2122, op.span, op.name+" is not a valid test operator; negate the opposite comparison, e.g. ! [ a "+escapedOpposite(double, op.name)+" b ].")
	}
	if op.redirected && strict && !posix {
		hint := ""
		if p.tree.Features().DoubleBracket {
			hint = " or use [[ ]]"
		}
		p.report(2073, op.span, "An unescaped "+op.name+" inside [ ] is a redirection, not a comparison; escape it as \\"+op.name+hint+".")
	}
}

var numericOperator = map[string]string{"<": "-lt", ">": "-gt", "<=": "-le", ">=": "-ge"}

func escapedOpposite(double bool, op string) string {
	opposite := map[string]string{"<=": ">", ">=": "<"}[op]
	if double {
		return opposite
	}
	return `\` + opposite
}

func (p *pass) checkDecimals(words ...*syntax.Word) {
	if p.dialect == dialect.Ksh {
		return
	}
	for _, w := range words {
		if !decimalNumber(roughText(w)) {
			continue
		}
		if span, ok := p.span(w); ok {
			p.report(2072, span, "Shell tests compare integers only; "+roughText(w)+" is a decimal, so compare it with bc or awk instead.")
		}
	}
}

func (p *pass) checkArithmeticOperands(double bool, op testOp, x, y *syntax.Word) {
	p.checkDecimals(x, y)
	for _, w := range []*syntax.Word{x, y} {
		if isNumericText(literalText(w)) {
			continue
		}
		span, ok := p.span(w)
		if !ok {
			continue
		}
		switch {
		case !double:
			p.report(2170, span, op.name+" compares numbers, but this operand is not a number; use "+stringOperator[op.name]+" to compare strings.")
		case p.namesUnassignedVariable(w):
			p.report(2309, span, op.name+" inside [[ ]] evaluates this operand as an arithmetic expression or variable name; use "+stringOperator[op.name]+" to compare strings, or $ to expand a variable.")
		}
	}
}

var stringOperator = map[string]string{"-eq": "=", "-ne": "!=", "-lt": `\<`, "-le": `\< or =`, "-gt": `\>`, "-ge": `\> or =`}

func (sc *script) namesUnassignedVariable(w *syntax.Word) bool {
	name := roughText(w)
	if !parser.IsName(name) || hasQuotes(w) {
		return true
	}
	return sc.tree.Visible(name, sc.tree.ScopeAt(parser.Offset(w.Pos()))).Len() == 0
}

func hasQuotes(w *syntax.Word) bool {
	for _, part := range w.Parts {
		switch part.(type) {
		case *syntax.SglQuoted, *syntax.DblQuoted:
			return true
		}
	}
	return false
}

func isNumericText(s string) bool {
	return strings.Trim(s, "0123456789+-. ") == ""
}

func isNumericOperand(flow *flowResult, w *syntax.Word) bool {
	switch part := parser.SolePart(w).(type) {
	case *syntax.ArithmExp:
		return true
	case *syntax.ParamExp:
		return flow.mayHoldInteger(part)
	}
	text := roughText(w)
	return text != "" && strings.Trim(text, "0123456789") == ""
}

var regexMetacharacters = "[]*.+()|"

func (p *pass) checkRegexOperand(w *syntax.Word) {
	span, ok := p.span(w)
	if !ok {
		return
	}
	if len(w.Parts) == 1 && quotesRegex(w.Parts[0]) && p.tree.Features().QuotedRegexLiteral {
		p.report(2076, span, "Quoting the right-hand side of =~ makes it match literally; leave it unquoted (or store the regex in a variable) to match as a regex.")
	}
	text := regexText(w)
	if strings.HasPrefix(text, "*") || (len(text) == 2 && text[1] == char.Asterisk && text[0] != char.Backslash && text[0] != char.Dot) {
		p.report(2049, span, "=~ takes a regex, not a glob; use == for glob patterns or write the regex as .* style.")
	}
}

func quotesRegex(part syntax.WordPart) bool {
	switch part := part.(type) {
	case *syntax.SglQuoted:
		return strings.ContainsAny(part.Value, regexMetacharacters)
	case *syntax.DblQuoted:
		for _, inner := range part.Parts {
			lit, ok := inner.(*syntax.Lit)
			if !ok || strings.ContainsAny(lit.Value, regexMetacharacters) {
				return true
			}
		}
	}
	return false
}

const expansionPlaceholder = "${VAR}"

func roughText(w *syntax.Word) string {
	text, _ := parser.Text(w, expansionPlaceholder)
	return text
}

func regexText(w *syntax.Word) string {
	var sb strings.Builder
	for part := range unquotedParts(w) {
		switch part := part.(type) {
		case *syntax.Lit:
			sb.WriteString(part.Value)
		case *syntax.SglQuoted:
			sb.WriteString(part.Value)
		default:
			sb.WriteString(expansionPlaceholder)
		}
	}
	return sb.String()
}

func literalText(w *syntax.Word) string {
	var sb strings.Builder
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			for _, run := range literalRuns(part.Value) {
				sb.WriteString(part.Value[run.Start:run.End])
			}
		case *syntax.SglQuoted:
			sb.WriteString(part.Value)
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); ok {
					sb.WriteString(lit.Value)
				}
			}
		}
	}
	return sb.String()
}

func checkSplitBracket(p *pass, bin *syntax.BinaryCmd) {
	if bin.Op != syntax.AndStmt && bin.Op != syntax.OrStmt {
		return
	}
	if _, tail := bracketTailWords(bin.Y.Cmd); !tail || !isUnterminatedBracket(bin.X.Cmd) {
		return
	}
	op := opAt(bin.OpPos, bin.Op.String())
	if bin.Op == syntax.AndStmt {
		p.report(2107, op.span, "&& cannot be used inside [ ]; write [ p ] && [ q ] or use [[ p && q ]].")
		return
	}
	p.report(2109, op.span, "|| cannot be used inside [ ]; write [ p ] || [ q ] or use [[ p || q ]].")
}

func checkRejectedTestOperators(p *pass) {
	e, ok := p.rootParseError()
	if !ok || !p.insideDoubleBracket(e.Span.Start) {
		return
	}
	switch p.spanText(e.Span) {
	case "-a":
		p.report(2108, e.Span, "-a does not combine tests inside [[ ]]; use && instead.")
	case "-o":
		p.report(2110, e.Span, "-o does not combine tests inside [[ ]]; use || instead.")
	case `\<`, `\>`, `"<"`, `">"`, `'<'`, `'>'`:
		p.report(2075, e.Span, "Inside [[ ]] the comparison operators < and > must not be escaped or quoted.")
	}
}

func (sc *script) insideDoubleBracket(offset int) bool {
	line := sc.text[textline.Start(sc.text, offset):offset]
	return strings.LastIndex(line, "[[") > strings.LastIndex(line, "]]")
}

func isPattern(w *syntax.Word) bool { return scanGlob(w, true) || hasBraceExpansion(w) }
