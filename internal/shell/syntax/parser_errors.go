// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

// Recovered reports whether the last parse went on past an error.
func (p *Parser) Recovered() bool { return p.recoveredErrors > 0 }

// TooDeep reports whether the last parse failed as the input nests too deeply.
func (p *Parser) TooDeep() bool { return p.tooDeep }

func (p *Parser) recoverError() bool {
	if p.recoveredErrors < p.recoverErrorsMax {
		p.recoveredErrors++
		return true
	}
	return false
}

type noQuote string

func (s noQuote) Format(f fmt.State, verb rune) {
	fmt.Fprint(f, string(s))
}

func (t token) Format(f fmt.State, verb rune) {
	if t < _realTokenBoundary && verb == quotedVerb {
		// EOF, Lit and the others should not be quoted in error messages
		// as they are not real shell syntax like `if` or `{`.
		fmt.Fprint(f, t.String())
	} else {
		fmt.Fprintf(f, fmt.FormatString(f, verb), t.String())
	}
}

func (p *Parser) followErr(pos Pos, left, right any) {
	p.posErr(pos, msgFollowedBy, left, right)
}

func (p *Parser) followErrExp(pos Pos, left any) {
	p.followErr(pos, left, noQuote(descExpression))
}

func (p *Parser) follow(lpos Pos, left string, tok token) {
	if !p.got(tok) {
		p.followErr(lpos, left, tok)
	}
}

func (p *Parser) followRsrv(lpos Pos, left, val string) Pos {
	pos, ok := p.gotRsrv(val)
	if !ok {
		if p.recoverCloser(wordCloser(val)) {
			return recoveredPos
		}
		p.followErr(lpos, left, val)
	}
	return pos
}

func (p *Parser) followStmts(left string, lpos Pos, stops ...string) ([]*Stmt, []Comment) {
	// "A list is a sequence of one or more AND-OR lists..." in POSIX, while zsh
	// takes none at all, mksh takes none but in a branch of an if, as in `{ }`,
	// and ksh93 counts a lone `;` as a command, but not as a condition.
	empty := dialect.EmptyList
	semi := p.has(dialect.EmptyCommand)
	switch left {
	case TextThen, TextElse:
		empty = dialect.EmptyBranch
	case TextIf, TextElif, TextWhile, TextUntil:
		semi = semi && p.has(empty)
	}
	if !semi && p.got(semicolon) {
		p.followErr(lpos, left, noQuote(descStmtList))
		return nil, nil
	}
	p.noLoneSemi = p.noLoneSemi || !semi
	stmts, last := p.stmtList(stops...)
	if len(stmts) < 1 && !p.has(empty) {
		if p.loneSemi.IsValid() {
			s := p.stmtAt(p.loneSemi)
			s.Semicolon = p.loneSemi
			s.Comments, last = splitComments(last, p.loneSemi)
			return []*Stmt{s}, last
		}
		if p.recoverError() {
			return []*Stmt{{Position: recoveredPos}}, nil
		}
		p.followErr(lpos, left, noQuote(descStmtList))
	}
	return stmts, last
}

func (p *Parser) followWordTok(tok any, pos Pos) *Word {
	w := p.getWord()
	if w == nil {
		if p.recoverError() {
			return p.wordOne(&Lit{ValuePos: recoveredPos})
		}
		p.followErr(pos, tok, noQuote(descWord))
	}
	return w
}

func (p *Parser) stmtEnd(n Node, start, end string) Pos {
	pos, ok := p.gotRsrv(end)
	if !ok {
		if p.recoverCloser(wordCloser(end)) {
			return recoveredPos
		}
		p.closerErr(n.Pos(), wordCloser(end), msgStmtEnd, start, end)
	}
	return pos
}

func (p *Parser) quoteErr(lpos Pos, quote token) {
	if group := p.unclosedGroup(); group != nil {
		p.closerErr(group.pos, quote.String(), msgUnmatched, p.tok, group.tok, group.closer())
		return
	}
	p.closerErr(lpos, quote.String(), msgUnclosedQuote, p.tok, quote)
}

func (p *Parser) matchingErr(lpos Pos, left, right token) {
	p.closerErr(lpos, closerText(left, right), msgUnmatched, p.tok, left, right)
}

// closedQuote is like [Parser.matched] for quotes.
func (p *Parser) closedQuote(lpos Pos, quote token) Pos {
	pos := p.pos
	if !p.got(quote) {
		if p.recoverCloser(quote.String()) {
			return recoveredPos
		}
		p.quoteErr(lpos, quote)
	}
	return pos
}

// matchedRsrv is like [Parser.matched] for closing reserved words.
func (p *Parser) matchedRsrv(lpos Pos, left, right token) Pos {
	pos, ok := p.gotRsrv(right.String())
	if !ok {
		if p.recoverCloser(closerText(left, right)) {
			return recoveredPos
		}
		p.matchingErr(lpos, left, right)
	}
	return pos
}

func (p *Parser) matched(lpos Pos, left, right token) Pos {
	pos := p.pos
	if p.got(right) {
		p.closed = lpos
		return pos
	}
	if p.recoverCloser(closerText(left, right)) {
		return recoveredPos
	}
	p.matchingErr(lpos, left, right)
	return pos
}

// closerText returns the text which closes a construct opened by left with
// right, on a new line when right is a reserved word, like the "}" of a
// block or the "]]" of a test, so that it is read as a word of its own.
func closerText(left, right token) string {
	if left == leftBrace || left == dblLeftBrack {
		return wordCloser(right.String())
	}
	return right.String()
}

// wordCloser returns the text which closes a construct with a reserved
// word, like "fi", on a new line so that it is read as a word of its own.
func wordCloser(word string) string {
	return TextNewline + word
}

func (p *Parser) errPass(err error) {
	if p.err == nil {
		p.err = err
		p.errOffset = p.offs + int64(p.bsp)
		p.bsp = uint(len(p.bs)) + 1
		p.r = runeEOF
		p.w = 1
		p.tok = _EOF
	}
}

// ParseError represents an error found when parsing a source file, from which
// the parser cannot recover.
type ParseError struct {
	Pos  Pos
	Text string

	Incomplete bool

	// Closer is the text which would close the constructs left open at the
	// error, innermost last, so that a caller completing partial input can
	// append it and parse again.
	Closer string
}

func (e ParseError) Error() string {
	return fmt.Sprintf(errPosition, e.Pos, e.Text)
}

// LangError is returned when the parser encounters code that is only valid in
// other shell language variants. The error includes what feature is not present
// in the current language variant, and what languages support it.
type LangError struct {
	Pos Pos

	// Feature briefly describes which language feature caused the error.
	Feature string
	// Langs lists some of the language variants which support the feature.
	Langs []dialect.Language
	// LangUsed is the language variant used which led to the error.
	LangUsed dialect.Language
}

func (e LangError) Error() string {
	var sb strings.Builder
	sb.WriteString(e.Pos.String())
	sb.WriteString(errTextSeparator)
	sb.WriteString(e.Feature)
	if strings.HasSuffix(e.Feature, errFeaturePlural) {
		sb.WriteString(errFeatureMany)
	} else {
		sb.WriteString(errFeatureOne)
	}
	for i, lang := range e.Langs {
		if i > 0 {
			sb.WriteString(errLangSeparator)
		}
		sb.WriteString(lang.String())
	}
	sb.WriteString(errFeatureParsing)
	sb.WriteString(e.LangUsed.String())
	return sb.String()
}

func (p *Parser) posErr(pos Pos, format string, args ...any) {
	p.errPass(ParseError{
		Pos:        pos,
		Text:       fmt.Sprintf(format, args...),
		Incomplete: p.tok == _EOF && p.incomplete(),
	})
}

func (p *Parser) curErr(format string, args ...any) {
	p.posErr(p.pos, format, args...)
}

// paramTextErr reports text which a parameter expansion cannot hold, setting
// [Parser.badParamText] if it is the first error.
func (p *Parser) paramTextErr(pos Pos, format string, args ...any) {
	p.badParamText = p.badParamText || p.err == nil
	p.posErr(pos, format, args...)
}

func (p *Parser) has(construct dialect.Construct) bool {
	return p.lang.In(construct.Languages())
}

// require reports a construct which the parser's language lacks. The
// arguments fill in the construct's name.
func (p *Parser) require(pos Pos, construct dialect.Construct, args ...any) {
	if p.has(construct) {
		return
	}
	langs := construct.Languages()
	if dialect.LangBashLike.In(langs) {
		// If we're reporting an error because a feature is for bash-like funcs,
		// just mention "bash" rather than every shell which shares its grammar for the sake of clarity.
		langs &^= dialect.LangBats | dialect.LangAsPOSIX
	}
	p.errPass(LangError{
		Pos:      pos,
		Feature:  fmt.Sprintf(construct.Name(), args...),
		Langs:    slices.Collect(langs.Members()),
		LangUsed: p.lang,
	})
}

// closerErr is [Parser.posErr] for a construct which is missing its closer.
func (p *Parser) closerErr(pos Pos, closer string, format string, args ...any) {
	err := ParseError{
		Pos:        pos,
		Text:       fmt.Sprintf(format, args...),
		Incomplete: p.tok == _EOF && p.incomplete(),
	}
	if closer != textNone {
		err.Closer = strings.Join(p.eofClosers, textNone) + closer
	}
	p.errPass(err)
}

// recoverCloser is like [Parser.recoverError], for a missing closer, given
// as the text which would close the construct. When the input has ended,
// the text is noted too, so that an error about a construct around this
// one can tell what would close both; see [ParseError.Closer]. It refuses an
// unclosed group in a pattern, as no node holds the position of its closer.
func (p *Parser) recoverCloser(closer string) bool {
	if p.unclosedGroup() != nil || !p.recoverError() {
		return false
	}
	if p.tok == _EOF {
		p.eofClosers = append(p.eofClosers, closer)
	}
	return true
}
