// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func (p *Parser) testClause(s *Stmt) {
	tc := &TestClause{Left: p.pos}
	old := p.preNested(testExpr)
	p.next()
	if tc.X = p.testExprOr(); tc.X == nil {
		p.followErrExp(tc.Left, dblLeftBrack)
	}
	// Like the comments in a for clause's header,
	// the comments inside the test belong to its statement.
	s.Comments = append(s.Comments, p.accComs...)
	p.accComs = nil
	p.quote = old.quote // what follows the "]]" is not part of the test
	tc.Right = p.matchedRsrv(tc.Left, dblLeftBrack, dblRightBrack)
	p.postNested(old)
	s.Cmd = tc
}

// testExprOr parses a test expression, in which || binds less tightly than
// &&, like bash, mksh, ksh93 and zsh evaluate it: a && b || c is
// (a && b) || c, and a || b && c is a || (b && c).
func (p *Parser) testExprOr() TestExpr {
	return p.testExprList(orOr, p.testExprAnd)
}

func (p *Parser) testExprAnd() TestExpr {
	return p.testExprList(andAnd, p.testExprBinary)
}

// testExprList parses one or more operands joined by op, grouping them from
// the right, like a || (b || c).
func (p *Parser) testExprList(op token, operand func() TestExpr) TestExpr {
	p.got(_Newl)
	left := operand()
	if left == nil || p.tok != op {
		return left
	}
	b := &BinaryTest{
		OpPos: p.pos,
		Op:    BinTestOperator(op),
		X:     left,
	}
	p.next()
	p.enterNode()
	b.Y = p.testExprList(op, operand)
	p.leaveNode()
	if b.Y == nil {
		p.followErrExp(b.OpPos, b.Op)
	}
	p.settle(b)
	return b
}

// testExprBinary parses one or more comparisons joined by their operators,
// without the && or || around them, so that the shell's precedence applies.
func (p *Parser) testExprBinary() TestExpr {
	p.got(_Newl)
	left := p.testExprUnary()
	if left == nil {
		return left
	}
	for {
		if p.tok == _Newl {
			if _, lone := left.(*Word); lone {
				p.require(p.pos, dialect.TestLineBreak, descLoneWord)
			}
			p.next()
		}
		switch p.tok {
		case andAnd, orOr, _EOF, rightParen:
			return left
		case _LitWord:
			if p.val == TextDoubleRightBracket {
				return left
			}
			if lw, ok := left.(*Word); ok && binaryTestOps[p.val] == 0 && p.zshModuleTestName(p.val) {
				left = p.zshInfixModuleTest(lw)
				continue
			}
			if p.tok = token(binaryTestOps[p.val]); p.tok == illegalTok {
				p.curErr(msgTestOperator, p.val)
			}
		case rdrIn, rdrOut:
		case _LitRedir:
			p.curErr(msgTestDescriptor, p.val)
		case _Lit:
			p.curErr(msgTestOperatorLiteral)
		default:
			p.curErr(msgTestOperator, p.tok)
		}
		b := &BinaryTest{
			OpPos: p.pos,
			Op:    BinTestOperator(p.tok),
			X:     left,
		}
		if b.Op == TsReMatch {
			p.require(p.pos, dialect.RegexTest)
			if !p.lang.In(dialect.LangZsh) { // where it is like any other word
				p.rxOpenParens, p.rxOpenBracks = 0, 0
				// TODO(mvdan): Using nested states within a regex will break in
				// all sorts of ways. The better fix is likely to use a stop
				// token, like we do with heredocs.
				p.quote = testExprRegexp
			}
		}
		if _, ok := b.X.(*Word); !ok {
			p.posErr(b.OpPos, msgComplexTest,
				AndTest, OrTest, dblRightBrack)
		}
		p.next()
		b.Y = p.testOperand(token(b.Op), b.OpPos)
		p.settle(b)
		left = b
	}
}

func (p *Parser) testExprUnary() TestExpr {
	switch p.tok {
	case _EOF, rightParen:
		return nil
	case _LitRedir:
		p.curErr(msgTestDescriptor, p.val)
	case _LitWord:
		op := token(unaryTestOps[p.val])
		switch op {
		case exclMark:
			if !p.startsGlob() {
				p.tok = op
			}
		case illegalTok:
		case tsRefVar: // not available in mksh nor zsh
			if p.has(dialect.TestNameRef) {
				p.tok = op
			}
		case tsModif: // not available in mksh
			if p.has(dialect.TestModified) {
				p.tok = op
			}
		default:
			p.tok = op
		}
	}
	switch p.tok {
	case exclMark:
		u := &UnaryTest{OpPos: p.pos, Op: TsNot}
		p.next()
		p.enterNode()
		u.X = p.testExprBinary()
		p.leaveNode()
		if u.X == nil {
			p.followErrExp(u.OpPos, u.Op)
		}
		p.settle(u)
		return u
	case tsExists, tsRegFile, tsDirect, tsCharSp, tsBlckSp, tsNmPipe,
		tsSocket, tsSmbLink, tsSticky, tsGIDSet, tsUIDSet, tsGrpOwn,
		tsUsrOwn, tsModif, tsRead, tsWrite, tsExec, tsNoEmpty,
		tsFdTerm, tsEmpStr, tsNempStr, tsOptSet, tsVarSet, tsRefVar:
		u := &UnaryTest{OpPos: p.pos, Op: UnTestOperator(p.tok)}
		name := p.val
		p.next()
		if p.lang.In(dialect.LangZsh) && p.testOperandsEnd() {
			// An operator alone is a word like any other, as in `[[ -f ]]`.
			return p.wordOne(&Lit{ValuePos: u.OpPos, ValueEnd: posAddCol(u.OpPos, len(name)), Value: name})
		}
		u.X = p.testOperand(token(u.Op), u.OpPos)
		return u
	case leftParen:
		pe := &ParenTest{Lparen: p.pos}
		p.next()
		if pe.X = p.testExprOr(); pe.X == nil {
			p.followErrExp(pe.Lparen, leftParen)
		}
		pe.Rparen = p.matched(pe.Lparen, leftParen, rightParen)
		return pe
	case _LitWord:
		if p.val == TextDoubleRightBracket || p.stopToken() {
			return nil
		}
		fallthrough
	default:
		if w := p.getWord(); w != nil {
			if mt := p.zshPrefixModuleTest(w); mt != nil {
				return mt
			}
			return w
		}
		// otherwise we'd return a typed nil above
		return nil
	}
}

// testOperand parses the word after the operator op at pos.
func (p *Parser) testOperand(op token, pos Pos) *Word {
	if p.tok == _Newl {
		p.require(p.pos, dialect.TestLineBreak, descOperand)
		p.next()
	}
	if p.tok == _LitWord {
		switch p.val {
		case TextDoubleRightBracket:
			// mksh takes any word, and ksh93 any regex.
			if p.lang.In(dialect.LangMirBSDKorn) || op == tsReMatch && p.lang.In(dialect.LangKsh93) {
				break
			}
			p.followErr(pos, op, noQuote(descWord))
		case TextRightBrace:
			if p.lang.In(dialect.LangZsh) {
				p.followErr(pos, op, noQuote(descWord))
			}
		}
	}
	return p.followWordTok(op, pos)
}

// zshModuleTestName reports whether name, read where a test operator could
// be, names a zsh condition provided by a module: zsh accepts any word
// starting with '-' there and looks the condition up when the test runs.
func (p *Parser) zshModuleTestName(name string) bool {
	return p.lang.In(dialect.LangZsh) && len(name) > 1 && name[0] == char.Minus
}

// zshPrefixModuleTest parses the arguments of a prefix zsh condition provided
// by a module, like [[ -prefix -c ]] or [[ -between 1 a b ]], after its name
// w. It returns nil if w is not such a name, or if what follows is a binary
// operator, in which case w is its left operand.
func (p *Parser) zshPrefixModuleTest(w *Word) *ModuleTest {
	if len(w.Parts) != 1 {
		return nil
	}
	name, ok := w.Parts[0].(*Lit)
	if !ok || !p.zshModuleTestName(name.Value) || unaryTestOps[name.Value] != 0 {
		return nil
	}
	if p.tok == _LitWord && binaryTestOps[p.val] != 0 {
		return nil
	}
	mt := &ModuleTest{Name: name}
	for !p.testOperandsEnd() {
		arg := p.getWord()
		if arg == nil {
			break
		}
		mt.Args = append(mt.Args, arg)
	}
	if len(mt.Args) == 0 {
		return nil
	}
	return mt
}

// zshInfixModuleTest parses an infix zsh condition provided by a module, like
// [[ $s -pcre-match pat ]], whose name is the current token, after its left
// operand.
func (p *Parser) zshInfixModuleTest(left *Word) *ModuleTest {
	mt := &ModuleTest{Left: left, Name: p.lit(p.pos, p.val)}
	p.next()
	p.got(_Newl)
	if arg := p.getWord(); arg != nil {
		mt.Args = []*Word{arg}
	} else {
		p.followErr(mt.Name.Pos(), mt.Name.Value, noQuote(descWord))
	}
	return mt
}

// testOperandsEnd reports whether the current token, or the one after a
// newline, ends the operands of a zsh test expression.
func (p *Parser) testOperandsEnd() bool {
	p.got(_Newl)
	switch p.tok {
	case _EOF, andAnd, orOr, rightParen:
		return true
	case _LitWord:
		return p.val == TextDoubleRightBracket
	}
	return false
}
