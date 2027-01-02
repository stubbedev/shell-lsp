// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func (p *Parser) caseClause(s *Stmt) {
	cc := &CaseClause{Case: p.pos}
	p.next()
	cc.Word = p.getWord()
	if cc.Word == nil {
		p.followErr(cc.Case, TextCase, noQuote(descWord))
	}
	end := TextEsac
	p.got(_Newl)
	if pos, ok := p.gotRsrv(TextLeftBrace); ok {
		cc.In = pos
		cc.Braces = true
		p.require(cc.Pos(), dialect.CaseBrace)
		end = TextRightBrace
	} else {
		cc.In = p.followRsrv(cc.Case, descCaseWord, TextIn)
	}
	cc.Items = p.caseItems(end)
	cc.Last, p.accComs = p.accComs, nil
	cc.Esac = p.stmtEnd(cc, TextCase, end)
	s.Cmd = cc
}

func (p *Parser) caseItems(stop string) (items []*CaseItem) {
	p.got(_Newl)
	for p.tok != _EOF && (p.tok != _LitWord || p.val != stop) {
		ci := &CaseItem{}
		ci.Comments, p.accComs = p.accComs, nil
		if p.lang.In(dialect.LangZsh) {
			ci.Patterns, ci.Lparen = p.zshCasePatterns()
		} else {
			if p.tok == leftParen {
				ci.Lparen = p.pos
				p.next()
			}
			for p.tok != _EOF {
				if w := p.getWord(); w == nil {
					p.curErr(msgPatternWords)
				} else {
					ci.Patterns = append(ci.Patterns, w)
				}
				if p.tok == rightParen {
					break
				}
				if !p.got(or) {
					p.curErr(msgPatternSeparator, or)
				}
			}
		}
		if len(ci.Patterns) == 0 { // reached EOF right after "("
			if !p.recoverError() {
				p.curErr(msgPatternWords)
			}
			ci.Patterns = append(ci.Patterns, p.wordOne(&Lit{ValuePos: recoveredPos}))
		}
		old := p.preNested(switchCase)
		p.next()
		ci.Stmts, ci.Last = p.stmtList(stop)
		p.postNested(old)
		switch p.tok {
		case dblSemicolon, semiAnd, dblSemiAnd, semiOr:
		default:
			ci.Op = Break
			items = append(items, ci)
			return items
		}
		ci.Last = append(ci.Last, p.accComs...)
		p.accComs = nil
		ci.OpPos = p.pos
		ci.Op = CaseOperator(p.tok)
		if ci.Op == Resume {
			p.require(p.pos, dialect.CaseContinue, ci.Op)
		}
		p.next()
		p.got(_Newl)

		// Split the comments:
		//
		// case x in
		// a)
		//   foo
		//   ;;
		//   # comment for a
		// # comment for b
		// b)
		//   [...]
		split := p.alignedComsStart()
		ci.Comments = append(ci.Comments, p.accComs[:split]...)
		p.accComs = p.accComs[split:]

		items = append(items, ci)
	}
	return items
}

// zshCasePatterns parses the patterns of a case item with [dialect.LangZsh], up to the
// ")" which ends them, left as the current token. A leading "(" either opens
// the list of patterns, as in `(a|b) cmd`, or starts a parenthesized group
// which is part of the first pattern, as in `(a|b)*) cmd`; zsh tells them
// apart by what follows the matching ")". The position of the opening "("
// is valid only when the parentheses surround the list of patterns.
func (p *Parser) zshCasePatterns() (pats []*Word, listLparen Pos) {
	switch p.tok {
	case leftParen, dblLeftParen:
		lparen := p.pos
		group, bars, rparen := p.zshPatternGroup(lparen, p.tok == dblLeftParen)
		if p.err != nil {
			return nil, Pos{}
		}
		switch p.r {
		case char.Space, char.Tab, char.CarriageReturn, char.Newline, escNewl, char.Semicolon, char.Ampersand, runeEOF:
			if slices.Contains(group, nil) {
				p.posErr(lparen, msgPatternWords)
			}
			return group, lparen // the optional "(" before the patterns
		}
		pats = append(pats, p.zshGroupWord(lparen, group, bars, rparen))
	default:
		pats = append(pats, p.zshCasePattern())
	}
	for p.tok == or {
		p.next()
		pats = append(pats, p.zshCasePattern())
	}
	if p.tok != rightParen {
		p.curErr(msgPatternSeparator, or)
	}
	return pats, Pos{}
}

// zshCasePattern parses a single zsh case pattern, which may start with a
// parenthesized group of patterns.
func (p *Parser) zshCasePattern() *Word {
	switch p.tok {
	case leftParen, dblLeftParen:
		lparen := p.pos
		group, bars, rparen := p.zshPatternGroup(lparen, p.tok == dblLeftParen)
		return p.zshGroupWord(lparen, group, bars, rparen)
	}
	w := p.getWord()
	if w == nil {
		p.curErr(msgPatternWords)
	}
	return w
}

// zshPatternGroup parses the patterns of a parenthesized group, separated by
// "|", after its "(" at lparen, and returns them with the positions of the
// "|" and of the closing ")", which is left as the current token. If nested
// is set, the "(" was lexed as part of "((", so the first pattern starts with
// another group, as in `((a|b)|c)`.
func (p *Parser) zshPatternGroup(lparen Pos, nested bool) (pats []*Word, bars []Pos, rparen Pos) {
	// A '#' directly after '(' is part of the pattern, like in `(#i)foo`.
	defer func(old bool) { p.wordCont = old }(p.wordCont)
	p.wordCont = true
	if nested {
		inner := posAddCol(lparen, 1)
		group, innerBars, innerRparen := p.zshPatternGroup(inner, false)
		pats = append(pats, p.zshGroupWord(inner, group, innerBars, innerRparen))
	} else {
		p.next()
		pats = append(pats, p.zshGroupAlternative())
	}
	for p.err == nil && p.tok == or {
		bars = append(bars, p.pos)
		p.next()
		pats = append(pats, p.zshGroupAlternative())
	}
	rparen = p.pos
	if p.err == nil && p.tok != rightParen {
		p.matchingErr(lparen, leftParen, rightParen)
	}
	return pats, bars, rparen
}

// zshGroupAlternative parses one of the patterns separated by "|" in a
// parenthesized group, which zsh allows to be empty, as in `(|l)server` or
// `(un|)install`; an empty one is returned as nil.
func (p *Parser) zshGroupAlternative() *Word {
	if p.tok == or || p.tok == rightParen {
		return nil
	}
	return p.zshCasePattern()
}

// zshGroupWord builds the word for a pattern starting with a parenthesized
// group, consuming the closing ")" and whatever continues the word after it.
func (p *Parser) zshGroupWord(lparen Pos, group []*Word, bars []Pos, rparen Pos) *Word {
	if p.err != nil {
		return nil
	}
	// A '#' directly after the closing ')' continues the word,
	// like in `(a)#b)`, rather than starting a comment.
	defer func(old bool) { p.wordCont = old }(p.wordCont)
	p.wordCont = true
	punct := func(pos Pos, val string) *Lit {
		return &Lit{ValuePos: pos, ValueEnd: posAddCol(pos, len(val)), Value: val}
	}
	parts := []WordPart{punct(lparen, TextLeftParen)}
	for i, w := range group {
		if i > 0 {
			parts = append(parts, punct(bars[i-1], TextVerticalBar))
		}
		if w != nil {
			parts = append(parts, w.Parts...)
		}
	}
	parts = append(parts, punct(rparen, TextRightParen))
	p.next()
	if !p.spaced {
		parts = p.wordParts(parts)
	}
	return &Word{Parts: parts}
}
