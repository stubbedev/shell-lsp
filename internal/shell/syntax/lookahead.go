package syntax

import (
	"bytes"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// closingParenAhead finds the ')' which closes the '(' that is the current
// rune, skipping quoted and escaped characters, nested parentheses and the
// braces of parameter expansions, like Bash does to find the end of "((".
// It returns the offset of that ')' from the byte after the current rune,
// and false if the input ends first.
func (p *Parser) closingParenAhead() (int, bool) {
	n, _, closed := p.closeAhead(0, char.RightParen, endsWithInput)
	return n, closed
}

// textAhead returns the text which starts at the current rune, after an
// opening '[' or "${", up to closer, the ']' or '}' which closes it, skipping
// what [Parser.closingParenAhead] does and nested brackets; false if the
// input ends first.
func (p *Parser) textAhead(closer byte) ([]byte, bool) {
	n, _, closed := p.closeAhead(-p.w, closer, endsWithInput)
	if !closed {
		return nil, false
	}
	return p.bs[int(p.bsp)-p.w : int(p.bsp)+n], true
}

// closeLimit is what ends a search for a closer besides the end of the input.
type closeLimit uint8

const (
	endsWithInput closeLimit = iota
	endsAtNewline
	// The following end the string which the text is in, whose quotes are text
	// too, but not in what nests in it.
	endsAtDoubleQuote
	endsAtLine
	endsAtBrace
)

var stringEnds = [...]byte{endsAtDoubleQuote: char.DoubleQuote, endsAtLine: char.Newline, endsAtBrace: char.RightBrace}

// closeStride is how many bytes lie between the places where a search for a
// closer notes where it ends, so that one which starts later, in the same
// text, goes no further. A search shorter than that notes nothing.
const closeStride = 64

// closeKey is a place in the input which a search for a closer is at, outside
// of anything nested, which decides where that closer is.
type closeKey struct {
	offset int64
	closer byte
	limit  closeLimit
}

// closeEnd is where a search for a closer ends.
type closeEnd struct {
	offset int64
	closed bool
	// input is set when the input ended first.
	input bool
	// blank is set when a blank which nothing quotes or nests comes first.
	blank bool
}

// closeFrame is a closer being looked for.
type closeFrame struct {
	closer byte
	// blank is the offset of the last blank before the closer, or one before
	// the text it closes.
	blank int
	// mark is the offset from which on the next place is noted.
	mark int
}

// closeNote is a place at the offset at, within depth closers, whose
// [closeEnd] is to be noted once it is known.
type closeNote struct {
	depth, at int
}

// closeSearch looks for closer, with the closers of what nests in between. All
// its offsets are from the byte after the current rune.
type closeSearch struct {
	p      *Parser
	base   int64
	closer byte
	limit  closeLimit
	frames []closeFrame
	notes  []closeNote
	// unmarked is the offset up to which nothing is noted.
	unmarked int
}

// closeAhead finds closer, which closes an opener, from the offset at on,
// counted from the byte after the current rune. It returns the offset of the
// closer and whether a blank stands before it which nothing quotes or nests,
// or the offset where the search ended and false.
func (p *Parser) closeAhead(at int, closer byte, limit closeLimit) (n int, blank, closed bool) {
	s := closeSearch{p: p, base: p.offs + int64(p.bsp), closer: closer, limit: limit, unmarked: at + closeStride}
	s.frames = make([]closeFrame, 0, 8)
	s.open(at-1, closer)
	for i := at; ; i++ {
		b := p.byteAhead(i)
		end, found := s.endAt(i, b)
		if !found {
			i = s.text(i, b)
			continue
		}
		i = int(end.offset - s.base)
		if top := s.close(end); !end.closed || len(s.frames) == 0 {
			return i, top.blank >= at, end.closed
		}
	}
}

func (s *closeSearch) markAfter(i int) int {
	i = max(i, s.unmarked)
	return int((s.base+int64(i))/closeStride+1)*closeStride - int(s.base)
}

// endAt returns where the innermost closer is, or the search ends, if the byte
// b at offset i or what is noted about that place tells.
func (s *closeSearch) endAt(i, b int) (closeEnd, bool) {
	frame := &s.frames[len(s.frames)-1]
	top := frame.closer
	end := closeEnd{offset: s.base + int64(i)}
	switch {
	case b < 0:
		end.input = true
		return end, true
	case b == int(top):
		end.closed = true
		return end, true
	case s.limit == endsAtNewline && (b == char.Newline || b == char.CarriageReturn):
		return end, true
	case s.limit > endsAtNewline && top == s.closer && b == int(stringEnds[s.limit]):
		return end, true
	case i < frame.mark:
		return end, false
	}
	frame.mark = s.markAfter(i)
	if noted, ok := s.p.notedEnd(closeKey{end.offset, top, s.limit}); ok {
		return noted, true
	}
	s.notes = append(s.notes, closeNote{len(s.frames), i})
	return end, false
}

// close drops the innermost closer, or all if the search ended before any of
// them, and notes the end of the places within.
func (s *closeSearch) close(end closeEnd) closeFrame {
	depth := len(s.frames)
	i := int(end.offset - s.base)
	if end.blank {
		s.frames[depth-1].blank = i
	}
	top := s.frames[depth-1]
	for n := len(s.notes) - 1; n >= 0 && (!end.closed || s.notes[n].depth == depth); n-- {
		note := s.notes[n]
		frame := s.frames[note.depth-1]
		end.blank = frame.blank >= note.at
		s.p.noteEnd(closeKey{s.base + int64(note.at), frame.closer, s.limit}, end)
		s.notes = s.notes[:n]
	}
	s.frames = s.frames[:depth-1]
	return top
}

// text follows the byte b at offset i, which is part of the text before the
// innermost closer, and returns the offset of the last byte it covers.
func (s *closeSearch) text(i, b int) int {
	top := &s.frames[len(s.frames)-1]
	switch top.closer {
	case char.SingleQuote:
		return i
	case char.Backtick:
		if b == char.Backslash {
			i++
		}
		return i
	case s.closer:
		if s.limit > endsAtNewline && (b == char.SingleQuote || b == char.DoubleQuote) {
			return i
		}
	}
	switch b {
	case char.Space, char.Tab:
		top.blank = i
	case char.Backslash:
		i++
	case char.Backtick, char.DoubleQuote:
		s.open(i, byte(b))
	case char.SingleQuote:
		if top.closer != char.DoubleQuote {
			s.open(i, char.SingleQuote)
		}
	case char.Dollar:
		switch next := s.p.byteAhead(i + 1); next {
		case char.LeftParen, char.LeftBrace:
			i++
			s.open(i, ClosingDelimiter(byte(next)))
		}
	case char.LeftParen, char.LeftBracket:
		if closer := ClosingDelimiter(byte(b)); top.closer == closer {
			s.open(i, closer)
		}
	}
	return i
}

// open starts looking for closer after an opener which ends at offset i. No
// place is in the longest opener, so one due there is noted right after it.
func (s *closeSearch) open(i int, closer byte) {
	s.frames = append(s.frames, closeFrame{closer, i, s.markAfter(i - len(TextParamStart))})
}

// notedEnd returns what [Parser.noteEnd] noted for a place, unless the input
// of this parser, which may be part of another's, ends elsewhere.
func (p *Parser) notedEnd(key closeKey) (closeEnd, bool) {
	end, ok := p.ahead.ends[key]
	if !ok {
		return end, false
	}
	within := p.byteAhead(int(end.offset-p.offs-int64(p.bsp))) >= 0
	return end, within != end.input
}

func (p *Parser) noteEnd(key closeKey, end closeEnd) {
	if p.ahead.ends == nil {
		p.ahead.ends = make(map[closeKey]closeEnd)
	}
	p.ahead.ends[key] = end
}

// lookahead is what a parser and its [Parser.probe] found out about the input
// ahead, by offset, so that neither reads it again for everything nested in it.
type lookahead struct {
	ends   map[closeKey]closeEnd
	probes map[probeKey]probeResult
}

// probeKey is a construct which [Parser.probe] reads: what follows left, its
// opener, which is a '[', "${", "((" or "$((", from the offset start on, and
// whether single quotes are text in the operand of an expansion in it.
type probeKey struct {
	start  int64
	left   token
	quoted bool
}

// probeResult is how reading a construct went.
type probeResult struct {
	// end is the offset of the closer, or how far the input was read at err.
	end int64
	// limit is the offset the text being probed ended at. A construct which
	// does not parse may do so with more text.
	limit int64
	parseFailure
}

// parseFailure is the first error of a parser, if any, and what kind it is of.
type parseFailure struct {
	err error
	// notName is set when an arithmetic operator which assigns, like `=` or
	// `++`, follows something other than a name.
	notName bool
	// tooDeep is set when the nesting exceeds [MaxNesting].
	tooDeep bool
	// badParamText is set for text which a parameter expansion cannot hold,
	// like the quotes in ${x"y"}, which bash, POSIX shells and mksh only
	// reject when the expansion runs.
	badParamText bool
}

// probeStart returns the key of the construct whose opener left is the current
// token, and which starts at the current rune.
func (p *Parser) probeStart(left token) probeKey {
	key := probeKey{start: p.offs + int64(p.bsp) - int64(p.w), left: left}
	switch left {
	case leftBrack:
		key.quoted = p.operand.quoted
	case dollBrace:
		key.quoted = p.quotesExpansion()
	}
	return key
}

// knownBad reports whether the construct at key was found not to parse, and if
// so fails like it did.
func (p *Parser) knownBad(key probeKey) bool {
	found, ok := p.ahead.probes[key]
	if !ok || found.err == nil || p.srcEnd > found.limit || p.err != nil || p.openBquotes > 0 {
		return false
	}
	p.errPass(found.err)
	p.parseFailure, p.errOffset = found.parseFailure, found.end
	return true
}

// noteProbe notes how the construct at key went, whose opener and closer, if
// it has one, are at left and right.
func (p *Parser) noteProbe(key probeKey, left, right Pos) {
	if p.openBquotes > 0 {
		return
	}
	found := probeResult{end: int64(right.Offset()), limit: p.srcEnd}
	if p.closed != left {
		found.end, found.parseFailure = p.errOffset, p.parseFailure
	}
	if p.ahead.probes == nil {
		p.ahead.probes = make(map[probeKey]probeResult)
	}
	p.ahead.probes[key] = found
}

// arithmProbe notes how [Parser.probe] gets on with the arithmetic it is at the
// start of. For any other parser it does nothing.
type arithmProbe struct {
	p   *Parser
	key probeKey
	// failed is set when the arithmetic was found not to parse before.
	failed bool
	// missing is set when there is no expression. What comes instead may end
	// other arithmetic with an error of its own, so that is not noted.
	missing bool
}

func (p *Parser) probeArithm(left token) arithmProbe {
	if !p.probing {
		return arithmProbe{p: p, key: probeKey{left: left}}
	}
	key := p.probeStart(left)
	return arithmProbe{p: p, key: key, failed: p.knownBad(key)}
}

func (a *arithmProbe) followArithm(lpos Pos) ArithmExpr {
	x := a.p.arithmExpr(false)
	if x == nil {
		a.missing = a.p.err == nil
		a.p.followErrExp(lpos, a.key.left)
	}
	return x
}

func (a *arithmProbe) note(left, right Pos) {
	if a.p.probing && !a.missing {
		a.p.noteProbe(a.key, left, right)
	}
}

// probed returns how the construct at key, which closes at the offset end,
// went when [Parser.probe] read it as part of another one.
func (p *Parser) probed(key probeKey, end int64) (probeResult, bool) {
	found, ok := p.ahead.probes[key]
	if found.err != nil {
		return found, end <= found.limit
	}
	return found, ok && found.end == end
}

// probeParser returns [Parser.probe], set up to read the construct at key as p
// would.
func (p *Parser) probeParser(key probeKey) *Parser {
	if p.probe == nil {
		p.probe = NewParser()
		p.probe.probing = true
		p.probe.ahead = p.ahead
	}
	p.probe.lang = p.lang
	p.probe.startOffs, p.probe.startQuoted, p.probe.startNodes = key.start, key.quoted, p.openNodes
	return p.probe
}

// startProbe starts reading src, the text from the start of the construct which
// [Parser.probeParser] set p up for.
func (p *Parser) startProbe(src []byte) {
	p.reset()
	p.f = &File{}
	p.src = bytes.NewReader(src)
	p.srcEnd = p.startOffs + int64(len(src))
	p.rune()
}

// plainParamAhead reports whether the text of a parameter expansion, which
// starts at the current rune, is a parameter with an optional '#' or '!'
// prefix, and with an optional subscript if it is a name, followed by nothing
// or by the first rune of an operator, which never holds text that
// [Parser.unexpandableAhead] looks for.
func (p *Parser) plainParamAhead() bool {
	start := -p.w
	if b := p.byteAhead(start); (b == char.Hash || b == char.Bang) && p.byteAhead(start+1) != char.RightBrace {
		start++
	}
	end := start
	for b := p.byteAhead(end); b >= 0 && paramNameRune(rune(b)); b = p.byteAhead(end) {
		end++
	}
	first := p.byteAhead(start)
	name := end > start && !char.Digit(rune(first))
	switch {
	case end > start:
		if !name && !numberLiteral(p.bs[int(p.bsp)+start:int(p.bsp)+end]) {
			return false
		}
	case first >= 0 && singleRuneParam(rune(first)):
		end++
	default:
		return false
	}
	if p.byteAhead(end) == char.LeftBracket {
		if !name {
			return false
		}
		subscript, _, closed := p.closeAhead(end+1, char.RightBracket, endsWithInput)
		if brace, _, _ := p.closeAhead(-p.w, char.RightBrace, endsWithInput); !closed || subscript > brace {
			return false
		}
		end = subscript + 1
	}
	next := p.byteAhead(end)
	return next == char.RightBrace || next >= 0 && strings.IndexByte(textParamOperators, byte(next)) >= 0
}
