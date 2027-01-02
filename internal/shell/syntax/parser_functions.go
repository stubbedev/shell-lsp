// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// funcBody parses the body of a function. A compound command is all of it,
// so that in `f() { foo; } && bar`, bar is not part of the function.
func (p *Parser) funcBody(fd *FuncDecl) *Stmt {
	if p.tok == _LitWord && p.val == TextBang {
		if !p.has(dialect.PrefixedFuncBody) {
			p.curErr(MsgFunctionBody)
			return nil
		}
		return p.getStmt(false, false, true)
	}
	defer func(n int) { p.openNodes = n }(p.openNodes)
	p.enterNode()
	s := p.command(p.stmtAt(p.pos))
	if s == nil || p.err != nil {
		return nil
	}
	if _, block := s.Cmd.(*Block); !block && fd.RsrvWord && !p.has(dialect.KeywordFuncBody) {
		p.posErr(s.Pos(), msgKeywordFuncBody)
		return nil
	}
	if IsCompound(s.Cmd) {
		return s
	}
	if !p.has(simpleBodyConstruct(s)) {
		p.posErr(s.Pos(), MsgFunctionBody)
		return nil
	}
	if s = p.pipelineFrom(s); p.err != nil {
		return nil
	}
	return p.listFrom(s)
}

// simpleBodyConstruct returns what a shell must have to take s, which is not a
// compound command, as the body of a function.
func simpleBodyConstruct(s *Stmt) dialect.Construct {
	switch cmd := s.Cmd.(type) {
	case nil:
		return dialect.RedirectFuncBody
	case *TimeClause:
		return dialect.TimedFuncBody
	case *CoprocClause:
		// A shell without coprocesses runs a command of that name, whose
		// arguments cannot be a compound command.
		if cmd.Name != nil || cmd.Stmt != nil && IsCompound(cmd.Stmt.Cmd) {
			return dialect.PrefixedFuncBody
		}
		return dialect.CoprocFuncBody
	}
	return dialect.SimpleFuncBody
}

// missingFuncBody reports whether the function ends without a body, where the
// shell takes that.
func (p *Parser) missingFuncBody(fd *FuncDecl) bool {
	construct := dialect.BodylessFunctions
	if fd.RsrvWord {
		construct = dialect.BodylessFunctionKeyword
	}
	if !p.has(construct) || !fd.RsrvWord && fd.anonymous() {
		return false
	}
	if p.tok == _LitWord && slices.Contains(p.stops[:], p.val) {
		return true
	}
	return p.stopToken() && (p.has(dialect.BodylessFunctions) || !p.tok.runsInBackground())
}

// keywordFuncDecl parses a function declared with the function keyword.
func (p *Parser) keywordFuncDecl(s *Stmt) {
	fd := &FuncDecl{Position: p.pos, RsrvWord: true}
	header := posAddCol(p.pos, len(TextFunction))
	p.next()
	for !p.stopToken() && (p.tok != _LitWord || p.val != TextLeftBrace) {
		if fd.Name != nil && p.lang.In(dialect.LangBashLike) && p.compoundAhead() {
			break // as in `function f if foo; then bar; fi`
		}
		if fd.Name != nil && p.lang.In(dialect.LangKsh93) && p.tok == _LitWord && strings.HasPrefix(fd.Name.Value, textMathPrefix) {
			// The other words name the arguments of an arithmetic function.
			fd.Params = append(fd.Params, p.getLit())
			continue
		}
		end := p.funcName(fd)
		if !end.IsValid() {
			break
		}
		header = end
	}
	if len(fd.Names) > 1 {
		p.require(fd.Position, dialect.MultiNameFunctions)
	}
	if p.tok == leftParen && (p.emptyParens() || !p.has(dialect.KeywordFuncBody)) {
		header = p.funcParens(fd, TextFunction+textSpace+descFuncStart)
	}
	if fd.anonymous() {
		if fd.Parens || (p.tok == _LitWord && p.val == TextLeftBrace) {
			p.require(fd.Position, dialect.AnonymousFunctions)
		} else if !p.lang.In(dialect.LangZsh) {
			p.followErr(fd.Position, TextFunction, noQuote(descName))
		}
	}
	p.funcDecl(s, fd, header)
}

// funcName parses one more name after the function keyword and returns where
// it ends, or an invalid position if the current token is not a name.
func (p *Parser) funcName(fd *FuncDecl) Pos {
	var w *Word
	if p.tok == _LitWord {
		if !p.validFuncName(p.val) {
			p.curErr(msgFuncName)
			return Pos{}
		}
		name := p.lit(p.pos, p.val)
		p.next()
		var rest []WordPart
		if p.lang.In(dialect.LangZsh) && !p.spaced {
			rest = p.wordParts(nil)
		}
		if fd.anonymous() && len(rest) == 0 {
			fd.Name = name
			return name.End()
		}
		w = p.wordOne(name)
		w.Parts = append(w.Parts, rest...)
	} else {
		if !p.has(dialect.QuotedFuncNames) {
			return Pos{}
		}
		if w = p.getWord(); w == nil {
			return Pos{}
		}
		if !p.validFuncWord(w) {
			p.posErr(w.Pos(), msgFuncName)
		}
	}
	if fd.Name != nil {
		fd.Names = []*Word{p.wordOne(fd.Name)}
		fd.Name = nil
	}
	fd.Names = append(fd.Names, w)
	return w.End()
}

// emptyParens reports whether the current "(" opens the parentheses after the
// name of a function, rather than a subshell which is its body. Only zsh wants
// them as one token.
func (p *Parser) emptyParens() bool {
	r := p.r
	for i := 0; !p.lang.In(dialect.LangZsh) && (r == char.Space || r == char.Tab); i++ {
		r = rune(p.byteAhead(i))
	}
	return r == char.RightParen
}

// funcParens consumes the parentheses after the name of a function, starting
// at the current "(", and returns where they end.
func (p *Parser) funcParens(fd *FuncDecl, left string) Pos {
	p.next()
	end := posAddCol(p.pos, 1)
	p.follow(fd.Position, left, rightParen)
	fd.Parens = true
	return end
}

// wordsFuncDecl parses the rest of a function declaration from its
// parentheses on, which follow the words that name it.
func (p *Parser) wordsFuncDecl(s *Stmt, words []*Word) {
	fd := &FuncDecl{Position: words[0].Pos()}
	if name, ok := singleLit(words); ok {
		fd.Name = name
	} else {
		fd.Names = words
	}
	p.funcDecl(s, fd, p.funcParens(fd, descFuncStart))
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

// funcDecl parses the body of a function, whose header ends at the given
// position, and the arguments of an anonymous one.
func (p *Parser) funcDecl(s *Stmt, fd *FuncDecl, header Pos) {
	if p.lang.In(dialect.LangZsh) {
		// Zsh allows a separator before the body, as in `function f; cmd`.
		fd.Separated = p.got(semicolon)
		fd.Separated = p.got(_Newl) || fd.Separated
	} else {
		p.got(_Newl)
	}
	if p.missingFuncBody(fd) {
		fd.Body = p.stmtAt(header)
		s.Cmd = fd
		return
	}
	if fd.Body = p.funcBody(fd); fd.Body == nil {
		p.followErr(fd.Pos(), descFunc, noQuote(descStmt))
	} else if tc, ok := fd.Body.Cmd.(*TryClause); ok {
		// Zsh only allows `always` after a block which is a statement by itself.
		p.posErr(tc.AlwaysPos, msgAlwaysAfterFunc)
	}
	if fd.anonymous() && p.lang.In(dialect.LangZsh) {
		p.anonFuncArgs(s, fd)
	}
	p.settle(fd)
	s.Cmd = fd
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

// singleLit returns the literal which words consist of, if that is all of it.
func singleLit(words []*Word) (*Lit, bool) {
	if len(words) != 1 || len(words[0].Parts) != 1 {
		return nil, false
	}
	lit, ok := words[0].Parts[0].(*Lit)
	return lit, ok
}
