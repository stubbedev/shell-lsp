// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"bytes"
	"io"
	"unicode/utf8"
)

func asciiLetter[T rune | byte](r T) bool {
	return ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z')
}

func asciiDigit[T rune | byte](r T) bool {
	return r >= '0' && r <= '9'
}

// bytes that form or start a token
func regOps(r rune) bool {
	switch r {
	case ';', '"', '\'', '(', ')', '$', '|', '&', '>', '<', '`':
		return true
	}
	return false
}

// tokenize these inside parameter expansions
func paramOps(r rune) bool {
	switch r {
	case '}', '#', '!', ':', '-', '+', '=', '?', '%', '[', ']', '/', '^',
		',', '@', '*':
		return true
	}
	return false
}

// tokenize these inside arithmetic expansions
func arithmOps(r rune) bool {
	switch r {
	case '+', '-', '!', '~', '*', '/', '%', '(', ')', '^', '<', '>', ':', '=',
		',', '?', '|', '&', '[', ']', '#', '.':
		return true
	}
	return false
}

// letMetaRune reports whether r is a shell metacharacter which ends a let argument
// rather than being an arithmetic operator, as let arguments are regular words.
func letMetaRune(r rune) bool {
	switch r {
	case '|', '&', '<', '>':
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
		case '\n', runeEOF:
			break runeLoop
		case escNewl:
			// A backslash has no meaning in a comment, so treat the
			// escaped newline as a backslash and a plain newline.
			p.litBs = append(p.litBs, '\\', '\n')
			p.r, p.w = '\n', 1
			break runeLoop
		case '`':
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
	case '$', '`', '\\':
		return true
	}
	return false
}

func dquoteEscaped(b byte) bool {
	switch b {
	case '$', '`', '"', '\\':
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
	if p.r == '\n' || p.r == escNewl {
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
		case '\x00':
			// Ignore null bytes while parsing, like bash.
			p.col++
			goto retry
		case '\r':
			if p.peek() == '\n' { // \r\n turns into \n
				p.col++
				goto retry
			}
		case '\\':
			if p.r == '\\' {
			} else if p.peek() == '\n' {
				return p.escapedNewline(1, bquotes)
			} else if p1, p2 := p.peekTwo(); p1 == '\r' && p2 == '\n' { // \\\r\n turns into \\\n
				return p.escapedNewline(2, bquotes)
			}
			// TODO: why is this necessary to ensure correct position info?
			p.readEOF = false
			if p.openBquotes > 0 && p.bsp < uint(len(p.bs)) &&
				((bquotes < p.openBquotes && bquoteEscaped(p.bs[p.bsp])) ||
					// Backquotes within double quotes also escape double quotes.
					(bquotes < p.openBquoteDbls && p.bs[p.bsp] == '"')) {
				// We turn backquote command substitutions into $(),
				// so we remove the extra backslashes needed by the backquotes.
				bquotes++
				p.col++
				goto retry
			}
		}
		if b == '`' {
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
		p.posErr(p.nextPos(), "invalid UTF-8 encoding")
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
		case '`', '"', '$':
			p.tok = p.dqToken(r)
		default:
			p.advanceLitDquote(r)
		}
	case zshSubscript:
		switch {
		case r == '`', r == '$':
			p.tok = p.dqToken(r)
		case r == ']' && p.zshSubDepth == 0:
			p.rune()
			p.tok = rightBrack
		default:
			p.advanceLitZshSubscript(r)
		}
	case extGlobPattern:
		switch {
		case r == '`', r == '"', r == '$', r == '\'':
			p.tok = p.regToken(r)
		case r == ')' && p.extGlobDepth == 0:
			p.rune()
			p.tok = rightParen
		default:
			p.advanceLitExtGlob(r)
		}
	case hdocBody, hdocBodyTabs, hdocBodyBlanks:
		switch r {
		case '`', '$':
			p.tok = p.dqToken(r)
		default:
			p.advanceLitHdoc(r)
		}
	case paramExpKey:
		switch {
		case r == ']':
			p.tok = p.arithmToken(r)
		case r == '`' || r == '"' || r == '$' || r == '\'':
			p.tok = p.regToken(r)
		default:
			p.advanceLitOther(r)
		}
	case paramExpRepl:
		if r == '/' {
			p.rune()
			p.tok = slash
			break
		}
		fallthrough
	case paramExpExp:
		switch r {
		case '}':
			p.tok = p.paramToken(r)
		case '`', '"', '$', '\'':
			p.tok = p.regToken(r)
		default:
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
		p.tok, p.val, p.pos = _LitWord, "}", p.zshRbrace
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
	if p.quote == testExprRegexp && p.rxOpenParens > 0 && (r == ' ' || r == '\t') {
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
		case ' ', '\t', '\r':
			p.spaced = true
			r = p.rune()
		case '\n':
			if p.tok == _Newl {
				// merge consecutive newline tokens
				r = p.rune()
				continue
			}
			p.spaced = true
			p.tok = _Newl
			if p.quote != hdocWord && len(p.heredocs) > p.buriedHdocs {
				p.doHeredocs()
			}
			return
		default:
			break skipSpace
		}
	}
	if p.lang.in(LangZsh) && p.zshWordStart() {
		p.zshBraceDepth = 0 // unmatched braces start over in a new word
	}
	if p.stopAt != nil && (p.spaced || p.tok == illegalTok || p.stopToken()) {
		// Note that the buffer may have been refilled since we read r,
		// such as when peeking at the byte which follows a backslash,
		// in which case r's bytes are gone and we cannot match on them.
		w := uint(utf8.RuneLen(r))
		if p.bsp >= w && bytes.HasPrefix(p.bs[p.bsp-w:], p.stopAt) {
			p.r = runeEOF
			p.w = 1
			p.tok = _EOF
			return
		}
	}
	p.pos = p.nextPos()
	switch {
	case p.quote&allRegTokens != 0:
		switch r {
		case ';', '"', '\'', '(', ')', '$', '|', '&', '>', '<', '`':
			if r == '<' && p.lang.in(LangZsh) && p.zshNumRange() {
				p.advanceLitNone(r)
				return
			}
			p.tok = p.regToken(r)
		case '#':
			// If we're parsing $foo#bar, ${foo}#bar, 'foo'#bar, or "foo"#bar,
			// #bar is a continuation of the same word, not a comment.
			if !p.spaced && p.wordCont {
				p.advanceLitNone(r)
				return
			}
			p.comment()
		case '[':
			// `[` only starts an `[idx]=val` element when it begins a new word;
			// otherwise it continues a glob like `foo[0-9]`.
			if p.quote == arrayElems && (p.spaced || p.tok == leftParen || p.tok == _Newl) {
				p.rune()
				p.tok = leftBrack
			} else {
				p.advanceLitNone(r)
			}
		case '=':
			if p.peek() == '(' {
				p.rune()
				p.rune()
				p.tok = assgnParen
			} else if p.quote == arrayElems {
				p.rune()
				p.tok = assgn
			} else {
				p.advanceLitNone(r)
			}
		case '?', '*', '+', '@', '!':
			if p.extendedGlob() {
				switch r {
				case '?':
					p.tok = globQuest
				case '*':
					p.tok = globStar
				case '+':
					p.tok = globPlus
				case '@':
					p.tok = globAt
				case '!':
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
	case p.quote&allArithmExpr != 0 && r == '#' && !p.spaced && p.wordCont && (p.tok == rightBrace || p.tok == dollar):
		// Directly after an expansion, as in $(( ${base}#ff )), '#' continues
		// a number in that base rather than being an operator.
		p.advanceLitOther(r)
	case p.quote == paramExpArithm && r == '#':
		// '#' is mksh's unsigned prefix, which only [ArithmExp] and [ArithmCmd]
		// can represent, so in a subscript it starts a literal instead;
		// it can be part of an associative array key, like in ${args[cmd,#]}.
		p.advanceLitOther(r)
	case p.quote == arithmExprLet && r == '#' && p.spaced:
		// Like in any other command, a '#' after a blank starts a comment.
		p.comment()
	case p.quote == arithmExprLet && letMetaRune(r):
		// Like a blank, a shell metacharacter ends a let argument.
		p.spaced = true
		p.tok = p.regToken(r)
	case p.quote&allArithmExpr != 0 && r == '.' && p.lang.in(LangKsh93) && paramNameStartRune(p.peek()):
		// A ksh93 vname like .sh.value, or a float like .5.
		p.advanceLitOther(r)
	case p.quote&allArithmExpr != 0 && r == '.' && p.lang.in(LangZsh) && asciiDigit(p.peek()):
		// A zsh float like .5.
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
		switch r {
		case ';', '"', '\'', '$', '&', '>', '<', '`':
			p.tok = p.regToken(r)
		case ')':
			if p.rxOpenParens > 0 {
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
	if p.lang.in(LangZsh) {
		// Zsh supports Bash extended globs via the KSH_GLOB option.
		// In Bash we would parse extended globs as [ExtGlob] nodes,
		// but trying to do that in Zsh would cause ambiguity with glob qualifiers.
		// Just like glob qualifiers, parse extended globs as literals in Zsh.
		return false
	}
	if p.val == "function" {
		// We don't support e.g. `function @() { ... }` at the moment, but we could.
		return false
	}
	return p.peek() == '('
}

// anonFuncAhead reports whether the current '(' rune, following another '(',
// starts a zsh anonymous function like in `$(() { echo hi })` rather than
// an arithmetic expression. An arithmetic expression cannot start with ')',
// but `(())` and `$(())` are empty ones.
func (p *Parser) anonFuncAhead() bool {
	if !p.lang.in(LangZsh) {
		return false
	}
	next, after := p.peekTwo()
	return next == ')' && after != ')'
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
	if !p.lang.in(langBashLike | langKshLike | LangZsh) {
		return true
	}
	if left == dblLeftParen && (p.forHeader || p.quote&(noState|subCmd|subCmdBckquo|subCmdBraces) == 0) {
		return true
	}
	n, closed := p.closingParenAhead()
	if !closed {
		return true
	}
	if p.byteAhead(n+1) != ')' {
		return false
	}
	if p.probing || p.lang.in(LangZsh) {
		return true
	}
	body := p.bs[p.bsp : int(p.bsp)+n]
	probe := p.probeParser()
	return probe.parsesArithm(body, left) || !probe.parsesStmts(body)
}

// closingParenAhead finds the ')' which closes the '(' that is the current
// rune, skipping quoted and escaped characters, nested parentheses and the
// braces of parameter expansions, like Bash does to find the end of "((".
// It returns the offset of that ')' from the byte after the current rune,
// and false if the input ends first.
func (p *Parser) closingParenAhead() (int, bool) {
	return closingAhead(')', p.byteAhead)
}

// textAhead returns the text which starts at the current rune, after an
// opening '[' or "${", up to closer, the ']' or '}' which closes it, skipping
// what [Parser.closingParenAhead] does and nested brackets; false if the
// input ends first.
func (p *Parser) textAhead(closer byte) ([]byte, bool) {
	var first [utf8.UTFMax]byte
	w := utf8.EncodeRune(first[:], p.r)
	n, closed := closingAhead(closer, func(i int) int {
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
// input.
func closingAhead(closer byte, byteAt func(int) int) (int, bool) {
	closers := append(make([]byte, 0, 8), closer)
	for i := 0; ; i++ {
		b := byteAt(i)
		if b < 0 {
			return 0, false
		}
		top := closers[len(closers)-1]
		if b == int(top) {
			if closers = closers[:len(closers)-1]; len(closers) == 0 {
				return i, true
			}
			continue
		}
		switch top {
		case '\'':
			continue
		case '`':
			if b == '\\' {
				i++
			}
			continue
		}
		switch b {
		case '\\':
			i++
		case '`', '"':
			closers = append(closers, byte(b))
		case '\'':
			if top != '"' {
				closers = append(closers, '\'')
			}
		case '$':
			switch byteAt(i + 1) {
			case '(':
				closers = append(closers, ')')
				i++
			case '{':
				closers = append(closers, '}')
				i++
			}
		case '(':
			if top == ')' {
				closers = append(closers, ')')
			}
		case '[':
			if top == ']' {
				closers = append(closers, ']')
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
	case '\'':
		p.rune()
		return sglQuote
	case '"':
		p.rune()
		return dblQuote
	case '`':
		// Don't call p.rune, as we need to work out p.openBquotes to
		// properly handle backslashes in the lexer.
		return bckQuote
	case '&':
		switch p.rune() {
		case '&':
			p.rune()
			return andAnd
		case '>':
			switch p.rune() {
			case '|':
				p.rune()
				return rdrAllClob
			case '!':
				if p.lang.in(LangZsh) {
					p.rune()
					return rdrAllClob
				}
			case '>':
				switch p.rune() {
				case '|':
					p.rune()
					return appAllClob
				case '!':
					if p.lang.in(LangZsh) {
						p.rune()
						return appAllClob
					}
				}
				return appAll
			}
			return rdrAll
		case '|':
			if p.lang.in(LangZsh) {
				p.rune()
				return andPipe
			}
		case '!':
			if p.lang.in(LangZsh) {
				p.rune()
				return andBang
			}
		}
		return and
	case '|':
		switch p.rune() {
		case '|':
			p.rune()
			return orOr
		case '&':
			if !p.lang.in(langBashLike | langKshLike | LangZsh) {
				break
			}
			p.rune()
			return orAnd
		}
		return or
	case '$':
		switch p.rune() {
		case '\'':
			if !p.lang.in(langBashLike | langKshLike | LangZsh) {
				break
			}
			p.rune()
			return dollSglQuote
		case '"':
			if !p.lang.in(langBashLike | langKshLike) {
				break
			}
			p.rune()
			return dollDblQuote
		case '{':
			p.rune()
			return dollBrace
		case '[':
			if !p.lang.in(langBashLike) {
				// latter to not tokenise ${$[@]} as $[
				break
			}
			p.rune()
			return dollBrack
		case '(':
			if p.rune() == '(' && !p.anonFuncAhead() && p.dblParenArithm(dollDblParen) {
				p.rune()
				return dollDblParen
			}
			return dollParen
		}
		return dollar
	case '(':
		if p.rune() == '(' && p.lang.in(langBashLike|langKshLike|LangZsh) && p.quote != testExpr && !p.anonFuncAhead() && p.dblParenArithm(dblLeftParen) {
			p.rune()
			return dblLeftParen
		}
		return leftParen
	case ')':
		p.rune()
		return rightParen
	case ';':
		switch p.rune() {
		case ';':
			if p.rune() == '&' && p.lang.in(langBashLike|langKshLike) {
				p.rune()
				return dblSemiAnd
			}
			return dblSemicolon
		case '&':
			if !p.lang.in(langBashLike | langKshLike | LangZsh) {
				break
			}
			p.rune()
			return semiAnd
		case '|':
			if !p.lang.in(LangMirBSDKorn | LangZsh) {
				break
			}
			p.rune()
			return semiOr
		}
		return semicolon
	case '<':
		switch p.rune() {
		case '<':
			switch p.rune() {
			case '-':
				p.rune()
				return dashHdoc
			case '<':
				p.rune()
				return wordHdoc
			case '#':
				if p.lang.in(LangKsh93) {
					p.rune()
					return hashHdoc
				}
			}
			return hdoc
		case '>':
			if p.rune() == ';' && p.lang.in(LangKsh93) {
				p.rune()
				return rdrInOutTr
			}
			return rdrInOut
		case '#':
			if !p.lang.in(LangKsh93) {
				break
			}
			if p.rune() == '#' {
				p.rune()
				return seekInCopy
			}
			return seekIn
		case '&':
			p.rune()
			return dplIn
		case '(':
			if !p.lang.in(langBashLike | LangZsh | LangKsh93) {
				break
			}
			p.rune()
			return cmdIn
		}
		return rdrIn
	case '>':
		switch p.rune() {
		case '>':
			switch p.rune() {
			case '|':
				p.rune()
				return appClob
			case '!':
				if p.lang.in(LangZsh) {
					p.rune()
					return appClob
				}
			case '&':
				if !p.lang.in(LangZsh) {
					break
				}
				switch p.rune() {
				case '|':
					p.rune()
					return appAllClob // >>&| is an alias for &>>|
				case '!':
					p.rune()
					return appAllClob // >>&! is an alias for &>>|
				}
				return appAll // >>& is an alias for &>>
			}
			return appOut
		case '&':
			r = p.rune()
			if p.lang.in(LangZsh) {
				switch r {
				case '|':
					p.rune()
					return rdrAllClob // >&| is an alias for &>|
				case '!':
					p.rune()
					return rdrAllClob // >&! is an alias for &>|
				}
			}
			return dplOut
		case '|':
			p.rune()
			return rdrClob
		case '!':
			if p.lang.in(LangZsh) {
				p.rune()
				return rdrClob
			}
		case ';':
			if p.lang.in(LangKsh93) {
				p.rune()
				return rdrOutRepl
			}
		case '#':
			if p.lang.in(LangKsh93) {
				p.rune()
				return seekOut
			}
		case '(':
			if !p.lang.in(langBashLike | LangZsh | LangKsh93) {
				break
			}
			p.rune()
			return cmdOut
		}
		return rdrOut
	}
	panic("unreachable")
}

func (p *Parser) dqToken(r rune) token {
	switch r {
	case '"':
		p.rune()
		return dblQuote
	case '`':
		// Don't call p.rune, as we need to work out p.openBquotes to
		// properly handle backslashes in the lexer.
		return bckQuote
	case '$':
		switch p.rune() {
		case '{':
			p.rune()
			return dollBrace
		case '[':
			if !p.lang.in(langBashLike) {
				break
			}
			p.rune()
			return dollBrack
		case '(':
			if p.rune() == '(' && !p.anonFuncAhead() && p.dblParenArithm(dollDblParen) {
				p.rune()
				return dollDblParen
			}
			return dollParen
		}
		return dollar
	}
	panic("unreachable")
}

func (p *Parser) paramToken(r rune) token {
	switch r {
	case '}':
		p.rune()
		return rightBrace
	case ':':
		switch p.rune() {
		case '+':
			p.rune()
			return colPlus
		case '-':
			p.rune()
			return colMinus
		case '?':
			p.rune()
			return colQuest
		case '=':
			p.rune()
			return colAssgn
		case '#':
			p.rune()
			return colHash
		case '|':
			p.rune()
			return colPipe
		case '*':
			p.rune()
			return colStar
		case '^':
			if !p.lang.in(LangZsh) {
				break
			}
			if p.rune() == '^' {
				p.rune()
				return colDblCaret
			}
			return colCaret
		case ':':
			if p.lang.in(LangZsh) && p.peek() == '=' {
				p.rune()
				p.rune()
				return colColAssgn
			}
		}
		return colon
	case '+':
		p.rune()
		return plus
	case '-':
		p.rune()
		return minus
	case '?':
		p.rune()
		return quest
	case '=':
		p.rune()
		return assgn
	case '%':
		if p.rune() == '%' {
			p.rune()
			return dblPerc
		}
		return perc
	case '#':
		if p.rune() == '#' {
			p.rune()
			return dblHash
		}
		return hash
	case '!':
		p.rune()
		return exclMark
	case ']':
		p.rune()
		return rightBrack
	case '/':
		if p.rune() == '/' {
			p.rune()
			return dblSlash
		}
		return slash
	case '^':
		if p.rune() == '^' {
			p.rune()
			return dblCaret
		}
		return caret
	case ',':
		if p.rune() == ',' {
			p.rune()
			return dblComma
		}
		return comma
	case '@':
		p.rune()
		return at
	case '*':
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
	case '!':
		if p.rune() == '=' {
			p.rune()
			return nequal
		}
		return exclMark
	case '=':
		if p.rune() == '=' {
			p.rune()
			return equal
		}
		return assgn
	case '~':
		p.rune()
		return tilde
	case '(':
		p.rune()
		return leftParen
	case ')':
		p.rune()
		return rightParen
	case '&':
		switch p.rune() {
		case '&':
			if p.rune() == '=' && p.lang.in(LangZsh) {
				p.rune()
				return andBoolAssgn
			}
			return andAnd
		case '=':
			p.rune()
			return andAssgn
		}
		return and
	case '|':
		switch p.rune() {
		case '|':
			if p.rune() == '=' && p.lang.in(LangZsh) {
				p.rune()
				return orBoolAssgn
			}
			return orOr
		case '=':
			p.rune()
			return orAssgn
		}
		return or
	case '<':
		switch p.rune() {
		case '<':
			if p.rune() == '=' {
				p.rune()
				return shlAssgn
			}
			return hdoc
		case '=':
			p.rune()
			return lequal
		}
		return rdrIn
	case '>':
		switch p.rune() {
		case '>':
			if p.rune() == '=' {
				p.rune()
				return shrAssgn
			}
			return appOut
		case '=':
			p.rune()
			return gequal
		}
		return rdrOut
	case '+':
		switch p.rune() {
		case '+':
			p.rune()
			return addAdd
		case '=':
			p.rune()
			return addAssgn
		}
		return plus
	case '-':
		switch p.rune() {
		case '-':
			p.rune()
			return subSub
		case '=':
			p.rune()
			return subAssgn
		}
		return minus
	case '%':
		if p.rune() == '=' {
			p.rune()
			return remAssgn
		}
		return perc
	case '*':
		switch p.rune() {
		case '*':
			if p.rune() == '=' && p.lang.in(LangZsh) {
				p.rune()
				return powAssgn
			}
			return power
		case '=':
			p.rune()
			return mulAssgn
		}
		return star
	case '/':
		if p.rune() == '=' {
			p.rune()
			return quoAssgn
		}
		return slash
	case '^':
		switch p.rune() {
		case '^':
			if p.rune() == '=' && p.lang.in(LangZsh) {
				p.rune()
				return xorBoolAssgn
			}
			return dblCaret
		case '=':
			p.rune()
			return xorAssgn
		}
		return caret
	case '[':
		p.rune()
		return leftBrack
	case ']':
		p.rune()
		return rightBrack
	case ',':
		p.rune()
		return comma
	case '?':
		p.rune()
		return quest
	case ':':
		p.rune()
		return colon
	case '#':
		if p.lang.in(LangZsh) && p.peek() == '#' {
			p.val = p.arithmCharCode()
			return _LitWord
		}
		p.rune()
		return hash
	case '.':
		p.rune()
		return period
	}
	panic("unreachable")
}

// arithmCharCode lexes a zsh character code constant in an arithmetic
// expression, like ##a, starting at its first '#'. The character may be
// written as an escape sequence like \n or \M-\C-x, or as ^x for a control
// character.
func (p *Parser) arithmCharCode() string {
	p.newLit(p.r)
	p.rune() // the second '#'
	r := p.rune()
	for r == '\\' {
		if n1, n2 := p.peekTwo(); (n1 != 'M' && n1 != 'C') || n2 != '-' {
			p.rune() // the escaped character
			break
		}
		p.rune()
		p.rune()
		r = p.rune()
	}
	if r == '^' {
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

func (p *Parser) endLit() (s string) {
	if p.r == runeEOF || p.r == escNewl {
		s = string(p.litBs)
	} else {
		s = string(p.litBs[:len(p.litBs)-p.w])
	}
	p.litBs = nil
	return s
}

func (p *Parser) isLitRedir() bool {
	lit := p.litBs[:len(p.litBs)-1]
	if lit[0] == '{' && lit[len(lit)-1] == '}' {
		name := lit[1 : len(lit)-1]
		// Bash also allows an array element such as {name[idx]}.
		if p.lang.in(langBashLike) && len(name) > 0 && name[len(name)-1] == ']' {
			if i := bytes.IndexByte(name, '['); i > 0 && i < len(name)-2 {
				name = name[:i]
			}
		}
		return validName(name)
	}
	return numberLiteral(lit)
}

func singleRuneParam[T rune | byte](r T) bool {
	switch r {
	case '@', '*', '#', '$', '?', '!', '-':
		return true
	}
	return asciiDigit(r)
}

func paramNameRune[T rune | byte](r T) bool {
	return asciiLetter(r) || asciiDigit(r) || r == '_'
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
		case '\\': // escaped byte follows
			p.rune()
		case '\'', '"', '`', '$':
			tok = _Lit
			break loop
		case '}':
			if p.quote&allParamExp != 0 {
				break loop
			}
			if p.quote == arithmExprLet {
				rbraceEnd, rbrace = len(p.litBs), p.nextPos()
			}
		case '/':
			if p.quote != paramExpExp && p.quote != paramExpKey {
				break loop
			}
		case ':', '=', '%', '^', ',', '?', '!', '~', '*':
			if p.quote&allArithmExpr != 0 {
				break loop
			}
		case '.':
			if !p.lang.in(LangZsh|LangKsh93) && p.quote&allArithmExpr != 0 {
				break loop
			}
		case '[', ']':
			if p.quote == paramExpKey {
				if r == ']' {
					break loop
				}
				continue
			}
			if p.lang.in(langBashLike|langKshLike|LangZsh) && p.quote&allArithmExpr != 0 {
				break loop
			}
			fallthrough
		case '+', '-', ' ', '\t', ';', '&', '>', '<', '|', '(', ')', '\n', '\r':
			if p.quote&allKeepSpaces == 0 {
				break loop
			}
		}
	}
	val := p.endLit()
	// let arguments are words too, as in `{ let x=1}`.
	if rbraceEnd == len(val) && p.lang.in(LangZsh) && p.zshWordEnd(p.r) {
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
	for len(rest) > 0 && asciiDigit(rest[0]) {
		rest = rest[1:]
	}
	if len(rest) == 0 || rest[0] != '-' {
		return false
	}
	rest = rest[1:]
	for len(rest) > 0 && asciiDigit(rest[0]) {
		rest = rest[1:]
	}
	return len(rest) > 0 && rest[0] == '>'
}

// zshBraces reports whether we are lexing unquoted zsh words,
// where braces are tracked via [Parser.zshBraceDepth].
// Like zsh, this covers all words besides array elements,
// where shfmt keeps a trailing '}' rather than reject it.
func (p *Parser) zshBraces() bool {
	return p.lang.in(LangZsh) && p.quote&(allRegTokens&^(subCmdBraces|arrayElems)) != 0
}

// zshWordEnd reports whether r, which follows a `}`, ends an unquoted zsh word.
func (p *Parser) zshWordEnd(r rune) bool {
	switch r {
	case ' ', '\t', '\r', '\n', ';', '&', '|', ')', '<', '>', runeEOF:
		return true
	case '`':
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
		case ' ', '\t', '\n', '\r', '&', '|', ';', ')':
			break loop
		case '(':
			break loop
		case '\\': // escaped byte follows
			p.rune()
		case '>', '<':
			if r == '<' && p.lang.in(LangZsh) && p.zshNumRange() {
				// Zsh numeric range glob like <-> or <1-100>; consume until '>'.
				for {
					if r = p.rune(); r == '>' || r == runeEOF {
						break
					}
				}
				continue
			}
			if p.peek() == '(' {
				tok = _Lit
			} else if p.isLitRedir() {
				tok = _LitRedir
			}
			break loop
		case '`':
			// A closing backquote ends the word, also in `[[ x ]]`.
			if p.quote != subCmdBckquo && (p.quote != testExpr || !p.backquoteEnd()) {
				tok = _Lit
			}
			break loop
		case '"', '\'', '$':
			tok = _Lit
			break loop
		case '?', '*', '+', '@', '!':
			if p.extendedGlob() {
				tok = _Lit
				break loop
			}
		case '=':
			if p.eqlOffs < 0 {
				p.eqlOffs = len(p.litBs) - 1
			}
		case '}':
			if p.quote == subCmdBraces && len(p.litBs) == 1 {
				// A word-initial `}` closes the substitution even if
				// more characters follow, as in `${ foo;}bar`.
				p.rune()
				break loop
			}
			if p.quote == subCmdBraces && p.lang.in(LangMirBSDKorn) {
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
		case '{':
			if p.zshBraces() {
				p.zshBraceDepth++
			}
		case '[':
			// Split `a[` off so that the parser can read an assignment index
			// as arithmetic, unless the word cannot be an assignment.
			// Words like `{a[i]}` are kept whole to prefix a redirect operator.
			// Only the first '[' can follow a name.
			if !sawBrack && p.lang.in(langBashLike|langKshLike|LangZsh) &&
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
	if tok == _LitWord && rbraceEnd == len(val) && p.r != '(' {
		val = p.zshSplitRbrace(val, rbrace, prevEnd)
	}
	p.tok, p.val = tok, val
}

// indexAssign peeks past the '[' just read, and any further subscripts like
// the [2] in a[1][2]=x, to report whether the index is followed by '=' or
// "+=". When unsure, such as with an index which is not a plain literal or
// which does not fit in the buffer, it reports true.
func (p *Parser) indexAssign() bool {
	const (
		peekEOF  = -1
		peekFull = -2 // the read buffer cannot fit more bytes
	)
	byteAt := func(i int) int {
		for int(p.bsp)+i >= len(p.bs) {
			if !p.fits(i) {
				return peekFull
			}
			if p.fill() == 0 {
				return peekEOF
			}
		}
		return int(p.bs[int(p.bsp)+i])
	}
	i := 0
	for {
		for b := byteAt(i); b != ']'; b = byteAt(i) {
			switch b {
			case peekEOF, peekFull, ' ', '\t', '\r', '\n', '\\', '[', '{', '}':
				return true
			}
			if regOps(rune(b)) {
				return true
			}
			i++
		}
		// Skip any further subscript, such as the [2] in a[1][2]=x.
		if byteAt(i+1) != '[' {
			break
		}
		i += 2
	}
	// next returns the following byte, skipping line continuations like bash.
	next := func() int {
		i++
		for byteAt(i) == '\\' {
			n := byteAt(i + 1)
			if n == '\r' {
				n = byteAt(i + 2)
				i++
			}
			switch n {
			case '\n':
				i += 2
			case peekFull:
				return peekFull
			default:
				return '\\'
			}
		}
		return byteAt(i)
	}
	b := next()
	if b == '+' {
		b = next()
	}
	return b == '=' || b == peekFull
}

func (p *Parser) advanceLitDquote(r rune) {
	tok := _LitWord
loop:
	for p.newLit(r); r != runeEOF; r = p.rune() {
		switch r {
		case '"':
			break loop
		case '\\': // escaped byte follows
			p.rune()
		case escNewl, '`', '$':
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
		case '\\': // escaped byte follows
			p.rune()
		case '[':
			p.zshSubDepth++
		case ']':
			if p.zshSubDepth == 0 {
				break loop
			}
			p.zshSubDepth--
		case escNewl, '`', '$':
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
		case '\\': // escaped byte follows
			p.rune()
		case '(':
			p.extGlobDepth++
		case ')':
			if p.extGlobDepth == 0 {
				break loop
			}
			p.extGlobDepth--
		case escNewl, '`', '"', '$', '\'':
			tok = _Lit
			break loop
		}
	}
	p.tok, p.val = tok, p.endLit()
}

// hdocIndent reports whether r is indentation to skip at the start of a line
// of a here-document: tabs with <<-, and with ksh93's <<#, spaces as well.
func (p *Parser) hdocIndent(r rune) bool {
	switch p.quote {
	case hdocBodyTabs:
		return r == '\t'
	case hdocBodyBlanks:
		return r == '\t' || r == ' '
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
		case escNewl, '$':
			p.val = p.endLit()
			return
		case '\\': // escaped byte follows
			p.rune()
		case ')':
			if p.hdocParenEnds && lStart >= 0 && !(lStart == 0 && lastTok == _Lit) && bytes.Equal(p.litBs[lStart:len(p.litBs)-1], stop) {
				p.closeHdoc(lStart, lPos)
				return
			}
		case '`':
			if !p.backquoteEnd() {
				p.val = p.endLit()
				return
			}
			fallthrough
		case '\n', runeEOF:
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
			if r != '\n' {
				// Like other shells, end an unclosed heredoc
				// at EOF or at a closing backquote.
				if p.val = p.endLit(); p.val == "" {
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
	if p.val == "" {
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
			case runeEOF, '\n':
				break runeLoop
			case '`':
				if p.backquoteEnd() {
					break runeLoop
				}
			case ')':
				if p.hdocParenEnds && lStart >= 0 && bytes.Equal(p.litBs[lStart:len(p.litBs)-1], stop) {
					break runeLoop
				}
			case escNewl:
				p.litBs = append(p.litBs, '\\', '\n')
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
			if val == "" {
				return nil
			}
			return p.wordOne(p.lit(pos, val))
		}
		if r == '`' {
			break // closing backquote
		}
	}
	// Like other shells, end an unclosed heredoc
	// at EOF or at a closing backquote.
	if val := p.endLit(); val != "" {
		return p.wordOne(p.lit(pos, val))
	}
	return nil
}

func (p *Parser) advanceLitRe(r rune) {
	for p.newLit(r); ; r = p.rune() {
		switch r {
		case '\\':
			p.rune()
		case '(':
			p.rxOpenParens++
		case ')':
			if p.rxOpenParens--; p.rxOpenParens < 0 {
				p.tok, p.val = _LitWord, p.endLit()
				p.quote = testExpr
				return
			}
		case ' ', '\t', '\r', '\n', ';', '&', '>', '<':
			if p.rxOpenParens <= 0 {
				p.tok, p.val = _LitWord, p.endLit()
				p.quote = testExpr
				return
			}
		case '"', '\'', '$', '`':
			p.tok, p.val = _Lit, p.endLit()
			return
		case runeEOF:
			p.tok, p.val = _LitWord, p.endLit()
			p.quote = noState
			return
		}
	}
}

func testUnaryOp(val string) UnTestOperator {
	switch val {
	case "!":
		return TsNot
	case "-e", "-a":
		return TsExists
	case "-f":
		return TsRegFile
	case "-d":
		return TsDirect
	case "-c":
		return TsCharSp
	case "-b":
		return TsBlckSp
	case "-p":
		return TsNmPipe
	case "-S":
		return TsSocket
	case "-L", "-h":
		return TsSmbLink
	case "-k":
		return TsSticky
	case "-g":
		return TsGIDSet
	case "-u":
		return TsUIDSet
	case "-G":
		return TsGrpOwn
	case "-O":
		return TsUsrOwn
	case "-N":
		return TsModif
	case "-r":
		return TsRead
	case "-w":
		return TsWrite
	case "-x":
		return TsExec
	case "-s":
		return TsNoEmpty
	case "-t":
		return TsFdTerm
	case "-z":
		return TsEmpStr
	case "-n":
		return TsNempStr
	case "-o":
		return TsOptSet
	case "-v":
		return TsVarSet
	case "-R":
		return TsRefVar
	default:
		return 0
	}
}

func testBinaryOp(val string) BinTestOperator {
	switch val {
	case "=":
		return TsMatchShort
	case "==":
		return TsMatch
	case "!=":
		return TsNoMatch
	case "=~":
		return TsReMatch
	case "-nt":
		return TsNewer
	case "-ot":
		return TsOlder
	case "-ef":
		return TsDevIno
	case "-eq":
		return TsEql
	case "-ne":
		return TsNeq
	case "-le":
		return TsLeq
	case "-ge":
		return TsGeq
	case "-lt":
		return TsLss
	case "-gt":
		return TsGtr
	default:
		return 0
	}
}
