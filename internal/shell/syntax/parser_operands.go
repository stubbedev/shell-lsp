// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// operandState is how the text of a parameter expansion is read, such as its
// operand, which is the word in ${name:-word}.
type operandState struct {
	// quoted is set when a single quote is text, as the expansion is within
	// double quotes, a here-document or arithmetic.
	quoted  bool
	nesting operandNesting
	// slashText is set when the operand's first byte is a slash which is text.
	slashText bool
	// openers is the length of [Parser.openers] before the operand.
	openers int32

	// delims is how many delimiters the arguments of the current zsh modifier
	// still need, and delim is that delimiter, or zero before the first one.
	delims uint8
	delim  rune
}

// operandNesting is which brackets a shell looks for the end of an operand
// outside of.
type operandNesting uint8

const (
	// nestNothing ends the operand at the first '}', like bash and dash do.
	nestNothing operandNesting = iota
	// nestBraces is how zsh reads unquoted text.
	nestBraces
	// nestParens is how mksh reads the pattern to remove.
	nestParens
	// nestParenPairs is how mksh reads the pattern to replace, where a '(' after
	// a ')' pairs up with it too.
	nestParenPairs
	// nestPattern is how ksh93 reads a pattern: parentheses, braces and bracket
	// expressions nest, and those which do not match are errors.
	nestPattern
)

// opener is a bracket left open in an operand.
type opener struct {
	tok token
	pos Pos
}

// closer returns the bracket which pairs up with the opener.
func (o opener) closer() token {
	switch o.tok {
	case leftParen:
		return rightParen
	case rightParen:
		return leftParen
	case leftBrack:
		return rightBrack
	}
	return rightBrace
}

// expansionState is what [Parser.enterExpansion] replaces.
type expansionState struct {
	quote   quoteState
	operand operandState
}

func (p *Parser) enterExpansion() expansionState {
	outer := expansionState{p.quote, p.operand}
	p.operand = operandState{quoted: p.quotesExpansion(), openers: int32(len(p.openers))}
	p.quote = runeByRune
	return outer
}

// quotesExpansion reports whether a single quote is text in an expansion which
// starts at the current token.
func (p *Parser) quotesExpansion() bool {
	switch {
	case p.quote&expansionText != 0:
		return p.operand.quoted
	case p.lang.In(dialect.LangMirBSDKorn) && p.quote&allArithmExpr != 0:
		return false // mksh wants the quote closed there
	}
	return p.quote&quotedText != 0 && p.has(dialect.LiteralOperandQuotes)
}

func (p *Parser) leaveExpansion(outer expansionState) {
	p.quote, p.operand = outer.quote, outer.operand
}

// startOperand sets how the operand of the operator op, which starts at
// [Parser.r], is read.
func (p *Parser) startOperand(op token) {
	if p.lang.In(dialect.LangZsh) {
		if !p.operand.quoted {
			p.operand.nesting = nestBraces
		}
		return
	}
	switch op {
	case hash, dblHash, perc, dblPerc, slash, dblSlash:
	default:
		return
	}
	p.operand.quoted = false
	switch {
	case p.lang.In(dialect.LangMirBSDKorn):
		p.operand.nesting = nestParens
		if op == slash || op == dblSlash {
			p.operand.nesting = nestParenPairs
		}
	case p.lang.In(dialect.LangKsh93):
		p.operand.nesting = nestPattern
		if p.r == char.LeftParen && op != dblPerc {
			p.posErr(p.nextPos(), msgPatternStart, leftParen)
		}
	}
}

// endOperand reports the brackets which the input ended within.
func (p *Parser) endOperand() {
	open := p.openers[p.operand.openers:]
	for i := len(open) - 1; i >= 0 && p.tok == _EOF && p.err == nil; i-- {
		if open[i].tok == leftBrack {
			continue
		}
		right := open[i].closer()
		if !p.recoverCloser(right.String()) {
			p.closerErr(open[i].pos, right.String(), msgUnmatched, p.tok, open[i].tok, right)
		}
	}
	p.openers = p.openers[:p.operand.openers]
}

// unclosedGroup returns the parenthesis which the rest of the input is within,
// if mksh read on past the '}' of the expansion because of it, so that an error
// does not blame a quote which comes after that.
func (p *Parser) unclosedGroup() *opener {
	if p.tok != _EOF || p.operand.nesting != nestParens && p.operand.nesting != nestParenPairs || !p.inGroup() {
		return nil
	}
	return &p.openers[len(p.openers)-1]
}

// innermostOpener returns the last bracket left open in the operand, or
// [illegalTok] if there is none.
func (p *Parser) innermostOpener() token {
	if len(p.openers) == int(p.operand.openers) {
		return illegalTok
	}
	return p.openers[len(p.openers)-1].tok
}

// endsOperand reports whether a '}' ends the operand. Unlike the other
// brackets, a '[' without its ']' is plain text.
func (p *Parser) endsOperand() bool {
	for _, open := range p.openers[p.operand.openers:] {
		if open.tok != leftBrack {
			return false
		}
	}
	return true
}

func (p *Parser) openBracket(tok token) {
	p.openers = append(p.openers, opener{tok, p.nextPos()})
}

func (p *Parser) closeBracket() { p.openers = p.openers[:len(p.openers)-1] }

// operandBracket follows r, a bracket which is part of the text of an operand.
func (p *Parser) operandBracket(r rune) {
	switch p.operand.nesting {
	case nestBraces:
		switch r {
		case char.LeftBrace:
			p.openBracket(leftBrace)
		case char.RightBrace:
			p.closeBracket()
		}
	case nestParens:
		switch {
		case r == char.LeftParen:
			p.openBracket(leftParen)
		case r == char.RightParen && p.innermostOpener() == leftParen:
			p.closeBracket()
		}
	case nestParenPairs:
		opening, closing := leftParen, rightParen
		switch r {
		case char.LeftParen:
		case char.RightParen:
			opening, closing = closing, opening
		default:
			return
		}
		if p.innermostOpener() == closing {
			p.closeBracket()
		} else {
			p.openBracket(opening)
		}
	case nestPattern:
		p.patternBracket(r)
	}
}

// inGroup reports whether a parenthesis is open in the operand, so that a '/'
// does not end the pattern to replace.
func (p *Parser) inGroup() bool {
	top := p.innermostOpener()
	return top == leftParen || top == rightParen
}

// patternBracket is [Parser.operandBracket] for [nestPattern].
func (p *Parser) patternBracket(r rune) {
	top := p.innermostOpener()
	switch r {
	case char.LeftParen:
		p.openBracket(leftParen)
	case char.LeftBrace:
		p.openBracket(leftBrace)
	case char.LeftBracket:
		if top != leftBrack || bracketClass(p.peek()) {
			p.openBracket(leftBrack)
		}
	case char.RightBracket:
		switch top {
		case leftBrack:
			p.closeBracket()
		case leftParen:
			p.posErr(p.nextPos(), msgPatternCloser, rightBrack)
		}
	case char.RightBrace:
		for p.innermostOpener() == leftBrack {
			p.closeBracket()
		}
		if p.innermostOpener() == leftParen {
			p.posErr(p.openers[len(p.openers)-1].pos, msgUnmatched, rightBrace, leftParen, rightParen)
			return
		}
		p.closeBracket()
	case char.RightParen:
		// A brace without its '}' is plain text within parentheses.
		i := len(p.openers) - 1
		for i >= int(p.operand.openers) && p.openers[i].tok == leftBrace {
			i--
		}
		if i < int(p.operand.openers) || p.openers[i].tok != leftParen {
			p.posErr(p.nextPos(), msgPatternCloser, rightParen)
			return
		}
		p.openers = p.openers[:i]
	}
}

// bracketClass reports whether r, after a '[' within a bracket expression,
// starts an element with a ']' of its own, like [:space:], [.x.] or [=x=].
func bracketClass(r byte) bool {
	return r == char.Colon || r == char.Dot || r == char.Equals
}

// operandQuote lexes r if it starts a quoted string or an expansion within an
// operand, and returns [illegalTok] if it does not.
func (p *Parser) operandQuote(r rune) token {
	switch r {
	case char.DoubleQuote, char.Backtick:
		return p.regToken(r)
	case char.Dollar:
		if p.operand.quoted && p.lang.In(dialect.LangZsh) {
			return p.dqToken(r)
		}
		return p.regToken(r)
	case char.SingleQuote:
		if !p.operand.quoted {
			return p.regToken(r)
		}
	}
	return illegalTok
}

// advanceLitModifier lexes a literal in zsh modifiers, which ends at a ':'
// outside of the arguments of a modifier like s/a:b/c/.
func (p *Parser) advanceLitModifier(r rune) {
	tok := _LitWord
loop:
	for p.newLit(r); r != runeEOF; r = p.rune() {
		switch r {
		case char.Backslash: // escaped byte follows
			p.rune()
			continue
		case char.SingleQuote, char.DoubleQuote, char.Backtick, char.Dollar:
			if r == char.SingleQuote && p.operand.quoted {
				break
			}
			if p.operand.delim == 0 {
				p.operand.delims = 0
			}
			tok = _Lit
			break loop
		case char.LeftBrace:
			p.operandBracket(r)
		case char.RightBrace:
			if p.endsOperand() {
				break loop
			}
			p.operandBracket(r)
		}
		if !p.modifierText(r) {
			break loop
		}
	}
	p.tok, p.val = tok, p.endLit()
}

// modifierText follows the arguments of a zsh modifier at r, and reports
// whether r is part of the modifier rather than the ':' after it.
func (p *Parser) modifierText(r rune) bool {
	o := &p.operand
	switch {
	case o.delims == 0:
		switch r {
		case char.Colon:
			return false
		case zshModSubstitute:
			o.delims, o.delim = 2, 0
		case zshModRepeat, zshModWords:
			o.delims, o.delim = 1, 0
		}
	case o.delim == 0:
		o.delim = r
		if o.delims == 1 {
			o.delim = ClosingDelimiter(r)
		}
	case r == o.delim:
		o.delims--
	}
	return true
}

// quotedSubscriptCloses reports whether the '[' which is the current rune, after
// a name like $a in the text of a string, has the ']' which makes it a zsh
// subscript. Without one before the string ends, it is text.
func (p *Parser) quotedSubscriptCloses(outer expansionState) bool {
	var limit closeLimit
	switch {
	case outer.quote == dblQuotes:
		limit = endsAtDoubleQuote
	case outer.quote&hdocText != 0:
		limit = endsAtLine
	case outer.quote&operandText != 0 && outer.operand.quoted:
		limit = endsAtBrace
	default:
		return true
	}
	start := p.offs + int64(p.bsp)
	switch {
	case start < p.closedTo:
		return true
	case start < p.unclosedTo:
		return p.simpleSubscriptAhead(int(p.unclosedTo - start))
	}
	n, _, closed := p.closeAhead(0, char.RightBracket, limit)
	if closed {
		p.closedTo = start + int64(n)
	} else {
		p.unclosedTo = start + int64(n)
	}
	return closed
}

// simpleSubscriptAhead reports whether a ']' follows within limit bytes, before
// any '['. It is how the rest of a string with an unclosed subscript is read,
// which zsh never expands, so that no part of it is searched twice.
func (p *Parser) simpleSubscriptAhead(limit int) bool {
	for i := 0; i < limit; i++ {
		switch p.byteAhead(i) {
		case char.Backslash:
			i++
		case char.RightBracket:
			return true
		case char.LeftBracket:
			return false
		}
	}
	return false
}

// ClosingDelimiter returns the delimiter which ends an argument of a zsh flag
// that starts with open.
func ClosingDelimiter[T rune | byte](open T) T {
	switch open {
	case char.LeftParen:
		return char.RightParen
	case char.LeftBracket:
		return char.RightBracket
	case char.LeftBrace:
		return char.RightBrace
	case char.LessThan:
		return char.GreaterThan
	}
	return open
}

// ParamFlagArguments returns how many arguments the zsh parameter expansion
// flag takes at most.
func ParamFlagArguments[T rune | byte](flag T) int {
	switch flag {
	case zshFlagPadLeft, zshFlagPadRight:
		return 3
	case zshFlagMatch, zshFlagSplitWords, zshFlagExtra, zshFlagEscapes, zshFlagJoin, zshFlagSplit:
		return 1
	}
	return 0
}
