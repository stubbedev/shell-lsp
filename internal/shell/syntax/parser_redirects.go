// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func unquotedWordBytes(w *Word) (buf []byte, quoted bool) {
	buf = make([]byte, 0, 4)
	for _, wp := range w.Parts {
		var partQuoted bool
		buf, partQuoted = unquotedWordPart(buf, wp, false)
		quoted = quoted || partQuoted
	}
	return buf, quoted
}

func unquotedWordPart(buf []byte, wp WordPart, quotes bool) (_ []byte, quoted bool) {
	switch wp := wp.(type) {
	case *Lit:
		for i := 0; i < len(wp.Value); i++ {
			// Within double quotes, only some backslashes are escapes.
			if b := wp.Value[i]; b == char.Backslash && (!quotes ||
				(i+1 < len(wp.Value) && dquoteEscaped(wp.Value[i+1]))) {
				if i++; i < len(wp.Value) {
					buf = append(buf, wp.Value[i])
				}
				quoted = true
			} else {
				buf = append(buf, b)
			}
		}
	case *SglQuoted:
		buf = append(buf, []byte(wp.Value)...)
		quoted = true
	case *DblQuoted:
		for _, wp2 := range wp.Parts {
			buf, _ = unquotedWordPart(buf, wp2, true)
		}
		quoted = true
	}
	return buf, quoted
}

func (p *Parser) doHeredocs() {
	hdocs := p.heredocs[p.buriedHdocs:]
	if len(hdocs) == 0 {
		// Nothing do do; don't even issue a read.
		return
	}
	p.rune() // consume '\n', since we know p.tok == _Newl
	old := p.quote
	p.hdocParenEnds = old == subCmd && p.has(dialect.ParenEndsHeredoc)
	p.heredocs = p.heredocs[:p.buriedHdocs]
	for i, r := range hdocs {
		if p.err != nil {
			break
		}
		p.quote = hdocBody
		switch r.Op {
		case DashHdoc:
			p.quote = hdocBodyTabs
		case HashHdoc:
			p.quote = hdocBodyBlanks
		}
		stop, quoted := unquotedWordBytes(r.Word)
		p.hdocStops = append(p.hdocStops, stop)
		if i > 0 && p.r == char.Newline {
			p.rune()
		}
		if quoted {
			r.Hdoc = p.quotedHdocWord()
		} else {
			p.next()
			r.Hdoc = p.getWord()
		}
		if p.hdocStops[len(p.hdocStops)-1] == nil {
			r.ClosePos = p.hdocClosePos
		} else {
			// Unlike upstream, report an unclosed heredoc for every
			// language, so that shell-lsp can name the near miss;
			// the body stays in r.Hdoc.
			stop, _ := unquotedWordBytes(r.Word)
			p.posErr(r.Pos(), msgUnclosedHeredoc, stop)
		}
		p.hdocStops = p.hdocStops[:len(p.hdocStops)-1]
	}
	p.quote = old
}

func (p *Parser) peekRedir() bool {
	switch p.tok {
	case _LitRedir, rdrOut, appOut, rdrIn, rdrInOut, dplIn, dplOut,
		rdrClob, appClob, hdoc, dashHdoc, wordHdoc,
		rdrAll, rdrAllClob, appAll, appAllClob,
		hashHdoc, rdrOutRepl, rdrInOutTr, seekIn, seekInCopy, seekOut:
		return true
	}
	return false
}

func (p *Parser) doRedirect(s *Stmt) {
	var r *Redirect
	if s.Redirs == nil {
		var alloc struct {
			redirs [4]*Redirect
			redir  Redirect
		}
		s.Redirs = alloc.redirs[:0]
		r = &alloc.redir
		s.Redirs = append(s.Redirs, r)
	} else {
		r = p.nodes.redirects.in(p.text).Alloc()
		s.Redirs = append(s.Redirs, r)
	}
	r.N = p.getLit()
	if r.N != nil && r.N.Value[0] == char.LeftBrace {
		p.require(r.N.Pos(), dialect.VarRedirect)
	}
	r.Op, r.OpPos = RedirOperator(p.tok), p.pos
	switch r.Op {
	case RdrAll:
		p.require(p.pos, dialect.RedirectBoth, r.Op)
	case AppAll:
		p.require(p.pos, dialect.AppendBoth, r.Op)
	case AppClob, RdrAllClob, AppAllClob:
		p.require(p.pos, dialect.ZshRedirect, r.Op)
	}
	p.next()
	switch r.Op {
	case Hdoc, DashHdoc, HashHdoc:
		old := p.quote
		p.quote, p.forbidNested = hdocWord, true
		r.Word = p.followWordTok(token(r.Op), r.OpPos)
		if r.Word != nil {
			// Only queue heredocs with a word, unlike a broken "<<" alone.
			p.heredocs = append(p.heredocs, r)
		}
		p.quote, p.forbidNested = old, false
		if p.tok == _Newl {
			p.gotLineCom(s)
			p.doHeredocs()
		}
	case WordHdoc:
		p.require(r.OpPos, dialect.Herestring)
		r.Word = p.followWordTok(token(r.Op), r.OpPos)
	case SeekIn, SeekOut:
		switch {
		case p.tok == dblLeftParen:
			// ksh93's <#((expr)) seeks to the offset that expr evaluates to.
			r.Word = p.wordOne(p.arithmExp(dblLeftParen))
		case r.Op == SeekIn && p.tok == rightParen && p.quote == subCmd:
			// ksh93's $(n<#) expands to the offset of file descriptor n.
		default:
			r.Word = p.followWordTok(token(r.Op), r.OpPos)
		}
	default:
		r.Word = p.followWordTok(token(r.Op), r.OpPos)
	}
}
