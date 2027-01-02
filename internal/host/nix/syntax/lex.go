package syntax

import (
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type TokenKind uint8

const (
	TokEOF TokenKind = iota
	TokInvalid
	TokIdent
	TokInt
	TokFloat
	TokPath
	TokHomePath
	TokSearchPath
	TokURI
	TokQuote
	TokIndentQuote
	TokInterp
	TokIf
	TokThen
	TokElse
	TokAssert
	TokWith
	TokLet
	TokIn
	TokRec
	TokInherit
	TokOrKeyword
	TokEllipsis
	TokLBrace
	TokRBrace
	TokLBracket
	TokRBracket
	TokLParen
	TokRParen
	TokDot
	TokComma
	TokSemicolon
	TokColon
	TokAssign
	TokAt
	TokQuestion
	TokNot
	TokPlus
	TokMinus
	TokStar
	TokSlash
	TokUpdate
	TokConcat
	TokEq
	TokNe
	TokLt
	TokLe
	TokGt
	TokGe
	TokAnd
	TokOr
	TokImplies
	TokPipeInto
	TokPipeFrom
	TokWhitespace
	TokLineComment
	TokBlockComment
	TokStringText
	TokEscape
	TokPathText
	TokUnparsed
	tokenKinds
)

type token struct {
	kind  TokenKind
	start int
	end   int
}

func isIdentStart(c byte) bool { return char.Letter(c) || c == char.Underscore }

func isIdentByte(c byte) bool {
	return isIdentStart(c) || char.Digit(c) || c == char.SingleQuote || c == char.Minus
}

func isPathByte(c byte) bool {
	return char.Letter(c) || char.Digit(c) || c == char.Dot || c == char.Underscore || c == char.Minus || c == char.Plus
}

func isSchemeByte(c byte) bool {
	return char.Letter(c) || char.Digit(c) || c == char.Plus || c == char.Minus || c == char.Dot
}

func isURIByte(c byte) bool {
	return char.Letter(c) || char.Digit(c) || strings.IndexByte("%/?:@&=+$,-_.!~*'", c) >= 0
}

type triviaEnd uint8

const (
	triviaPlain triviaEnd = iota
	triviaComments
	triviaUnclosed
)

type run struct {
	start int
	end   int
}

type lexer struct {
	src       string
	pathRun   run
	schemeRun run
	comments  []Comment
	tokens    []Token
	emitted   int
}

func (l *lexer) emit(kind TokenKind, start, end int) {
	if end <= start {
		return
	}
	l.tokens = append(l.tokens, Token{start: int32(start), end: int32(end), Kind: kind}) //nolint:gosec // offsets of a source file, which the transport caps well below 2^31
	l.emitted = end
}

func (l *lexer) comment(kind TokenKind, comment Comment) {
	l.comments = append(l.comments, comment)
	l.emit(kind, comment.Span.Start, comment.Span.End)
}

func (l *lexer) runOf(memo *run, at int, member func(byte) bool) int {
	if memo.start <= at && at < memo.end {
		return memo.end
	}
	end := at
	for end < len(l.src) && member(l.src[end]) {
		end++
	}
	if end > at {
		*memo = run{start: at, end: end}
	}
	return end
}

func (l *lexer) matchPath(at int) (int, bool) {
	src := l.src
	if !isPathByte(src[at]) && src[at] != char.Slash {
		return 0, false
	}
	slash := l.runOf(&l.pathRun, at, isPathByte)
	if slash >= len(src) || src[slash] != char.Slash {
		return 0, false
	}
	return l.pathSegments(slash)
}

func (l *lexer) matchHomePath(at int) (int, bool) {
	if at+1 >= len(l.src) || l.src[at+1] != char.Slash {
		return 0, false
	}
	return l.pathSegments(at + 1)
}

func (l *lexer) pathSegments(slash int) (int, bool) {
	src := l.src
	segments := 0
	for {
		next := slash + 1
		end := l.runOf(&l.pathRun, next, isPathByte)
		if end == next {
			switch {
			case strings.HasPrefix(src[next:], "${"), segments > 0:
				return next, true
			}
			return 0, false
		}
		segments++
		if end >= len(src) || src[end] != char.Slash {
			return end, true
		}
		slash = end
	}
}

func (l *lexer) matchSearchPath(at int) (int, bool) {
	src := l.src
	i := at + 1
	for {
		end := i
		for end < len(src) && isPathByte(src[end]) {
			end++
		}
		if end == i || end >= len(src) {
			return 0, false
		}
		switch src[end] {
		case char.GreaterThan:
			return end + 1, true
		case char.Slash:
			i = end + 1
		default:
			return 0, false
		}
	}
}

func (l *lexer) matchURI(at int) (int, bool) {
	src := l.src
	colon := l.runOf(&l.schemeRun, at, isSchemeByte)
	if colon >= len(src) || src[colon] != char.Colon {
		return 0, false
	}
	end := colon + 1
	for end < len(src) && isURIByte(src[end]) {
		end++
	}
	return end, end > colon+1
}

func matchFloat(src string, at int) (int, bool) {
	digits := func(i int) int {
		for i < len(src) && char.Digit(src[i]) {
			i++
		}
		return i
	}
	i := at
	fraction := 0
	if i < len(src) && char.NonZeroDigit(src[i]) {
		i = digits(i)
	} else {
		if i < len(src) && src[i] == char.DigitZero {
			i++
		}
		fraction = 1
	}
	if i >= len(src) || src[i] != char.Dot {
		return 0, false
	}
	i++
	end := digits(i)
	if end-i < fraction {
		return 0, false
	}
	return exponent(src, end, digits), true
}

func exponent(src string, at int, digits func(int) int) int {
	if at >= len(src) || src[at] != 'e' && src[at] != 'E' {
		return at
	}
	i := at + 1
	if i < len(src) && (src[i] == char.Plus || src[i] == char.Minus) {
		i++
	}
	if end := digits(i); end > i {
		return end
	}
	return at
}

func keyword(text string) TokenKind {
	switch text {
	case "if":
		return TokIf
	case "then":
		return TokThen
	case "else":
		return TokElse
	case "assert":
		return TokAssert
	case "with":
		return TokWith
	case "let":
		return TokLet
	case "in":
		return TokIn
	case "rec":
		return TokRec
	case "inherit":
		return TokInherit
	case "or":
		return TokOrKeyword
	}
	return TokIdent
}

func punctuation(s string) (TokenKind, int) {
	var second byte
	if len(s) > 1 {
		second = s[1]
	}
	switch s[0] {
	case char.Dot:
		if strings.HasPrefix(s, "...") {
			return TokEllipsis, 3
		}
		return TokDot, 1
	case char.Dollar:
		if second == char.LeftBrace {
			return TokInterp, 2
		}
	case char.SingleQuote:
		if second == char.SingleQuote {
			return TokIndentQuote, 2
		}
	case char.Slash:
		return choose(second == char.Slash, TokUpdate, TokSlash)
	case char.Plus:
		return choose(second == char.Plus, TokConcat, TokPlus)
	case char.Equals:
		return choose(second == char.Equals, TokEq, TokAssign)
	case char.Bang:
		return choose(second == char.Equals, TokNe, TokNot)
	case char.GreaterThan:
		return choose(second == char.Equals, TokGe, TokGt)
	case char.Minus:
		return choose(second == char.GreaterThan, TokImplies, TokMinus)
	case char.LessThan:
		if second == char.VerticalBar {
			return TokPipeFrom, 2
		}
		return choose(second == char.Equals, TokLe, TokLt)
	case char.Ampersand:
		if second == char.Ampersand {
			return TokAnd, 2
		}
	case char.VerticalBar:
		if second == char.GreaterThan {
			return TokPipeInto, 2
		}
		if second == char.VerticalBar {
			return TokOr, 2
		}
	case char.DoubleQuote:
		return TokQuote, 1
	case char.LeftBrace:
		return TokLBrace, 1
	case char.RightBrace:
		return TokRBrace, 1
	case char.LeftBracket:
		return TokLBracket, 1
	case char.RightBracket:
		return TokRBracket, 1
	case char.LeftParen:
		return TokLParen, 1
	case char.RightParen:
		return TokRParen, 1
	case char.Comma:
		return TokComma, 1
	case char.Semicolon:
		return TokSemicolon, 1
	case char.Colon:
		return TokColon, 1
	case char.At:
		return TokAt, 1
	case char.Question:
		return TokQuestion, 1
	case char.Asterisk:
		return TokStar, 1
	}
	_, width := utf8.DecodeRuneInString(s)
	return TokInvalid, width
}

func choose(double bool, long, short TokenKind) (TokenKind, int) {
	if double {
		return long, 2
	}
	return short, 1
}

func (l *lexer) trivia(at int, record bool) (int, triviaEnd) {
	src := l.src
	end := triviaPlain
	run := at
	for at < len(src) {
		switch c := src[at]; {
		case c == char.Space || c == char.Tab || c == char.CarriageReturn || c == char.Newline:
			at++
			continue
		case c == char.Hash:
			stop := len(src)
			if i := strings.IndexAny(src[at:], "\r\n"); i >= 0 {
				stop = at + i
			}
			if record {
				l.emit(TokWhitespace, run, at)
				l.comment(TokLineComment, Comment{Span: Span{Start: at, End: stop}, Body: Span{Start: at + 1, End: stop}, Kind: LineComment})
			}
			end = triviaComments
			at, run = stop, stop
			continue
		case c == char.Slash && strings.HasPrefix(src[at:], "/*"):
			i := strings.Index(src[at+2:], "*/")
			if i < 0 {
				if record {
					l.emit(TokWhitespace, run, at)
					l.comment(TokBlockComment, Comment{Span: Span{Start: at, End: len(src)}, Body: Span{Start: at + 2, End: len(src)}, Kind: BlockComment})
				}
				return at, triviaUnclosed
			}
			stop := at + 2 + i
			if record {
				l.emit(TokWhitespace, run, at)
				l.comment(TokBlockComment, Comment{Span: Span{Start: at, End: stop + 2}, Body: Span{Start: at + 2, End: stop}, Kind: BlockComment})
			}
			end = triviaComments
			at, run = stop+2, stop+2
			continue
		}
		break
	}
	if record {
		l.emit(TokWhitespace, run, at)
	}
	return at, end
}

func (l *lexer) scan(at int) token {
	src := l.src
	if at >= len(src) {
		return token{kind: TokEOF, start: len(src), end: len(src)}
	}
	c := src[at]
	if end, ok := l.matchPath(at); ok {
		return token{kind: TokPath, start: at, end: end}
	}
	switch {
	case c == char.Tilde:
		if end, ok := l.matchHomePath(at); ok {
			return token{kind: TokHomePath, start: at, end: end}
		}
	case c == char.LessThan:
		if end, ok := l.matchSearchPath(at); ok {
			return token{kind: TokSearchPath, start: at, end: end}
		}
	case char.Letter(c):
		if end, ok := l.matchURI(at); ok {
			return token{kind: TokURI, start: at, end: end}
		}
	}
	if end, ok := matchFloat(src, at); ok {
		return token{kind: TokFloat, start: at, end: end}
	}
	if char.Digit(c) {
		end := at
		for end < len(src) && char.Digit(src[end]) {
			end++
		}
		return token{kind: TokInt, start: at, end: end}
	}
	if isIdentStart(c) {
		end := at
		for end < len(src) && isIdentByte(src[end]) {
			end++
		}
		return token{kind: keyword(src[at:end]), start: at, end: end}
	}
	kind, width := punctuation(src[at:])
	return token{kind: kind, start: at, end: at + width}
}
