// Copyright (c) 2017, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// Simplify modifies a node to remove redundant pieces of syntax.
//
// The changes currently applied are:
//
//	Remove clearly useless parentheses       $(( (expr) ))
//	Remove dollars from vars in exprs        (($var))
//	Remove duplicate subshells               $( (stmts) )
//	Remove redundant quotes                  [[ "$var" == str ]]
//	Merge negations with unary operators     [[ ! -n $var ]]
//	Use single quotes to shorten literals    "\$foo"
func Simplify(n Node) {
	s := simplifier{inIndex: make(map[ArithmExpr]bool)}
	for node := range Preorder(n) {
		s.visit(node)
	}
	if s.modified {
		Settle(n)
	}
}

type simplifier struct {
	modified bool

	// inIndex holds arithmetic nodes within an array index
	// or a math function call; see [simplifier.markIndex].
	inIndex map[ArithmExpr]bool

	// assigned holds the variables set within the outermost arithmetic up to
	// arithmEnd; see [simplifier.noteAssigned].
	assigned  map[string]bool
	arithmEnd Pos
}

// noteAssigned collects the variables which the arithmetic exprs of root set. The
// shell expands `$a` before it evaluates anything, and `a` only once it gets to
// it, so these must keep their dollars, as in `a++ + $a`.
func (s *simplifier) noteAssigned(root Node, exprs ...ArithmExpr) {
	end := root.End()
	if !end.After(s.arithmEnd) {
		return // within the last root
	}
	s.arithmEnd = end
	clear(s.assigned)
	for i, expr := range exprs {
		// An assignment around the whole last expression follows all else.
		for i == len(exprs)-1 {
			assign, ok := withoutParens(expr).(*BinaryArithm)
			if !ok || !assign.Op.Assigns() {
				break
			}
			s.noteAssignedIn(assign.X)
			expr = assign.Y
		}
		s.noteAssignedIn(expr)
	}
}

func withoutParens(expr ArithmExpr) ArithmExpr {
	for {
		paren, ok := expr.(*ParenArithm)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

func (s *simplifier) noteAssignedIn(expr ArithmExpr) {
	if expr == nil {
		return
	}
	Walk(expr, func(node Node) bool {
		switch node := node.(type) {
		case *BinaryArithm:
			if node.Op.Assigns() {
				s.noteTarget(node.X)
			}
		case *UnaryArithm:
			if node.Op == Inc || node.Op == Dec {
				s.noteTarget(node.X)
			}
		case *ParamExp:
			if node.Param != nil && node.Exp != nil && node.Exp.Op.assigns() {
				s.noteName(node.Param)
			}
		}
		return true
	})
}

func (s *simplifier) noteTarget(target ArithmExpr) {
	w, ok := target.(*Word)
	if !ok {
		return
	}
	switch part := w.Parts[0].(type) {
	case *Lit:
		s.noteName(part)
	case *ParamExp:
		if part.Param != nil {
			s.noteName(part.Param)
		}
	}
}

func (s *simplifier) noteName(name *Lit) {
	if s.assigned == nil {
		s.assigned = make(map[string]bool)
	}
	s.assigned[name.Value] = true
}

// markIndex records an array index so that its parentheses are not removed
// and its parameters are not inlined, as x[i], x[(i)], and x[$i] differ
// when x is an associative array.
// Nested arithmetic expansions like x[$((i))] are left out,
// as those are always arithmetic and never string keys.
func (s *simplifier) markIndex(expr ArithmExpr) {
	switch expr := expr.(type) {
	case *BinaryArithm:
		s.inIndex[expr] = true
		s.markIndex(expr.X)
		s.markIndex(expr.Y)
	case *ParenArithm:
		s.inIndex[expr] = true
		s.markIndex(expr.X)
	case *UnaryArithm:
		// visit never inlines the parameters of a unary expression.
		s.markIndex(expr.X)
	}
}

func (s *simplifier) visit(node Node) {
	switch node := node.(type) {
	case *Assign:
		s.markIndex(node.Index)
	case *ArrayElem:
		s.markIndex(node.Index)
	case *CallArithm:
		// Zsh math functions declared with "functions -s -M"
		// take their argument as a string.
		for _, arg := range node.Args {
			s.markIndex(arg)
		}
	case *ParamExp:
		s.markIndex(node.Index)
		for _, sub := range node.Subscripts() {
			s.markIndex(sub)
		}

		if node.Slice == nil {
			break
		}
		s.noteAssigned(node, node.Slice.Offset, node.Slice.Length)
		node.Slice.Offset = s.removeParensArithm(node.Slice.Offset)
		node.Slice.Offset = s.inlineSimpleParams(node.Slice.Offset)
		node.Slice.Length = s.removeParensArithm(node.Slice.Length)
		node.Slice.Length = s.inlineSimpleParams(node.Slice.Length)
	case *ArithmExp:
		s.noteAssigned(node, node.X)
		node.X = s.removeParensArithm(node.X)
		node.X = s.inlineSimpleParams(node.X)
	case *ArithmCmd:
		s.noteAssigned(node, node.X)
		node.X = s.removeParensArithm(node.X)
		node.X = s.inlineSimpleParams(node.X)
	case *ParenArithm:
		if !s.inIndex[node] {
			node.X = s.removeParensArithm(node.X)
			node.X = s.inlineSimpleParams(node.X)
		}
	case *BinaryArithm:
		s.noteAssigned(node, node)
		if !s.inIndex[node] {
			node.X = s.inlineSimpleParams(node.X)
			node.Y = s.inlineSimpleParams(node.Y)
		}
	case *CmdSubst:
		node.Stmts = s.inlineSubshell(node.Stmts)
	case *Subshell:
		node.Stmts = s.inlineSubshell(node.Stmts)
	case *Word:
		node.Parts = s.simplifyWord(node.Parts)
	case *TestClause:
		node.X = s.simplifyGroupedTest(node.X)
	case *ParenTest:
		node.X = s.simplifyGroupedTest(node.X)
	case *BinaryTest:
		node.X = s.unquoteParams(node.X)
		node.X = s.removeNegateTest(node.X)
		if node.Op == TsMatchShort {
			s.modified = true
			node.Op = TsMatch
		}
		switch node.Op {
		case TsMatch, TsNoMatch:
			// unquoting enables globbing
		case TsReMatch:
			// unquoting turns a literal string into a regular expression
		default:
			node.Y = s.unquoteParams(node.Y)
		}
		node.Y = s.removeNegateTest(node.Y)
	case *UnaryTest:
		node.X = s.unquoteParams(node.X)
	}
}

func (s *simplifier) simplifyWord(wps []WordPart) []WordPart {
parts:
	for i, wp := range wps {
		dq, _ := wp.(*DblQuoted)
		if dq == nil || len(dq.Parts) != 1 {
			break
		}
		lit, _ := dq.Parts[0].(*Lit)
		if lit == nil {
			break
		}
		var sb strings.Builder
		escaped := false
		for _, r := range lit.Value {
			switch r {
			case char.Backslash:
				escaped = !escaped
				if escaped {
					continue
				}
			case char.SingleQuote:
				continue parts
			case char.Dollar, char.DoubleQuote, char.Backtick:
				escaped = false
			default:
				if escaped {
					continue parts
				}
				escaped = false
			}
			sb.WriteRune(r)
		}
		newVal := sb.String()
		if newVal == lit.Value {
			break
		}
		s.modified = true
		wps[i] = &SglQuoted{
			Left:   dq.Pos(),
			Right:  dq.End(),
			Dollar: dq.Dollar,
			Value:  newVal,
		}
	}
	return wps
}

func (s *simplifier) removeParensArithm(x ArithmExpr) ArithmExpr {
	for {
		par, _ := x.(*ParenArithm)
		if par == nil {
			return x
		}
		s.modified = true
		x = par.X
	}
}

func (s *simplifier) inlineSimpleParams(x ArithmExpr) ArithmExpr {
	w, _ := x.(*Word)
	if w == nil || len(w.Parts) != 1 {
		return x
	}
	pe, _ := w.Parts[0].(*ParamExp)
	if pe == nil || pe.Param == nil || !ValidName(pe.Param.Value) {
		// Not a POSIX-like parameter expansion, or not a valid name without `$`, like $3.
		return x
	}
	if !pe.simple() {
		// A complex parameter expansion can't be simplified.
		//
		// Note that index expressions can't generally be simplified
		// either. It's fine to turn ${a[0]} into a[0], but others like
		// a[*] are invalid in many shells including Bash.
		return x
	}
	if s.assigned[pe.Param.Value] {
		return x
	}
	s.modified = true
	return &Word{Parts: []WordPart{pe.Param}}
}

func (s *simplifier) inlineSubshell(stmts []*Stmt) []*Stmt {
	for len(stmts) == 1 {
		st := stmts[0]
		if st.Negated || st.Background || st.Coprocess || st.Disown ||
			len(st.Redirs) > 0 {
			break
		}
		sub, _ := st.Cmd.(*Subshell)
		if sub == nil {
			break
		}
		s.modified = true
		stmts = sub.Stmts
	}
	return stmts
}

func (s *simplifier) unquoteParams(x TestExpr) TestExpr {
	w, _ := x.(*Word)
	if w == nil || len(w.Parts) != 1 {
		return x
	}
	dq, _ := w.Parts[0].(*DblQuoted)
	if dq == nil || len(dq.Parts) != 1 {
		return x
	}
	if _, ok := dq.Parts[0].(*ParamExp); !ok {
		return x
	}
	s.modified = true
	w.Parts = dq.Parts
	return w
}

// simplifyGroupedTest simplifies a test which is all there is between its
// brackets or parentheses, where a double negation may leave parentheses.
func (s *simplifier) simplifyGroupedTest(x TestExpr) TestExpr {
	for {
		x = s.removeNegateTest(x)
		par, _ := x.(*ParenTest)
		if par == nil {
			return x
		}
		s.modified = true
		x = par.X
	}
}

func (s *simplifier) removeNegateTest(x TestExpr) TestExpr {
	for {
		u, _ := x.(*UnaryTest)
		if u == nil || u.Op != TsNot {
			return x
		}
		switch y := u.X.(type) {
		case *UnaryTest:
			switch y.Op {
			case TsEmpStr:
				y.Op = TsNempStr
			case TsNempStr:
				y.Op = TsEmpStr
			case TsNot:
				s.modified = true
				x = y.X
				continue
			default:
				return x
			}
			s.modified = true
			return y
		case *BinaryTest:
			switch y.Op {
			case TsMatch, TsMatchShort:
				y.Op = TsNoMatch
			case TsNoMatch:
				y.Op = TsMatch
			default:
				return x
			}
			s.modified = true
			return y
		}
		return x
	}
}
