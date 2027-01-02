// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func (p *Parser) wordAnyNumber() *Word {
	alloc := p.nodes.words.in(p.text).Alloc()
	w := &alloc.word
	w.Parts = p.wordParts(alloc.parts[:0])
	return w
}

func (p *Parser) wordOne(part WordPart) *Word {
	alloc := p.nodes.words.in(p.text).Alloc()
	w := &alloc.word
	w.Parts = alloc.parts[:1]
	w.Parts[0] = part
	return w
}

func (p *Parser) getWord() *Word {
	if w := p.wordAnyNumber(); len(w.Parts) > 0 && p.err == nil {
		return w
	}
	return nil
}

func (p *Parser) getLit() *Lit {
	if p.tok.isLit() {
		l := p.lit(p.pos, p.val)
		p.next()
		return l
	}
	return nil
}

func (p *Parser) wordParts(wps []WordPart) []WordPart {
	defer func(old bool) { p.wordCont = old }(p.wordCont)
	p.wordCont = true
	for {
		p.enterNode()
		n := p.wordPart()
		p.leaveNode()
		if n != nil {
			wps = append(wps, n)
			if !p.spaced {
				continue
			}
		}
		if p.quote == globGroup && p.group.depth > 0 {
			p.matchingErr(p.group.lparen, leftParen, rightParen)
		}
		if len(wps) == 0 {
			return nil // normalize empty lists into nil
		}
		return wps
	}
}

func (p *Parser) ensureNoNested(pos Pos) {
	if p.forbidNested {
		p.posErr(pos, msgHeredocExpansion)
	}
}

func (p *Parser) wordPart() WordPart {
	switch p.tok {
	case _Lit, _LitWord, _LitRedir:
		l := p.lit(p.pos, p.val)
		p.next()
		return l
	case dollBrace:
		p.ensureNoNested(p.pos)
		switch p.r {
		case char.VerticalBar:
			p.require(p.pos, dialect.ReplyVarSubstitution)
			fallthrough
		case char.Space, char.Tab, char.Newline:
			p.require(p.pos, dialect.CurrentShellSubstitution)
			cs := &CmdSubst{
				Left:     p.pos,
				TempFile: p.r != char.VerticalBar,
				ReplyVar: p.r == char.VerticalBar,
			}
			old := p.preNested(subCmdBraces)
			p.rune() // don't tokenize '|'
			p.next()
			p.noLoneSemi = true
			cs.Stmts, cs.Last = p.stmtList(TextRightBrace)
			p.postNested(old)
			cs.Right = p.matchedRsrv(cs.Left, dollBrace, rightBrace)
			return cs
		default:
			switch {
			case p.unexpandableStart():
				return p.unexpandableParamExp()
			case p.probing:
				return p.probedParamExp()
			case p.unexpandableAhead():
				return p.unexpandableParamExp()
			}
			return p.paramExp()
		}
	case dollDblParen, dollBrack:
		p.ensureNoNested(p.pos)
		return p.arithmExp(p.tok)
	case dollParen:
		p.ensureNoNested(p.pos)
		return p.cmdSubst()
	case dollar:
		pe := p.paramExp()
		if pe == nil { // was not actually a parameter expansion, like: "foo$"
			l := p.lit(p.pos, TextDollar)
			p.next()
			return l
		}
		p.ensureNoNested(pe.Dollar)
		return pe
	case assgnParen:
		p.require(p.pos, dialect.FileProcessSubstitution, p.tok)
		fallthrough
	case cmdIn, cmdOut:
		p.ensureNoNested(p.pos)
		ps := &ProcSubst{Op: ProcOperator(p.tok), OpPos: p.pos}
		old := p.preNested(subCmd)
		p.next()
		p.noLoneSemi = true
		ps.Stmts, ps.Last = p.stmtList()
		p.postNested(old)
		ps.Rparen = p.matched(ps.OpPos, token(ps.Op), rightParen)
		return ps
	case sglQuote, dollSglQuote:
		sq := p.nodes.single.in(p.text).Alloc()
		sq.Left, sq.Dollar = p.pos, p.tok == dollSglQuote
		r := p.r
		for p.newLit(r); ; r = p.rune() {
			switch r {
			case char.Backslash:
				if sq.Dollar && p.rune() == mkshControlEscape && p.lang.In(dialect.LangMirBSDKorn) {
					// mksh's \c takes the next character as is, even ' or \.
					p.rune()
				}
			case char.SingleQuote:
				sq.Right = p.nextPos()
				sq.Value = p.endLit()

				p.rune()
				p.next()
				return sq
			case escNewl:
				p.litBs = append(p.litBs, char.Backslash, char.Newline)
			case runeEOF:
				p.tok = _EOF
				if p.recoverCloser(sglQuote.String()) {
					sq.Right = recoveredPos
					sq.Value = p.endLit()
					return sq
				}
				p.quoteErr(sq.Pos(), sglQuote)
				return nil
			}
		}
	case dblQuote, dollDblQuote:
		if p.quote == dblQuotes {
			// p.tok == dblQuote, as "foo$" puts $ in the lit
			return nil
		}
		return p.dblQuoted()
	case bckQuote:
		if p.backquoteEnd() {
			return nil
		}
		p.ensureNoNested(p.pos)
		cs := &CmdSubst{Left: p.pos, Backquotes: true}
		old := p.preNested(subCmdBckquo)
		p.openBquotes++
		if old.quote == dblQuotes {
			p.openBquoteDbls++
		}

		// The lexer didn't call p.rune for us, so that it could have
		// the right p.openBquotes to properly handle backslashes.
		p.rune()

		p.next()
		cs.Stmts, cs.Last = p.stmtList()
		if p.tok == bckQuote && p.lastBquoteEsc < p.openBquotes-1 {
			// e.g. found ` before the nested backquote \` was closed.
			p.tok = _EOF
			p.quoteErr(cs.Pos(), bckQuote)
		}
		// Do not end the heredocs pending at the closing
		// backquote here: their bodies are read from within the
		// backquote, as other shells do.
		p.postNested(old)
		p.openBquotes--
		if old.quote == dblQuotes {
			p.openBquoteDbls--
		}
		// Like above, the lexer didn't call p.rune for us.
		p.rune()
		cs.Right = p.closedQuote(cs.Pos(), bckQuote)
		return cs
	case leftParen:
		if (p.lang.In(dialect.LangZsh) || p.kshPatternGroup()) && p.r != char.RightParen {
			// Zsh glob qualifier like *(N) or .(:a), or a ksh93 pattern group
			// like ~(E)re or {2}(ab); the only case where ( immediately after
			// a word is not one is () for a function declaration, which the
			// parser handles earlier.
			return p.groupStart()
		}
		return nil
	case dblLeftParen:
		if p.lang.In(dialect.LangZsh) {
			// A group which starts with another one, like ((a|b)|c)*.
			return p.groupStart()
		}
		return nil
	case globQuest, globStar, globPlus, globAt, globExcl:
		return p.extGlob()
	default:
		return nil
	}
}

func (p *Parser) extGlob() *ExtGlob {
	p.require(p.pos, dialect.ExtendedGlobs)
	eg := &ExtGlob{Op: GlobOperator(p.tok), OpPos: p.pos}
	old, oldDepth := p.preNested(extGlobPattern), p.extGlobDepth
	p.extGlobDepth = 0
	p.next()
	eg.Parts = p.wordParts(nil)
	p.extGlobDepth = oldDepth
	p.postNested(old)
	eg.Rparen = p.matched(eg.OpPos, token(eg.Op), rightParen)
	return eg
}

func (p *Parser) cmdSubst() *CmdSubst {
	cs := p.nodes.substs.in(p.text).Alloc()
	cs.Left = p.pos
	old := p.preNested(subCmd)
	p.next()
	p.noLoneSemi = true
	cs.Stmts, cs.Last = p.stmtList()
	p.postNested(old)
	cs.Right = p.matched(cs.Left, dollParen, rightParen)
	return cs
}

func (p *Parser) dblQuoted() *DblQuoted {
	alloc := p.nodes.quoted.in(p.text).Alloc()
	q := &alloc.quoted
	q.Left, q.Dollar = p.pos, p.tok == dollDblQuote
	old := p.quote
	p.quote = dblQuotes
	p.next()
	q.Parts = p.wordParts(alloc.parts[:0])
	p.quote = old
	q.Right = p.closedQuote(q.Pos(), dblQuote)
	return q
}

func (p *Parser) backquoteEnd() bool {
	return p.lastBquoteEsc < p.openBquotes
}

// kshPatternGroup reports whether the current "(" token, right after a literal
// word part, starts one of the ksh93 pattern groups whose prefix is not one
// of the extended globs, like {2}(ab), {1,3}(ab), ~(E)re, %(pairs) or *-(x).
func (p *Parser) kshPatternGroup() bool {
	if !p.lang.In(dialect.LangKsh93) || p.tok != leftParen || p.spaced || p.val == textNone {
		return false
	}
	switch p.val[len(p.val)-1] {
	case char.RightBrace, char.Tilde, char.Percent, char.Minus:
		return true
	}
	return false
}

// groupStart starts lexing a zsh glob qualifier, a parenthesized group, or a
// ksh93 pattern group, like (N), (a|(b|c)) or the (E) in ~(E)re, after its
// opening parentheses. It returns the text up to the first quote or expansion
// in it, as in (e:'cmd':) or (a|$b); the next tokens are the rest of the group.
func (p *Parser) groupStart() *Lit {
	pos, opening := p.pos, p.tok.String()
	p.group = openGroup{lparen: pos, depth: int32(len(opening)), outer: p.quote}
	p.quote = globGroup
	p.advanceLitGroup(opening)
	l := p.lit(pos, p.val)
	p.next()
	return l
}

// startsGlob reports whether the current literal word goes on with a zsh
// group, like `!(a|b)` or `then(a)`, and is thus not a reserved word. Every
// command asks, so the first byte is compared inline.
func (p *Parser) startsGlob() bool { return p.r == char.LeftParen && p.groupFollows() }

// groupFollows is [Parser.startsGlob] once a '(' follows the word. Braces are
// words of their own, as in `{(a)}`.
func (p *Parser) groupFollows() bool {
	return p.lang.In(dialect.LangZsh) &&
		p.val != TextLeftBrace && p.val != TextRightBrace && p.peek() != char.RightParen
}

// arithmExp parses an arithmetic expansion starting at the current left
// token: "$((", "$[", or "((" for the bare ((expr)) of ksh93's seek
// redirections.
func (p *Parser) arithmExp(left token) *ArithmExp {
	ar := &ArithmExp{Left: p.pos, Bracket: left == dollBrack, Bare: left == dblLeftParen}
	probe := p.probeArithm(left)
	if probe.failed {
		return ar
	}
	old := p.preNested(arithmExpr)
	p.next()
	ar.Unsigned = p.unsignedPrefix(ar.Left)
	ar.X = probe.followArithm(ar.Left)
	if ar.Bracket {
		if p.tok != rightBrack {
			if p.recoverCloser(rightBrack.String()) {
				ar.Right = recoveredPos
				return ar
			}
			p.arithmMatchingErr(ar.Left, dollBrack, rightBrack)
		}
		p.postNested(old)
		ar.Right = p.pos
		p.next()
	} else {
		ar.Right = p.arithmEnd(left, ar.Left, old)
		probe.note(ar.Left, ar.Right)
	}
	return ar
}
