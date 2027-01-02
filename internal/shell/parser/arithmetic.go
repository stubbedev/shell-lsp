package parser

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type NameRead struct {
	Name  string
	Span  textspan.Span
	Array string
}

var arithmeticStatusBuiltins = map[string]bool{"break": true, "continue": true, "exit": true, "return": true}

func ArithmeticStatusBuiltin(name string) bool { return arithmeticStatusBuiltins[name] }

type ArithmeticAssignment struct {
	Name     string
	NameSpan textspan.Span
	OpSpan   textspan.Span
	Span     textspan.Span
	Node     syntax.ArithmExpr
}

type ArithmeticNames struct {
	Reads       []NameRead
	Assignments []ArithmeticAssignment
}

func LiteralArithmeticReads(w *syntax.Word) ([]NameRead, bool) {
	if w == nil || len(w.Parts) != 1 {
		return nil, false
	}
	lit, ok := w.Parts[0].(*syntax.Lit)
	if !ok {
		return nil, false
	}
	return arithmeticReads(lit.Value, offset(lit.Pos()))
}

func QuotedArithmetic(expr syntax.ArithmExpr) (ArithmeticNames, bool) {
	w, ok := expr.(*syntax.Word)
	if !ok || len(w.Parts) != 1 {
		return ArithmeticNames{}, false
	}
	var left syntax.Pos
	switch part := w.Parts[0].(type) {
	case *syntax.SglQuoted:
		left = part.Left
	case *syntax.DblQuoted:
		left = part.Left
	default:
		return ArithmeticNames{}, false
	}
	text, ok := Literal(w)
	if !ok {
		return ArithmeticNames{}, false
	}
	return arithmeticNames(text, offset(left)+1)
}

func arithmeticReads(text string, base int) ([]NameRead, bool) {
	names, ok := arithmeticNames(text, base)
	return names.Reads, ok
}

func arithmeticNames(text string, base int) (ArithmeticNames, bool) {
	if IsDigits(text) {
		return ArithmeticNames{}, true
	}
	expr, err := syntax.NewParser(syntax.Variant(dialect.LangZsh)).Arithmetic(strings.NewReader(text))
	if err != nil || expr == nil {
		return ArithmeticNames{}, false
	}
	var names ArithmeticNames
	at := func(pos syntax.Pos, length int) textspan.Span {
		start := base + offset(pos)
		return textspan.Span{Start: start, End: start + length}
	}
	assigned := func(target, node syntax.ArithmExpr, opPos syntax.Pos, op string) {
		name, ok := ArithmeticTarget(target)
		if !ok {
			return
		}
		names.Assignments = append(names.Assignments, ArithmeticAssignment{
			Name:     name.Value,
			NameSpan: at(name.Pos(), len(name.Value)),
			OpSpan:   at(opPos, len(op)),
			Span:     textspan.Span{Start: base + offset(node.Pos()), End: base + offset(node.End())},
			Node:     node,
		})
	}
	stack := []syntax.Node{&syntax.ArithmExp{}}
	Walk(expr, func(n syntax.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		switch n := n.(type) {
		case *syntax.Word:
			if name, array, ok := ArithmeticWordRead(stack, n); ok {
				names.Reads = append(names.Reads, NameRead{Name: name.Value, Span: at(name.Pos(), len(name.Value)), Array: array})
			}
		case *syntax.ParamExp:
			if n.Param != nil && IsName(n.Param.Value) && !AssignedElement(n, stack) {
				names.Reads = append(names.Reads, NameRead{Name: n.Param.Value, Span: at(n.Param.Pos(), len(n.Param.Value))})
			}
		case *syntax.BinaryArithm:
			if IsArithmeticAssignment(n.Op) {
				assigned(n.X, n, n.OpPos, n.Op.String())
			}
		case *syntax.UnaryArithm:
			if n.Op == syntax.Inc || n.Op == syntax.Dec {
				assigned(n.X, n, n.OpPos, n.Op.String())
			}
		}
		stack = append(stack, n)
		return true
	})
	return names, true
}

func ArithmeticConstant(expr syntax.ArithmExpr) (int64, bool) {
	switch e := expr.(type) {
	case *syntax.ParenArithm:
		return ArithmeticConstant(e.X)
	case *syntax.UnaryArithm:
		if e.Op != syntax.Minus || e.Post {
			return 0, false
		}
		v, ok := ArithmeticConstant(e.X)
		return -v, ok
	case *syntax.Word:
		return arithmeticNumber(e.Lit())
	}
	return 0, false
}

func arithmeticNumber(s string) (int64, bool) {
	base := 10
	switch {
	case strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X"):
		base, s = 16, s[2:]
	case strings.Contains(s, "#"):
		prefix, digits, _ := strings.Cut(s, "#")
		b, err := strconv.Atoi(prefix)
		if err != nil || b < 2 || b > 64 {
			return 0, false
		}
		base, s = b, digits
	case len(s) > 1 && s[0] == char.DigitZero:
		base, s = 8, s[1:]
	}
	if s == "" {
		return 0, false
	}
	var v int64
	for i := range len(s) {
		d, ok := arithmeticDigit(s[i], base)
		if !ok || v > (math.MaxInt64-d)/int64(base) {
			return 0, false
		}
		v = v*int64(base) + d
	}
	return v, true
}

func arithmeticDigit(c byte, base int) (int64, bool) {
	var d int64
	switch {
	case char.Digit(c):
		d = int64(c - char.DigitZero)
	case char.Lower(c):
		d = int64(c-'a') + 10
	case char.Upper(c) && base > 36:
		d = int64(c-'A') + 36
	case char.Upper(c):
		d = int64(c-'A') + 10
	case c == char.At:
		d = 62
	case c == char.Underscore:
		d = 63
	default:
		return 0, false
	}
	return d, d < int64(base)
}

func ArithmeticWordRead(ancestors []syntax.Node, w *syntax.Word) (name *syntax.Lit, array string, ok bool) {
	if len(ancestors) == 0 {
		return nil, "", false
	}
	parent := ancestors[len(ancestors)-1]
	name, ok = arithmeticReadLit(parent, w)
	if !ok {
		name, ok = subscriptRead(parent, w)
	}
	if !ok {
		return nil, "", false
	}
	return name, SubscriptOwner(ancestors, w), true
}

func subscriptRead(parent syntax.Node, w *syntax.Word) (*syntax.Lit, bool) {
	switch n := parent.(type) {
	case *syntax.ParamExp:
		if n.Index == w && n.Param != nil || n.Slice != nil && (n.Slice.Offset == w || n.Slice.Length == w) {
			return arithmeticNameLit(w)
		}
	case *syntax.Assign:
		if n.Index == w {
			return arithmeticNameLit(w)
		}
	case *syntax.ArrayElem:
		if n.Index == w {
			return arithmeticNameLit(w)
		}
	}
	return nil, false
}

func SubscriptOwner(ancestors []syntax.Node, w *syntax.Word) string {
	var child syntax.Node = w
	for i, n := range slices.Backward(ancestors) {
		switch n := n.(type) {
		case *syntax.BinaryArithm, *syntax.UnaryArithm, *syntax.ParenArithm, *syntax.CallArithm:
			child = n
			continue
		case *syntax.ParamExp:
			if n.Param != nil && n.Index != nil && syntax.Node(n.Index) == child {
				return n.Param.Value
			}
		case *syntax.Assign:
			if n.Name != nil && n.Index != nil && syntax.Node(n.Index) == child {
				return n.Name.Value
			}
		case *syntax.ArrayElem:
			if n.Index == nil || syntax.Node(n.Index) != child || i < 2 {
				return ""
			}
			if owner, ok := ancestors[i-2].(*syntax.Assign); ok && owner.Name != nil {
				return owner.Name.Value
			}
		}
		return ""
	}
	return ""
}

func ArithmeticRead(parent syntax.Node, w *syntax.Word) (string, bool) {
	lit, ok := arithmeticReadLit(parent, w)
	if !ok {
		return "", false
	}
	return lit.Value, true
}

func arithmeticReadLit(parent syntax.Node, w *syntax.Word) (*syntax.Lit, bool) {
	if !IsArithmetic(parent) {
		return nil, false
	}
	if bin, ok := parent.(*syntax.BinaryArithm); ok && bin.Op == syntax.Assgn && bin.X == w {
		return nil, false
	}
	if _, ok := parent.(*syntax.LetClause); ok {
		// A whole argument in quotes is read by [QuotedArithmetic].
		return arithmeticNameLit(w)
	}
	return operandNameLit(w)
}

func IsArithmetic(node syntax.Node) bool {
	switch node := node.(type) {
	case *syntax.BinaryArithm, *syntax.UnaryArithm, *syntax.ParenArithm, *syntax.CallArithm,
		*syntax.ArithmExp, *syntax.ArithmCmd, *syntax.CStyleLoop, *syntax.LetClause:
		return true
	case *syntax.FlagsArithm:
		return !SubscriptPattern(node)
	}
	return false
}

func ArithmeticName(expr syntax.ArithmExpr) (string, bool) {
	lit, ok := arithmeticNameLit(expr)
	if !ok {
		return "", false
	}
	return lit.Value, true
}

func arithmeticNameLit(expr syntax.ArithmExpr) (*syntax.Lit, bool) {
	w, ok := expr.(*syntax.Word)
	if !ok || len(w.Parts) != 1 {
		return nil, false
	}
	lit, ok := w.Parts[0].(*syntax.Lit)
	return lit, ok && IsName(lit.Value)
}

// operandNameLit returns the name which is the whole of expr, be it in double
// quotes, which the shells remove before they evaluate an expression.
func operandNameLit(expr syntax.ArithmExpr) (*syntax.Lit, bool) {
	w, ok := expr.(*syntax.Word)
	if !ok || len(w.Parts) != 1 {
		return nil, false
	}
	quoted, ok := w.Parts[0].(*syntax.DblQuoted)
	if !ok || quoted.Dollar || len(quoted.Parts) != 1 {
		return arithmeticNameLit(w)
	}
	lit, ok := quoted.Parts[0].(*syntax.Lit)
	return lit, ok && IsName(lit.Value)
}

func unparenthesized(expr syntax.ArithmExpr) syntax.ArithmExpr {
	for {
		paren, ok := expr.(*syntax.ParenArithm)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

func ArithmeticElement(expr syntax.ArithmExpr) (*syntax.ParamExp, bool) {
	w, ok := unparenthesized(expr).(*syntax.Word)
	if !ok || len(w.Parts) != 1 {
		return nil, false
	}
	pe, ok := w.Parts[0].(*syntax.ParamExp)
	if !ok || !bareElement(pe) {
		return nil, false
	}
	return pe, true
}

func bareElement(pe *syntax.ParamExp) bool {
	return pe.Short && pe.Index != nil && !pe.Dollar.IsValid() && pe.Param != nil && IsName(pe.Param.Value)
}

func ArithmeticTarget(expr syntax.ArithmExpr) (*syntax.Lit, bool) {
	if pe, ok := ArithmeticElement(expr); ok {
		return pe.Param, true
	}
	return operandNameLit(unparenthesized(expr))
}

func AssignedElement(pe *syntax.ParamExp, ancestors []syntax.Node) bool {
	if len(ancestors) < 2 {
		return false
	}
	bin, ok := ancestors[len(ancestors)-2].(*syntax.BinaryArithm)
	if !ok || bin.Op != syntax.Assgn {
		return false
	}
	element, ok := ArithmeticElement(bin.X)
	return ok && element == pe
}

func IsArithmeticAssignment(op syntax.BinAritOperator) bool {
	switch op {
	case syntax.Assgn, syntax.AddAssgn, syntax.SubAssgn, syntax.MulAssgn, syntax.QuoAssgn,
		syntax.RemAssgn, syntax.AndAssgn, syntax.OrAssgn, syntax.XorAssgn, syntax.ShlAssgn,
		syntax.ShrAssgn, syntax.AndBoolAssgn, syntax.OrBoolAssgn, syntax.XorBoolAssgn, syntax.PowAssgn:
		return true
	}
	return false
}
