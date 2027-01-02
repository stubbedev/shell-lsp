// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"strings"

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
// the list of patterns, as in `(a|b) cmd`, or starts a group which is part of
// the first pattern, as in `(a|b)*) cmd` or `(a|b) | c) cmd`; zsh tells them
// apart by what follows the matching ")". The position of the opening "("
// is valid only when the parentheses surround the list of patterns.
func (p *Parser) zshCasePatterns() (pats []*Word, listLparen Pos) {
	if p.tok == leftParen || p.tok == dblLeftParen {
		lparen := p.pos
		group, bars := p.zshCaseGroup()
		if p.err != nil {
			return nil, Pos{}
		}
		if p.zshCaseListEnd() {
			for i, w := range group {
				end := p.pos
				if i < len(bars) {
					end = bars[i]
				}
				group[i] = trimPattern(w, end)
			}
			return group, lparen
		}
		pats = append(pats, p.zshGroupPattern(lparen, group, bars))
	} else {
		start := p.pos
		pats = append(pats, p.zshCasePattern())
		if p.pos == start && p.tok != or && p.tok != orOr {
			p.curErr(msgPatternWords)
		}
	}
	for p.err == nil {
		switch p.tok {
		case or:
			p.next()
		case orOr:
			// An empty pattern between the two bars.
			pats = append(pats, emptyPattern(posAddCol(p.pos, 1)))
			p.next()
		case rightParen:
			return pats, Pos{}
		default:
			p.curErr(msgPatternSeparator, or)
			continue
		}
		pats = append(pats, p.zshCasePattern())
	}
	return pats, Pos{}
}

// zshCasePattern parses a zsh case pattern outside of parentheses, which may
// be empty next to a "|", like the last one in `a|) cmd`.
func (p *Parser) zshCasePattern() *Word {
	pos := p.pos
	if w := p.getWord(); w != nil {
		w.Parts = joinLits(w.Parts)
		return w
	}
	return emptyPattern(pos)
}

func emptyPattern(pos Pos) *Word {
	return &Word{Parts: []WordPart{&Lit{ValuePos: pos, ValueEnd: pos}}}
}

// zshCaseGroup reads the parenthesized group which starts a case item, up to
// its ")", left as the current token. It returns the patterns in it with the
// blanks around them, nil for an empty one, and the positions of each "|".
func (p *Parser) zshCaseGroup() (pats []*Word, bars []Pos) {
	lparen, quote := p.pos, p.quote
	p.quote, p.group = globGroup, openGroup{}
	switch {
	case p.tok == dblLeftParen: // the first pattern starts with a group
		p.tok, p.pos = leftParen, posAddCol(p.pos, 1)
	case p.r == char.RightParen:
		p.curErr(msgPatternWords)
	default:
		p.next()
	}
	pats = append(pats, p.getWord())
	for p.tok == or {
		bars = append(bars, p.pos)
		p.next()
		pats = append(pats, p.getWord())
	}
	if p.err == nil && p.tok != rightParen {
		p.matchingErr(lparen, leftParen, rightParen)
	}
	p.quote = quote
	return pats, bars
}

// zshCaseListEnd reports whether the current ")" ends the list of patterns of
// a case item, rather than a group in its first pattern, which goes on right
// after it or is followed by another "|" or ")".
func (p *Parser) zshCaseListEnd() bool {
	for p.r == escNewl {
		p.rune()
	}
	switch p.r {
	case char.VerticalBar, char.RightParen:
		return false
	case char.Space, char.Tab:
		for i := 0; ; i++ {
			switch p.byteAhead(i) {
			case char.Space, char.Tab:
			case char.VerticalBar, char.RightParen:
				return false
			default:
				return true
			}
		}
	case char.LessThan:
		return p.peek() != char.LeftParen && !p.zshNumRange()
	case char.GreaterThan:
		return p.peek() != char.LeftParen
	}
	return p.zshWordEnd(p.r)
}

// trimPattern joins the literals of a pattern of a list in parentheses, which
// ends at end and is nil if empty, and drops the blanks around it. Like in zsh, a newline is kept.
func trimPattern(w *Word, end Pos) *Word {
	const blanks = " \t"
	if w == nil {
		return emptyPattern(end)
	}
	w.Parts = joinLits(w.Parts)
	if first, ok := w.Parts[0].(*Lit); ok {
		text := strings.TrimLeft(first.Value, blanks)
		first.ValuePos = posAddCol(first.ValuePos, len(first.Value)-len(text))
		if first.Value = text; text == textNone && len(w.Parts) > 1 {
			w.Parts = w.Parts[1:]
		}
	}
	if last, ok := w.Parts[len(w.Parts)-1].(*Lit); ok {
		text := strings.TrimRight(last.Value, blanks)
		if escaped := len(text) - len(strings.TrimRight(text, TextBackslash)); escaped%2 == 1 && len(text) < len(last.Value) {
			text = last.Value[:len(text)+1]
		}
		last.ValueEnd = posAddCol(last.ValueEnd, len(text)-len(last.Value))
		if last.Value = text; text == textNone && len(w.Parts) > 1 {
			w.Parts = w.Parts[:len(w.Parts)-1]
		}
	}
	return w
}

// zshGroupPattern builds the word for a pattern which starts with a group at
// lparen, consuming its ")" and whatever continues the word after it.
func (p *Parser) zshGroupPattern(lparen Pos, group []*Word, bars []Pos) *Word {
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
	parts = append(parts, punct(p.pos, TextRightParen))
	p.next()
	if !p.spaced {
		parts = p.wordParts(parts)
	}
	return &Word{Parts: joinLits(parts)}
}

// joinLits makes one literal of each run of them, as how the lexer splits the
// text of a pattern depends on whether parentheses surround the pattern list.
func joinLits(parts []WordPart) []WordPart {
	joined := parts[:0]
	for len(parts) > 0 {
		var text strings.Builder
		first, run := (*Lit)(nil), 0
		for ; run < len(parts); run++ {
			lit, ok := parts[run].(*Lit)
			if !ok {
				break
			}
			switch run {
			case 0:
				first = lit
				continue
			case 1:
				text.WriteString(first.Value)
			}
			text.WriteString(lit.Value)
			first.ValueEnd = lit.ValueEnd
		}
		if run > 1 {
			first.Value = text.String()
		}
		joined = append(joined, parts[0])
		parts = parts[max(run, 1):]
	}
	return joined
}
