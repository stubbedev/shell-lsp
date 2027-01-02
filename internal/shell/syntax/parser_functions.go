// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// funcBody parses the body of a function. A compound command is all of it,
// so that in `f() { foo; } && bar`, bar is not part of the function.
func (p *Parser) funcBody() *Stmt {
	if p.tok == _LitWord && p.val == TextBang {
		return p.getStmt(false, false, true)
	}
	defer func(n int) { p.openNodes = n }(p.openNodes)
	p.enterNode()
	s := p.command(p.stmtAt(p.pos))
	if s == nil || p.err != nil {
		return nil
	}
	if IsCompound(s.Cmd) {
		return s
	}
	if s = p.pipelineFrom(s); p.err != nil {
		return nil
	}
	return p.listFrom(s)
}

func (p *Parser) bashFuncDecl(s *Stmt) {
	fpos := p.pos
	p.next()
	names := make([]*Lit, 0, 1)
	var params []*Lit
	for p.tok == _LitWord && p.val != TextLeftBrace {
		if len(names) == 1 && p.lang.In(dialect.LangBash|dialect.LangBats) && p.compoundAhead() {
			break // as in `function f if foo; then bar; fi`
		}
		if !p.validFuncName(p.val) {
			p.curErr(msgFuncName)
			return
		}
		names = append(names, p.lit(p.pos, p.val))
		p.next()
	}
	hasParens := p.got(leftParen)
	switch len(names) {
	case 0:
		if hasParens || (p.tok == _LitWord && p.val == TextLeftBrace) {
			p.require(fpos, dialect.AnonymousFunctions)
		} else if !p.lang.In(dialect.LangZsh) {
			p.followErr(fpos, TextFunction, noQuote(descName))
		}
		names = nil // avoid non-nil zero-length slices
	case 1:
		// allowed in all variants
	default:
		if p.lang.In(dialect.LangKsh93) && strings.HasPrefix(names[0].Value, textMathPrefix) {
			// The other words name the arguments of an arithmetic function.
			params = names[1:]
			names = names[:1]
			break
		}
		p.require(fpos, dialect.MultiNameFunctions)
	}
	if hasParens {
		p.follow(fpos, TextFunction+textSpace+descFuncStart, rightParen)
	}
	p.funcDecl(s, fpos, true, hasParens, names...).Params = params
}

func (p *Parser) testDecl(s *Stmt) {
	td := &TestDecl{Position: p.pos}
	p.next()
	for !p.testBodyStart() {
		w := p.getWord()
		if w == nil {
			break
		}
		td.Description = append(td.Description, w)
	}
	if len(td.Description) == 0 {
		p.followErr(td.Position, TextBatsTest, noQuote(descDescription))
	}
	if !p.testBodyStart() {
		p.followErr(td.Position, descTest, TextLeftBrace)
	} else {
		td.Body = p.getStmt(false, false, true)
	}
	s.Cmd = td
}

// testBodyStart reports whether the current token opens the body of a Bats
// test. Like Bats, which matches the line against a regular expression, the
// body starts at the last { after a blank on the line, so any { before it
// belongs to the description, as in @test a { b {.
func (p *Parser) testBodyStart() bool {
	if p.tok != _LitWord || p.val != TextLeftBrace {
		return false
	}
	prev := p.r
	if prev == char.Newline || prev == runeEOF {
		return true
	}
	for i := 0; ; i++ {
		b := p.byteAhead(i)
		if b < 0 || b == char.Newline {
			return true
		}
		if b == char.LeftBrace && (prev == char.Space || prev == char.Tab) {
			return false
		}
		prev = rune(b)
	}
}

func (p *Parser) funcDecl(s *Stmt, pos Pos, long, withParens bool, names ...*Lit) *FuncDecl {
	fd := &FuncDecl{
		Position: pos,
		RsrvWord: long,
		Parens:   withParens,
	}
	if len(names) == 1 {
		fd.Name = names[0]
	} else {
		fd.Names = names
	}
	if p.lang.In(dialect.LangZsh) {
		// Zsh allows a separator before the body, as in `function f; cmd`.
		fd.Separated = p.got(semicolon)
		fd.Separated = p.got(_Newl) || fd.Separated
	} else {
		p.got(_Newl)
	}
	// TODO: reject any body which isn't a compound command, like a quoted word
	if fd.Body = p.funcBody(); fd.Body == nil {
		p.followErr(fd.Pos(), descFunc, noQuote(descStmt))
	} else if tc, ok := fd.Body.Cmd.(*TryClause); ok {
		// Zsh only allows `always` after a block which is a statement by itself.
		p.posErr(tc.AlwaysPos, msgAlwaysAfterFunc)
	}
	if len(names) == 0 && p.lang.In(dialect.LangZsh) {
		p.anonFuncArgs(s, fd)
	}
	s.Cmd = fd
	return fd
}

// anonFuncArgs parses the words following a zsh anonymous function body,
// which are its arguments. Redirects may be mixed with them.
func (p *Parser) anonFuncArgs(s *Stmt, fd *FuncDecl) {
	for !p.stopToken() {
		switch {
		case p.peekRedir():
			p.doRedirect(s)
			continue
		case p.tok == leftParen && p.r == char.RightParen:
			return
		}
		w := p.getWord()
		if w == nil {
			return
		}
		fd.Args = append(fd.Args, w)
	}
}

// funcNames returns the names of the words before `()` in a zsh function
// declaration such as `foo bar () { ... }`, if they are all literal.
func funcNames(words []*Word) ([]*Lit, bool) {
	names := make([]*Lit, 0, len(words))
	for _, w := range words {
		if len(w.Parts) != 1 {
			return nil, false
		}
		lit, ok := w.Parts[0].(*Lit)
		if !ok {
			return nil, false
		}
		names = append(names, lit)
	}
	return names, true
}
