package syntax

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Span = textspan.Span

type Kind uint8

const (
	TokInvalid Kind = iota
	TokIdent
	TokNumber
	TokOQuote
	TokCQuote
	TokQuotedLit
	TokOHeredoc
	TokCHeredoc
	TokStringLit
	TokTemplateInterp
	TokTemplateControl
	TokTemplateSeqEnd
	TokOBrace
	TokCBrace
	TokOBrack
	TokCBrack
	TokOParen
	TokCParen
	TokEqual
	TokColon
	TokComma
	TokDot
	TokEllipsis
	TokDoubleColon
	TokQuestion
	TokFatArrow
	TokPlus
	TokMinus
	TokStar
	TokSlash
	TokPercent
	TokEqualOp
	TokNotEqual
	TokLess
	TokLessEq
	TokGreater
	TokGreaterEq
	TokAnd
	TokOr
	TokBang
	TokComment
	TokNewline
	TokEOF
)

type Token struct {
	Kind Kind
	Span Span
}

func (t Token) Text(src string) string { return src[t.Span.Start:t.Span.End] }

type Error struct {
	Span    Span
	Message string
}

var punctuation = []struct {
	text string
	kind Kind
}{
	{"...", TokEllipsis},
	{"==", TokEqualOp},
	{"!=", TokNotEqual},
	{"<=", TokLessEq},
	{">=", TokGreaterEq},
	{"&&", TokAnd},
	{"||", TokOr},
	{"=>", TokFatArrow},
	{"::", TokDoubleColon},
	{"=", TokEqual},
	{"<", TokLess},
	{">", TokGreater},
	{"!", TokBang},
	{"+", TokPlus},
	{"-", TokMinus},
	{"*", TokStar},
	{"/", TokSlash},
	{"%", TokPercent},
	{"?", TokQuestion},
	{":", TokColon},
	{",", TokComma},
	{".", TokDot},
	{"[", TokOBrack},
	{"]", TokCBrack},
	{"(", TokOParen},
	{")", TokCParen},
}

const (
	interpOpen   = "${"
	controlOpen  = "%{"
	strip        = "~"
	heredocOpen  = "<<"
	lineComment  = "//"
	commentOpen  = "/*"
	commentClose = "*/"
)

type modeKind uint8

const (
	modeExpr modeKind = iota
	modeQuoted
	modeHeredoc
)

type mode struct {
	kind   modeKind
	braces int
	interp bool
	open   int
	marker string
}

type lexer struct {
	src   string
	pos   int
	toks  []Token
	errs  []Error
	modes []mode
}

func Lex(src string) ([]Token, []Error) {
	l := &lexer{src: src, modes: []mode{{kind: modeExpr}}}
	l.run()
	return l.toks, l.errs
}

func lexTemplate(src string) ([]Token, []Error) {
	l := &lexer{src: src, modes: []mode{{kind: modeExpr}, {kind: modeHeredoc}}}
	l.run()
	return l.toks, l.errs
}

func (l *lexer) emit(kind Kind, start, end int) {
	l.toks = append(l.toks, Token{Kind: kind, Span: Span{Start: start, End: end}})
}

func (l *lexer) fail(start, end int, message string) {
	l.errs = append(l.errs, Error{Span: Span{Start: start, End: end}, Message: message})
}

func (l *lexer) top() *mode { return &l.modes[len(l.modes)-1] }

func (l *lexer) push(m mode) { l.modes = append(l.modes, m) }

func (l *lexer) pop() { l.modes = l.modes[:len(l.modes)-1] }

func (l *lexer) run() {
	for l.pos < len(l.src) {
		switch l.top().kind {
		case modeQuoted:
			l.quoted()
		case modeHeredoc:
			l.heredoc()
		default:
			l.expr()
		}
	}
	for len(l.modes) > 1 {
		m := l.top()
		switch {
		case m.kind == modeHeredoc && m.marker != "":
			l.fail(m.open, m.open+len(heredocOpen), "the heredoc is never closed by a line with "+m.marker)
		case m.kind == modeQuoted:
			l.fail(m.open, m.open+1, "the string is never closed")
		case m.interp:
			l.fail(m.open, m.open+len(interpOpen), "the template sequence is never closed")
		}
		l.pop()
	}
	l.emit(TokEOF, len(l.src), len(l.src))
}

func identStart(r rune) bool { return r == char.Underscore || unicode.IsLetter(r) }

func IdentPart(r rune) bool {
	return identStart(r) || r == char.Minus || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r)
}

func IsIdentifier(text string) bool {
	r, size := utf8.DecodeRuneInString(text)
	if size == 0 || !identStart(r) {
		return false
	}
	return identEnd(text, size) == len(text)
}

func identEnd(text string, from int) int {
	for from < len(text) {
		r, n := utf8.DecodeRuneInString(text[from:])
		if !IdentPart(r) {
			break
		}
		from += n
	}
	return from
}

func lineEnd(text string, from int) int {
	if end := strings.IndexByte(text[from:], char.Newline); end >= 0 {
		return from + end
	}
	return len(text)
}

func (l *lexer) expr() {
	start := l.pos
	rest := l.src[start:]
	r, size := utf8.DecodeRuneInString(rest)
	m := l.top()
	switch {
	case r == char.Space || r == char.Tab:
		l.pos += size
	case r == char.CarriageReturn && strings.HasPrefix(rest, "\r\n"):
		l.pos += 2
		l.emit(TokNewline, start, l.pos)
	case r == char.Newline:
		l.pos++
		l.emit(TokNewline, start, l.pos)
	case r == char.Hash || strings.HasPrefix(rest, lineComment):
		end := lineEnd(l.src, start)
		if end < len(l.src) {
			end++
		}
		l.pos = end
		l.emit(TokComment, start, end)
	case strings.HasPrefix(rest, commentOpen):
		end := strings.Index(rest[len(commentOpen):], commentClose)
		if end < 0 {
			l.fail(start, start+len(commentOpen), "the comment is never closed")
			l.pos = len(l.src)
			l.emit(TokComment, start, l.pos)
			return
		}
		l.pos += len(commentOpen) + end + len(commentClose)
		l.emit(TokComment, start, l.pos)
	case r == char.DoubleQuote:
		l.pos++
		l.emit(TokOQuote, start, l.pos)
		l.push(mode{kind: modeQuoted, open: start})
	case strings.HasPrefix(rest, heredocOpen) && l.heredocStart():
	case r == char.LeftBrace:
		l.pos++
		m.braces++
		l.emit(TokOBrace, start, l.pos)
	case m.interp && m.braces == 0 && (r == char.RightBrace || strings.HasPrefix(rest, strip+"}")):
		l.pos += strings.IndexByte(rest, char.RightBrace) + 1
		l.emit(TokTemplateSeqEnd, start, l.pos)
		l.pop()
	case r == char.RightBrace:
		l.pos++
		if m.braces > 0 {
			m.braces--
		}
		l.emit(TokCBrace, start, l.pos)
	case identStart(r):
		l.pos = identEnd(l.src, start+size)
		l.emit(TokIdent, start, l.pos)
	case char.Digit(r):
		l.pos = numberEnd(l.src, start)
		l.emit(TokNumber, start, l.pos)
	default:
		for _, p := range punctuation {
			if strings.HasPrefix(rest, p.text) {
				l.pos += len(p.text)
				l.emit(p.kind, start, l.pos)
				return
			}
		}
		l.pos += size
		l.emit(TokInvalid, start, l.pos)
		if r == utf8.RuneError && size == 1 {
			l.fail(start, l.pos, "the file is not valid UTF-8 here")
			return
		}
		l.fail(start, l.pos, "`"+string(r)+"` cannot start an expression")
	}
}

func digitsEnd(text string, from int) int {
	for from < len(text) && char.Digit(text[from]) {
		from++
	}
	return from
}

func numberEnd(text string, from int) int {
	end := digitsEnd(text, from)
	if end+1 < len(text) && text[end] == char.Dot && char.Digit(text[end+1]) {
		end = digitsEnd(text, end+1)
	}
	if end < len(text) && (text[end] == 'e' || text[end] == 'E') {
		exp := end + 1
		if exp < len(text) && (text[exp] == char.Plus || text[exp] == char.Minus) {
			exp++
		}
		if digits := digitsEnd(text, exp); digits > exp {
			end = digits
		}
	}
	return end
}

func heredocMarker(text string) (marker string, header int, ok bool) {
	rest := strings.TrimPrefix(text[len(heredocOpen):], "-")
	at := len(text) - len(rest)
	r, size := utf8.DecodeRuneInString(rest)
	if !identStart(r) {
		return "", 0, false
	}
	end := identEnd(rest, size)
	after := rest[end:]
	switch {
	case strings.HasPrefix(after, "\r\n"):
		return rest[:end], at + end + 2, true
	case strings.HasPrefix(after, "\n"):
		return rest[:end], at + end + 1, true
	}
	return "", 0, false
}

func (l *lexer) heredocStart() bool {
	marker, header, ok := heredocMarker(l.src[l.pos:])
	if !ok {
		return false
	}
	start := l.pos
	l.pos += header
	l.emit(TokOHeredoc, start, l.pos)
	l.push(mode{kind: modeHeredoc, open: start, marker: marker})
	return true
}

func templateOpen(rest string) (int, bool) {
	switch {
	case strings.HasPrefix(rest, "$"+interpOpen), strings.HasPrefix(rest, "%"+controlOpen):
		return 0, false
	case strings.HasPrefix(rest, interpOpen+strip), strings.HasPrefix(rest, controlOpen+strip):
		return len(interpOpen) + len(strip), true
	case strings.HasPrefix(rest, interpOpen), strings.HasPrefix(rest, controlOpen):
		return len(interpOpen), true
	}
	return 0, false
}

func (l *lexer) sequence(at, n int) {
	kind := TokTemplateInterp
	if l.src[at] == char.Percent {
		kind = TokTemplateControl
	}
	l.pos = at + n
	l.emit(kind, at, l.pos)
	l.push(mode{kind: modeExpr, interp: true, open: at})
}

func (l *lexer) quoted() {
	start := l.pos
	at := start
	for at < len(l.src) {
		c := l.src[at]
		switch {
		case c == char.DoubleQuote:
			l.literal(TokQuotedLit, start, at)
			l.pos = at + 1
			l.emit(TokCQuote, at, l.pos)
			l.pop()
			return
		case c == char.Newline || c == char.CarriageReturn && strings.HasPrefix(l.src[at:], "\r\n"):
			l.literal(TokQuotedLit, start, at)
			l.fail(l.top().open, l.top().open+1, "the string is never closed")
			l.pos = at
			l.pop()
			return
		case c == char.Backslash && at+1 < len(l.src) && (l.src[at+1] == char.Newline || l.src[at+1] == char.CarriageReturn):
			at++
		case c == char.Backslash:
			_, size := utf8.DecodeRuneInString(l.src[min(at+1, len(l.src)):])
			at += 1 + size
		case c == char.Dollar || c == char.Percent:
			if n, ok := templateOpen(l.src[at:]); ok {
				l.literal(TokQuotedLit, start, at)
				l.sequence(at, n)
				return
			}
			if strings.HasPrefix(l.src[at+1:], string(c)+"{") {
				at += 3
				continue
			}
			at++
		default:
			at++
		}
	}
	l.literal(TokQuotedLit, start, len(l.src))
	l.pos = len(l.src)
}

func (l *lexer) literal(kind Kind, start, end int) {
	if end > start {
		l.emit(kind, start, end)
	}
}

func (l *lexer) closesHeredoc(at int) (int, bool) {
	marker := l.top().marker
	text := l.src[at:]
	trimmed := strings.TrimLeft(text, " \t")
	if !strings.HasPrefix(trimmed, marker) {
		return 0, false
	}
	end := len(text) - len(trimmed) + len(marker)
	after := text[end:]
	if after == "" || after[0] == char.Newline || strings.HasPrefix(after, "\r\n") {
		return at + end, true
	}
	return 0, false
}

func (l *lexer) heredoc() {
	start := l.pos
	atLineStart := start > 0 && l.src[start-1] == char.Newline
	if atLineStart && l.top().marker != "" {
		if end, ok := l.closesHeredoc(start); ok {
			l.pos = end
			l.emit(TokCHeredoc, start, end)
			l.pop()
			return
		}
	}
	at := start
	for at < len(l.src) {
		c := l.src[at]
		switch c {
		case char.Newline:
			l.pos = at + 1
			l.emit(TokStringLit, start, l.pos)
			return
		case char.Dollar, char.Percent:
			if n, ok := templateOpen(l.src[at:]); ok {
				l.literal(TokStringLit, start, at)
				l.sequence(at, n)
				return
			}
			if strings.HasPrefix(l.src[at+1:], string(c)+"{") {
				at += 3
				continue
			}
			at++
		default:
			at++
		}
	}
	l.literal(TokStringLit, start, len(l.src))
	l.pos = len(l.src)
}
