// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func (p *Parser) compoundAhead() bool {
	switch p.tok {
	case leftParen, dblLeftParen:
		return true
	case _LitWord:
		switch p.val {
		case TextLeftBrace, TextDoubleLeftBracket, TextIf, TextWhile, TextUntil, TextFor, TextCase, TextSelect:
			return true
		}
	}
	return false
}

// IsCompound reports whether cmd may be the body of a function in every shell.
func IsCompound(cmd Command) bool {
	switch cmd.(type) {
	case *Block, *Subshell, *IfClause, *WhileClause, *ForClause, *RepeatClause, *CaseClause, *TestClause, *ArithmCmd, *TryClause:
		return true
	}
	return false
}

func (p *Parser) subshell(s *Stmt) {
	sub := &Subshell{Lparen: p.pos}
	old := p.preNested(subCmd)
	// Unlike a command substitution, a subshell does not postpone the
	// pending here-documents: their bodies start after its first newline.
	p.buriedHdocs = old.buriedHdocs
	p.next()
	sub.Stmts, sub.Last = p.followStmts(TextLeftParen, sub.Lparen)
	p.postNested(old)
	sub.Rparen = p.matched(sub.Lparen, leftParen, rightParen)
	s.Cmd = sub
}

func (p *Parser) arithmExpCmd(s *Stmt) {
	ar := &ArithmCmd{Left: p.pos}
	probe := p.probeArithm(dblLeftParen)
	if probe.failed {
		return
	}
	old := p.preNested(arithmExprCmd)
	p.next()
	ar.Unsigned = p.unsignedPrefix(ar.Left)
	ar.X = probe.followArithm(ar.Left)
	ar.Right = p.arithmEnd(dblLeftParen, ar.Left, old)
	probe.note(ar.Left, ar.Right)
	s.Cmd = ar
}

// gotBlock parses a block if the current token in command position opens one,
// as well as a zsh `{ try-list } always { always-list }`.
func (p *Parser) gotBlock(s *Stmt) bool {
	b := p.openBlock()
	if b == nil {
		return false
	}
	if p.tok != _LitWord || p.val != TextAlways {
		s.Cmd = b
		return true
	}
	// "always" must directly follow the closing brace on the same line.
	p.require(p.pos, dialect.AlwaysBlock)
	tc := &TryClause{Try: b, AlwaysPos: p.pos}
	p.next()
	for p.got(_Newl) || p.got(semicolon) {
	}
	if tc.Always = p.openBlock(); tc.Always == nil {
		if !p.recoverError() {
			p.followErr(tc.AlwaysPos, TextAlways, TextLeftBrace)
		}
		// Keep the node complete even in a partial tree after an error.
		tc.Always = &Block{Lbrace: recoveredPos, Rbrace: recoveredPos}
	}
	s.Cmd = tc
	return true
}

// openBlock parses a block if the current token in command position opens one,
// returning nil otherwise.
func (p *Parser) openBlock() *Block {
	lbrace, ok := p.gotLbrace()
	if !ok {
		return nil
	}
	b := &Block{Lbrace: lbrace}
	b.Stmts, b.Last = p.followStmts(TextLeftBrace, b.Lbrace, TextRightBrace)
	b.Rbrace = p.matchedRsrv(b.Lbrace, leftBrace, rightBrace)
	return b
}

// gotLbrace consumes the "{" which opens a block or a body in braces, if the
// current token in command position is one. Zsh also allows `{}`, and splits a
// leading `{` off any longer word, as in `{foo bar}`.
func (p *Parser) gotLbrace() (Pos, bool) {
	lbrace := p.pos
	switch {
	case p.tok == _LitWord && p.val == TextLeftBrace:
		p.next()
		return lbrace, true
	case !p.lang.In(dialect.LangZsh), p.tok != _LitWord && p.tok != _Lit,
		!strings.HasPrefix(p.val, TextLeftBrace),
		strings.HasPrefix(p.val, textCommentBrace): // would start a comment
		return lbrace, false
	case p.tok == _LitWord && p.val == TextBraces:
		p.zshRbrace = posAddCol(lbrace, 1)
		p.next()
		return lbrace, true
	case p.val == TextBraces:
		return lbrace, false
	}
	end := p.zshLbraceEnd()
	if end == 0 && p.zshBraceDepth > 0 {
		p.zshBraceDepth-- // the lexer counted the leading '{' as open
	}
	rest := p.val[1:]
	if rest == textNone { // followed by a quote or expansion, as in `{$foo}`
		p.next()
		return lbrace, true
	}
	p.pos = posAddCol(p.pos, 1)
	if p.eqlOffs > 0 {
		p.eqlOffs--
	}
	if p.tok == _LitWord && end == len(p.val) {
		// The '}' closing the leading '{' ends the word, and is now unmatched.
		rbrace := posAddCol(p.pos, len(rest)-1)
		if p.zshRbrace.IsValid() {
			// A '}' was already split off the word, as in `{{foo}}`.
			p.zshKeptRbrace = rbrace
		} else if p.r != char.LeftParen && !strings.Contains(rest, TextNewline) {
			rest = rest[:len(rest)-1]
			p.zshRbrace = rbrace
		}
	}
	p.val = rest
	return lbrace, true
}

// zshLbraceEnd returns the offset just past the '}' which closes the '{'
// starting the literal p.val, or zero if there is none.
func (p *Parser) zshLbraceEnd() int {
	at := int(p.pos.Offset())
	if at < p.zshLbraces.start || at >= p.zshLbraces.start+len(p.zshLbraces.ends) {
		p.zshLbraces = leadingBraces(p.val, at, p.zshLbraces.ends[:0])
	}
	skipped := at - p.zshLbraces.start
	return max(p.zshLbraces.ends[skipped]-skipped, 0)
}

// zshLbraces is the run of '{' which starts a word at the offset start, and
// for each the offset in the word just past the '}' which closes it, or zero.
// [Parser.gotLbrace] takes them off the word one at a time.
type zshLbraces struct {
	start int
	ends  []int
}

func leadingBraces(word string, start int, ends []int) zshLbraces {
	for strings.HasPrefix(word[len(ends):], TextLeftBrace) {
		ends = append(ends, 0)
	}
	depth, open := len(ends), len(ends)
	for i := len(ends); i < len(word) && open > 0; i++ {
		switch word[i] {
		case char.Backslash:
			i++ // escaped byte follows
		case char.LeftBrace:
			depth++
		case char.RightBrace:
			if depth--; depth < open {
				open = depth
				ends[open] = i + 1
			}
		}
	}
	return zshLbraces{start, ends}
}

func (p *Parser) ifClause(s *Stmt) {
	rootIf := &IfClause{Position: p.pos}
	p.next()
	p.ifBranch(rootIf, TextIf)
	curIf := rootIf
	defer func(n int) { p.openNodes = n }(p.openNodes)
	for !curIf.Short && p.tok == _LitWord && p.val == TextElif {
		// Each elif nests the syntax tree one level deeper.
		p.enterNode()
		elf := &IfClause{Position: p.pos}
		curIf.Last, p.accComs = p.accComs, nil
		p.next()
		p.ifBranch(elf, TextElif)
		curIf.Else = elf
		curIf = elf
	}
	if !curIf.Short {
		if elsePos, ok := p.gotRsrv(TextElse); ok {
			curIf.Last, p.accComs = p.accComs, nil
			els := &IfClause{Position: elsePos}
			// After a branch in braces, zsh allows "else { list }" without "fi";
			// otherwise, a brace group simply starts the "else" list.
			if curIf.Braces {
				for p.got(_Newl) || p.got(semicolon) {
				}
				if lbrace, ok := p.gotLbrace(); ok {
					els.Braces = true
					els.Then, els.ThenLast, els.Rbrace = p.bracedBody(rootIf, TextIf, lbrace)
				}
			}
			if !els.Braces {
				els.Then, els.ThenLast = p.followStmts(TextElse, els.Position, TextFi)
			}
			curIf.Else = els
			curIf = els
		}
	}
	s.Cmd = rootIf
	p.ifEnd(rootIf, curIf)
	p.settleBranches(rootIf)
}

func (p *Parser) settleBranches(ic *IfClause) {
	if ic.Else != nil {
		p.settleBranches(ic.Else)
	}
	p.settle(ic)
}

// ifEnd consumes the "fi" of an "if" whose final branch is curIf.
func (p *Parser) ifEnd(rootIf, curIf *IfClause) {
	switch {
	case curIf.Short, curIf.Braces && !curIf.ThenPos.IsValid():
		return // zsh's alternate forms do not end with "fi"
	case curIf.Braces:
		// Without an "else", zsh takes a needless "fi" or a separator, but
		// nothing else which may follow a command, like `|` or `}`.
		fiPos, ok := p.gotRsrv(TextFi)
		if !ok {
			if p.tok != semicolon && p.tok != _Newl && p.tok != _EOF {
				p.curErr(msgAfterBracedIf)
			}
			return
		}
		rootIf.FiPos = fiPos
	default:
		curIf.Last, p.accComs = p.accComs, nil
		rootIf.FiPos = p.stmtEnd(rootIf, TextIf, TextFi)
	}
	for els := rootIf.Else; els != nil; els = els.Else {
		// All the nested IfClauses share the same FiPos.
		els.FiPos = rootIf.FiPos
	}
}

// ifBranch parses the condition and body of an "if" or "elif" branch.
func (p *Parser) ifBranch(ic *IfClause, rsrv string) {
	// A zsh condition ends at a statement not followed by a separator,
	// so that the body can follow as in `if a { b }`.
	p.unsepEnds = p.lang.In(dialect.LangZsh)
	ic.Cond, ic.CondLast = p.followStmts(rsrv, ic.Position, TextThen)
	p.unsepEnds = false // followStmts may return without parsing a list
	if p.lang.In(dialect.LangZsh) {
		lbrace, ok := p.gotLbrace()
		switch {
		case ok:
			ic.Braces = true
			ic.ThenPos = lbrace
			ic.Then, ic.ThenLast, ic.Rbrace = p.bracedBody(ic, rsrv, lbrace)
			return
		case p.shortBodyStart():
			ic.Short = true
			ic.Then = p.shortBody()
			return
		}
	}
	ic.ThenPos = p.followRsrv(ic.Position, rsrv+descCond, TextThen)
	ic.Then, ic.ThenLast = p.followStmts(TextThen, ic.ThenPos, TextFi, TextElif, TextElse)
}

// bracedBody parses the body of a compound command after its "{" at lbrace,
// and returns its statements and the position of "}".
func (p *Parser) bracedBody(n Node, rsrv string, lbrace Pos) ([]*Stmt, []Comment, Pos) {
	stmts, last := p.followStmts(TextLeftBrace, lbrace, TextRightBrace)
	return stmts, last, p.stmtEnd(n, rsrv, TextRightBrace)
}

// shortBodyStart reports whether the current token starts the single sublist
// which forms the body of one of zsh's short forms of complex commands,
// such as `if [[ cond ]] body`.
func (p *Parser) shortBodyStart() bool {
	if p.stopToken() {
		return false
	}
	if p.tok == _LitWord {
		switch p.val {
		case TextThen, TextElif, TextElse, TextFi, TextDo, TextDone, TextEsac, TextLeftBrace, TextRightBrace:
			return false
		}
	}
	return true
}

// shortBody parses the single sublist which forms the body of one of zsh's
// short forms of complex commands. Any separator after it is left to the
// statement holding the complex command.
func (p *Parser) shortBody() []*Stmt {
	s := p.getStmt(false, false, true)
	if s == nil {
		if p.err == nil {
			p.invalidStmtStart()
		}
		return nil
	}
	return []*Stmt{s}
}

// whileClause parses a while or until loop.
func (p *Parser) whileClause(s *Stmt) {
	rsrv := p.val
	wc := &WhileClause{WhilePos: p.pos, Until: rsrv == TextUntil}
	p.next()
	// A zsh loop condition ends at a statement not followed by a separator,
	// so that the body can follow as in `while ((x)) { body }`.
	p.unsepEnds = p.lang.In(dialect.LangZsh)
	wc.Cond, wc.CondLast = p.followStmts(rsrv, wc.WhilePos, TextDo)
	p.unsepEnds = false // followStmts may return without parsing a list
	var end string
	wc.DoPos, end, wc.Do, wc.DoLast, wc.DonePos = p.loopBody(s, wc, rsrv)
	wc.Braces, wc.Short = end == TextRightBrace, end == textNone
	p.settle(wc)
	s.Cmd = wc
}

// forClause parses a for, foreach, or select loop.
func (p *Parser) forClause(s *Stmt) {
	rsrv := p.val
	fc := &ForClause{ForPos: p.pos, Select: rsrv == TextSelect}
	p.forHeader = rsrv == TextFor
	p.next()
	p.forHeader = false
	fc.Loop = p.loop(rsrv, fc.ForPos)
	var end string
	fc.DoPos, end, fc.Do, fc.DoLast, fc.DonePos = p.loopBody(s, fc, rsrv)
	fc.Braces, fc.Foreach, fc.Short = end == TextRightBrace, end == TextEnd, end == textNone
	p.settle(fc)
	s.Cmd = fc
}

func (p *Parser) repeatClause(s *Stmt) {
	rc := &RepeatClause{RepeatPos: p.pos}
	p.next()
	rc.Count = p.followWordTok(TextRepeat, rc.RepeatPos)
	var end string
	rc.DoPos, end, rc.Do, rc.DoLast, rc.DonePos = p.loopBody(s, rc, TextRepeat)
	rc.Braces, rc.Short = end == TextRightBrace, end == textNone
	p.settle(rc)
	s.Cmd = rc
}

// loopBody parses the body of the loop n, as `do list done` or `{ list }`.
// With [dialect.LangZsh], it can also be `list end` in a foreach loop,
// or a single statement in the short form, for which it returns an empty end.
func (p *Parser) loopBody(s *Stmt, n Node, rsrv string) (doPos Pos, end string, body []*Stmt, last []Comment, donePos Pos) {
	// Comments left over from the header go before the body,
	// including those between zsh's parenthesized words.
	s.Comments, p.accComs = append(s.Comments, p.accComs...), nil
	if p.lang.In(dialect.LangZsh) {
		for p.got(semicolon) || p.got(_Newl) {
		}
	}
	start := TextDo
	end = TextDone
	if pos, ok := p.gotLbrace(); ok {
		p.require(pos, dialect.BraceLoop, rsrv)
		doPos = pos
		start, end = TextLeftBrace, TextRightBrace
	} else if pos, ok := p.gotRsrv(TextDo); ok {
		doPos = pos
	} else if !p.lang.In(dialect.LangZsh) {
		header := rsrv + descForWords
		if _, ok := n.(*WhileClause); ok {
			header = rsrv + descCond
		}
		doPos = p.followRsrv(n.Pos(), header, TextDo)
	} else if rsrv == TextForeach {
		start, end = TextForeach, TextEnd
	} else {
		end = textNone
	}
	switch {
	case end != textNone:
		body, last = p.followStmts(start, doPos, end)
		donePos = p.stmtEnd(n, rsrv, end)
	case p.tok == _LitWord && slices.Contains(p.stops[:], p.val):
		// The short form, allowed by zsh's SHORT_LOOPS option, which is on by default.
		// Like zsh, allow an empty body, such as before the enclosing list's closing word.
		// Any comments are left for the enclosing list.
	default:
		stmt := p.getStmt(false, false, true)
		switch {
		case stmt != nil:
			// Comments before the body go before the implied `do`, as with the long form.
			s.Comments, stmt.Comments = append(s.Comments, stmt.Comments...), nil
			body = []*Stmt{stmt}
		case p.tok.runsInBackground():
			// Unlike `|` or `&&`, zsh does not allow backgrounding an empty body.
			p.invalidStmtStart()
		}
	}
	return doPos, end, body, last, donePos
}

func (p *Parser) loop(ftok string, fpos Pos) Loop {
	if ftok != TextFor {
		return p.wordIter(ftok, fpos)
	}
	switch p.tok {
	case leftParen, dblLeftParen:
		p.require(p.pos, dialect.CStyleFor)
	}
	if p.tok == dblLeftParen {
		cl := &CStyleLoop{Lparen: p.pos}
		old := p.preNested(arithmExprCmd)
		p.next()
		cl.Init = p.arithmExpr(false)
		if !p.got(dblSemicolon) {
			p.follow(p.pos, descCStyleExpr, semicolon)
			cl.Cond = p.arithmExpr(false)
			p.follow(p.pos, descCStyleExpr, semicolon)
		}
		cl.Post = p.arithmExpr(false)
		cl.Rparen = p.arithmEnd(dblLeftParen, cl.Lparen, old)
		p.got(semicolon)
		p.got(_Newl)
		return cl
	}
	return p.wordIter(ftok, fpos)
}

func (p *Parser) wordIter(ftok string, fpos Pos) *WordIter {
	wi := &WordIter{}
	if wi.Name = p.getLit(); wi.Name == nil {
		p.followErr(fpos, ftok, noQuote(descLiteral))
	} else if !p.validLoopName(wi.Name.Value) {
		p.posErr(wi.Name.Pos(), msgLoopName)
	}
	for ftok != TextSelect && p.iterName() {
		// Zsh assigns the words to any number of names in turn, like
		// `for key value in ${(kv)assoc}`, and a name may be a positional
		// parameter, as in `for 1 2 in "${(@0)tmp}"`.
		if wi.Names == nil {
			p.require(fpos, dialect.MultiNameFor)
			wi.Names = []*Lit{wi.Name}
			wi.Name = nil
		}
		wi.Names = append(wi.Names, p.getLit())
	}
	if p.got(semicolon) {
		p.got(_Newl)
		return wi
	}
	newLine := p.got(_Newl)
	zsh := p.lang.In(dialect.LangZsh)
	if pos, ok := p.gotRsrv(TextIn); ok {
		wi.InPos = pos
		for !p.stopToken() {
			p.wordIterItem(wi)
		}
		semi := p.got(semicolon)
		newl := p.got(_Newl)
		if zsh && !semi && !newl && !p.recoverError() {
			// Without the separator, zsh would not know where the words end.
			p.followErr(fpos, ftok+descForInWords, noQuote(descForSeparator))
		}
	} else if zsh && !newLine && p.tok == leftParen && p.r != char.RightParen {
		// Zsh's alternate form, where newlines and semicolons may separate the words.
		wi.Lparen = p.pos
		p.next()
		for p.tok != rightParen && p.tok != _EOF {
			if !p.got(_Newl) && !p.got(semicolon) {
				p.wordIterItem(wi)
			}
		}
		wi.Rparen = p.matched(wi.Lparen, leftParen, rightParen)
	} else {
		do := p.tok == _LitWord && p.val == TextDo
		// With zsh, the body can also follow in braces or in the short form,
		// like `for i\n echo $i` or `for i () echo $i` with an anonymous function.
		zshBody := zsh && (newLine || p.tok == leftParen || (p.tok == _LitWord && p.val == TextLeftBrace))
		if !do && !zshBody {
			want := descForBody
			if zsh {
				want = descZshForBody
			}
			p.followErr(fpos, ftok+descForName, noQuote(want))
		}
	}
	return wi
}

// iterName reports whether the current token is one more name for a for loop
// to assign words to, as opposed to what follows the names. With zsh a name
// need not be a valid variable name, as in `for 1 2 in words`.
func (p *Parser) iterName() bool {
	if p.tok != _LitWord {
		return false
	}
	switch p.val {
	case TextIn, TextLeftBrace, TextRightBrace, TextThen, TextElif, TextElse, TextFi, TextDo, TextDone, TextEsac, TextEnd:
		return false
	}
	if !p.lang.In(dialect.LangZsh) && !ValidName(p.val) || !p.validLoopName(p.val) {
		return false
	}
	return !isKeyword(p.val, p.lang, true)
}

func (p *Parser) wordIterItem(wi *WordIter) {
	if w := p.getWord(); w == nil {
		p.curErr(msgWordList)
	} else {
		wi.Items = append(wi.Items, w)
	}
}

func (p *Parser) timeClause(s *Stmt) {
	tc := &TimeClause{Time: p.pos}
	p.next()
	if _, ok := p.gotRsrv(TextPosixFormat); ok {
		tc.PosixFormat = true
	}
	p.enterNode()
	tc.Stmt = p.pipeline(p.stmtAt(p.pos))
	p.leaveNode()
	p.settle(tc)
	s.Cmd = tc
}

func (p *Parser) coprocClause(s *Stmt) {
	cc := &CoprocClause{Coproc: p.pos}
	p.enterNode()
	defer p.leaveNode()
	if p.next(); isBashCompoundCommand(p.tok, p.val) {
		// has no name
		cc.Stmt = p.pipeline(p.stmtAt(p.pos))
		p.settle(cc)
		s.Cmd = cc
		return
	}
	cc.Name = p.getWord()
	cc.Stmt = p.pipeline(p.stmtAt(p.pos))
	if cc.Stmt == nil {
		if cc.Name == nil {
			p.posErr(cc.Coproc, msgCoprocCommand)
			return
		}
		// name was in fact the stmt
		cc.Stmt = p.stmtAt(cc.Name.Pos())
		cc.Stmt.Cmd = p.call(cc.Name)
		cc.Name = nil
	} else if cc.Name != nil {
		if call, ok := cc.Stmt.Cmd.(*CallExpr); ok {
			// name was in fact the start of a call
			call.Args = append([]*Word{cc.Name}, call.Args...)
			cc.Name = nil
		}
	}
	p.settle(cc)
	s.Cmd = cc
}

// zshCoprocClause parses a zsh coproc clause, which unlike bash's takes no
// name: the rest of the pipeline is the coprocess.
func (p *Parser) zshCoprocClause(s *Stmt) {
	cc := &CoprocClause{Coproc: p.pos}
	p.enterNode()
	defer p.leaveNode()
	p.next()
	if cc.Stmt = p.pipeline(p.stmtAt(p.pos)); cc.Stmt == nil {
		p.posErr(cc.Coproc, msgCoprocCommand)
	}
	p.settle(cc)
	s.Cmd = cc
}

// braceGroup parses the list of statements in braces of a namespace, starting
// at the current "{" token.
func (p *Parser) braceGroup() *Block {
	b := &Block{Lbrace: p.pos}
	p.next()
	p.noLoneSemi = true
	b.Stmts, b.Last = p.followStmts(TextLeftBrace, b.Lbrace, TextRightBrace)
	if pos, ok := p.gotRsrv(TextRightBrace); ok {
		b.Rbrace = pos
	} else if p.recoverCloser(wordCloser(rightBrace.String())) {
		b.Rbrace = recoveredPos
	} else {
		p.matchingErr(b.Lbrace, leftBrace, rightBrace)
	}
	return b
}

// closesBlock reports whether the current token is a "}" which closes a block
// with [dialect.LangZsh], which unlike other shells does not require a separator
// before it, as in `{ local x }`.
func (p *Parser) closesBlock() bool {
	return p.lang.In(dialect.LangZsh) && p.tok == _LitWord && p.val == TextRightBrace
}
