package lint

import (
	"math"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const codeEmptyRange = finding.NativeBase + 2011

var testLogicFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeEmptyRange: {Severity: finding.SeverityWarning},
		2053:           {Severity: finding.SeverityWarning, Summary: "An unquoted right-hand side of == or != in [[ ]] is matched as a glob pattern."},
		2055:           {Severity: finding.SeverityWarning, Summary: "A value always differs from at least one of two others, so a != ... -o != ... test is always true."},
		2056:           {Severity: finding.SeverityWarning, Summary: "A value always differs from at least one of two others, so a != ... || != ... list is always true."},
		2057:           {Severity: finding.SeverityWarning, Summary: "A comparison uses an operator that test does not understand."},
		2058:           {Severity: finding.SeverityWarning, Summary: "A test uses an operator that does not exist."},
		2065:           {Severity: finding.SeverityWarning, Summary: "> or < inside test is a file redirection, not a comparison."},
		2081:           {Severity: finding.SeverityError, Summary: "[ ] compares a glob pattern as literal text and never matches it."},
		2252:           {Severity: finding.SeverityWarning, Summary: "A value always differs from at least one of several constants, so a || chain of != tests is always true."},
		2330:           {Severity: finding.SeverityError, Summary: "busybox sh expands a glob on the right of == or != in [[ ]] against file names before comparing."},
		2333:           {Severity: finding.SeverityWarning, Summary: "A value cannot equal two different constants at once, so the condition is always false."},
		2334:           {Severity: finding.SeverityWarning, Summary: "A value cannot equal two different numbers at once, so the && is always false."},
	},
	commands: []commandRule{
		{match: matchBase, names: []string{"test"}, check: checkTestRedirect},
	},
	nodes: []nodeRule{
		onNodes(checkTestLogic, &syntax.BinaryCmd{}, &syntax.CallExpr{}, &syntax.TestClause{}),
		onNode(checkChainedTests),
		onNode(checkArithmeticContradiction),
		onNode(checkEmptyRange),
	},
	finish: []func(*pass){checkRejectedUnknownOperators},
}

type comparison struct {
	op          string
	left, right *syntax.Word
	at          textspan.Span
}

func comparisonOf(expr syntax.TestExpr) (comparison, bool) {
	bin, ok := expr.(*syntax.BinaryTest)
	if !ok || bin.Op == syntax.AndTest || bin.Op == syntax.OrTest {
		return comparison{}, false
	}
	left, ok := bin.X.(*syntax.Word)
	if !ok {
		return comparison{}, false
	}
	right, ok := bin.Y.(*syntax.Word)
	if !ok {
		return comparison{}, false
	}
	op := bin.Op.String()
	return comparison{op: op, left: left, right: right, at: posSpan(bin.OpPos, len(op))}, true
}

func checkTestLogic(p *pass, n syntax.Node) {
	switch n := n.(type) {
	case *syntax.BinaryCmd:
		if t, ok := splitBracketTest(n); ok {
			p.checkTestCommand(t)
		}
	case syntax.Command:
		if t, ok := testCommandOf(n); ok && t.bracketed() {
			p.checkTestCommand(t)
		}
	}
}

func splitBracketTest(cmd *syntax.BinaryCmd) (testCommand, bool) {
	if cmd.Op != syntax.AndStmt && cmd.Op != syntax.OrStmt {
		return testCommand{}, false
	}
	head, ok := testCommandOf(cmd.X.Cmd)
	if !ok || head.style != singleBracket || !head.unterminated || head.expr == nil || !head.complete {
		return testCommand{}, false
	}
	words, ok := bracketTailWords(cmd.Y.Cmd)
	if !ok || len(words) == 0 {
		return testCommand{}, false
	}
	tail := testOf(singleBracket, words)
	if !tail.complete {
		return testCommand{}, false
	}
	op := syntax.OrTest
	if cmd.Op == syntax.AndStmt {
		op = syntax.AndTest
	}
	expr := syntax.NewBinaryTest(cmd.OpPos, op, head.expr, tail.expr)
	return testCommand{style: singleBracket, expr: expr, opaque: append(head.opaque, tail.opaque...), complete: true}, true
}

func (p *pass) checkTestCommand(t testCommand) {
	if !t.complete {
		return
	}
	if t.style == singleBracket {
		for _, op := range t.opaque {
			p.reportUnknownTestOperator(op)
		}
	}
	walkTest(t.expr, func(e syntax.TestExpr, _ *syntax.UnaryTest) {
		bin, ok := e.(*syntax.BinaryTest)
		if !ok {
			return
		}
		if c, ok := comparisonOf(bin); ok {
			p.checkPatternOperand(t.style, c)
			return
		}
		left, okLeft := comparisonOf(bin.X)
		right, okRight := comparisonOf(bin.Y)
		if okLeft && okRight {
			p.checkContradiction(bin.Op == syntax.AndTest, t.style == doubleBracket, posSpan(bin.OpPos, 2), left, right)
		}
	})
}

func (p *pass) reportUnknownTestOperator(op opaqueTest) {
	if !isOperatorShaped(op.name) {
		return
	}
	span, ok := p.span(op.op)
	if !ok {
		return
	}
	if op.unary() {
		p.report(2058, span, op.name+" is not a test operator, so [ ] cannot evaluate this condition; check the spelling (see help test).")
		return
	}
	p.report(2057, span, op.name+" is not a comparison operator that test understands; check the spelling (see help test).")
}

func (p *pass) checkPatternOperand(style bracketStyle, c comparison) {
	if testOperators[c.op].kind != equalityTest {
		return
	}
	span, ok := p.span(c.right)
	if !ok {
		return
	}
	text := p.spanText(span)
	switch style {
	case doubleBracket:
		if p.dialect == dialect.Busybox && p.isGlob(c.right) {
			p.report(2330, span, "busybox sh expands "+text+" as a file name glob before [[ ]] compares with it, so the result depends on the files in the current directory; use a case statement to match patterns.")
		}
		if p.globbedOperand(solePartUnquoted(c.right)) {
			p.report(2053, span, "The unquoted "+text+" on the right of "+c.op+" is matched as a glob pattern; quote it to compare literally, or keep it unquoted only when it deliberately holds a pattern.")
		}
	case singleBracket:
		if !p.isGlob(c.right) {
			return
		}
		advice := "use a case statement to match patterns"
		switch p.dialect {
		case dialect.Bash, dialect.Ksh, dialect.Zsh:
			advice = "use [[ ]] or a case statement to match patterns"
		default:
		}
		p.report(2081, span, "[ ] compares "+text+" as literal text, it never matches it as a glob; "+advice+".")
	case testBuiltin:
	}
}

func (sc *script) globbedOperand(part syntax.WordPart) bool {
	switch part := part.(type) {
	case *syntax.ParamExp:
		return sc.implicitlyGlobbed(part)
	case *syntax.Lit:
		return sc.tree.Unexpandable(part) && sc.globSubstituted(part)
	}
	return false
}

func solePartUnquoted(w *syntax.Word) syntax.WordPart {
	if len(w.Parts) != 1 {
		return nil
	}
	return w.Parts[0]
}

func checkChainedTests(p *pass, cmd *syntax.BinaryCmd) {
	if cmd.Op != syntax.AndStmt && cmd.Op != syntax.OrStmt {
		return
	}
	left, okLeft := soleComparison(p.firstOfChain(cmd))
	right, okRight := soleComparison(cmd.Y)
	if !okLeft || !okRight {
		return
	}
	left, okLeft = p.constantOnRight(left)
	right, okRight = p.constantOnRight(right)
	if !okLeft || !okRight {
		return
	}
	at := posSpan(cmd.OpPos, 2)
	if cmd.Op == syntax.AndStmt {
		if p.alwaysFalseAnd(left, right) {
			p.report(2333, at, "Both tests compare "+p.nodeText(left.left)+" with different constants, so they can never succeed together; you probably meant ||.")
		}
		return
	}
	if p.alwaysTrueOr(left, right) {
		p.report(2252, at, p.nodeText(left.left)+" always differs from at least one of these constants, so this || chain is always true; you probably meant &&.")
	}
}

// testChain remembers the command a chain of the same operator starts with and
// the inner part of the chain, which the walk visits next.
type testChain struct {
	inner *syntax.BinaryCmd
	first *syntax.Stmt
}

func (sc *script) firstOfChain(cmd *syntax.BinaryCmd) *syntax.Stmt {
	inner, chained := sameOperatorBefore(cmd)
	first := sc.testChain.first
	if sc.testChain.inner != cmd {
		first = cmd.X
		for next, ok := inner, chained; ok; next, ok = sameOperatorBefore(next) {
			first = next.X
		}
	}
	sc.testChain = testChain{inner: inner, first: first}
	return first
}

func sameOperatorBefore(cmd *syntax.BinaryCmd) (*syntax.BinaryCmd, bool) {
	before, ok := cmd.X.Cmd.(*syntax.BinaryCmd)
	if !ok || before.Op != cmd.Op {
		return nil, false
	}
	return before, true
}

func soleComparison(stmt *syntax.Stmt) (comparison, bool) {
	if stmt.Negated || stmt.Background || stmt.Coprocess {
		return comparison{}, false
	}
	t, ok := testCommandOf(stmt.Cmd)
	if !ok || !t.bracketed() || t.unterminated || t.malformed() {
		return comparison{}, false
	}
	return comparisonOf(t.expr)
}

func (sc *script) constantOnRight(c comparison) (comparison, bool) {
	leftConstant, rightConstant := sc.isConstantWord(c.left, true), sc.isConstantWord(c.right, true)
	switch {
	case leftConstant == rightConstant:
		return comparison{}, false
	case leftConstant:
		c.left, c.right = c.right, c.left
	}
	return c, true
}

func (p *pass) checkContradiction(and, doubleBracket bool, at textspan.Span, left, right comparison) {
	switch {
	case and && p.alwaysFalseAnd(left, right):
		alternative := "-o"
		if doubleBracket {
			alternative = "||"
		}
		p.report(2333, at, p.nodeText(left.left)+" cannot equal two different values at once, so this condition is always false; you probably meant "+alternative+".")
	case !and && p.alwaysTrueOr(left, right):
		alternative := "-a"
		if doubleBracket {
			alternative = "&&"
		}
		p.report(2055, at, p.nodeText(left.left)+" always differs from at least one of these values, so this condition is always true; you probably meant "+alternative+".")
	}
}

func (sc *script) alwaysTrueOr(a, b comparison) bool {
	return a.op == b.op && (a.op == "-ne" || a.op == "!=") &&
		sc.sameText(a.left, b.left) && !sc.sameText(a.right, b.right) &&
		!sc.isGlob(a.right) && !sc.isGlob(b.right)
}

func (sc *script) alwaysFalseAnd(a, b comparison) bool {
	if a.op != b.op || !sc.sameText(a.left, b.left) || sc.sameText(a.right, b.right) {
		return false
	}
	switch a.op {
	case "-eq":
		return isDigitWord(a.right) && isDigitWord(b.right)
	case "=", "==":
		return sc.isPlainLiteral(a.right) && sc.isPlainLiteral(b.right)
	}
	return false
}

func (sc *script) isPlainLiteral(w *syntax.Word) bool {
	_, ok := parser.Literal(w)
	return ok && !sc.isGlob(w)
}

func isDigitWord(w *syntax.Word) bool {
	lit, ok := parser.Literal(w)
	return ok && parser.IsDigits(lit)
}

func (sc *script) sameText(a, b syntax.Node) bool {
	return sc.nodeText(a) == sc.nodeText(b)
}

func checkArithmeticContradiction(p *pass, bin *syntax.BinaryArithm) {
	if bin.Op != syntax.OrArit && bin.Op != syntax.AndArit {
		return
	}
	left, okLeft := bin.X.(*syntax.BinaryArithm)
	right, okRight := bin.Y.(*syntax.BinaryArithm)
	if !okLeft || !okRight || left.Op != right.Op || !p.sameText(left.X, right.X) {
		return
	}
	at := posSpan(bin.OpPos, 2)
	subject := p.nodeText(left.X)
	switch {
	case bin.Op == syntax.OrArit && left.Op == syntax.Neq:
		p.report(2056, at, subject+" always differs from at least one of these values, so this || is always true; you probably meant &&.")
	case bin.Op == syntax.AndArit && left.Op == syntax.Eql && isDigitArithm(left.Y) && isDigitArithm(right.Y):
		p.report(2334, at, subject+" cannot equal two numbers at once, so this && is always false; you probably meant ||.")
	}
}

func isDigitArithm(expr syntax.ArithmExpr) bool {
	w, ok := expr.(*syntax.Word)
	return ok && parser.IsDigits(w.Lit())
}

type arithmeticBound struct {
	subject      string
	lower, upper int64
	expr         syntax.ArithmExpr
}

func checkEmptyRange(p *pass, and *syntax.BinaryArithm) {
	if and.Op != syntax.AndArit {
		return
	}
	if parent, ok := p.parent().(*syntax.BinaryArithm); ok && parent.Op == syntax.AndArit {
		return
	}
	lowest := map[string]arithmeticBound{}
	highest := map[string]arithmeticBound{}
	for _, operand := range andOperands(and) {
		b, ok := boundOf(operand)
		if !ok {
			continue
		}
		low, hasLow := lowest[b.subject]
		if !hasLow || b.lower > low.lower {
			lowest[b.subject], low = b, b
		}
		high, hasHigh := highest[b.subject]
		if !hasHigh || b.upper < high.upper {
			highest[b.subject], high = b, b
		}
		if low.lower > high.upper {
			p.reportNode(codeEmptyRange, operand, p.nodeText(low.expr)+" and "+p.nodeText(high.expr)+" cannot both hold, so this && is always false; check the bounds.")
			return
		}
	}
}

func andOperands(expr syntax.ArithmExpr) []syntax.ArithmExpr {
	bin, ok := expr.(*syntax.BinaryArithm)
	if !ok || bin.Op != syntax.AndArit {
		return []syntax.ArithmExpr{expr}
	}
	return append(andOperands(bin.X), andOperands(bin.Y)...)
}

func boundOf(expr syntax.ArithmExpr) (arithmeticBound, bool) {
	for paren, ok := expr.(*syntax.ParenArithm); ok; paren, ok = expr.(*syntax.ParenArithm) {
		expr = paren.X
	}
	cmp, ok := expr.(*syntax.BinaryArithm)
	if !ok {
		return arithmeticBound{}, false
	}
	op := cmp.Op
	subject, isSubject := parser.ArithmeticName(cmp.X)
	value, isConstant := parser.ArithmeticConstant(cmp.Y)
	if !isSubject || !isConstant {
		subject, isSubject = parser.ArithmeticName(cmp.Y)
		value, isConstant = parser.ArithmeticConstant(cmp.X)
		op = mirroredComparison(op)
	}
	if !isSubject || !isConstant {
		return arithmeticBound{}, false
	}
	b := arithmeticBound{subject: subject, lower: math.MinInt64, upper: math.MaxInt64, expr: expr}
	switch {
	case op == syntax.Leq:
		b.upper = value
	case op == syntax.Lss && value > math.MinInt64:
		b.upper = value - 1
	case op == syntax.Geq:
		b.lower = value
	case op == syntax.Gtr && value < math.MaxInt64:
		b.lower = value + 1
	default:
		return arithmeticBound{}, false
	}
	return b, true
}

func mirroredComparison(op syntax.BinAritOperator) syntax.BinAritOperator {
	switch op {
	case syntax.Lss:
		return syntax.Gtr
	case syntax.Gtr:
		return syntax.Lss
	case syntax.Leq:
		return syntax.Geq
	case syntax.Geq:
		return syntax.Leq
	}
	return op
}

func checkTestRedirect(p *pass, _ command) {
	stmt, ok := p.parent().(*syntax.Stmt)
	if !ok {
		return
	}
	for _, r := range stmt.Redirs {
		if (r.Op != syntax.RdrOut && r.Op != syntax.RdrIn) || (r.N != nil && r.N.Value == "2") {
			continue
		}
		span, ok := p.span(r)
		if !ok {
			continue
		}
		p.report(2065, span, "This "+r.Op.String()+" is a file redirection, not a comparison, so test never sees it; escape it as \\"+r.Op.String()+" or use [[ ]].")
	}
}

func checkRejectedUnknownOperators(p *pass) {
	e, ok := p.rootParseError()
	if !ok || !p.insideDoubleBracket(e.Span.Start) {
		return
	}
	token := p.spanText(e.Span)
	if isOperatorShaped(token) && testOperators[token].kind == notTestOperator {
		p.report(2057, e.Span, token+" is not a comparison operator that [[ ]] understands; check the spelling (see help test).")
		return
	}
	start := textline.Start(p.text, e.Span.Start)
	fields := strings.Fields(p.text[start:e.Span.Start])
	if len(fields) == 0 {
		return
	}
	previous := fields[len(fields)-1]
	if !isOperatorShaped(previous) || isUnaryTestOperator(previous) {
		return
	}
	at := strings.LastIndex(p.text[start:e.Span.Start], previous) + start
	p.report(2058, textspan.Span{Start: at, End: at + len(previous)}, previous+" is not a test operator, so [[ ]] cannot evaluate this condition; check the spelling (see help test).")
}
