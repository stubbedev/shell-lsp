package awk

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/embedded/lang"
	"github.com/stubbedev/shell-lsp/internal/embedded/regex"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

type kind uint8

const (
	tEOF kind = iota
	tIllegal
	tUnterminated
	tNewline
	tSemicolon
	tLBrace
	tRBrace
	tLParen
	tRParen
	tLBracket
	tRBracket
	tComma
	tNumber
	tString
	tRegexp
	tName
	tFuncName
	tBuiltinFunc
	tBegin
	tEnd
	tFunction
	tIf
	tElse
	tWhile
	tFor
	tDo
	tBreak
	tContinue
	tNext
	tNextFile
	tExit
	tReturn
	tDelete
	tGetline
	tPrint
	tPrintf
	tIn
	tAdd
	tSub
	tMul
	tDiv
	tMod
	tPow
	tNot
	tLess
	tLessEq
	tGreater
	tGreaterEq
	tEqual
	tNotEqual
	tMatch
	tNoMatch
	tAnd
	tOr
	tQuestion
	tColon
	tAssign
	tAddAssign
	tSubAssign
	tMulAssign
	tDivAssign
	tModAssign
	tPowAssign
	tIncr
	tDecr
	tDollar
	tPipe
	tPipeBoth
	tAppend
	tAt
	tContextual
)

var keywords = map[string]kind{
	"BEGIN": tBegin, "END": tEnd, "function": tFunction,
	"if": tIf, "else": tElse, "while": tWhile, "for": tFor, "do": tDo,
	"break": tBreak, "continue": tContinue, "next": tNext, "nextfile": tNextFile,
	"exit": tExit, "return": tReturn, "delete": tDelete, "getline": tGetline,
	"print": tPrint, "printf": tPrintf, "in": tIn,
}

var operators = lang.NewOperators(map[string]kind{
	"+=": tAddAssign, "++": tIncr, "+": tAdd,
	"-=": tSubAssign, "--": tDecr, "-": tSub,
	"**=": tPowAssign, "**": tPow, "*=": tMulAssign, "*": tMul,
	"/=": tDivAssign, "/": tDiv,
	"%=": tModAssign, "%": tMod,
	"^=": tPowAssign, "^": tPow,
	"!=": tNotEqual, "!~": tNoMatch, "!": tNot,
	"<=": tLessEq, "<": tLess,
	">=": tGreaterEq, ">>": tAppend, ">": tGreater,
	"==": tEqual, "=": tAssign,
	"~": tMatch, "&&": tAnd,
	"||": tOr, "|&": tPipeBoth, "|": tPipe,
	"?": tQuestion, ":": tColon, "$": tDollar, "@": tAt,
}, map[string]kind{
	"{": tLBrace, "}": tRBrace, "(": tLParen, ")": tRParen, "[": tLBracket, "]": tRBracket, ",": tComma, ";": tSemicolon,
})

type class uint8

const (
	keywordClass class = iota
	functionClass
	variableClass
)

type word struct {
	class class
	kind  kind
}

var words = func() map[string]word {
	out := make(map[string]word, len(keywords)+len(functions)+len(variables))
	for name := range variables {
		out[name] = word{class: variableClass}
	}
	for name := range functions {
		out[name] = word{class: functionClass}
	}
	for name, k := range keywords {
		out[name] = word{class: keywordClass, kind: k}
	}
	return out
}()

type token = lang.Lexeme[kind]

type lexer struct {
	lang.Lexer[kind]
	prev kind
}

func (l *lexer) next() token {
	t := l.scan()
	l.prev = t.Kind
	return t
}

func (l *lexer) scan() token {
	for l.Pos < len(l.Src) {
		c := l.Src[l.Pos]
		switch {
		case c == char.Space || c == char.Tab || c == char.CarriageReturn || c == char.FormFeed || c == char.VerticalTab:
			l.Pos++
		case c == char.Backslash && l.continuation():
		case c == char.Hash:
			start := l.Pos
			l.Pos = textline.End(l.Src, l.Pos)
			l.Res.Emit(start, l.Pos, lang.Comment, 0)
		default:
			return l.token(c)
		}
	}
	return token{Kind: tEOF, Start: len(l.Src), End: len(l.Src)}
}

func (l *lexer) continuation() bool {
	rest := l.Src[l.Pos+1:]
	switch {
	case strings.HasPrefix(rest, "\n"):
		l.Pos += 2
	case strings.HasPrefix(rest, "\r\n"):
		l.Pos += 3
	default:
		return false
	}
	return true
}

func (l *lexer) token(c byte) token {
	start := l.Pos
	switch {
	case c == char.Newline:
		l.Pos++
		return token{Kind: tNewline, Start: start, End: l.Pos}
	case c == char.DoubleQuote:
		return l.quoted(tString, lang.String, char.DoubleQuote, "unterminated string")
	case c == char.Slash && l.regexpAllowed():
		return l.quoted(tRegexp, lang.Regexp, char.Slash, "unterminated regular expression")
	case lang.StartsNumber(l.Src, start):
		l.Pos = scanNumber(l.Src, start)
		return l.Emit(tNumber, start, lang.Number, 0)
	case char.NameStart(c):
		return l.name()
	}
	if t, ok := operators.Scan(l.Res, l.Src, start); ok {
		l.Pos = t.End
		return t
	}
	return l.Illegal(tIllegal, start)
}

func (l *lexer) regexpAllowed() bool {
	switch l.prev {
	case tName, tFuncName, tBuiltinFunc, tNumber, tString, tRegexp, tRParen, tRBracket, tDollar, tIncr, tDecr, tGetline:
		return false
	default:
	}
	return true
}

func (l *lexer) quoted(k kind, sem lang.Kind, closer byte, unterminated string) token {
	start := l.Pos
	l.Pos++
	inBracket := false
	lineEnd := -1
	var unclosed [len(regex.BracketElements)]bool
	for l.Pos < len(l.Src) {
		c := l.Src[l.Pos]
		switch {
		case c == char.Newline:
			return l.unterminated(sem, start, unterminated)
		case c == char.Backslash:
			l.Pos += 2
			continue
		case closer == char.Slash && c == char.LeftBracket && !inBracket:
			inBracket = true
			l.Pos = bracketBody(l.Src, l.Pos+1)
			continue
		case closer == char.Slash && c == char.LeftBracket && l.Pos+1 < len(l.Src):
			if l.Pos > lineEnd {
				lineEnd, unclosed = textline.End(l.Src, l.Pos), [len(regex.BracketElements)]bool{}
			}
			kind := strings.IndexByte(regex.BracketElements, l.Src[l.Pos+1])
			if kind < 0 || unclosed[kind] {
				break
			}
			if end := strings.Index(l.Src[l.Pos+2:lineEnd], l.Src[l.Pos+1:l.Pos+2]+"]"); end >= 0 {
				l.Pos += end + 4
				continue
			}
			unclosed[kind] = true
		case closer == char.Slash && c == char.RightBracket:
			inBracket = false
		case c == closer && !inBracket:
			l.Pos++
			if k == tRegexp && !l.Quiet {
				l.Res.CheckRegex(lang.Verbatim(l.Src, start+1, l.Pos-1), regex.Awk)
			}
			return l.Emit(k, start, sem, 0)
		}
		l.Pos++
	}
	l.Pos = len(l.Src)
	return l.unterminated(sem, start, unterminated)
}

func bracketBody(src string, at int) int {
	if at < len(src) && src[at] == char.Caret {
		at++
	}
	if at < len(src) && src[at] == char.RightBracket {
		at++
	}
	return at
}

func (l *lexer) unterminated(sem lang.Kind, start int, message string) token {
	l.Pos = min(l.Pos, len(l.Src))
	l.Fail(start, l.Pos, message)
	return l.Emit(tUnterminated, start, sem, 0)
}

func scanNumber(src string, at int) int {
	if src[at] != char.DigitZero || at+2 >= len(src) || src[at+1]|0x20 != 'x' || !char.HexDigit(src[at+2]) {
		return lang.ScanNumber(src, at)
	}
	at += 2
	for at < len(src) && char.HexDigit(src[at]) {
		at++
	}
	return at
}

func (l *lexer) name() token {
	start := l.Pos
	l.Pos = lang.ScanQualifiedName(l.Src, start)
	name := l.Src[start:l.Pos]
	w, known := words[name]
	switch {
	case known && w.class == keywordClass:
		return l.Emit(w.kind, start, lang.Keyword, 0)
	case known && w.class == functionClass && (name == "length" || l.callFollows()):
		return l.Emit(tBuiltinFunc, start, lang.Function, lang.Builtin)
	case l.Pos < len(l.Src) && l.Src[l.Pos] == char.LeftParen:
		return l.Emit(tFuncName, start, lang.Function, 0)
	case known && w.class == variableClass:
		return l.Emit(tName, start, lang.Variable, lang.Builtin)
	}
	return l.Emit(tName, start, lang.Variable, 0)
}

func (l *lexer) callFollows() bool {
	rest := strings.TrimLeft(l.Src[l.Pos:], " \t")
	return rest != "" && rest[0] == char.LeftParen
}
