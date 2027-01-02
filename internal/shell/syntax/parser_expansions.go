// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// unexpandableStart reports whether the ${ token just lexed starts an
// expansion that bash, POSIX shells and mksh can never expand, but which
// they only reject with "bad substitution" when the expansion runs: one that
// starts with a rune that cannot begin a parameter, like ${(%):-%x} or
// ${.sh.file}, or a special parameter followed by a word, like ${@name@}.
// Such expansions are common in scripts which run them only under zsh or
// ksh93, and in templates whose placeholders are filled in later.
func (p *Parser) unexpandableStart() bool {
	if !p.has(dialect.LazyParamExpansion) {
		return false
	}
	switch r := p.r; {
	case r == runeEOF || r == escNewl || paramNameRune(r) || r == char.Hash || r == char.Bang:
		return false
	case r == char.Percent:
		return !p.lang.In(dialect.LangMirBSDKorn)
	case singleRuneParam(r):
		next := p.peek()
		return paramNameRune(next) || next == char.LeftBrace || next == char.LeftParen
	}
	return true
}

// unexpandableAhead reports whether the ${ token just lexed starts an
// expansion which bash, POSIX shells and mksh accept when parsing but which
// holds text no expansion can, like the quotes in ${x"y"} or ${#"x"}, the
// word after the name in ${@ x} or the pattern after the subscript in
// ${a[@](a|b)}, so that they only reject it with "bad substitution" when it
// runs. The text up to the closing '}' is parsed with [Parser.probe] unless it
// is a parameter, with an optional prefix and subscript, which is followed
// by nothing or by an operator, as nearly every expansion is.
func (p *Parser) unexpandableAhead() bool {
	if p.probing || !p.has(dialect.LazyParamExpansion) || p.r == escNewl || p.r == runeEOF {
		return false
	}
	body, closed := p.textAhead(char.RightBrace)
	if !closed || plainParamExp(body) {
		return false
	}
	return p.probeParser().parsesBadParamText(body)
}

// plainParamExp reports whether body, the text of a parameter expansion
// between its ${ and }, is a parameter with an optional '#' or '!' prefix,
// and with an optional subscript if it is a name, followed by nothing or by
// the first rune of an operator, which never holds text that
// [Parser.unexpandableAhead] looks for.
func plainParamExp(body []byte) bool {
	rest := body
	if len(rest) > 1 && (rest[0] == char.Hash || rest[0] == char.Bang) {
		rest = rest[1:]
	}
	n := 0
	for n < len(rest) && paramNameRune(rest[n]) {
		n++
	}
	name := n > 0 && !char.Digit(rest[0])
	switch {
	case n > 0 && !name && !numberLiteral(string(rest[:n])):
		return false
	case n == 0 && len(rest) > 0 && singleRuneParam(rest[0]):
		n = 1
	case n == 0:
		return false
	}
	rest = rest[n:]
	if len(rest) > 0 && rest[0] == char.LeftBracket {
		if !name {
			return false
		}
		end, _, closed := closingAhead(char.RightBracket, func(i int) int {
			if i+1 < len(rest) {
				return int(rest[i+1])
			}
			return -1
		})
		if !closed {
			return false
		}
		rest = rest[end+2:]
	}
	return len(rest) == 0 || strings.IndexByte(textParamOperators, rest[0]) >= 0
}

// unexpandableParamExp parses an expansion which [Parser.unexpandableStart]
// or [Parser.unexpandableAhead] accepted as a literal holding its text, up to
// the '}' that closes it outside of quotes and nested braces, like the shells
// do.
func (p *Parser) unexpandableParamExp() *Lit {
	pos := p.pos
	var text strings.Builder
	text.WriteString(TextParamStart)
	depth, quote, escaped := 0, rune(0), false
	for ; ; p.rune() {
		r := p.r
		switch {
		case r == runeEOF:
			p.tok = _EOF
			p.matchingErr(pos, dollBrace, rightBrace)
			return p.lit(pos, text.String())
		case r == escNewl:
			continue
		case escaped:
			escaped = false
		case r == char.Backslash && quote != char.SingleQuote:
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == char.SingleQuote || r == char.DoubleQuote || r == char.Backtick:
			quote = r
		case r == char.LeftBrace:
			depth++
		case r == char.RightBrace && depth == 0:
			text.WriteRune(r)
			p.rune()
			l := p.lit(pos, text.String())
			p.next()
			return l
		case r == char.RightBrace:
			depth--
		}
		text.WriteRune(r)
	}
}

// paramExp parses a short or full parameter expansion, depending on whether
// [Parser.tok] is [dollar] or [dollBrace]. It returns nil if a [dollar] token
// does not form a valid parameter expansion, in which case it should be parsed
// as a literal.
func (p *Parser) paramExp() *ParamExp {
	outer := p.enterExpansion()
	// [ParamExp.Short] means we are parsing $exp rather than ${exp}.
	pe := &ParamExp{
		Dollar: p.pos,
		Short:  p.tok == dollar,
	}
	if !pe.Short && p.r == char.LeftParen {
		p.require(pe.Pos(), dialect.ParamFlags)
		pe.extras().Flags = p.paramFlags()
	}
	// Zsh-only prefixes that change how the parameter is expanded.
	// They may appear in any combination, like ${=^name}.
	// Doubling the rune (${==a}, ${~~a}, ${^^a}) forces the option off.
zshPrefixLoop:
	for p.lang.In(dialect.LangZsh) {
		var field *OptState
		switch p.r {
		case char.Equals:
			field = &pe.Split
		case char.Tilde:
			field = &pe.GlobSubst
		case char.Caret:
			field = &pe.RcExpand
		default:
			break zshPrefixLoop
		}
		next, after := p.peekTwo()
		state := OptOn
		check := next
		if rune(next) == p.r {
			state = OptOff
			check = after
		}
		if check == utf8.RuneSelf || check == char.RightBrace {
			break zshPrefixLoop
		}
		// For the short form, only treat as a prefix if followed by something
		// that could start a parameter name or another zsh prefix.
		if pe.Short && check != char.Equals && check != char.Tilde && check != char.Caret &&
			!paramNameStartRune(check) {
			break zshPrefixLoop
		}
		if state == OptOff {
			p.rune() // consume the first of the doubled pair
		}
		p.rune()
		*field = state
	}
	if !pe.Short || p.lang.In(dialect.LangZsh) {
		// Prefixes, like ${#name} to get the length of a variable.
		// Note that zsh allows the short forms $#name and $+name too,
		// but not $%name nor $!name.
		switch p.r {
		case char.Hash:
			if p.paramNameStart(pe) {
				pe.Length = true
			}
		case char.Percent:
			if !pe.Short && p.paramNameStart(pe) {
				p.require(pe.Pos(), dialect.ParamWidth)
				pe.Width = true
			}
		case char.Bang:
			if !pe.Short && p.paramNameStart(pe) {
				p.require(pe.Pos(), dialect.IndirectExpansion)
				pe.Excl = true
			}
		case char.Plus:
			if p.paramNameStart(pe) {
				p.require(pe.Pos(), dialect.ParamIsSet)
				pe.IsSet = true
			}
		case char.At:
			if p.lang.In(dialect.LangKsh93) && !pe.Short && p.paramNameStart(pe) {
				pe.Attributes = true
			}
		}
	}
	if pe = p.paramExpParameter(pe); pe == nil {
		p.leaveExpansion(outer)
		return nil // just "$"
	}
	// In short mode, any indexing or suffixes is not allowed, and we don't require '}'.
	// Zsh is an exception: $foo[1] and $foo[1,3] are valid. Note that $1[x] does not qualify.
	if pe.Short {
		if p.lang.In(dialect.LangZsh) && p.r == char.LeftBracket && (len(p.val) != 1 || !char.Digit(p.val[0])) &&
			p.quotedSubscriptCloses(outer) {
			p.pos = p.nextPos()
			p.rune()
			pe.Index = p.subscript(pe.Param)
			p.tok = rightBrack // tells next that the word goes on
		}
		p.leaveExpansion(outer)
		p.next()
		return pe
	}
	// Index expressions like ${foo[1]}. Note that expansion suffixes can be combined,
	// like ${foo[@]//replace/with}.
	if p.r == char.LeftBracket {
		p.require(p.nextPos(), dialect.Arrays)
		// In zsh some of these like ${@[-1]} or ${*[1,3]} work,
		// so we don't do this sort of check at all.
		if !p.lang.In(dialect.LangZsh) && pe.Param != nil && !p.validVarName(pe.Param.Value) {
			p.paramTextErr(p.nextPos(), msgSpecialIndex)
		}
		p.pos = p.nextPos()
		p.rune()
		pe.Index = p.subscript(pe.Param)
		switch {
		case p.lang.In(dialect.LangZsh):
			for p.r == char.LeftBracket {
				p.pos = p.nextPos()
				p.rune()
				pe.extras().Subscripts = append(pe.Subscripts(), p.eitherIndex())
			}
		case !p.has(dialect.ElementReferences) && p.r == char.LeftBracket:
			p.require(p.nextPos(), dialect.MultipleSubscripts)
		}
		if elems := p.refElems(); len(elems) > 0 {
			pe.extras().Elems = elems
		}
	}
	if p.r == char.Backslash && p.lang.In(dialect.LangZsh) && escapableParamOp(p.peek()) {
		p.rune()
		pe.EscapedOp = true
	}
	tokRune := p.r
	p.pos = p.nextPos()
	p.tok = p.paramToken(p.r)
	if p.tok == rightBrace {
		pe.Rbrace = p.pos
		p.leaveExpansion(outer)
		p.next()
		return pe
	}
	// Zsh applies ${#name} to the result of any further operator,
	// so ${#name%pat} is the length of ${name%pat}.
	zshLength := pe.Length && p.lang.In(dialect.LangZsh)
	if p.tok != _EOF && p.tok != illegalTok && (pe.Length && !zshLength || pe.Width || pe.IsSet || pe.Attributes) && !p.kshCountNames(pe) {
		p.curErr(msgCombinedOperators)
	}
	switch p.tok {
	case slash, dblSlash: // pattern search and replace
		p.require(p.pos, dialect.SearchReplace)
		pe.Repl = &Replace{All: p.tok == dblSlash}
		p.paramExpReplace(pe.Repl, p.tok)
	case colon: // slicing
		if p.lang.In(dialect.LangZsh) && p.r == char.Slash {
			p.rune()
			pe.Repl = &Replace{Whole: true}
			p.paramExpReplace(pe.Repl, slash)
			break
		}
		if p.zshModifiersAhead() {
			p.zshModifiers(pe)
			break
		}
		p.require(p.pos, dialect.Slicing)
		pe.Slice = &Slice{}
		colonPos := p.pos
		p.quote = paramExpSlice
		if p.next(); p.tok != colon {
			pe.Slice.Offset = p.sliceArithm(colonPos)
		}
		colonPos = p.pos
		if !p.zshModifiersAhead() && p.got(colon) {
			pe.Slice.Length = p.sliceArithm(colonPos)
		}
		if p.zshModifiersAhead() {
			p.zshModifiers(pe)
			break
		}
		// Need to use a different matched style so arithm errors
		// get reported correctly
		p.leaveExpansion(outer)
		pe.Rbrace = p.pos
		p.matchedArithm(pe.Dollar, dollBrace, rightBrace)
		return pe
	case caret, dblCaret, comma, dblComma: // upper/lower case
		p.require(p.pos, dialect.CaseConversion)
		pe.Exp = p.paramExpExp()
	case at, star:
		switch {
		case p.kshCountNames(pe):
			pe.Names = ParNamesOperator(p.tok)
			p.next()
		case p.tok == star && !pe.Excl:
			p.paramTextErr(p.pos, msgParamOperator, p.tok)
		case pe.Excl && p.r == char.RightBrace:
			p.require(pe.Pos(), dialect.NamesPrefix, p.tok)
			pe.Names = ParNamesOperator(p.tok)
			p.next()
		case p.tok == at:
			p.require(p.pos, dialect.ParamTransformation)
			fallthrough
		default:
			pe.Exp = p.paramExpExp()
		}
	case plus, colPlus, minus, colMinus, quest, colQuest, assgn, colAssgn,
		perc, dblPerc, hash, dblHash, colHash, colPerc, colPipe, colStar,
		colColAssgn, colCaret, colDblCaret:
		pe.Exp = p.paramExpExp()
	case _EOF:
	default:
		if paramNameRune(tokRune) {
			if pe.Param != nil {
				p.paramTextErr(p.pos, msgNoWordAfter, pe.Param.Value)
			} else {
				p.paramTextErr(p.pos, msgNestedParamWord)
			}
		} else {
			p.paramTextErr(p.pos, msgParamOperator, string(tokRune))
		}
	}
	if p.tok != _EOF && p.tok != rightBrace {
		p.tok = p.paramToken(p.r)
	}
	p.leaveExpansion(outer)
	pe.Rbrace = p.matched(pe.Dollar, dollBrace, rightBrace)
	return pe
}

// zshModifiersAhead reports whether the current token is the colon before a
// zsh modifier like :h or :s/a/b/, rather than one before the offset or the
// length of a slice, which zsh tells apart by the rune after the colon.
func (p *Parser) zshModifiersAhead() bool {
	return p.tok == colon && p.lang.In(dialect.LangZsh) && (p.r == char.Ampersand || char.Letter(p.r))
}

// zshModifiers parses zsh modifiers like the :h2 and :gs/a/b/ of
// ${name:h2:gs/a/b/}, with the colon before the first one as the current token.
func (p *Parser) zshModifiers(pe *ParamExp) {
	p.startOperand(colon)
	p.quote = paramExpModifier
	extras := pe.extras()
	for p.tok == colon {
		p.operand.delims = 0
		p.next()
		w := p.getWord()
		if w == nil {
			w = p.wordOne(&Lit{ValuePos: p.pos, ValueEnd: p.pos})
		}
		extras.Modifiers = append(extras.Modifiers, w)
	}
	p.endOperand()
}

// escapableParamOp reports whether r starts an operator which zsh's grammar
// lets a backslash precede, like in ${name\:#pattern}.
func escapableParamOp(r byte) bool {
	switch r {
	case char.Colon, char.Hash, char.Percent, char.Slash, char.Minus, char.Plus, char.Equals, char.Question:
		return true
	}
	return false
}

// kshCountNames reports whether the current token is the "@" or "*" of
// ksh93's ${#prefix@} or ${#prefix*}, which count the variables whose names
// start with prefix.
func (p *Parser) kshCountNames(pe *ParamExp) bool {
	return p.lang.In(dialect.LangKsh93) && pe.Length && (p.tok == at || p.tok == star) && p.r == char.RightBrace
}

// paramNameStart reports whether a parameter name can begin after a prefix rune
// such as the '#' in ${#foo}, consuming the prefix rune if so.
// Only the long form allows a quoted nested expansion like ${#"$(foo)"} or EOF;
// in the short form the prefix rune is the parameter itself, as in "$#" or $#"$foo".
func (p *Parser) paramNameStart(pe *ParamExp) bool {
	r := p.peek()
	if paramNameStartRune(r) || (r == char.Dot && !pe.Short && p.has(dialect.Namespaces)) || (!pe.Short && (r == char.DoubleQuote || r == utf8.RuneSelf)) {
		p.rune()
		return true
	}
	return false
}

func (p *Parser) nestedParameterStart(pe *ParamExp) (left token, quotePos Pos) {
	if pe.Short {
		return illegalTok, Pos{}
	}
	if p.r == char.DoubleQuote {
		quotePos = p.nextPos()
		p.rune()
	}
	if p.r != char.Dollar {
		if quotePos.IsValid() {
			return dollar, quotePos
		}
		return illegalTok, Pos{}
	}
	switch p1 := p.peek(); p1 {
	case char.LeftBrace, char.LeftParen:
		p.pos = p.nextPos()
		p.require(p.pos, dialect.NestedParams)
		if p.err != nil {
			return illegalTok, Pos{}
		}
		p.rune()
		if p1 == char.LeftBrace {
			p.rune()
			left = dollBrace
		} else { // '('
			left = p.dollParenToken()
		}
	}
	return left, quotePos
}

func (p *Parser) paramExpParameter(pe *ParamExp) *ParamExp {
	// Check for Zsh nested parameter expressions like ${(f)"$(foo)"}.
	if left, quotePos := p.nestedParameterStart(pe); left != illegalTok {
		var wp WordPart
		quoted := p.operand.quoted
		p.operand.quoted = quoted || quotePos.IsValid()
		switch p.tok = left; p.tok {
		case dollBrace: // ${#${nested parameter}}
			p.enterNode()
			wp = p.paramExp()
			p.leaveNode()
		case dollParen: // ${#$(nested command)}
			wp = p.cmdSubst()
		case dollDblParen: // ${(#)$((nested arithmetic))}
			wp = p.arithmExp(p.tok)
		default: // dollar
			p.paramTextErr(pe.Pos(), msgNestedParam)
		}
		p.operand.quoted = quoted
		if quotePos.IsValid() {
			if p.r != char.DoubleQuote {
				p.tok = p.paramToken(p.r)
				if p.tok == illegalTok {
					p.paramTextErr(pe.Pos(), msgNestedParam)
				} else {
					p.quoteErr(quotePos, dblQuote)
				}
			}
			pe.extras().NestedParam = &DblQuoted{
				Left:  quotePos,
				Right: p.nextPos(),
				Parts: []WordPart{wp},
			}
			p.rune()
		} else {
			pe.extras().NestedParam = wp
		}
		return pe
	}
	// The parameter name itself, like $foo or $?.
	switch p.r {
	case char.Question, char.Minus, char.Hash:
		if pe.Length && p.peek() != char.RightBrace {
			// actually ${#-default} or ${##prefix}, not ${#-} or ${##};
			// fix the ambiguity
			pe.Length = false
			pos := p.nextPos()
			pe.Param = p.lit(posAddCol(pos, -1), TextHash)
			pe.Param.ValueEnd = pos
			break
		}
		fallthrough
	case char.At, char.Asterisk, char.Bang, char.Dollar:
		r, pos := p.r, p.nextPos()
		p.rune()
		pe.Param = p.lit(pos, string(r))
	default:
		// Note that $1a is equivalent to ${1}a, but ${1a} is not.
		// POSIX Shell says the latter is unspecified behavior, so match Bash's behavior.
		pos := p.nextPos()
		if pe.Short && p.lang.In(dialect.LangZsh) && char.Digit(p.r) {
			// Zsh reads every digit of a short positional parameter,
			// so $10 is ${10} rather than ${1}0.
			for p.newLit(p.r); char.Digit(p.r); p.rune() {
			}
			p.val = p.endLit()
		} else if pe.Short && singleRuneParam(p.r) {
			p.val = string(p.r)
			p.rune()
		} else {
			// With ksh93, ${a.b} and ${.sh.version} name variables too,
			// and with zsh those in a namespace, like ${.a.b}.
			dots := !pe.Short && (p.lang.In(dialect.LangKsh93) || p.r == char.Dot && p.has(dialect.Namespaces))
			for p.newLit(p.r); p.r != runeEOF; p.rune() {
				if !paramNameRune(p.r) && p.r != escNewl && (!dots || p.r != char.Dot) {
					break
				}
			}
			p.val = p.endLit()
			if !numberLiteral(p.val) && !p.validVarName(p.val) && !p.kshNamePrefix(pe, p.val) {
				if pe.Short {
					return nil // just "$"
				}
				if p.lang.In(dialect.LangZsh) && p.val == textNone {
					// Zsh allows omitting the parameter name, e.g. ${:-word}.
					return pe
				}
				p.paramTextErr(pos, msgParamName)
			}
		}
		pe.Param = p.lit(pos, p.val)
	}
	return pe
}

// paramExpReplace parses the pattern and the replacement of a search and
// replace expansion, with [Parser.r] at the rune after the operator op.
func (p *Parser) paramExpReplace(repl *Replace, op token) {
	p.startOperand(op)
	p.quote = paramExpRepl
	p.next()
	repl.Orig = p.getWord()
	p.quote = paramExpExp
	if p.tok == slash {
		if p.operand.nesting == nestParenPairs {
			p.operand.nesting = nestNothing
		}
		p.next()
		repl.With = p.getWord()
	}
	p.endOperand()
}

func (p *Parser) paramExpExp() *Expansion {
	op := ParExpOperator(p.tok)
	switch op {
	case MatchEmpty, MatchEmptyPercent, ArrayExclude, ArrayIntersect, AssignAlways, ArrayZip, ArrayZipLongest:
		p.require(p.pos, dialect.ParamArgument, op)
	}
	p.startOperand(p.tok)
	p.quote = paramExpExp
	p.next()
	if op == OtherParamOps {
		if !p.tok.isLit() {
			p.curErr(msgOperatorLiteral)
		}
		switch p.val {
		case paramOpAttributes, paramOpKeyValue, paramOpUpperFirst, paramOpAssign, paramOpExpand, paramOpQuotedKeyValue, paramOpLower, paramOpPrompt, paramOpUpper:
			p.require(p.pos, dialect.BashTransformation)
		case TextHash:
			p.require(p.pos, dialect.HashTransformation)
		case paramOpQuote:
		}
	}
	exp := &Expansion{Op: op, Word: p.getWord()}
	p.endOperand()
	return exp
}

// subscriptFlags lexes the parenthesized flags of a zsh subscript like
// ${a[(flags)b]}, with [Parser.r] at the opening paren, leaving the rune after
// ')' as next.
func (p *Parser) subscriptFlags() *Lit {
	lparen := p.startFlags()
	for p.r != runeEOF && p.r != char.RightParen {
		p.rune()
	}
	return p.endFlags(lparen)
}

// paramFlags lexes the flags of a zsh expansion like ${(flags)name}, as
// [Parser.subscriptFlags] does. The arguments of a flag may hold a ')', like
// in ${(j:):)name}.
//
// For now, for simplicity, we parse flags as just a literal.
// In the future, parsing as a word is better for cases like `${(ps.$sep.)val}`.
func (p *Parser) paramFlags() *Lit {
	lparen := p.startFlags()
	for p.r != runeEOF && p.r != char.RightParen {
		flag := p.r
		p.rune()
		if ParamFlagArguments(flag) > 0 {
			p.flagArguments()
		}
	}
	return p.endFlags(lparen)
}

// flagArguments lexes the arguments of a zsh flag, each between delimiters
// like the two in (l:5::-:), with [Parser.r] at the first delimiter.
func (p *Parser) flagArguments() {
	open := p.r
	if open == char.RightParen || open == runeEOF {
		return
	}
	closer := ClosingDelimiter(open)
	for p.r == open {
		pos := p.nextPos()
		depth := 0
		for p.rune(); p.r != closer || depth > 0 && closer == char.RightBrace; p.rune() {
			switch p.r {
			case runeEOF:
				p.tok = _EOF
				p.closerErr(pos, string(closer), msgFlagArgument, string(closer))
				return
			case char.Backslash:
				if next := p.peek(); next == char.LeftBrace || next == char.RightBrace {
					p.rune()
				}
			case char.Dollar:
				if p.operand.quoted && p.peek() == char.LeftBrace {
					p.rune()
					depth++
				}
			case char.LeftBrace:
				if !p.operand.quoted {
					depth++
				}
			case char.RightBrace:
				if depth == 0 {
					p.posErr(pos, msgFlagArgument, string(closer))
					return
				}
				depth--
			}
		}
		p.rune()
	}
}

func (p *Parser) startFlags() (lparen Pos) {
	lparen = p.nextPos()
	p.rune()
	p.pos = p.nextPos()
	p.newLit(p.r)
	return lparen
}

func (p *Parser) endFlags(lparen Pos) *Lit {
	p.val = p.endLit()
	if p.r != char.RightParen {
		p.tok = _EOF // we can only get here due to EOF
		p.matchingErr(lparen, leftParen, rightParen)
	}
	flags := p.lit(p.pos, p.val)
	p.rune()
	return flags
}
