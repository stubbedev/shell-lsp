// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"bytes"
	"io"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// bytes that form or start a token
func regOps(r rune) bool {
	switch r {
	case char.Semicolon, char.DoubleQuote, char.SingleQuote, char.LeftParen, char.RightParen, char.Dollar, char.VerticalBar, char.Ampersand, char.GreaterThan, char.LessThan, char.Backtick:
		return true
	}
	return false
}

// tokenize these inside parameter expansions
func paramOps(r rune) bool {
	switch r {
	case char.RightBrace, char.Hash, char.Bang, char.Colon, char.Minus, char.Plus, char.Equals, char.Question, char.Percent, char.LeftBracket, char.RightBracket, char.Slash, char.Caret,
		char.Comma, char.At, char.Asterisk:
		return true
	}
	return false
}

// tokenize these inside arithmetic expansions
func arithmOps(r rune) bool {
	switch r {
	case char.Plus, char.Minus, char.Bang, char.Tilde, char.Asterisk, char.Slash, char.Percent, char.LeftParen, char.RightParen, char.Caret, char.LessThan, char.GreaterThan, char.Colon, char.Equals,
		char.Comma, char.Question, char.VerticalBar, char.Ampersand, char.LeftBracket, char.RightBracket, char.Hash, char.Dot:
		return true
	}
	return false
}

// letMetaRune reports whether r is a shell metacharacter which ends a let argument
// rather than being an arithmetic operator, as let arguments are regular words.
func letMetaRune(r rune) bool {
	switch r {
	case char.VerticalBar, char.Ampersand, char.LessThan, char.GreaterThan:
		return true
	}
	return false
}

// comment lexes a comment from its '#' to the end of the line, then the
// token which follows it.
func (p *Parser) comment() {
	r := p.rune()
	p.newLit(r)
runeLoop:
	for {
		switch r {
		case char.Newline, runeEOF:
			break runeLoop
		case escNewl:
			// A backslash has no meaning in a comment, so treat the
			// escaped newline as a backslash and a plain newline.
			p.litBs = append(p.litBs, char.Backslash, char.Newline)
			p.r, p.w = char.Newline, 1
			break runeLoop
		case char.Backtick:
			if p.backquoteEnd() {
				break runeLoop
			}
		}
		r = p.rune()
	}
	if p.keepComments {
		*p.curComs = append(*p.curComs, Comment{
			Hash: p.pos,
			Text: p.endLit(),
		})
	} else {
		p.litBs = nil
	}
	hash, trailing := p.pos, p.tok != _Newl
	p.next()
	if trailing {
		p.lineCom = hash
	}
}

func bquoteEscaped(b byte) bool {
	switch b {
	case char.Dollar, char.Backtick, char.Backslash:
		return true
	}
	return false
}

func dquoteEscaped(b byte) bool {
	switch b {
	case char.Dollar, char.Backtick, char.DoubleQuote, char.Backslash:
		return true
	}
	return false
}

// Sentinel rune values used by [Parser.rune]. They are above [utf8.MaxRune]
// so that they can never collide with runes decoded from the input.
const (
	runeEOF rune = utf8.MaxRune + 1 // the input ran out, or we stopped early
	escNewl rune = utf8.MaxRune + 2 // an escaped newline, "\\\n"
)

func (p *Parser) rune() rune {
	if p.r == char.Newline || p.r == escNewl {
		// p.r instead of b so that newline
		// character positions don't have col 0.
		p.line++
		p.col = 0
	}
	// TODO: an escaped "\r\n" has a width of 2,
	// so the line following it starts at column 2.
	p.col += int64(p.w)
	bquotes := 0
retry:
	if p.bsp >= uint(len(p.bs)) && p.fill() == 0 {
		// Necessary for the last position to be correct,
		// even if the buffer kept consumed bytes when a peek hit EOF.
		// TODO: this is not exactly intuitive; figure out a better way.
		p.bsp = uint(len(p.bs)) + 1
		p.r = runeEOF
		p.w = 1
		return p.r
	}
	if b := p.bs[p.bsp]; b < utf8.RuneSelf {
		p.bsp++
		switch b {
		case char.Nul:
			// Ignore null bytes while parsing, like bash.
			p.col++
			goto retry
		case char.CarriageReturn:
			if p.peek() == char.Newline { // \r\n turns into \n
				p.col++
				goto retry
			}
		case char.Backslash:
			if p.r == char.Backslash {
			} else if p.peek() == char.Newline {
				return p.escapedNewline(1, bquotes)
			} else if p1, p2 := p.peekTwo(); p1 == char.CarriageReturn && p2 == char.Newline { // \\\r\n turns into \\\n
				return p.escapedNewline(2, bquotes)
			}
			// TODO: why is this necessary to ensure correct position info?
			p.readEOF = false
			if p.openBquotes > 0 && p.bsp < uint(len(p.bs)) &&
				((bquotes < p.openBquotes && bquoteEscaped(p.bs[p.bsp])) ||
					// Backquotes within double quotes also escape double quotes.
					(bquotes < p.openBquoteDbls && p.bs[p.bsp] == char.DoubleQuote)) {
				// We turn backquote command substitutions into $(),
				// so we remove the extra backslashes needed by the backquotes.
				bquotes++
				p.col++
				goto retry
			}
		}
		if b == char.Backtick {
			p.lastBquoteEsc = bquotes
		}
		if p.litBs != nil {
			p.litBs = append(p.litBs, b)
		}
		p.w, p.r = 1, rune(b)
		return p.r
	}
decodeRune:
	var w int
	p.r, w = utf8.DecodeRune(p.bs[p.bsp:])
	if p.r == utf8.RuneError && !utf8.FullRune(p.bs[p.bsp:]) {
		// we need more bytes to read a full non-ascii rune
		if p.fill() > 0 {
			goto decodeRune
		}
	}
	if p.litBs != nil {
		p.litBs = append(p.litBs, p.bs[p.bsp:p.bsp+uint(w)]...)
	}
	p.bsp += uint(w)
	if p.r == utf8.RuneError && w == 1 {
		p.posErr(p.nextPos(), msgInvalidUTF8)
	}
	p.w = w
	return p.r
}

// escapedNewline consumes the newline of width w after the backslash just
// read, and records where its run of escaped newlines starts and ends.
// bquotes is the number of backslashes before it removed for backquotes.
func (p *Parser) escapedNewline(w, bquotes int) rune {
	if p.r != escNewl {
		p.escNewlPos = p.newPos(p.offs+int64(p.bsp)-1-int64(bquotes), p.col-int64(bquotes))
	}
	p.col += int64(w - 1)
	p.bsp += uint(w)
	p.escNewlEnd = p.offs + int64(p.bsp)
	p.w, p.r = w, escNewl
	return escNewl
}

// fill reads more bytes from the input src into readBuf.
// Any bytes that had not yet been used at the end of the buffer
// are slid into the beginning of the buffer, along with the bytes of the
// current rune, which newLit reads back.
// The number of read bytes is returned, which is at least one
// unless a read error occurred, such as [io.EOF].
func (p *Parser) fill() (n int) {
	if p.readEOF || p.r == runeEOF {
		// If the reader already gave us [io.EOF], do not try again.
		// If we decided to stop for any reason, do not bother reading either.
		return 0
	}
	start := int(p.bsp) - p.retained()
	p.offs += int64(start)
	left := len(p.bs) - start
	copy(p.readBuf[:left], p.readBuf[start:])
readAgain:
	n, err := 0, p.readErr
	if err == nil {
		n, err = p.src.Read(p.readBuf[left:])
		p.readErr = err
		if err == io.EOF {
			p.readEOF = true
		}
	}
	if n == 0 {
		if err == nil {
			goto readAgain
		}
		// don't use p.errPass as we don't want to overwrite p.tok
		if err != io.EOF {
			p.err = err
		}
		if left > 0 {
			p.bs = p.readBuf[:left]
		} else {
			p.bs = nil
		}
	} else {
		p.bs = p.readBuf[:left+n]
	}
	p.bsp = uint(int(p.bsp) - start)
	return n
}

// retained is the number of bytes before bsp which fill keeps: those of the
// current rune.
func (p *Parser) retained() int {
	return min(int(p.bsp), p.w)
}

// fits reports whether the buffer can hold the i bytes after the current
// rune, along with the bytes fill keeps, and still read one more.
func (p *Parser) fits(i int) bool {
	return p.retained()+i < len(p.readBuf)
}

func (p *Parser) nextKeepSpaces() {
	r := p.r
	if p.quote&(hdocBody|hdocBodyTabs|hdocBodyBlanks) == 0 {
		// Heredocs handle escaped newlines in a special way, but others do not.
		for r == escNewl {
			r = p.rune()
		}
	}
	p.pos = p.nextPos()
	switch p.quote {
	case runeByRune:
		p.tok = illegalTok
	case dblQuotes:
		switch r {
		case char.Backtick, char.DoubleQuote, char.Dollar:
			p.tok = p.dqToken(r)
		default:
			p.advanceLitDquote(r)
		}
	case zshSubscript:
		switch {
		case r == char.Backtick, r == char.Dollar:
			p.tok = p.dqToken(r)
		case r == char.RightBracket && p.zshSubDepth == 0:
			p.rune()
			p.tok = rightBrack
		default:
			p.advanceLitZshSubscript(r)
		}
	case extGlobPattern:
		switch {
		case r == char.Backtick, r == char.DoubleQuote, r == char.Dollar, r == char.SingleQuote:
			p.tok = p.regToken(r)
		case r == char.RightParen && p.extGlobDepth == 0:
			p.rune()
			p.tok = rightParen
		default:
			p.advanceLitExtGlob(r)
		}
	case globGroup:
		switch {
		case !p.groupTextEnd(r):
			p.advanceLitGroup(textNone)
		case r == char.LeftParen:
			p.rune()
			p.tok = leftParen
		case r == char.VerticalBar:
			p.rune()
			p.tok = or
		default:
			p.tok = p.regToken(r)
		}
	case hdocBody, hdocBodyTabs, hdocBodyBlanks:
		switch r {
		case char.Backtick, char.Dollar:
			p.tok = p.dqToken(r)
		default:
			p.advanceLitHdoc(r)
		}
	case paramExpKey:
		switch r {
		case char.RightBracket:
			p.tok = p.arithmToken(r)
		case char.Backtick, char.DoubleQuote, char.Dollar, char.SingleQuote:
			p.tok = p.regToken(r)
		default:
			p.advanceLitOther(r)
		}
	case paramExpModifier:
		if r == char.Colon && p.operand.delims == 0 {
			p.rune()
			p.tok = colon
			break
		}
		if quote := p.operandQuote(r); quote != illegalTok {
			p.tok = quote
		} else if r == char.RightBrace && p.endsOperand() {
			p.tok = p.paramToken(r)
		} else {
			p.advanceLitModifier(r)
		}
	case paramExpRepl:
		if r == char.Slash && !p.inGroup() {
			p.rune()
			p.tok = slash
			break
		}
		fallthrough
	case paramExpExp:
		if quote := p.operandQuote(r); quote != illegalTok {
			p.tok = quote
		} else if r == char.RightBrace && p.endsOperand() {
			p.tok = p.paramToken(r)
		} else {
			p.advanceLitOther(r)
		}
	}
	if p.err != nil {
		p.tok = _EOF
	}
}

func (p *Parser) next() {
	p.lineCom = Pos{}
	p.eqlOffs = -1
	if p.zshSplit {
		p.zshSplit, p.zshKeptRbrace = false, Pos{}
	}
	if p.zshRbrace.IsValid() {
		p.tok, p.val, p.pos = _LitWord, TextRightBrace, p.zshRbrace
		p.spaced, p.eqlOffs, p.zshSplit = true, -1, true
		p.zshRbrace = Pos{}
		return
	}
	if p.r == runeEOF {
		p.tok = _EOF
		return
	}
	p.spaced = false
	if p.quote&allKeepSpaces != 0 {
		p.nextKeepSpaces()
		return
	}
	r := p.r
	for r == escNewl {
		r = p.rune()
	}
	if p.quote == testExprRegexp && p.rxOpenParens+p.rxOpenBracks > 0 && (r == char.Space || r == char.Tab || r == char.Newline) {
		// Blanks within the parentheses of a regex are part of it, even
		// right after an expansion, like in `[[ $x =~ (^$y ) ]]`.
		p.pos = p.nextPos()
		p.advanceLitRe(r)
		return
	}
skipSpace:
	for {
		switch r {
		case runeEOF:
			p.tok = _EOF
			return
		case escNewl:
			r = p.rune()
		case char.Space, char.Tab, char.CarriageReturn:
			p.spaced = true
			r = p.rune()
		case char.Newline:
			if p.tok == _Newl {
				// merge consecutive newline tokens
				r = p.rune()
				continue
			}
			p.spaced = true
			p.tok = _Newl
			if p.quote == testExprRegexp {
				p.quote = testExpr
			}
			if p.quote != hdocWord && len(p.heredocs) > p.buriedHdocs {
				p.doHeredocs()
			}
			return
		default:
			break skipSpace
		}
	}
	if p.lang.In(dialect.LangZsh) && p.zshWordStart() {
		p.zshBraceDepth = 0 // unmatched braces start over in a new word
	}
	p.pos = p.nextPos()
	switch {
	case p.quote&allRegTokens != 0:
		switch r {
		case char.Semicolon, char.DoubleQuote, char.SingleQuote, char.LeftParen, char.RightParen, char.Dollar, char.VerticalBar, char.Ampersand, char.GreaterThan, char.LessThan, char.Backtick:
			if r == char.LessThan && p.lang.In(dialect.LangZsh) && p.zshNumRange() {
				p.advanceLitNone(r)
				return
			}
			p.tok = p.regToken(r)
		case char.Hash:
			// If we're parsing $foo#bar, ${foo}#bar, 'foo'#bar, or "foo"#bar,
			// #bar is a continuation of the same word, not a comment.
			if !p.spaced && p.wordCont {
				p.advanceLitNone(r)
				return
			}
			p.comment()
		case char.LeftBracket:
			// `[` only starts an `[idx]=val` element when it begins a new word;
			// otherwise it continues a glob like `foo[0-9]`.
			if p.quote == arrayElems && (p.spaced || p.tok == leftParen || p.tok == _Newl || p.tok == semicolon) {
				p.rune()
				p.tok = leftBrack
			} else {
				p.advanceLitNone(r)
			}
		case char.Equals:
			if p.peek() == char.LeftParen && (p.spaced || !p.wordCont || !p.lang.In(dialect.LangZsh)) {
				p.rune()
				p.rune()
				p.tok = assgnParen
			} else if p.quote == arrayElems && p.tok == rightBrack && !p.wordCont {
				p.rune()
				p.tok = assgn
			} else {
				p.advanceLitNone(r)
			}
		case char.Question, char.Asterisk, char.Plus, char.At, char.Bang:
			if r == char.Plus && p.quote == arrayElems && p.tok == rightBrack && !p.wordCont && p.peek() == char.Equals {
				p.rune() // the `=` may be part of `=(`
				p.tok = addAssgn
			} else if p.extendedGlob() {
				switch r {
				case char.Question:
					p.tok = globQuest
				case char.Asterisk:
					p.tok = globStar
				case char.Plus:
					p.tok = globPlus
				case char.At:
					p.tok = globAt
				case char.Bang:
					p.tok = globExcl
				}
				p.rune()
				p.rune()
			} else {
				p.advanceLitNone(r)
			}
		default:
			p.advanceLitNone(r)
		}
	case p.quote&allArithmExpr != 0 && r == char.Hash && !p.spaced && p.wordCont && (p.tok == rightBrace || p.tok == dollar):
		// Directly after an expansion, as in $(( ${base}#ff )), '#' continues
		// a number in that base rather than being an operator.
		p.advanceLitOther(r)
	case p.quote == paramExpArithm && r == char.Hash:
		// '#' is mksh's unsigned prefix, which only [ArithmExp] and [ArithmCmd]
		// can represent, so in a subscript it starts a literal instead;
		// it can be part of an associative array key, like in ${args[cmd,#]}.
		p.advanceLitOther(r)
	case p.quote == arithmExprLet && r == char.Hash && p.spaced:
		// Like in any other command, a '#' after a blank starts a comment.
		p.comment()
	case p.quote == arithmExprLet && letMetaRune(r):
		// Like a blank, a shell metacharacter ends a let argument.
		p.spaced = true
		p.tok = p.regToken(r)
	case p.quote&allArithmExpr != 0 && r == char.Dot && p.has(dialect.FloatArithmetic) && (paramNameRune(p.peek()) || p.peek() == char.Dollar):
		// A dotted name like .sh.value, or a float like .5.
		p.advanceLitOther(r)
	case p.quote&allArithmExpr != 0 && arithmOps(r):
		p.tok = p.arithmToken(r)
	case p.quote&allParamExp != 0 && paramOps(r):
		p.tok = p.paramToken(r)
	case p.quote == testExprRegexp:
		if p.wordCont && p.spaced {
			p.quote = testExpr
			goto skipSpace
		}
		ksh93 := p.lang.In(dialect.LangKsh93)
		switch r {
		case char.DoubleQuote, char.SingleQuote, char.Dollar, char.Backtick:
			p.tok = p.regToken(r)
		case char.Semicolon, char.Ampersand, char.GreaterThan, char.LessThan:
			if ksh93 {
				p.advanceLitRe(r)
			} else {
				p.tok = p.regToken(r)
			}
		case char.Hash:
			if p.spaced && !ksh93 {
				p.comment()
			} else {
				p.advanceLitRe(r)
			}
		case char.RightParen:
			if p.rxOpenParens > 0 || ksh93 {
				// continuation of open paren
				p.advanceLitRe(r)
			} else {
				p.tok = rightParen
				p.quote = testExpr
				p.rune() // we are tokenizing manually
			}
		default: // including '(', '|'
			p.advanceLitRe(r)
		}
	case regOps(r):
		p.tok = p.regToken(r)
	default:
		p.advanceLitOther(r)
	}
	if p.err != nil {
		p.tok = _EOF
	}
}

// extendedGlob determines whether we're parsing a Bash extended globbing expression.
// For example, whether `*` or `@` are followed by `(` to form `@(foo)`.
func (p *Parser) extendedGlob() bool {
	if p.lang.In(dialect.LangZsh) {
		// Zsh supports Bash extended globs via the KSH_GLOB option.
		// In Bash we would parse extended globs as [ExtGlob] nodes,
		// but trying to do that in Zsh would cause ambiguity with glob qualifiers.
		// Just like glob qualifiers, parse extended globs as literals in Zsh.
		return false
	}
	if p.val == TextFunction {
		// We don't support e.g. `function @() { ... }` at the moment, but we could.
		return false
	}
	return p.peek() == char.LeftParen
}

// anonFuncAhead reports whether the current '(' rune, following another '(',
// starts a zsh anonymous function like in `$(() { echo hi })` rather than
// an arithmetic expression. An arithmetic expression cannot start with ')',
// but `(())` and `$(())` are empty ones.
func (p *Parser) anonFuncAhead() bool {
	if !p.lang.In(dialect.LangZsh) {
		return false
	}
	next, after := p.peekTwo()
	return next == char.RightParen && after != char.RightParen
}

// dblParenArithm reports whether the "((" or "$((" being lexed, whose second
// '(' is the current rune, opens arithmetic. Like Bash, ksh, mksh and zsh, it
// does only if the ')' which closes that second '(' directly precedes another
// ')'; otherwise, as in "((cmd) || cmd)" or "$((cmd) | cmd)", it opens a
// subshell or command substitution whose first command is a subshell. Like
// ShellCheck, it also does not if the text in between parses as commands but
// not as an arithmetic expression, as in "((a $op b))" or
// "(([ -f a ] || [ -f b ]))", whose meaning only running the shell decides;
// zsh, which ShellCheck does not cover, keeps to its own rule. POSIX shells
// like dash read "$((" as arithmetic regardless.
// A "((" anywhere but in a command's place, like the header of a C-style for
// loop, is always arithmetic.
func (p *Parser) dblParenArithm(left token) bool {
	if !p.has(dialect.ArithmCommand) {
		return true
	}
	if left == dblLeftParen && (p.forHeader || p.quote&(noState|subCmd|subCmdBckquo|subCmdBraces|switchCase) == 0) {
		return true
	}
	n, closed := p.closingParenAhead()
	if !closed {
		return true
	}
	if p.byteAhead(n+1) != char.RightParen {
		return false
	}
	if p.probing || p.lang.In(dialect.LangZsh) {
		return true
	}
	body := p.bs[p.bsp : int(p.bsp)+n]
	probe := p.probeParser()
	return probe.parsesArithm(body, left) || !probe.parsesStmts(body)
}

// dollParenToken returns the token which starts with a '$' and the '(' that is
// the current rune: "$((" if it opens arithmetic, and "$(" otherwise.
func (p *Parser) dollParenToken() token {
	if p.rune() == char.LeftParen && !p.anonFuncAhead() && p.dblParenArithm(dollDblParen) {
		p.rune()
		return dollDblParen
	}
	return dollParen
}

// closingParenAhead finds the ')' which closes the '(' that is the current
// rune, skipping quoted and escaped characters, nested parentheses and the
// braces of parameter expansions, like Bash does to find the end of "((".
// It returns the offset of that ')' from the byte after the current rune,
// and false if the input ends first.
func (p *Parser) closingParenAhead() (int, bool) {
	n, _, closed := closingAhead(char.RightParen, p.byteAhead)
	return n, closed
}

// textAhead returns the text which starts at the current rune, after an
// opening '[' or "${", up to closer, the ']' or '}' which closes it, skipping
// what [Parser.closingParenAhead] does and nested brackets; false if the
// input ends first.
func (p *Parser) textAhead(closer byte) ([]byte, bool) {
	var first [utf8.UTFMax]byte
	w := utf8.EncodeRune(first[:], p.r)
	n, _, closed := closingAhead(closer, func(i int) int {
		if i < w {
			return int(first[i])
		}
		return p.byteAhead(i - w)
	})
	if !closed {
		return nil, false
	}
	return append(first[:w:w], p.bs[p.bsp:int(p.bsp)+n-w]...), true
}

// closingAhead finds closer, the ')' or ']' which closes an opener, reading
// the bytes after the opener with byteAt, which returns -1 at the end of the
// input. It also reports whether a blank stands in between which nothing
// quotes or nests.
func closingAhead(closer byte, byteAt func(int) int) (n int, blank, closed bool) {
	return closeAhead(append(make([]byte, 0, 8), closer), byteAt)
}

// closeAhead is [closingAhead] for closers, the last of which is the closer to
// find. The one before it, if any, ends the string which the text is in, whose
// quotes are text, and false is returned if it comes first.
func closeAhead(closers []byte, byteAt func(int) int) (n int, blank, closed bool) {
	outer := len(closers) - 1
	for i := 0; ; i++ {
		b := byteAt(i)
		if b < 0 {
			return 0, blank, false
		}
		top := closers[len(closers)-1]
		if b == int(top) {
			if closers = closers[:len(closers)-1]; len(closers) == outer {
				return i, blank, true
			}
			continue
		}
		switch top {
		case char.SingleQuote:
			continue
		case char.Backtick:
			if b == char.Backslash {
				i++
			}
			continue
		}
		if outer > 0 && top == closers[outer] {
			switch b {
			case int(closers[outer-1]):
				return 0, blank, false
			case char.SingleQuote, char.DoubleQuote:
				continue
			}
		}
		switch b {
		case char.Space, char.Tab:
			blank = blank || len(closers) == outer+1
		case char.Backslash:
			i++
		case char.Backtick, char.DoubleQuote:
			closers = append(closers, byte(b))
		case char.SingleQuote:
			if top != char.DoubleQuote {
				closers = append(closers, char.SingleQuote)
			}
		case char.Dollar:
			switch byteAt(i + 1) {
			case char.LeftParen:
				closers = append(closers, char.RightParen)
				i++
			case char.LeftBrace:
				closers = append(closers, char.RightBrace)
				i++
			}
		case char.LeftParen:
			if top == char.RightParen {
				closers = append(closers, char.RightParen)
			}
		case char.LeftBracket:
			if top == char.RightBracket {
				closers = append(closers, char.RightBracket)
			}
		}
	}
}

// byteAhead returns the byte i bytes after the current rune, reading more of
// the input and growing the read buffer as needed, or -1 if the input ends
// first.
func (p *Parser) byteAhead(i int) int {
	for int(p.bsp)+i >= len(p.bs) {
		if !p.fits(len(p.bs) - int(p.bsp)) {
			p.readBuf = append(p.readBuf, make([]byte, len(p.readBuf))...)
		}
		if p.fill() == 0 {
			return -1
		}
	}
	return int(p.bs[int(p.bsp)+i])
}

func (p *Parser) peek() byte {
	if int(p.bsp) >= len(p.bs) {
		p.fill()
	}
	if int(p.bsp) >= len(p.bs) {
		return utf8.RuneSelf
	}
	return p.bs[p.bsp]
}

func (p *Parser) peekTwo() (byte, byte) {
	// TODO: This should loop for slow readers, e.g. those providing one byte at
	// a time. Use a loop and test it with [testing/iotest.OneByteReader].
	if int(p.bsp+1) >= len(p.bs) {
		p.fill()
	}
	if int(p.bsp) >= len(p.bs) {
		return utf8.RuneSelf, utf8.RuneSelf
	}
	if int(p.bsp+1) >= len(p.bs) {
		return p.bs[p.bsp], utf8.RuneSelf
	}
	return p.bs[p.bsp], p.bs[p.bsp+1]
}

func (p *Parser) regToken(r rune) token {
	switch r {
	case char.SingleQuote:
		p.rune()
		return sglQuote
	case char.DoubleQuote:
		p.rune()
		return dblQuote
	case char.Backtick:
		// Don't call p.rune, as we need to work out p.openBquotes to
		// properly handle backslashes in the lexer.
		return bckQuote
	case char.Ampersand:
		switch p.rune() {
		case char.Ampersand:
			p.rune()
			return andAnd
		case char.GreaterThan:
			switch p.rune() {
			case char.VerticalBar:
				p.rune()
				return rdrAllClob
			case char.Bang:
				if p.lang.In(dialect.LangZsh) {
					p.rune()
					return rdrAllClob
				}
			case char.GreaterThan:
				switch p.rune() {
				case char.VerticalBar:
					p.rune()
					return appAllClob
				case char.Bang:
					if p.lang.In(dialect.LangZsh) {
						p.rune()
						return appAllClob
					}
				}
				return appAll
			}
			return rdrAll
		case char.VerticalBar:
			if p.lang.In(dialect.LangZsh) {
				p.rune()
				return andPipe
			}
		case char.Bang:
			if p.lang.In(dialect.LangZsh) {
				p.rune()
				return andBang
			}
		}
		return and
	case char.VerticalBar:
		switch p.rune() {
		case char.VerticalBar:
			p.rune()
			return orOr
		case char.Ampersand:
			if !p.has(dialect.PipeAll) {
				break
			}
			p.rune()
			return orAnd
		}
		return or
	case char.Dollar:
		switch p.rune() {
		case char.SingleQuote:
			if !p.has(dialect.AnsiQuotes) {
				break
			}
			p.rune()
			return dollSglQuote
		case char.DoubleQuote:
			if !p.has(dialect.LocalizedQuotes) {
				break
			}
			p.rune()
			return dollDblQuote
		case char.LeftBrace:
			p.rune()
			return dollBrace
		case char.LeftBracket:
			if !p.has(dialect.DollarBracketArithm) {
				// latter to not tokenise ${$[@]} as $[
				break
			}
			p.rune()
			return dollBrack
		case char.LeftParen:
			return p.dollParenToken()
		}
		return dollar
	case char.LeftParen:
		if p.rune() == char.LeftParen && p.has(dialect.ArithmCommand) && p.quote != testExpr && !p.anonFuncAhead() && p.dblParenArithm(dblLeftParen) {
			p.rune()
			return dblLeftParen
		}
		return leftParen
	case char.RightParen:
		p.rune()
		return rightParen
	case char.Semicolon:
		switch p.rune() {
		case char.Semicolon:
			if p.rune() == char.Ampersand {
				p.rune()
				return dblSemiAnd
			}
			return dblSemicolon
		case char.Ampersand:
			if !p.has(dialect.CaseFallthrough) {
				break
			}
			p.rune()
			return semiAnd
		case char.VerticalBar:
			if !p.has(dialect.CaseResume) {
				break
			}
			p.rune()
			return semiOr
		}
		return semicolon
	case char.LessThan:
		switch p.rune() {
		case char.LessThan:
			switch p.rune() {
			case char.Minus:
				p.rune()
				return dashHdoc
			case char.LessThan:
				p.rune()
				return wordHdoc
			case char.Hash:
				if p.lang.In(dialect.LangKsh93) {
					p.rune()
					return hashHdoc
				}
			}
			return hdoc
		case char.GreaterThan:
			if p.rune() == char.Semicolon && p.lang.In(dialect.LangKsh93) {
				p.rune()
				return rdrInOutTr
			}
			return rdrInOut
		case char.Hash:
			if !p.lang.In(dialect.LangKsh93) {
				break
			}
			if p.rune() == char.Hash {
				p.rune()
				return seekInCopy
			}
			return seekIn
		case char.Ampersand:
			p.rune()
			return dplIn
		case char.LeftParen:
			if !p.has(dialect.ProcessSubstitution) {
				break
			}
			p.rune()
			return cmdIn
		}
		return rdrIn
	case char.GreaterThan:
		switch p.rune() {
		case char.GreaterThan:
			switch p.rune() {
			case char.VerticalBar:
				p.rune()
				return appClob
			case char.Bang:
				if p.lang.In(dialect.LangZsh) {
					p.rune()
					return appClob
				}
			case char.Ampersand:
				if !p.lang.In(dialect.LangZsh) {
					break
				}
				switch p.rune() {
				case char.VerticalBar:
					p.rune()
					return appAllClob // >>&| is an alias for &>>|
				case char.Bang:
					p.rune()
					return appAllClob // >>&! is an alias for &>>|
				}
				return appAll // >>& is an alias for &>>
			}
			return appOut
		case char.Ampersand:
			r = p.rune()
			if p.lang.In(dialect.LangZsh) {
				switch r {
				case char.VerticalBar:
					p.rune()
					return rdrAllClob // >&| is an alias for &>|
				case char.Bang:
					p.rune()
					return rdrAllClob // >&! is an alias for &>|
				}
			}
			return dplOut
		case char.VerticalBar:
			p.rune()
			return rdrClob
		case char.Bang:
			if p.lang.In(dialect.LangZsh) {
				p.rune()
				return rdrClob
			}
		case char.Semicolon:
			if p.lang.In(dialect.LangKsh93) {
				p.rune()
				return rdrOutRepl
			}
		case char.Hash:
			if p.lang.In(dialect.LangKsh93) {
				p.rune()
				return seekOut
			}
		case char.LeftParen:
			if !p.has(dialect.ProcessSubstitution) {
				break
			}
			p.rune()
			return cmdOut
		}
		return rdrOut
	}
	panic(msgUnreachable)
}

func (p *Parser) dqToken(r rune) token {
	switch r {
	case char.DoubleQuote:
		p.rune()
		return dblQuote
	case char.Backtick:
		// Don't call p.rune, as we need to work out p.openBquotes to
		// properly handle backslashes in the lexer.
		return bckQuote
	case char.Dollar:
		switch p.rune() {
		case char.LeftBrace:
			p.rune()
			return dollBrace
		case char.LeftBracket:
			if !p.has(dialect.DollarBracketArithm) {
				break
			}
			p.rune()
			return dollBrack
		case char.LeftParen:
			return p.dollParenToken()
		}
		return dollar
	}
	panic(msgUnreachable)
}

func (p *Parser) paramToken(r rune) token {
	switch r {
	case char.RightBrace:
		p.rune()
		return rightBrace
	case char.Colon:
		switch p.rune() {
		case char.Plus:
			p.rune()
			return colPlus
		case char.Minus:
			p.rune()
			return colMinus
		case char.Question:
			p.rune()
			return colQuest
		case char.Equals:
			p.rune()
			return colAssgn
		case char.Hash:
			p.rune()
			return colHash
		case char.Percent:
			p.rune()
			return colPerc
		case char.VerticalBar:
			p.rune()
			return colPipe
		case char.Asterisk:
			p.rune()
			return colStar
		case char.Caret:
			if !p.lang.In(dialect.LangZsh) {
				break
			}
			if p.rune() == char.Caret {
				p.rune()
				return colDblCaret
			}
			return colCaret
		case char.Colon:
			if p.lang.In(dialect.LangZsh) && p.peek() == char.Equals {
				p.rune()
				p.rune()
				return colColAssgn
			}
		}
		return colon
	case char.Plus:
		p.rune()
		return plus
	case char.Minus:
		p.rune()
		return minus
	case char.Question:
		p.rune()
		return quest
	case char.Equals:
		p.rune()
		return assgn
	case char.Percent:
		if p.rune() == char.Percent {
			p.rune()
			return dblPerc
		}
		return perc
	case char.Hash:
		if p.rune() == char.Hash {
			p.rune()
			return dblHash
		}
		return hash
	case char.Bang:
		p.rune()
		return exclMark
	case char.RightBracket:
		p.rune()
		return rightBrack
	case char.Slash:
		if p.rune() == char.Slash {
			p.rune()
			return dblSlash
		}
		return slash
	case char.Caret:
		if p.rune() == char.Caret {
			p.rune()
			return dblCaret
		}
		return caret
	case char.Comma:
		if p.rune() == char.Comma {
			p.rune()
			return dblComma
		}
		return comma
	case char.At:
		p.rune()
		return at
	case char.Asterisk:
		p.rune()
		return star

	// This func gets called by the parser in [runeByRune] mode;
	// we need to handle EOF and unexpected runes.
	case runeEOF:
		return _EOF
	default:
		return illegalTok
	}
}

func (p *Parser) arithmToken(r rune) token {
	switch r {
	case char.Bang:
		if p.rune() == char.Equals {
			p.rune()
			return nequal
		}
		return exclMark
	case char.Equals:
		if p.rune() == char.Equals {
			p.rune()
			return equal
		}
		return assgn
	case char.Tilde:
		p.rune()
		return tilde
	case char.LeftParen:
		p.rune()
		return leftParen
	case char.RightParen:
		p.rune()
		return rightParen
	case char.Ampersand:
		switch p.rune() {
		case char.Ampersand:
			if p.rune() == char.Equals && p.lang.In(dialect.LangZsh) {
				p.rune()
				return andBoolAssgn
			}
			return andAnd
		case char.Equals:
			p.rune()
			return andAssgn
		}
		return and
	case char.VerticalBar:
		switch p.rune() {
		case char.VerticalBar:
			if p.rune() == char.Equals && p.lang.In(dialect.LangZsh) {
				p.rune()
				return orBoolAssgn
			}
			return orOr
		case char.Equals:
			p.rune()
			return orAssgn
		}
		return or
	case char.LessThan:
		switch p.rune() {
		case char.LessThan:
			if p.rune() == char.Equals {
				p.rune()
				return shlAssgn
			}
			return hdoc
		case char.Equals:
			p.rune()
			return lequal
		}
		return rdrIn
	case char.GreaterThan:
		switch p.rune() {
		case char.GreaterThan:
			if p.rune() == char.Equals {
				p.rune()
				return shrAssgn
			}
			return appOut
		case char.Equals:
			p.rune()
			return gequal
		}
		return rdrOut
	case char.Plus:
		switch p.rune() {
		case char.Plus:
			p.rune()
			return addAdd
		case char.Equals:
			p.rune()
			return addAssgn
		}
		return plus
	case char.Minus:
		switch p.rune() {
		case char.Minus:
			p.rune()
			return subSub
		case char.Equals:
			p.rune()
			return subAssgn
		}
		return minus
	case char.Percent:
		if p.rune() == char.Equals {
			p.rune()
			return remAssgn
		}
		return perc
	case char.Asterisk:
		switch p.rune() {
		case char.Asterisk:
			if p.rune() == char.Equals && p.lang.In(dialect.LangZsh) {
				p.rune()
				return powAssgn
			}
			return power
		case char.Equals:
			p.rune()
			return mulAssgn
		}
		return star
	case char.Slash:
		if p.rune() == char.Equals {
			p.rune()
			return quoAssgn
		}
		return slash
	case char.Caret:
		switch p.rune() {
		case char.Caret:
			if p.rune() == char.Equals && p.lang.In(dialect.LangZsh) {
				p.rune()
				return xorBoolAssgn
			}
			return dblCaret
		case char.Equals:
			p.rune()
			return xorAssgn
		}
		return caret
	case char.LeftBracket:
		p.rune()
		return leftBrack
	case char.RightBracket:
		p.rune()
		return rightBrack
	case char.Comma:
		p.rune()
		return comma
	case char.Question:
		p.rune()
		return quest
	case char.Colon:
		p.rune()
		return colon
	case char.Hash:
		if p.lang.In(dialect.LangZsh) {
			switch next, after := p.peekTwo(); {
			case next == char.Hash && (after == char.Dollar || after == char.Backtick):
				p.rune()
				p.rune()
				return dblHash
			case next == char.Hash || next == char.Backslash:
				p.val = p.arithmCharCode()
				return _LitWord
			}
		}
		p.rune()
		return hash
	case char.Dot:
		p.rune()
		return period
	}
	panic(msgUnreachable)
}

// arithmCharCode lexes a zsh character code constant in an arithmetic
// expression, like ##a or #\a, starting at its first '#'. The character may be
// written as an escape sequence like \n or \M-\C-x, or as ^x for a control
// character.
func (p *Parser) arithmCharCode() string {
	p.newLit(p.r)
	r := p.rune()
	if r == char.Hash {
		r = p.rune()
	}
	for r == char.Backslash {
		if n1, n2 := p.peekTwo(); (n1 != zshMetaEscape && n1 != zshControlEscape) || n2 != char.Minus {
			p.rune() // the escaped character
			break
		}
		p.rune()
		p.rune()
		r = p.rune()
	}
	if r == char.Caret {
		p.rune()
	}
	p.rune()
	return p.endLit()
}

func (p *Parser) newLit(r rune) {
	switch {
	case r < utf8.RuneSelf:
		p.litBs = p.litBuf[:1]
		p.litBs[0] = byte(r)
	case r == runeEOF || r == escNewl:
		// sentinel runes not present in the input as-is
		p.litBs = p.litBuf[:0]
	default:
		w := utf8.RuneLen(r)
		p.litBs = append(p.litBuf[:0], p.bs[p.bsp-uint(w):p.bsp]...)
	}
}

func (p *Parser) endLit() string {
	lit, end := p.litBs, p.offs+int64(p.bsp)
	if p.r != runeEOF && p.r != escNewl {
		lit, end = lit[:len(lit)-p.w], end-int64(p.w)
	}
	p.litBs = nil
	end -= p.textStart
	if start := end - int64(len(lit)); start >= 0 && end <= int64(len(p.text)) && p.text[start:end] == string(lit) {
		return p.text[start:end]
	}
	return string(lit)
}

func (p *Parser) isLitRedir() bool {
	lit := p.litBs[:len(p.litBs)-1]
	if p.quote == testExpr && !p.lang.In(dialect.LangBashLike) {
		// In a test, ksh93 reads any text before a `<` as an operand, and
		// zsh and mksh all but a single digit.
		return !p.lang.In(dialect.LangKsh93) && len(lit) == 1 && char.Digit(lit[0])
	}
	if lit[0] == char.LeftBrace && lit[len(lit)-1] == char.RightBrace {
		name := lit[1 : len(lit)-1]
		// Bash also allows an array element such as {name[idx]}.
		if p.has(dialect.ElementRedirect) && len(name) > 0 && name[len(name)-1] == char.RightBracket {
			if i := bytes.IndexByte(name, char.LeftBracket); i > 0 && i < len(name)-2 {
				name = name[:i]
			}
		}
		return validName(name)
	}
	return numberLiteral(lit) && (len(lit) == 1 || p.has(dialect.LongDescriptors))
}

func singleRuneParam[T rune | byte](r T) bool {
	switch r {
	case char.At, char.Asterisk, char.Hash, char.Dollar, char.Question, char.Bang, char.Minus:
		return true
	}
	return char.Digit(r)
}

func paramNameRune[T rune | byte](r T) bool {
	return char.Alnum(r) || r == char.Underscore
}

// paramNameStartRune reports whether a parameter name can begin with r,
// be it a single-rune name like $@ or a regular name like $foo.
func paramNameStartRune[T rune | byte](r T) bool {
	return singleRuneParam(r) || paramNameRune(r)
}

func (p *Parser) advanceLitOther(r rune) {
	tok := _LitWord
	rbraceEnd, rbrace := -1, Pos{} // an unmatched `}` in a let argument
loop:
	for p.newLit(r); r != runeEOF; r = p.rune() {
		switch r {
		case char.Backslash: // escaped byte follows
			p.rune()
		case char.SingleQuote, char.DoubleQuote, char.Backtick, char.Dollar:
			if r == char.SingleQuote && p.operand.quoted && p.quote&operandText != 0 {
				continue
			}
			tok = _Lit
			break loop
		case char.LeftBrace:
			if p.quote&operandText != 0 {
				p.operandBracket(r)
			}
		case char.RightBrace:
			if p.quote&operandText != 0 && !p.endsOperand() {
				p.operandBracket(r)
				continue
			}
			if p.quote&allParamExp != 0 {
				break loop
			}
			if p.quote == arithmExprLet {
				rbraceEnd, rbrace = len(p.litBs), p.nextPos()
			}
		case char.Slash:
			if p.quote != paramExpExp && p.quote != paramExpKey && (p.quote != paramExpRepl || !p.inGroup()) {
				break loop
			}
		case char.Colon, char.Equals, char.Percent, char.Caret, char.Comma, char.Question, char.Bang, char.Tilde, char.Asterisk:
			if p.quote&allArithmExpr != 0 {
				break loop
			}
		case char.Dot:
			if !p.has(dialect.FloatArithmetic) && p.quote&allArithmExpr != 0 {
				break loop
			}
		case char.LeftBracket, char.RightBracket:
			if p.quote == paramExpKey {
				if r == char.RightBracket {
					break loop
				}
				continue
			}
			if p.has(dialect.Arrays) && p.quote&allArithmExpr != 0 {
				break loop
			}
			fallthrough
		case char.Plus, char.Minus, char.Space, char.Tab, char.Semicolon, char.Ampersand, char.GreaterThan, char.LessThan, char.VerticalBar, char.LeftParen, char.RightParen, char.Newline, char.CarriageReturn:
			if p.quote&allKeepSpaces == 0 {
				break loop
			}
			if p.quote&operandText != 0 {
				p.operandBracket(r)
			}
		}
	}
	val := p.endLit()
	// let arguments are words too, as in `{ let x=1}`.
	if rbraceEnd == len(val) && p.lang.In(dialect.LangZsh) && p.zshWordEnd(p.r) {
		val = p.zshSplitRbrace(val, rbrace, -1)
	}
	p.tok, p.val = tok, val
}

// zshNumRange peeks at the bytes after '<' to check for a zsh numeric
// range glob pattern like <->, <5->, <-10>, or <5-10>.
func (p *Parser) zshNumRange() bool {
	// Peeking a handful of bytes here should be enough.
	// TODO: This should loop for slow readers, e.g. those providing one byte at
	// a time. Use a loop and test it with [testing/iotest.OneByteReader].
	if int(p.bsp) >= len(p.bs) {
		p.fill()
	}
	rest := p.bs[p.bsp:]
	for len(rest) > 0 && char.Digit(rest[0]) {
		rest = rest[1:]
	}
	if len(rest) == 0 || rest[0] != char.Minus {
		return false
	}
	rest = rest[1:]
	for len(rest) > 0 && char.Digit(rest[0]) {
		rest = rest[1:]
	}
	return len(rest) > 0 && rest[0] == char.GreaterThan
}

// skipNumRange consumes the text of a range which [Parser.zshNumRange] found,
// up to its '>'.
func (p *Parser) skipNumRange() {
	for p.r != char.GreaterThan && p.r != runeEOF {
		p.rune()
	}
}

// zshBraces reports whether we are lexing unquoted zsh words,
// where braces are tracked via [Parser.zshBraceDepth].
// Like zsh, this covers all words besides array elements,
// where shfmt keeps a trailing '}' rather than reject it.
func (p *Parser) zshBraces() bool {
	return p.lang.In(dialect.LangZsh) && p.quote&(allRegTokens&^(subCmdBraces|arrayElems)) != 0
}

// zshWordEnd reports whether r, which follows a `}`, ends an unquoted zsh word.
func (p *Parser) zshWordEnd(r rune) bool {
	switch r {
	case char.Space, char.Tab, char.CarriageReturn, char.Newline, char.Semicolon, char.Ampersand, char.VerticalBar, char.RightParen, char.LessThan, char.GreaterThan, runeEOF:
		return true
	case char.Backtick:
		return p.quote == subCmdBckquo
	}
	return false
}

// zshSplitRbrace splits an unmatched '}' at rbrace off the end of the zsh word val,
// so that it can close a block, as in `{ foo bar}`. prevEnd is the end of
// the unmatched '}' before it in val, or -1 if there is none.
func (p *Parser) zshSplitRbrace(val string, rbrace Pos, prevEnd int) string {
	if len(val) == 1 {
		p.zshSplit = !p.zshWordStart() // even when following `$foo` or `"foo"`
		p.spaced = true
		return val
	}
	// A lone `}` before it, as in `}}`, is not kept in a word.
	if prevEnd == len(val)-1 && (prevEnd > 1 || !p.zshWordStart()) {
		p.zshKeptRbrace = posAddCol(p.pos, prevEnd-1)
	}
	p.zshRbrace = rbrace
	return val[:len(val)-1]
}

// zshWordStart reports whether the token being lexed begins a zsh word,
// which is not the case after a glob qualifier like `{a(N)}`.
func (p *Parser) zshWordStart() bool {
	switch p.tok {
	case illegalTok, _Newl, semicolon, and, or, andAnd, orOr, orAnd, andPipe, andBang,
		dblSemicolon, semiAnd, dblSemiAnd, semiOr:
		return true
	}
	return p.spaced || p.peekRedir()
}

func (p *Parser) advanceLitNone(r rune) {
	p.eqlOffs = -1
	tok := _LitWord
	// The end of the last two unmatched `}` in the word, and the last one's position.
	rbraceEnd, prevEnd, rbrace := -1, -1, Pos{}
	sawBrack := false
loop:
	for p.newLit(r); r != runeEOF; r = p.rune() {
		switch r {
		case char.Space, char.Tab, char.Newline, char.CarriageReturn, char.Ampersand, char.VerticalBar, char.Semicolon, char.RightParen:
			break loop
		case char.LeftParen:
			break loop
		case char.Backslash: // escaped byte follows
			p.rune()
		case char.GreaterThan, char.LessThan:
			if r == char.LessThan && p.lang.In(dialect.LangZsh) && p.zshNumRange() {
				p.skipNumRange()
				continue
			}
			if p.peek() == char.LeftParen {
				tok = _Lit
			} else if p.isLitRedir() {
				tok = _LitRedir
			}
			break loop
		case char.Backtick:
			// A closing backquote ends the word, also in `[[ x ]]`.
			if p.quote != subCmdBckquo && (p.quote != testExpr || !p.backquoteEnd()) {
				tok = _Lit
			}
			break loop
		case char.DoubleQuote, char.SingleQuote, char.Dollar:
			tok = _Lit
			break loop
		case char.Question, char.Asterisk, char.Plus, char.At, char.Bang:
			if p.extendedGlob() {
				tok = _Lit
				break loop
			}
		case char.Equals:
			if p.eqlOffs < 0 {
				p.eqlOffs = len(p.litBs) - 1
			}
		case char.RightBrace:
			if p.quote == subCmdBraces && len(p.litBs) == 1 {
				// A word-initial `}` closes the substitution even if
				// more characters follow, as in `${ foo;}bar`.
				p.rune()
				break loop
			}
			if p.quote == subCmdBraces && p.lang.In(dialect.LangMirBSDKorn) {
				// mksh closes it at any `}`, as in `${ echo foo}`.
				break loop
			}
			switch {
			case !p.zshBraces():
			case p.zshBraceDepth > 0:
				p.zshBraceDepth--
			default:
				prevEnd, rbraceEnd, rbrace = rbraceEnd, len(p.litBs), p.nextPos()
			}
		case char.LeftBrace:
			if p.zshBraces() {
				p.zshBraceDepth++
			}
		case char.LeftBracket:
			// Split `a[` off so that the parser can read an assignment index
			// as arithmetic, unless the word cannot be an assignment.
			// Words like `{a[i]}` are kept whole to prefix a redirect operator.
			// Only the first '[' can follow a name.
			if !sawBrack && p.has(dialect.Arrays) &&
				validName(p.litBs[:len(p.litBs)-1]) &&
				(p.nakedIndex || p.indexAssign()) {
				tok = _Lit
				break loop
			}
			sawBrack = true
		}
	}
	val := p.endLit()
	// The word ends here, unless a glob qualifier like `a}(N)` follows.
	if tok == _LitWord && rbraceEnd == len(val) && p.r != char.LeftParen {
		val = p.zshSplitRbrace(val, rbrace, prevEnd)
	}
	p.tok, p.val = tok, val
}

// indexAssign peeks past the '[' just read, and any further subscripts like
// the [2] in a[1][2]=x, to report whether the index is followed by '=' or
// "+=". It also reports true for an index which does not close on its line or
// which holds a space, as those cannot be kept whole in a literal.
func (p *Parser) indexAssign() bool {
	byteAt := p.byteAhead
	i := 0
	for {
		n, blank, closed := closingAhead(char.RightBracket, func(k int) int {
			if b := byteAt(i + k); b != char.Newline && b != char.CarriageReturn {
				return b
			}
			return -1
		})
		if !closed || blank {
			return true
		}
		i += n
		if p.lang.In(dialect.LangKsh93) {
			i = p.skipMembers(i)
		}
		// Skip any further subscript, such as the [2] in a[1][2]=x.
		if byteAt(i+1) != char.LeftBracket {
			break
		}
		i += 2
	}
	// next returns the following byte, skipping line continuations like bash.
	next := func() int {
		i++
		for byteAt(i) == char.Backslash {
			n := byteAt(i + 1)
			if n == char.CarriageReturn {
				n = byteAt(i + 2)
				i++
			}
			switch n {
			case char.Newline:
				i += 2
			default:
				return char.Backslash
			}
		}
		return byteAt(i)
	}
	b := next()
	if b == char.Plus {
		b = next()
	}
	return b == char.Equals
}

// skipMembers returns the offset of the last byte of the members which follow
// the byte at offset i, like the .x in a[1].x=2.
func (p *Parser) skipMembers(i int) int {
	for p.byteAhead(i+1) == char.Dot {
		for i++; paramNameRune(rune(p.byteAhead(i + 1))); i++ {
		}
	}
	return i
}

func (p *Parser) advanceLitDquote(r rune) {
	tok := _LitWord
loop:
	for p.newLit(r); r != runeEOF; r = p.rune() {
		switch r {
		case char.DoubleQuote:
			break loop
		case char.Backslash: // escaped byte follows
			p.rune()
		case escNewl, char.Backtick, char.Dollar:
			tok = _Lit
			break loop
		}
	}
	p.tok, p.val = tok, p.endLit()
}

// advanceLitZshSubscript lexes a literal in a zsh subscript, which ends at
// the ']' matching the opening bracket. Quotes are literal, while a backslash
// escapes the next byte, which is how zsh allows a literal bracket in a key.
func (p *Parser) advanceLitZshSubscript(r rune) {
	tok := _LitWord
loop:
	for p.newLit(r); r != runeEOF; r = p.rune() {
		switch r {
		case char.Backslash: // escaped byte follows
			p.rune()
		case char.LeftBracket:
			p.zshSubDepth++
		case char.RightBracket:
			if p.zshSubDepth == 0 {
				break loop
			}
			p.zshSubDepth--
		case escNewl, char.Backtick, char.Dollar:
			tok = _Lit
			break loop
		}
	}
	p.tok, p.val = tok, p.endLit()
}

func (p *Parser) advanceLitExtGlob(r rune) {
	tok := _LitWord
loop:
	for p.newLit(r); r != runeEOF; r = p.rune() {
		switch r {
		case char.Backslash: // escaped byte follows
			p.rune()
		case char.LeftParen:
			p.extGlobDepth++
		case char.RightParen:
			if p.extGlobDepth == 0 {
				break loop
			}
			p.extGlobDepth--
		case escNewl, char.Backtick, char.DoubleQuote, char.Dollar, char.SingleQuote:
			tok = _Lit
			break loop
		}
	}
	p.tok, p.val = tok, p.endLit()
}

// groupTextEnd reports whether r ends the literal text within a [globGroup].
// Unlike blanks and newlines, zsh does not take the other characters which
// end a word, nor empty parentheses, as part of a group.
func (p *Parser) groupTextEnd(r rune) bool {
	switch r {
	case char.DoubleQuote, char.SingleQuote, char.Dollar, char.Backtick:
		return true
	case char.VerticalBar, char.RightParen:
		return p.group.depth == 0
	case char.LeftParen:
		return p.group.depth == 0 || p.lang.In(dialect.LangZsh) && p.peek() == char.RightParen
	case char.Semicolon, char.Ampersand, char.GreaterThan:
		return p.lang.In(dialect.LangZsh)
	case char.LessThan:
		return p.lang.In(dialect.LangZsh) && !p.zshNumRange()
	}
	return false
}

// advanceLitGroup lexes the literal text of a [globGroup], which follows
// opening, up to the ')' which closes the group or whatever ends the text.
func (p *Parser) advanceLitGroup(opening string) {
	p.litBs = append(p.litBuf[:0], opening...)
	if p.r < runeEOF {
		p.litBs = append(p.litBs, p.bs[p.bsp-uint(p.w):p.bsp]...)
	}
	for ; p.r != runeEOF && !p.groupTextEnd(p.r); p.rune() {
		switch p.r {
		case char.Backslash: // escaped byte follows
			p.rune()
		case char.LessThan:
			if p.lang.In(dialect.LangZsh) {
				p.skipNumRange()
			}
		case char.LeftParen:
			p.group.depth++
		case char.RightParen:
			p.group.depth--
			if p.group.depth == 0 {
				p.rune()
				p.quote = p.group.outer
				p.tok, p.val = _Lit, p.endLit()
				return
			}
		}
	}
	p.tok, p.val = _Lit, p.endLit()
}

// hdocIndent reports whether r is indentation to skip at the start of a line
// of a here-document: tabs with <<-, and with ksh93's <<#, spaces as well.
func (p *Parser) hdocIndent(r rune) bool {
	switch p.quote {
	case hdocBodyTabs:
		return r == char.Tab
	case hdocBodyBlanks:
		return r == char.Tab || r == char.Space
	}
	return false
}

func (p *Parser) advanceLitHdoc(r rune) {
	// Unlike the rest of nextKeepSpaces quote states, we handle escaped
	// newlines here. If lastTok==_Lit, then we know we're following an
	// escaped newline, so the first line can't end the heredoc.
	lastTok := p.tok
	for r == escNewl {
		r = p.rune()
		lastTok = _Lit
	}
	p.pos = p.nextPos()

	p.tok = _Lit
	p.newLit(r)
	for p.hdocIndent(r) {
		r = p.rune()
	}
	lStart := len(p.litBs) - p.w
	atLineStart := true
	var lPos Pos
	stop := p.hdocStops[len(p.hdocStops)-1]
	for ; ; r = p.rune() {
		if atLineStart {
			lPos = p.nextPos() // the first rune in the line
			atLineStart = false
		}
		switch r {
		case escNewl, char.Dollar:
			p.val = p.endLit()
			return
		case char.Backslash: // escaped byte follows
			p.rune()
		case char.RightParen:
			if p.hdocParenEnds && lStart >= 0 && (lStart != 0 || lastTok != _Lit) && bytes.Equal(p.litBs[lStart:len(p.litBs)-1], stop) {
				p.closeHdoc(lStart, lPos)
				return
			}
		case char.Backtick:
			if !p.backquoteEnd() {
				p.val = p.endLit()
				return
			}
			fallthrough
		case char.Newline, runeEOF:
			if lStart == 0 && lastTok == _Lit {
				// This line starts right after an escaped
				// newline, so it should never end the heredoc.
			} else if lStart >= 0 {
				// TODO: lStart is also 0 when this literal follows an
				// expansion mid-line, so "${x}EOF" wrongly ends the heredoc.
				// Compare the current line with the stop word.
				line := p.litBs[lStart:]
				if r != runeEOF && len(line) > 0 {
					line = line[:len(line)-1] // minus trailing character
				}
				if bytes.Equal(line, stop) {
					p.closeHdoc(lStart, lPos)
					return
				}
			}
			if r != char.Newline {
				// Like other shells, end an unclosed heredoc
				// at EOF or at a closing backquote.
				if p.val = p.endLit(); p.val == textNone {
					p.next()
				}
				return
			}
			if p.quote != hdocBody {
				for p.hdocIndent(rune(p.peek())) {
					p.rune()
				}
			}
			lStart = len(p.litBs)
			atLineStart = true
		}
	}
}

// closeHdoc ends the heredoc body being lexed at its end word, which
// starts at lStart in the literal and at lPos in the source.
func (p *Parser) closeHdoc(lStart int, lPos Pos) {
	stop := p.hdocStops[len(p.hdocStops)-1]
	p.tok = _LitWord
	p.val = p.endLit()[:lStart]
	if p.val == textNone {
		p.tok = _Newl
	}
	if stop != nil {
		// Not the newline lexed right after the closing word,
		// which matches as an empty line with a nil stop word.
		p.hdocClosePos = lPos
	}
	p.hdocStops[len(p.hdocStops)-1] = nil
}

func (p *Parser) quotedHdocWord() *Word {
	r := p.r
	p.newLit(r)
	pos := p.nextPos()
	stop := p.hdocStops[len(p.hdocStops)-1]
	for ; r != runeEOF; r = p.rune() {
		for p.hdocIndent(r) {
			r = p.rune()
		}
		lStart := len(p.litBs) - p.w
		lPos := p.nextPos()
	runeLoop:
		for {
			switch r {
			case runeEOF, char.Newline:
				break runeLoop
			case char.Backtick:
				if p.backquoteEnd() {
					break runeLoop
				}
			case char.RightParen:
				if p.hdocParenEnds && lStart >= 0 && bytes.Equal(p.litBs[lStart:len(p.litBs)-1], stop) {
					break runeLoop
				}
			case escNewl:
				p.litBs = append(p.litBs, char.Backslash, char.Newline)
				p.escNewlEnd = -1 // part of the literal, not removed
				break runeLoop
			}
			r = p.rune()
		}
		if lStart < 0 {
			continue
		}
		// Compare the current line with the stop word.
		line := p.litBs[lStart:]
		if r != runeEOF && len(line) > 0 {
			line = line[:len(line)-1] // minus \n
		}
		if bytes.Equal(line, stop) {
			p.hdocClosePos = lPos
			p.hdocStops[len(p.hdocStops)-1] = nil
			val := p.endLit()[:lStart]
			if val == textNone {
				return nil
			}
			return p.wordOne(p.lit(pos, val))
		}
		if r == char.Backtick {
			break // closing backquote
		}
	}
	// Like other shells, end an unclosed heredoc
	// at EOF or at a closing backquote.
	if val := p.endLit(); val != textNone {
		return p.wordOne(p.lit(pos, val))
	}
	return nil
}

// advanceLitRe lexes the literal text of a regex operand, which holds any
// character between parentheses. With [dialect.LangKsh93], only a blank ends
// it, and only outside of brackets too, as in `[a b]`.
func (p *Parser) advanceLitRe(r rune) {
	ksh93 := p.lang.In(dialect.LangKsh93)
	for p.newLit(r); ; r = p.rune() {
		switch r {
		case char.Backslash:
			p.rune()
		case char.LeftBracket:
			if ksh93 {
				p.rxOpenBracks++
				if p.peek() == char.RightBracket {
					p.rune()
				}
			}
		case char.RightBracket:
			if p.rxOpenBracks > 0 {
				p.rxOpenBracks--
			}
		case char.LeftParen:
			p.rxOpenParens++
		case char.RightParen:
			if p.rxOpenParens > 0 {
				p.rxOpenParens--
			} else if !ksh93 {
				p.tok, p.val = _LitWord, p.endLit()
				p.quote = testExpr
				return
			}
		case char.Semicolon, char.Ampersand, char.GreaterThan, char.LessThan:
			if ksh93 {
				continue
			}
			fallthrough
		case char.Space, char.Tab, char.CarriageReturn, char.Newline:
			if p.rxOpenParens+p.rxOpenBracks == 0 {
				p.tok, p.val = _LitWord, p.endLit()
				p.quote = testExpr
				return
			}
		case char.DoubleQuote, char.SingleQuote, char.Dollar, char.Backtick:
			p.tok, p.val = _Lit, p.endLit()
			return
		case runeEOF:
			p.tok, p.val = _LitWord, p.endLit()
			p.quote = noState
			return
		}
	}
}

var (
	unaryTestOps  = unaryTestOperators()
	binaryTestOps = binaryTestOperators()
)

// unaryTestOperators maps what [UnTestOperator] prints, and the other
// spellings some operators have, to the operator.
func unaryTestOperators() map[string]UnTestOperator {
	ops := map[string]UnTestOperator{TextBang: TsNot, textTestExistsAlias: TsExists, textTestSymlinkAlias: TsSmbLink}
	for op := tsExists; op <= tsRefVar; op++ {
		ops[op.String()] = UnTestOperator(op)
	}
	return ops
}

func binaryTestOperators() map[string]BinTestOperator {
	ops := map[string]BinTestOperator{}
	for _, op := range []BinTestOperator{TsMatchShort, TsMatch, TsNoMatch} {
		ops[op.String()] = op
	}
	for op := tsReMatch; op <= tsGtr; op++ {
		ops[op.String()] = BinTestOperator(op)
	}
	return ops
}
