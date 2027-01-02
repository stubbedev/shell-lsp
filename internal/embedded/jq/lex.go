package jq

import (
	"github.com/stubbedev/shell-lsp/internal/embedded/lang"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

type kind uint8

const (
	tEOF kind = iota
	tIllegal
	tUnterminated
	tIdent
	tField
	tVar
	tFormat
	tNumber
	tString
	tStringHead
	tStringMiddle
	tStringTail
	tDot
	tDotDot
	tPipe
	tComma
	tAlt
	tAltDestructure
	tAssign
	tUpdate
	tAddAssign
	tSubAssign
	tMulAssign
	tDivAssign
	tModAssign
	tAltAssign
	tEqual
	tNotEqual
	tLess
	tLessEq
	tGreater
	tGreaterEq
	tAdd
	tSub
	tMul
	tDiv
	tMod
	tQuestion
	tLParen
	tRParen
	tLBracket
	tRBracket
	tLBrace
	tRBrace
	tColon
	tSemicolon
	tDef
	tIf
	tThen
	tElif
	tElse
	tEnd
	tAs
	tReduce
	tForeach
	tTry
	tCatch
	tLabel
	tImport
	tInclude
	tModule
	tAnd
	tOr
	tBreak
)

var keywords = map[string]kind{
	"def": tDef, "if": tIf, "then": tThen, "elif": tElif, "else": tElse, "end": tEnd, "as": tAs,
	"reduce": tReduce, "foreach": tForeach, "try": tTry, "catch": tCatch, "label": tLabel,
	"import": tImport, "include": tInclude, "module": tModule, "and": tAnd, "or": tOr, "break": tBreak,
}

var literals = map[string]bool{"true": true, "false": true, "null": true}

var operators = lang.NewOperators(map[string]kind{
	"|=": tUpdate, "|": tPipe,
	"//=": tAltAssign, "//": tAlt, "/=": tDivAssign, "/": tDiv,
	"?//": tAltDestructure, "?": tQuestion,
	"==": tEqual, "=": tAssign, "!=": tNotEqual,
	"<=": tLessEq, "<": tLess, ">=": tGreaterEq, ">": tGreater,
	"+=": tAddAssign, "+": tAdd, "-=": tSubAssign, "-": tSub,
	"*=": tMulAssign, "*": tMul, "%=": tModAssign, "%": tMod,
}, map[string]kind{
	"(": tLParen, ")": tRParen, "[": tLBracket, "]": tRBracket, "{": tLBrace, "}": tRBrace,
	":": tColon, ";": tSemicolon, ",": tComma,
})

type token = lang.Lexeme[kind]

type lexer struct {
	lang.Lexer[kind]
	nested []int
}

func (l *lexer) next() token {
	for l.Pos < len(l.Src) {
		switch c := l.Src[l.Pos]; c {
		case char.Space, char.Tab, char.Newline, char.CarriageReturn:
			l.Pos++
		case char.Hash:
			start := l.Pos
			l.Pos = textline.End(l.Src, l.Pos)
			l.Res.Emit(start, l.Pos, lang.Comment, 0)
		default:
			return l.token(c)
		}
	}
	return token{Kind: tEOF, Start: len(l.Src), End: len(l.Src)}
}

func (l *lexer) token(c byte) token {
	start := l.Pos
	switch {
	case c == char.DoubleQuote:
		l.Pos++
		return l.stringPart(start, tString, tStringHead)
	case c == char.RightParen && len(l.nested) > 0 && l.nested[len(l.nested)-1] == 0:
		l.nested = l.nested[:len(l.nested)-1]
		l.Pos++
		l.Res.Emit(start, l.Pos, lang.Operator, 0)
		return l.stringPart(l.Pos, tStringTail, tStringMiddle)
	case lang.StartsNumber(l.Src, start):
		l.Pos = lang.ScanNumber(l.Src, start)
		return l.Emit(tNumber, start, lang.Number, 0)
	case c == char.Dot:
		return l.dot()
	case c == char.Dollar || c == char.At:
		return l.sigil(c)
	case char.NameStart(c):
		return l.ident()
	}
	if t, ok := operators.Scan(l.Res, l.Src, start); ok {
		l.Pos = t.End
		l.balance(t.Kind)
		return t
	}
	return l.Illegal(tIllegal, start)
}

func (l *lexer) balance(k kind) {
	if len(l.nested) == 0 {
		return
	}
	switch k {
	case tLParen:
		l.nested[len(l.nested)-1]++
	case tRParen:
		l.nested[len(l.nested)-1]--
	default:
	}
}

func (l *lexer) stringPart(start int, closed, interpolated kind) token {
	textStart := l.Pos
	for l.Pos < len(l.Src) {
		switch l.Src[l.Pos] {
		case char.DoubleQuote:
			l.Pos++
			l.Res.Emit(textStart-boolInt(closed == tString), l.Pos, lang.String, 0)
			return token{Kind: closed, Start: start, End: l.Pos}
		case char.Backslash:
			if l.Pos+1 < len(l.Src) && l.Src[l.Pos+1] == char.LeftParen {
				l.Res.Emit(textStart-boolInt(closed == tString), l.Pos, lang.String, 0)
				l.Pos += 2
				l.Res.Emit(l.Pos-2, l.Pos, lang.Operator, 0)
				l.nested = append(l.nested, 0)
				return token{Kind: interpolated, Start: start, End: l.Pos}
			}
			l.escape()
			continue
		}
		l.Pos++
	}
	l.Res.Emit(textStart-boolInt(closed == tString), l.Pos, lang.String, 0)
	l.Fail(start, l.Pos, "unterminated string")
	return token{Kind: tUnterminated, Start: start, End: l.Pos}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (l *lexer) escape() {
	at := l.Pos
	l.Pos++
	if l.Pos >= len(l.Src) {
		return
	}
	switch l.Src[l.Pos] {
	case char.DoubleQuote, char.Backslash, char.Slash, 'b', 'f', 'n', 'r', 't':
		l.Pos++
	case 'u':
		l.Pos++
		for range 4 {
			if l.Pos >= len(l.Src) || !char.HexDigit(l.Src[l.Pos]) {
				l.Fail(at, l.Pos, "invalid escape "+lang.Quote(l.Src, at, l.Pos)+" needs four hexadecimal digits")
				return
			}
			l.Pos++
		}
	default:
		end := lang.RuneEnd(l.Src, l.Pos)
		l.Fail(at, end, "invalid escape "+lang.Quote(l.Src, at, end))
		l.Pos = end
	}
}

func (l *lexer) dot() token {
	start := l.Pos
	l.Pos++
	if l.Pos < len(l.Src) && l.Src[l.Pos] == char.Dot {
		l.Pos++
		return l.Emit(tDotDot, start, lang.Operator, 0)
	}
	if l.Pos < len(l.Src) && char.NameStart(l.Src[l.Pos]) {
		l.Pos = lang.ScanName(l.Src, l.Pos)
		return l.Emit(tField, start, lang.Property, 0)
	}
	return l.Emit(tDot, start, lang.Operator, 0)
}

func (l *lexer) sigil(c byte) token {
	start := l.Pos
	l.Pos++
	if l.Pos >= len(l.Src) || !char.NameStart(l.Src[l.Pos]) {
		l.Fail(start, l.Pos, lang.Quote(l.Src, start, l.Pos)+" needs a name")
		return token{Kind: tIllegal, Start: start, End: l.Pos}
	}
	l.Pos = lang.ScanQualifiedName(l.Src, l.Pos)
	name := l.Src[start:l.Pos]
	if c == char.At {
		_, known := formats[name]
		return l.Emit(tFormat, start, lang.Function, builtinIf(known))
	}
	_, known := variables[name]
	return l.Emit(tVar, start, lang.Variable, builtinIf(known))
}

func builtinIf(known bool) lang.Modifier {
	if known {
		return lang.Builtin
	}
	return 0
}

func (l *lexer) ident() token {
	start := l.Pos
	l.Pos = lang.ScanQualifiedName(l.Src, start)
	name := l.Src[start:l.Pos]
	if k, ok := keywords[name]; ok {
		return l.Emit(k, start, lang.Keyword, 0)
	}
	if literals[name] {
		return l.Emit(tIdent, start, lang.Keyword, 0)
	}
	_, known := functions[name]
	return l.Emit(tIdent, start, lang.Function, builtinIf(known))
}
