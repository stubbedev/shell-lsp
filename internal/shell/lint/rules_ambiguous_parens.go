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

var ambiguousParensFamily = family{
	codes: map[finding.Code]rule.Spec{
		1102: {Severity: finding.SeverityError, Summary: "$(( opening a command substitution whose first command is a subshell is read differently by different shells."},
		1105: {Severity: finding.SeverityError, Summary: "(( opening a subshell whose first command is a subshell is read differently by different shells."},
		1106: {Severity: finding.SeverityError, Summary: "A test operator like -lt in arithmetic subtracts a variable instead of comparing."},
	},
	nodes: []nodeRule{
		onNode(checkAmbiguousSubshell),
		onNode(checkAmbiguousCommandSubstitution),
		onNode(checkTestOperatorInArithmetic),
		onNode(checkTestOperatorInLet),
	},
}

var arithmeticComparisons = map[string]string{
	"lt": "<",
	"gt": ">",
	"le": "<=",
	"ge": ">=",
	"eq": "==",
	"ne": "!=",
}

func checkAmbiguousSubshell(p *pass, sub *syntax.Subshell) {
	start := parser.Offset(sub.Lparen)
	if !startsWithParenthesizedAt(sub.Stmts, start+len("(")) || isFunctionBody(p.stack) {
		return
	}
	p.report(1105, textspan.Span{Start: start, End: start + len("((")}, "Shells disagree on whether (( opens arithmetic or a subshell in a subshell; for subshells write ( ( with a space, for arithmetic fix the expression so it parses.")
	p.reportTestOperatorsIn(start+len("(("), sub.Rparen)
}

func checkAmbiguousCommandSubstitution(p *pass, cs *syntax.CmdSubst) {
	start := parser.Offset(cs.Left)
	if cs.Backquotes || cs.TempFile || cs.ReplyVar || !startsWithParenthesizedAt(cs.Stmts, start+len("$(")) {
		return
	}
	p.report(1102, textspan.Span{Start: start, End: start + len("$((")}, "Shells disagree on whether $(( opens arithmetic or a command substitution starting with a subshell; for the command substitution write $( ( with a space, for arithmetic fix the expression so it parses.")
	p.reportTestOperatorsIn(start+len("$(("), cs.Right)
}

func startsWithParenthesizedAt(stmts []*syntax.Stmt, offset int) bool {
	if len(stmts) == 0 {
		return false
	}
	cmd := stmts[0].Cmd
	for {
		binary, ok := cmd.(*syntax.BinaryCmd)
		if !ok {
			break
		}
		cmd = binary.X.Cmd
	}
	switch cmd := cmd.(type) {
	case *syntax.Subshell:
		return parser.Offset(cmd.Lparen) == offset
	case *syntax.ArithmCmd:
		return parser.Offset(cmd.Left) == offset
	}
	return false
}

func checkTestOperatorInArithmetic(p *pass, bin *syntax.BinaryArithm) {
	if bin.Op != syntax.Sub || !p.inArithmetic(p.stack) || p.functionBodies.along(p.stack, isFunctionBodyArithmetic) {
		return
	}
	p.reportTestOperator(parser.Offset(bin.OpPos))
}

func isFunctionBody(path []syntax.Node) bool {
	fn, ok := above(path, 1).(*syntax.FuncDecl)
	return ok && above(path, 0) == syntax.Node(fn.Body)
}

// isFunctionBodyArithmetic tells whether the innermost arithmetic around a node
// is a command (( )) which is the whole body of a function.
func isFunctionBodyArithmetic(outer bool, path []syntax.Node) bool {
	switch above(path, 0).(type) {
	case *syntax.ArithmCmd:
		return isFunctionBody(path[:len(path)-1])
	case *syntax.ArithmExp, *syntax.CStyleLoop, *syntax.Assign:
		return false
	}
	return outer
}

func checkTestOperatorInLet(p *pass, let *syntax.LetClause) {
	w, ok := let.Exprs[len(let.Exprs)-1].(*syntax.Word)
	if !ok || len(w.Parts) != 1 {
		return
	}
	switch part := w.Parts[0].(type) {
	case *syntax.SglQuoted:
		p.reportTestOperatorsIn(parser.Offset(part.Left)+len("'"), part.Right)
	case *syntax.DblQuoted:
		p.reportTestOperatorsIn(parser.Offset(part.Left)+len(`"`), part.Right)
	}
}

func (p *pass) reportTestOperatorsIn(start int, closer syntax.Pos) {
	if !closer.IsValid() || closer.IsRecovered() {
		return
	}
	for _, minus := range testOperatorsReached(p.text[start:parser.Offset(closer)]) {
		p.reportTestOperator(start + minus)
	}
}

func (p *pass) reportTestOperator(minus int) {
	name, ok := testOperatorAt(p.text, minus)
	if !ok {
		return
	}
	p.report(1106, textspan.Span{Start: minus, End: minus + len("-") + len(name)}, "-"+name+" compares only in [ ] and [[ ]]; in arithmetic it subtracts "+name+", so write "+arithmeticComparisons[name]+" instead.")
}

func testOperatorAt(text string, minus int) (string, bool) {
	end := minus + len("-lt")
	if end >= len(text) || text[minus] != char.Minus || text[end] != char.Space && text[end] != char.Tab {
		return "", false
	}
	name := text[minus+1 : end]
	_, ok := arithmeticComparisons[name]
	return name, ok
}

var arithmeticBinaryOperators = []string{
	"<<=", ">>=", "**=",
	"**", "<<", ">>", "<=", ">=", "==", "!=", "&&", "||", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=",
	"*", "/", "%", "+", "-", "<", ">", "&", "|", "^", "=", "?", ":", ",",
}

func testOperatorsReached(expr string) []int {
	var found []int
	operand, depth := true, 0
	for i := skipArithmeticBlanks(expr, 0); i < len(expr); i = skipArithmeticBlanks(expr, i) {
		if operand {
			switch {
			case expr[i] == char.LeftParen:
				depth++
				i++
			case incrementAt(expr, i):
				i += len("++")
			case expr[i] == char.Plus || expr[i] == char.Minus || expr[i] == char.Bang || expr[i] == char.Tilde:
				i++
			default:
				end := arithmeticOperandEnd(expr, i)
				if end < 0 {
					return found
				}
				i, operand = end, false
			}
			continue
		}
		switch {
		case expr[i] == char.RightParen:
			if depth == 0 {
				return found
			}
			depth--
			i++
		case incrementAt(expr, i):
			i += len("++")
		default:
			op, ok := arithmeticOperatorAt(expr, i)
			if !ok {
				return found
			}
			if _, test := testOperatorAt(expr, i); op == "-" && test {
				found = append(found, i)
			}
			i, operand = i+len(op), true
		}
	}
	return found
}

func arithmeticOperatorAt(expr string, i int) (string, bool) {
	for _, op := range arithmeticBinaryOperators {
		if strings.HasPrefix(expr[i:], op) {
			return op, true
		}
	}
	return "", false
}

func incrementAt(expr string, i int) bool {
	return strings.HasPrefix(expr[i:], "++") || strings.HasPrefix(expr[i:], "--")
}

func skipArithmeticBlanks(expr string, i int) int {
	for i < len(expr) {
		switch {
		case expr[i] == char.Space || expr[i] == char.Tab || expr[i] == char.Newline:
			i++
		case strings.HasPrefix(expr[i:], "\\\n"):
			i += len("\\\n")
		default:
			return i
		}
	}
	return i
}

func arithmeticOperandEnd(expr string, i int) int {
	switch b := expr[i]; {
	case isArithmeticWordByte(b):
		for i < len(expr) && isArithmeticWordByte(expr[i]) {
			i++
		}
		if i < len(expr) && expr[i] == char.LeftBracket {
			return groupEnd(expr, i)
		}
		return i
	case b == char.DoubleQuote || b == char.SingleQuote || b == char.Backtick:
		return groupEnd(expr, i)
	case b == char.Dollar:
		return dollarOperandEnd(expr, i+1)
	}
	return -1
}

func dollarOperandEnd(expr string, i int) int {
	if i >= len(expr) {
		return -1
	}
	switch b := expr[i]; {
	case b == char.LeftParen || b == char.LeftBrace || b == char.LeftBracket:
		return groupEnd(expr, i)
	case strings.IndexByte("@*#?$!-", b) >= 0:
		return i + 1
	case isArithmeticWordByte(b):
		for i < len(expr) && isArithmeticWordByte(expr[i]) {
			i++
		}
		return i
	}
	return -1
}

func isArithmeticWordByte(b byte) bool {
	return b == char.Underscore || b == char.Hash || char.Digit(b) || char.Letter(b)
}

var groupClosers = map[byte]byte{char.LeftParen: char.RightParen, char.LeftBrace: char.RightBrace, char.LeftBracket: char.RightBracket, char.DoubleQuote: char.DoubleQuote, char.SingleQuote: char.SingleQuote, char.Backtick: char.Backtick}

func groupEnd(s string, i int) int {
	closers := []byte{groupClosers[s[i]]}
	for i++; i < len(s); i++ {
		b, top := s[i], closers[len(closers)-1]
		switch {
		case b == top:
			if closers = closers[:len(closers)-1]; len(closers) == 0 {
				return i + 1
			}
		case top == char.SingleQuote:
		case b == char.Backslash:
			i++
		case top == char.DoubleQuote || top == char.Backtick:
			if b == char.Dollar && i+1 < len(s) && (s[i+1] == char.LeftParen || s[i+1] == char.LeftBrace) {
				i++
				closers = append(closers, groupClosers[s[i]])
			}
		default:
			if closer, ok := groupClosers[b]; ok {
				closers = append(closers, closer)
			}
		}
	}
	return -1
}
