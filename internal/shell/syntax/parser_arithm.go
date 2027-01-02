package syntax

import (
	"bytes"
	"errors"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// compact specifies whether we allow spaces between expressions.
// This is true for let
func (p *Parser) arithmExpr(compact bool) ArithmExpr {
	p.enterNode()
	defer p.leaveNode()
	return p.arithmExprComma(compact)
}

// These function names are inspired by Bash's expr.c

func (p *Parser) arithmExprComma(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprAssign, Comma)
}

func (p *Parser) arithmExprAssign(compact bool) ArithmExpr {
	// Assign is different from the other binary operators because it's
	// right-associative and needs to check that it's placed after a name
	value := p.arithmExprTernary(compact)
	switch BinAritOperator(p.tok) {
	case AddAssgn, SubAssgn, MulAssgn, QuoAssgn, RemAssgn, AndAssgn,
		OrAssgn, XorAssgn, ShlAssgn, ShrAssgn, Assgn,
		AndBoolAssgn, OrBoolAssgn, XorBoolAssgn, PowAssgn:
		if compact && p.spaced {
			return value
		}
		if !p.isArithName(value) {
			p.notName = true
			p.posErr(p.pos, msgFollowName, p.tok)
		}
		pos := p.pos
		tok := p.tok
		p.nextArithOp(compact)
		p.enterNode()
		y := p.arithmExprAssign(compact)
		p.leaveNode()
		if y == nil {
			p.followErrExp(pos, tok)
		}
		return &BinaryArithm{
			OpPos: pos,
			Op:    BinAritOperator(tok),
			X:     value,
			Y:     y,
		}
	}
	return value
}

func (p *Parser) arithmExprTernary(compact bool) ArithmExpr {
	value := p.arithmExprLor(compact)
	if BinAritOperator(p.tok) != TernQuest || (compact && p.spaced) {
		return value
	}

	if value == nil {
		p.curErr(msgFollowExpr, p.tok)
	}
	questPos := p.pos
	p.nextArithOp(compact)
	if BinAritOperator(p.tok) == TernColon {
		p.followErrExp(questPos, TernQuest)
	}
	var trueExpr ArithmExpr
	if p.lang.In(dialect.LangZsh) {
		// zsh reads the operand between ? and : at the precedence of ?:
		// itself, so an assignment or a comma there needs parentheses.
		p.enterNode()
		trueExpr = p.arithmExprTernary(compact)
		p.leaveNode()
	} else {
		trueExpr = p.arithmExpr(compact)
	}
	if trueExpr == nil {
		p.followErrExp(questPos, TernQuest)
	}
	if BinAritOperator(p.tok) != TernColon {
		p.posErr(questPos, msgTernaryAfter, colon, quest)
	}
	colonPos := p.pos
	p.nextArithOp(compact)
	p.enterNode()
	falseExpr := p.arithmExprTernary(compact)
	p.leaveNode()
	if falseExpr == nil {
		p.followErrExp(colonPos, TernColon)
	}
	return &BinaryArithm{
		OpPos: questPos,
		Op:    TernQuest,
		X:     value,
		Y: &BinaryArithm{
			OpPos: colonPos,
			Op:    TernColon,
			X:     trueExpr,
			Y:     falseExpr,
		},
	}
}

func (p *Parser) arithmExprLor(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprLand, OrArit, XorBool)
}

func (p *Parser) arithmExprLand(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprBor, AndArit)
}

func (p *Parser) arithmExprBor(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprBxor, Or)
}

func (p *Parser) arithmExprBxor(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprBand, Xor)
}

func (p *Parser) arithmExprBand(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprEquality, And)
}

func (p *Parser) arithmExprEquality(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprComparison, Eql, Neq)
}

func (p *Parser) arithmExprComparison(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprShift, Lss, Gtr, Leq, Geq)
}

func (p *Parser) arithmExprShift(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprAddition, Shl, Shr)
}

func (p *Parser) arithmExprAddition(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprMultiplication, Add, Sub)
}

func (p *Parser) arithmExprMultiplication(compact bool) ArithmExpr {
	return p.arithmExprBinary(compact, p.arithmExprPower, Mul, Quo, Rem)
}

func (p *Parser) arithmExprPower(compact bool) ArithmExpr {
	// Power is different from the other binary operators because it's right-associative
	value := p.arithmExprUnary(compact)
	if BinAritOperator(p.tok) != Pow || (compact && p.spaced) {
		return value
	}

	if value == nil {
		p.curErr(msgFollowExpr, p.tok)
	}

	op := p.tok
	pos := p.pos
	p.nextArithOp(compact)
	p.enterNode()
	y := p.arithmExprPower(compact)
	p.leaveNode()
	if y == nil {
		p.followErrExp(pos, op)
	}
	return &BinaryArithm{
		OpPos: pos,
		Op:    BinAritOperator(op),
		X:     value,
		Y:     y,
	}
}

func (p *Parser) arithmExprUnary(compact bool) ArithmExpr {
	if !compact {
		p.got(_Newl)
	}

	switch op := UnAritOperator(p.tok); op {
	case CharCode, LitCharCode:
		if !p.charCodeOperand() {
			break
		}
		ue := &UnaryArithm{OpPos: p.pos, Op: op}
		p.nextArith(compact)
		p.enterNode()
		ue.X = p.arithmExprValue(compact)
		p.leaveNode()
		if ue.X == nil {
			p.followErr(ue.OpPos, ue.Op, noQuote(descName))
		}
		return ue
	case Not, BitNegation, Plus, Minus:
		ue := &UnaryArithm{OpPos: p.pos, Op: op}
		p.nextArithOp(compact)
		p.enterNode()
		ue.X = p.arithmExprUnary(compact)
		p.leaveNode()
		if ue.X == nil {
			p.followErrExp(ue.OpPos, ue.Op)
		}
		return ue
	}
	return p.arithmExprValue(compact)
}

// charCodeOperand reports whether the current '#' or "##" token applies to a
// name or an expansion which directly follows it, as in zsh's #name, the code
// of the first character of the value of name. Any other '#' where an operand
// is due is the number of arguments.
func (p *Parser) charCodeOperand() bool {
	return p.lang.In(dialect.LangZsh) &&
		(paramNameRune(p.r) || p.r == char.Dollar || p.r == char.Backtick && !p.backquoteEnd())
}

func (p *Parser) arithmExprValue(compact bool) ArithmExpr {
	var x ArithmExpr
	switch p.tok {
	case addAdd, subSub:
		ue := &UnaryArithm{OpPos: p.pos, Op: UnAritOperator(p.tok)}
		p.nextArith(compact)
		literal := p.tok == _LitWord
		p.enterNode()
		ue.X = p.arithmExprValue(compact)
		p.leaveNode()
		_, paren := ue.X.(*ParenArithm)
		if !literal && (paren && !p.lang.In(dialect.LangZsh) || !p.isArithName(ue.X)) {
			p.followErr(ue.OpPos, ue.Op, noQuote(descLiteral))
		}
		return ue
	case leftParen:
		pe := &ParenArithm{Lparen: p.pos}
		p.nextArithOp(compact)
		pe.X = p.followArithm(leftParen, pe.Lparen)
		pe.Rparen = p.matched(pe.Lparen, leftParen, rightParen)
		if p.quote == paramExpArithm && p.tok == _LitWord {
			// Zsh subscripts never get here, so this only reports the error.
			p.require(pe.Lparen, dialect.SubscriptFlags)
		}
		x = pe
	case leftBrack:
		if p.lang.In(dialect.LangZsh) && p.quote&(arithmExpr|arithmExprLet|arithmExprCmd) != 0 {
			return p.zshOutputBase(compact)
		}
		p.curErr(msgFollowIndexName, p.tok)
	case quest, hash:
		if !p.lang.In(dialect.LangZsh) {
			return nil
		}
		// Where an operand is due, zsh reads ? as $? and # as $#.
		x = p.wordOne(p.lit(p.pos, p.tok.String()))
		p.next()
	case colon:
		p.curErr(msgTernaryBefore, quest, colon)
	case period:
		if !char.Digit(p.r) {
			return nil
		}
		// A float like .5, which only zsh and ksh93 support, lexes as a
		// literal there; see [Parser.next].
		p.require(p.pos, dialect.FloatArithmetic)
		return nil
	case _LitWord:
		l := p.getLit()
		if p.tok == leftParen && !p.spaced && ValidName(l.Value) {
			x = p.callArithm(l)
			break
		}
		if p.tok != leftBrack {
			x = p.wordOne(l)
			break
		}
		if !p.validVarName(l.Value) {
			p.curErr(msgFollowIndexName, p.tok)
		}
		pe := &ParamExp{Short: true, Param: l}
		pe.Index = p.eitherIndex()
		// Bash and mksh, like ksh93, accept further subscripts as in
		// a[i][j] when parsing, and reject or misread them only when
		// running.
		for p.tok == leftBrack && !p.spaced && p.has(dialect.RepeatedSubscripts) {
			pe.extras().Elems = append(pe.Elems(), RefElem{Index: p.eitherIndex()})
		}
		x = p.wordOne(pe)
	case bckQuote:
		if p.quote == arithmExprLet && p.openBquotes > 0 {
			return nil
		}
		fallthrough
	default:
		if w := p.getWord(); w != nil {
			x = w
		} else {
			return nil
		}
	}

	if compact && p.spaced {
		return x
	}
	if !compact {
		p.got(_Newl)
	}

	// we want real nil, not (*Word)(nil) as that
	// sets the type to non-nil and then x != nil
	if p.tok == addAdd || p.tok == subSub {
		if !p.isArithName(x) {
			p.notName = true
			p.curErr(msgFollowName, p.tok)
		}
		u := &UnaryArithm{
			Post:  true,
			OpPos: p.pos,
			Op:    UnAritOperator(p.tok),
			X:     x,
		}
		p.nextArith(compact)
		return u
	}
	return x
}

// zshOutputBase parses zsh's output base for an arithmetic expression, like
// `[#16]` in `$(( [#16] x + 1 ))`, followed by the expression it applies to.
func (p *Parser) zshOutputBase(compact bool) ArithmExpr {
	fa := &FlagsArithm{Brackets: true}
	lbrack := p.pos
	old := p.quote
	p.quote = runeByRune
	p.pos = p.nextPos()
	for p.newLit(p.r); p.r != runeEOF && p.r != char.RightBracket; p.rune() {
	}
	p.val = p.endLit()
	if p.r != char.RightBracket {
		p.tok = _EOF // we can only get here due to EOF
		p.matchingErr(lbrack, leftBrack, rightBrack)
	}
	fa.Flags = p.lit(p.pos, p.val)
	p.rune()
	p.quote = old
	p.nextArith(compact)
	if fa.X = p.arithmExpr(compact); fa.X == nil {
		p.followErrExp(lbrack, leftBrack)
	}
	return fa
}

// callArithm parses a zsh math function call like atan(y, x),
// whose arguments are separated by commas.
func (p *Parser) callArithm(name *Lit) *CallArithm {
	p.require(p.pos, dialect.MathCalls)
	ca := &CallArithm{Name: name, Lparen: p.pos}
	p.enterNode()
	p.nextArith(false)
	sepTok, sepPos := leftParen, ca.Lparen
	for p.tok != rightParen || len(ca.Args) > 0 {
		arg := p.arithmExprAssign(false)
		if arg == nil {
			p.followErrExp(sepPos, sepTok)
		}
		ca.Args = append(ca.Args, arg)
		if BinAritOperator(p.tok) != Comma {
			break
		}
		sepTok, sepPos = p.tok, p.pos
		p.nextArith(false)
	}
	p.leaveNode()
	ca.Rparen = p.matched(ca.Lparen, leftParen, rightParen)
	return ca
}

// nextArith consumes a token.
// It returns true if compact and the token was followed by spaces
func (p *Parser) nextArith(compact bool) bool {
	p.next()
	if compact && p.spaced {
		return true
	}
	if !compact {
		p.got(_Newl)
	}
	return false
}

func (p *Parser) nextArithOp(compact bool) {
	pos := p.pos
	tok := p.tok
	if p.nextArith(compact) {
		p.followErrExp(pos, tok)
	}
}

// arithmExprBinary is used for all left-associative binary operators
func (p *Parser) arithmExprBinary(compact bool, nextOp func(bool) ArithmExpr, operators ...BinAritOperator) ArithmExpr {
	openNodes := p.openNodes
	value := nextOp(compact)
	for {
		foundOp := BinAritOperator(p.tok)
		if !slices.Contains(operators, foundOp) || (compact && p.spaced) {
			p.openNodes = openNodes
			return value
		}

		if value == nil {
			p.curErr(msgFollowExpr, p.tok)
		}
		// Each operator in a chain nests the syntax tree one level deeper.
		p.enterNode()

		pos := p.pos
		p.nextArithOp(compact)
		y := nextOp(compact)
		if y == nil {
			p.followErrExp(pos, foundOp)
		}

		value = &BinaryArithm{
			OpPos: pos,
			Op:    foundOp,
			X:     value,
			Y:     y,
		}
	}
}

// isArithName reports whether left can be assigned to: a name or an element,
// text which may expand to one, either of these in double quotes, which the
// shells remove first, or, in zsh and mksh, in parentheses.
func (p *Parser) isArithName(left ArithmExpr) bool {
	if paren, ok := left.(*ParenArithm); ok {
		return p.lang.In(dialect.LangZsh|dialect.LangMirBSDKorn) && p.quote != arithmExprLet && p.isArithName(paren.X)
	}
	w, ok := left.(*Word)
	if !ok || len(w.Parts) == 0 {
		return false
	}
	parts := w.Parts
	if quoted, ok := parts[0].(*DblQuoted); ok && len(parts) == 1 && !quoted.Dollar {
		parts = quoted.Parts
		if p.elementText(parts) {
			return true
		}
	}
	if len(parts) == 1 {
		switch wp := parts[0].(type) {
		case *Lit:
			return p.validVarName(wp.Value)
		case *ParamExp:
			if wp.nakedIndex() {
				return true
			}
		}
	}
	return runtimeName(parts)
}

// elementText reports whether parts, the text of a quoted word, spell an
// element such as a[1] or a[$i].
func (p *Parser) elementText(parts []WordPart) bool {
	if len(parts) == 0 {
		return false
	}
	first, ok := parts[0].(*Lit)
	if !ok {
		return false
	}
	last, ok := parts[len(parts)-1].(*Lit)
	if !ok || last.Value[len(last.Value)-1] != char.RightBracket {
		return false
	}
	open := strings.IndexByte(first.Value, char.LeftBracket)
	return open > 0 && p.validVarName(first.Value[:open])
}

// runtimeName reports whether parts hold an expansion and may expand to a name,
// like x$i in $(( x$i = 1 )) or $ref in $(( $ref++ )), as the shells expand
// the words of an arithmetic expression before evaluating it.
func runtimeName(parts []WordPart) bool {
	expands := false
	for i, part := range parts {
		switch part := part.(type) {
		case *Lit:
			if part.Value == textNone || (i == 0 && char.Digit(part.Value[0])) {
				return false
			}
			for j := range len(part.Value) {
				if !paramNameRune(part.Value[j]) {
					return false
				}
			}
		case *ParamExp:
			if part.nakedIndex() {
				return false
			}
			expands = true
		case *CmdSubst, *ArithmExp:
			expands = true
		default:
			return false
		}
	}
	return expands
}

// unsignedPrefix consumes the '#' with which mksh reads the expression opened
// at left as unsigned, and reports whether there is one. Repeating it has no
// effect. In zsh, a leading '#' belongs to the first operand.
func (p *Parser) unsignedPrefix(left Pos) bool {
	if p.lang.In(dialect.LangZsh) || p.tok != hash {
		return false
	}
	p.require(left, dialect.UnsignedExpressions)
	for p.got(hash) {
	}
	return true
}

// sliceArithm parses the offset or the length of a slice, after its colon.
func (p *Parser) sliceArithm(colonPos Pos) ArithmExpr {
	pos := p.pos
	if !p.unsignedPrefix(pos) {
		return p.followArithm(colon, colonPos)
	}
	return &UnaryArithm{OpPos: pos, Op: Unsigned, X: p.followArithm(colon, colonPos)}
}

func (p *Parser) followArithm(ftok token, fpos Pos) ArithmExpr {
	x := p.arithmExpr(false)
	if x == nil {
		p.followErrExp(fpos, ftok)
	}
	return x
}

func (p *Parser) peekArithmEnd() bool {
	return p.tok == rightParen && p.r == char.RightParen
}

func (p *Parser) arithmMatchingErr(pos Pos, left, right token) {
	switch p.tok {
	case _Lit, _LitWord:
		p.curErr(msgArithmOperator, p.val)
	case leftBrack:
		p.curErr(msgFollowIndexName, leftBrack)
	case colon:
		p.curErr(msgTernaryBefore, quest, colon)
	case rightParen, _EOF:
		p.matchingErr(pos, left, right)
	case period:
		p.require(p.pos, dialect.FloatArithmetic)
	default:
		if p.quote&allArithmExpr != 0 {
			p.curErr(msgArithmOperator, p.tok)
		}
		p.matchingErr(pos, left, right)
	}
}

func (p *Parser) matchedArithm(lpos Pos, left, right token) {
	if !p.got(right) {
		p.arithmMatchingErr(lpos, left, right)
	}
}

func (p *Parser) arithmEnd(ltok token, lpos Pos, old saveState) Pos {
	if !p.peekArithmEnd() {
		if p.recoverCloser(dblRightParen.String()) {
			return recoveredPos
		}
		p.arithmMatchingErr(lpos, ltok, dblRightParen)
	}
	p.rune()
	p.postNested(old)
	pos := p.pos
	p.next()
	return pos
}

// probeParser returns [Parser.probe], set up for the language of p.
func (p *Parser) probeParser() *Parser {
	if p.probe == nil {
		p.probe = NewParser()
		p.probe.probing = true
	}
	p.probe.lang = p.lang
	return p.probe
}

// parsesArithm reports whether src parses as the expression of an arithmetic
// command, if left is "((", or of an arithmetic expansion, if it is "$((",
// outside zsh.
// An expression which is only wrong in what it means, like assigning to
// something other than a name, which is how ShellCheck reads it too, one
// using a feature of another language, like floating point numbers outside
// zsh and ksh93, and one nested too deeply count as one, so that the problem
// is reported rather than the text read as commands.
func (p *Parser) parsesArithm(src []byte, left token) bool {
	p.reset()
	p.f = &File{}
	p.src = bytes.NewReader(src)
	p.rune()
	p.quote = arithmExpr
	if left == dblLeftParen {
		p.quote = arithmExprCmd
	}
	p.next()
	p.unsignedPrefix(p.pos)
	expr := p.arithmExpr(false)
	if p.err == nil && p.tok != _EOF {
		p.arithmMatchingErr(p.pos, left, dblRightParen)
	}
	if _, ok := errors.AsType[LangError](p.err); ok || p.notName || p.tooDeep {
		return true
	}
	return expr != nil && p.err == nil
}

// parsesSubscriptArithm reports whether src, the text of a subscript, parses
// as an arithmetic expression. Unlike with [Parser.parsesArithm], one using a
// feature of another language does not count as one, like the `.` in `a.b`,
// except for a decimal number like `0.5`, which ShellCheck too reads as
// arithmetic, so that the decimal is reported.
func (p *Parser) parsesSubscriptArithm(src []byte) bool {
	p.reset()
	p.f = &File{}
	p.src = bytes.NewReader(src)
	p.rune()
	p.quote = paramExpArithm
	p.next()
	expr := p.arithmExpr(false)
	if p.err == nil && p.tok == period {
		return decimalBefore(src, int(p.pos.Offset()))
	}
	return expr != nil && p.err == nil && p.tok == _EOF
}

// parsesBadParamText reports whether body, the text of a parameter expansion
// between its ${ and }, fails to parse first on text which an expansion
// cannot hold; see [Parser.unexpandableAhead].
func (p *Parser) parsesBadParamText(body []byte) bool {
	p.reset()
	p.f = &File{}
	src := make([]byte, 0, len(TextParamStart)+len(body)+len(TextRightBrace))
	src = append(append(append(src, TextParamStart...), body...), char.RightBrace)
	p.src = bytes.NewReader(src)
	p.rune()
	p.next()
	p.paramExp()
	return p.badParamText
}

// decimalBefore reports whether the period at offset dot in src ends the
// integer part of a decimal number, rather than a name like the `a` in `a.b`.
func decimalBefore(src []byte, dot int) bool {
	if dot >= len(src) || src[dot] != char.Dot {
		return false
	}
	start := dot
	for start > 0 && char.Digit(src[start-1]) {
		start--
	}
	return start < dot && (start == 0 || !char.Letter(src[start-1]) && src[start-1] != char.Underscore)
}

// parsesStmts reports whether src parses as a non-empty list of statements.
func (p *Parser) parsesStmts(src []byte) bool {
	f, err := p.Parse(bytes.NewReader(src), textNone)
	return err == nil && len(f.Stmts) > 0
}
