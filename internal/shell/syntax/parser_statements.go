// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// stmts reads statements up to one of stops onto [Parser.openStmts].
func (p *Parser) stmts(stops ...string) {
	defer func(old [3]string) { p.stops = old }(p.stops)
	p.stops = [3]string{}
	copy(p.stops[:], stops)
	unsepEnds := p.unsepEnds
	p.unsepEnds = false
	// Zsh takes any number of lone semicolons anywhere, but ksh93 only one in
	// a row on a line, and none directly in a condition or a substitution.
	manySemis := p.has(dialect.EmptyList)
	loneSemis := p.has(dialect.EmptyCommand) && (manySemis || !p.noLoneSemi)
	p.noLoneSemi, p.loneSemi = false, Pos{}
	gotEnd, gotSemi := true, false
loop:
	for p.tok != _EOF {
		newLine := p.got(_Newl)
		if !newLine && !gotEnd && unsepEnds {
			break
		}
		switch p.tok {
		case semicolon:
			if loneSemis && (manySemis || newLine || !gotSemi) {
				if !p.loneSemi.IsValid() {
					p.loneSemi = p.pos
				}
				p.next()
				gotEnd, gotSemi = true, true
				continue
			}
		case _LitWord:
			if slices.Contains(stops, p.val) && !p.startsGlob() {
				break loop
			}
			if p.val == TextRightBrace {
				p.curErr(msgClosesBlock, rightBrace)
			}
		case rightParen:
			if p.quote == subCmd {
				break loop
			}
		case bckQuote:
			if p.backquoteEnd() {
				break loop
			}
		case dblSemicolon, semiAnd, dblSemiAnd, semiOr:
			if p.quote == switchCase {
				break loop
			}
			p.curErr(msgOnlyInCase, p.tok)
		}
		if !newLine && !gotEnd {
			p.curErr(msgSeparateStmts)
		}
		if p.tok == _EOF {
			break
		}
		s := p.getStmt(true, false, false)
		if s == nil {
			p.invalidStmtStart()
			break
		}
		gotEnd, gotSemi = s.Semicolon.IsValid(), false
		p.openStmts = append(p.openStmts, s)
	}
}

func (p *Parser) stmtList(stops ...string) ([]*Stmt, []Comment) {
	var last []Comment
	outer := len(p.openStmts)
	p.stmts(stops...)
	var stmts []*Stmt
	if own := p.openStmts[outer:]; len(own) > 0 {
		stmts = p.nodes.stmtLists.in(p.text).AllocSlice(len(own))
		copy(stmts, own)
	}
	p.openStmts = p.openStmts[:outer]
	split := len(p.accComs)
	if p.tok == _LitWord && (p.val == TextElif || p.val == TextElse || p.val == TextFi) {
		// Split the comments, so that any aligned with an opening token
		// get attached to it. For example:
		//
		//     if foo; then
		//         # inside the body
		//     # document the else
		//     else
		//     fi
		split = p.alignedComsStart()
	}
	if split > 0 { // keep last nil if empty
		last = p.accComs[:split]
	}
	p.accComs = p.accComs[split:]
	return stmts, last
}

// alignedComsStart returns the index into p.accComs where the trailing
// comments aligned with the current token begin.
func (p *Parser) alignedComsStart() int {
	split := len(p.accComs)
	for i, c := range slices.Backward(p.accComs) {
		if c.Pos().Col() != p.pos.Col() {
			break
		}
		split = i
	}
	return split
}

func (p *Parser) invalidStmtStart() {
	switch p.tok {
	case semicolon, and, or, andAnd, orOr, andPipe, andBang:
		p.curErr(msgFollowStmt, p.tok)
	case rightParen:
		p.curErr(msgClosesSubshell, p.tok)
	default:
		p.curErr(msgStmtStart, p.tok)
	}
}

// emptyGlobStmt parses a command which starts with an empty pattern group. A
// function body after it would make it the name `@`, which no shell with these
// patterns takes.
func (p *Parser) emptyGlobStmt(s *Stmt) {
	eg := p.extGlob()
	if p.compoundAhead() {
		p.posErr(eg.Pos(), msgFuncName)
		return
	}
	w := &Word{Parts: []WordPart{eg}}
	if !p.spaced {
		w.Parts = append(w.Parts, p.wordParts(nil)...)
	}
	p.callExpr(s, w, false)
}

func (p *Parser) stopToken() bool {
	switch p.tok {
	case _EOF, _Newl, semicolon, and, or, andAnd, orOr, orAnd, andPipe, andBang,
		dblSemicolon, semiAnd, dblSemiAnd, semiOr, rightParen:
		return true
	case bckQuote:
		return p.backquoteEnd()
	case _LitWord:
		// Zsh does not require a semicolon to close a block.
		return p.lang.In(dialect.LangZsh) && p.val == TextRightBrace
	}
	return false
}

func (p *Parser) getStmt(readEnd, binCmd, fnBody bool) *Stmt {
	defer func(n int) { p.openNodes = n }(p.openNodes)
	p.enterNode()
	s := p.stmtAt(p.pos)
	p.bangs(s)
	if s = p.pipeline(s); s == nil || p.err != nil {
		return nil
	}
	if !binCmd {
		// left associativity: in a list of BinaryCmds, the
		// right recursion should only read a single element
		if s = p.listFrom(s); s == nil {
			return nil
		}
	}
	if readEnd {
		switch p.tok {
		case semicolon, and, orAnd, andPipe, andBang:
			s.Background = p.tok == and
			s.Coprocess = p.tok == orAnd
			s.Disown = p.tok == andPipe || p.tok == andBang
			s.Semicolon = p.pos
			p.next()
		}
	}
	if !binCmd && !fnBody {
		p.gotLineCom(s)
	}
	return s
}

// listFrom parses the rest of an and-or list which starts with s.
func (p *Parser) listFrom(s *Stmt) *Stmt {
	// instead of using recursion, iterate manually
	for p.tok == andAnd || p.tok == orOr {
		// Each operator in a chain nests the syntax tree one level deeper.
		p.enterNode()
		b := &BinaryCmd{
			OpPos: p.pos,
			Op:    BinCmdOperator(p.tok),
			X:     s,
		}
		p.next()
		p.got(_Newl)
		b.Y = p.getStmt(false, true, false)
		if b.Y == nil || p.err != nil {
			if p.recoverError() {
				b.Y = p.stmtAt(recoveredPos)
			} else {
				p.followErr(b.OpPos, b.Op, noQuote(descStmt))
				return nil
			}
		}
		s = p.stmtAt(s.Position)
		s.Cmd = b
		s.Comments, b.X.Comments = b.X.Comments, nil
	}
	return s
}

// gotLineCom attaches the comment which ended the logical line to s.
func (p *Parser) gotLineCom(s *Stmt) {
	if len(p.accComs) > 0 && p.accComs[0].Hash == p.lineCom {
		s.Comments = append(s.Comments, p.accComs[0])
		p.accComs = p.accComs[1:]
	}
}

// posixReserved reports a word which POSIX says may be reserved with
// unspecified results, as an error is more helpful than parsing it as a
// command name. It is only reserved when it starts a command,
// so not after a redirect.
func (p *Parser) posixReserved(s *Stmt, pos Pos, construct dialect.Construct) {
	if len(s.Redirs) == 0 {
		p.require(pos, construct)
	}
}

// bangs reads the `!` words which start a pipeline. Each pair cancels out.
func (p *Parser) bangs(s *Stmt) {
	for first := true; ; first = false {
		if _, ok := p.gotRsrv(TextBang); !ok {
			return
		}
		if !first && !p.has(dialect.RepeatedBang) {
			p.posErr(s.Pos(), msgNegatedTwice)
		}
		if s.Negated {
			s.CancelledBangs++
		}
		s.Negated = !s.Negated
		if p.stopToken() {
			p.posErr(s.Pos(), msgNegatedAlone, exclMark)
		}
	}
}

func (p *Parser) pipeline(s *Stmt) *Stmt {
	if s = p.command(s); s == nil {
		return nil
	}
	return p.pipelineFrom(s)
}

func (p *Parser) command(s *Stmt) *Stmt {
	s.Comments, p.accComs = p.accComs, nil
	for p.peekRedir() {
		p.doRedirect(s)
	}
	redirsStart := len(s.Redirs)
	switch p.tok {
	case _LitWord:
		if p.gotBlock(s) {
			break
		}
		// Set for POSIX words which [Parser.posixReserved] rejects
		// unless they name a func declaration.
		reserved := dialect.NoConstruct
		reservedWord := p.val
		if p.startsGlob() {
			reservedWord = textNone
		}
		switch reservedWord {
		case TextIf:
			p.ifClause(s)
		case TextWhile, TextUntil:
			p.whileClause(s)
		case TextFor:
			p.forClause(s)
		case TextForeach:
			if p.lang.In(dialect.LangZsh) {
				p.forClause(s)
			}
		case TextRepeat:
			if p.lang.In(dialect.LangZsh) {
				p.repeatClause(s)
			}
		case TextEnd:
			if p.lang.In(dialect.LangZsh) {
				p.curErr(msgEndsForeach, p.val)
			}
		case TextCase:
			p.caseClause(s)
		case TextRightBrace, TextThen, TextElif, TextElse, TextFi, TextDo, TextDone, TextEsac, TextBang:
			// Only reserved as the first word, so not after a redirect,
			// except in zsh.
			if redirsStart > 0 && !p.lang.In(dialect.LangZsh) {
				break
			}
			switch p.val {
			case TextRightBrace:
				p.curErr(msgClosesBlock, rightBrace)
			case TextThen, TextElif, TextElse:
				p.curErr(msgOnlyInIf, p.val)
			case TextFi:
				p.curErr(msgEndsIf, p.val)
			case TextDo:
				p.curErr(msgOnlyInLoop, p.val)
			case TextDone:
				p.curErr(msgEndsLoop, p.val)
			case TextEsac:
				p.curErr(msgEndsCase, p.val)
			case TextBang:
				if !s.Negated {
					p.curErr(msgOnlyInStmt, exclMark)
				}
			}
		case TextDoubleLeftBracket, TextDoubleRightBracket:
			if !p.has(dialect.DoubleBracketTest) {
				// Unlike `function` and `select`, not valid func names either.
				p.posixReserved(s, p.pos, dialect.DoubleBracketTest)
			} else if p.val == TextDoubleLeftBracket {
				p.testClause(s)
			} else {
				p.curErr(msgClosesTest, dblRightBrack)
			}
		case TextLet:
			if p.has(dialect.LetClause) && p.r != char.LeftParen {
				p.letClause(s)
			}
		case TextFunction:
			if p.has(dialect.FunctionKeyword) {
				p.keywordFuncDecl(s)
			} else {
				reserved = dialect.FunctionKeyword
			}
		case TextDeclare, TextLocal, TextExport, TextReadonly, TextTypeset, TextNameref:
			if p.isDeclKeyword() {
				p.declClause(s, nil)
			}
		case TextTime:
			if p.has(dialect.TimeClause) {
				p.timeClause(s)
			}
		case TextNamespace:
			if p.lang.In(dialect.LangKsh93) {
				p.namespaceClause(s)
			}
		case TextCoproc:
			switch {
			case p.has(dialect.CoprocClause): // Note that mksh lacks this one.
				p.coprocClause(s)
			case p.lang.In(dialect.LangZsh):
				p.zshCoprocClause(s)
			}
		case TextSelect:
			if p.has(dialect.SelectLoop) {
				p.forClause(s)
			} else {
				reserved = dialect.SelectLoop
			}
		case TextBatsTest:
			// Like ShellCheck, a space after @test starts a Bats test
			// block in any language but zsh, even outside .bats files.
			if p.r == char.Space && !p.lang.In(dialect.LangZsh) {
				p.testDecl(s)
			}
		}
		if s.Cmd != nil {
			break
		}
		if p.hasValidIdent() {
			p.callExpr(s, nil, true)
			break
		}
		name := p.lit(p.pos, p.val)
		p.next()
		// In zsh, ( after a word is a glob qualifier unless followed
		// immediately by ), which is the func declaration syntax.
		if p.tok == leftParen && !p.kshPatternGroup() && (!p.lang.In(dialect.LangZsh) || p.r == char.RightParen) {
			fd := &FuncDecl{Position: name.ValuePos, Name: name}
			header := p.funcParens(fd, descFuncStart)
			if !p.validFuncName(name.Value) {
				p.posErr(name.Pos(), msgFuncName)
			}
			p.funcDecl(s, fd, header)
		} else {
			if reserved != dialect.NoConstruct {
				p.posixReserved(s, name.ValuePos, reserved)
			}
			w := p.wordOne(name)
			if (p.lang.In(dialect.LangZsh) || p.kshPatternGroup()) && !p.spaced {
				w.Parts = append(w.Parts, p.wordParts(nil)...)
			}
			p.callExpr(s, w, false)
		}
	case bckQuote:
		if p.backquoteEnd() {
			break
		}
		fallthrough
	case _Lit, dollBrace, dollDblParen, dollParen, dollar, cmdIn, assgnParen, cmdOut,
		sglQuote, dollSglQuote, dblQuote, dollDblQuote, dollBrack,
		globQuest, globStar, globPlus, globAt, globExcl:
		if p.gotBlock(s) {
			break
		}
		if p.hasValidIdent() {
			p.callExpr(s, nil, true)
			break
		}
		if p.tok.isExtGlob() && p.r == char.RightParen {
			p.emptyGlobStmt(s)
			break
		}
		w := p.wordAnyNumber()
		if p.tok == leftParen && p.emptyParens() {
			if !p.validFuncWord(w) {
				p.posErr(w.Pos(), msgFuncName)
			}
			p.wordsFuncDecl(s, []*Word{w})
			break
		}
		p.callExpr(s, w, false)
	case leftParen:
		if p.r == char.RightParen {
			p.rune()
			fd := &FuncDecl{Position: p.pos, Parens: true}
			p.next()
			p.require(fd.Position, dialect.AnonymousFunctions)
			p.funcDecl(s, fd, posAddCol(fd.Position, 1))
			break
		}
		p.subshell(s)
	case dblLeftParen:
		p.arithmExpCmd(s)
	}
	if s.Cmd == nil && len(s.Redirs) == 0 {
		// No statement found; leave the comments for the caller.
		p.accComs = append(s.Comments, p.accComs...)
		return nil
	}
	if redirsStart > 0 && s.Cmd != nil {
		if _, ok := s.Cmd.(*CallExpr); !ok {
			p.require(s.Pos(), dialect.LeadingRedirect)
		}
	}
	for p.peekRedir() {
		p.doRedirect(s)
	}
	return s
}

// pipelineFrom parses the rest of a pipeline which starts with s.
func (p *Parser) pipelineFrom(s *Stmt) *Stmt {
	// instead of using recursion, iterate manually
	defer func(n int) { p.openNodes = n }(p.openNodes)
	for p.tok == or || p.tok == orAnd {
		if p.tok == orAnd && p.has(dialect.CoprocessPipe) {
			// No need to check for LangPOSIX, as on that language
			// we parse |& as two tokens.
			break
		}
		// Each operator in a chain nests the syntax tree one level deeper.
		p.enterNode()
		b := &BinaryCmd{OpPos: p.pos, Op: BinCmdOperator(p.tok), X: s}
		p.next()
		p.got(_Newl)
		stage := p.stmtAt(p.pos)
		if p.has(dialect.StageBang) {
			p.bangs(stage)
		}
		if b.Y = p.command(stage); b.Y == nil || p.err != nil {
			if p.recoverError() {
				b.Y = p.stmtAt(recoveredPos)
			} else {
				p.followErr(b.OpPos, b.Op, noQuote(descStmt))
				break
			}
		}
		s = p.stmtAt(s.Position)
		s.Cmd = b
		s.Comments, b.X.Comments = b.X.Comments, nil
		// in "! x | y", the bang applies to the entire pipeline
		s.Negated, s.CancelledBangs = b.X.Negated, b.X.CancelledBangs
		b.X.Negated, b.X.CancelledBangs = false, 0
	}
	return s
}

func (p *Parser) unexpectedInCallExpr(ce *CallExpr) {
	// Note that we'll only keep the first error that happens.
	if len(ce.Args) > 0 {
		if cmd := ce.Args[0].Lit(); isBashCompoundCommand(_LitWord, cmd) {
			p.require(p.pos, dialect.BashBuiltin, cmd)
		}
	}
	p.curErr(msgCommandWords, p.tok)
	if p.err != nil && p.tok != _EOF {
		// The error was recorded, and a recovered parse carries on, so that
		// skipping the token keeps the caller's loop moving towards EOF.
		p.next()
	}
}

func (p *Parser) callExpr(s *Stmt, w *Word, assign bool) {
	ce := p.call(w)
	if w == nil {
		ce.Args = ce.Args[:0]
	}
	if assign {
		ce.Assigns = append(ce.Assigns, p.getAssign(true))
	}
loop:
	for {
		switch p.tok {
		case _EOF, _Newl, semicolon, and, or, andAnd, orOr, orAnd, andPipe, andBang,
			dblSemicolon, semiAnd, dblSemiAnd, semiOr:
			break loop
		case _LitWord:
			if p.kshTypeDecl(s, ce) {
				return
			}
			if len(ce.Args) == 0 && p.hasValidIdent() {
				ce.Assigns = append(ce.Assigns, p.getAssign(true))
				break
			}
			if len(ce.Args) == 0 && p.isDeclKeyword() {
				p.requireArraysBesideWords(ce.Assigns)
				p.declClause(s, ce.Assigns)
				return
			}
			if p.stopToken() || p.funsubEnd() || len(ce.Args) == 0 && p.zshReserved() {
				break loop
			}
			w := p.wordOne(p.lit(p.pos, p.val))
			p.next()
			if (p.lang.In(dialect.LangZsh) || p.kshPatternGroup()) && !p.spaced {
				w.Parts = append(w.Parts, p.wordParts(nil)...)
			}
			ce.Args = append(ce.Args, w)
		case _Lit:
			if len(ce.Args) == 0 && p.hasValidIdent() {
				ce.Assigns = append(ce.Assigns, p.getAssign(true))
				break
			}
			if len(ce.Args) == 0 && p.zshReserved() {
				break loop
			}
			ce.Args = append(ce.Args, p.wordAnyNumber())
		case bckQuote:
			if p.backquoteEnd() {
				break loop
			}
			fallthrough
		case dollBrace, dollDblParen, dollParen, dollar, cmdIn, assgnParen, cmdOut,
			sglQuote, dollSglQuote, dblQuote, dollDblQuote, dollBrack,
			globQuest, globStar, globPlus, globAt, globExcl:
			ce.Args = append(ce.Args, p.wordAnyNumber())
		case dblLeftParen:
			if len(ce.Args) > 0 && p.lang.In(dialect.LangZsh) {
				ce.Args = append(ce.Args, p.wordAnyNumber())
				break
			}
			p.curErr(msgOpensArithm, p.tok)
		case leftParen:
			if len(ce.Args) > 0 && p.lang.In(dialect.LangZsh) && p.r != char.RightParen {
				ce.Args = append(ce.Args, p.wordAnyNumber())
				break
			}
			if p.lang.In(dialect.LangZsh) && len(ce.Args) > 0 && len(ce.Assigns) == 0 {
				// Zsh defines many functions at once with `foo bar () { ... }`.
				p.wordsFuncDecl(s, ce.Args)
				return
			}
			p.unexpectedInCallExpr(ce)
		case rightParen:
			if p.quote == subCmd {
				break loop
			}
			p.unexpectedInCallExpr(ce)
		default:
			if p.peekRedir() {
				p.doRedirect(s)
				continue
			}
			p.unexpectedInCallExpr(ce)
		}
	}
	if len(ce.Args) == 0 {
		ce.Args = nil
	}
	if len(ce.Assigns)+len(ce.Args) > 1 {
		p.requireArraysBesideWords(ce.Assigns)
	}
	s.Cmd = ce
}

// funsubEnd reports whether the current word is a `}` which closes a
// `${ stmts;}` even as an argument, as in `${ echo foo }`, like in mksh and
// ksh93; bash needs a separator before it.
func (p *Parser) funsubEnd() bool {
	return p.quote == subCmdBraces && p.has(dialect.UnseparatedFunsubEnd) && p.val == TextRightBrace
}
