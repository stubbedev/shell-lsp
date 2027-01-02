package parser

import (
	"fmt"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type EndTokenMistake uint8

const (
	TrailingWhitespace EndTokenMistake = iota + 1
	ClosingParenthesis
	TrailingComment
	TrailingOperator
	TrailingText
)

var endTokenMistakes = map[EndTokenMistake]string{
	TrailingWhitespace: "is followed by whitespace",
	ClosingParenthesis: "is followed by `)`, which belongs on the next line",
	TrailingComment:    "is followed by a comment, which belongs on its own line",
	TrailingOperator:   "is followed by an operator, which belongs on the line with `<<`",
	TrailingText:       "is followed by more text",
}

func (m EndTokenMistake) String() string { return endTokenMistakes[m] }

func NearMissEndToken(line, delimiter string) (EndTokenMistake, int, bool) {
	rest, ok := strings.CutPrefix(line, delimiter)
	if !ok || rest == "" || delimiter == "" {
		return 0, 0, false
	}
	trimmed := strings.TrimLeft(rest, " \t\r")
	at := len(line) - len(trimmed)
	switch {
	case trimmed == "":
		return TrailingWhitespace, len(delimiter), true
	case trimmed[0] == char.RightParen:
		return ClosingParenthesis, at, true
	case trimmed[0] == char.Hash:
		return TrailingComment, at, true
	case strings.IndexByte(";>|&", trimmed[0]) >= 0:
		return TrailingOperator, at, true
	case len(trimmed) < len(rest):
		return TrailingText, at, true
	}
	return 0, 0, false
}

type HeredocStrip uint8

const (
	StripNone HeredocStrip = iota
	StripTabs
	StripBlanks
)

func (s HeredocStrip) String() string {
	switch s {
	case StripNone:
		return "none"
	case StripTabs:
		return "tabs"
	case StripBlanks:
		return "blanks"
	}
	panic(fmt.Sprintf("parser: unknown here-document strip %d", s))
}

func IsHeredoc(op syntax.RedirOperator) bool {
	switch op {
	case syntax.Hdoc, syntax.DashHdoc, syntax.HashHdoc:
		return true
	}
	return false
}

func heredocStrip(op syntax.RedirOperator) HeredocStrip {
	switch op {
	case syntax.DashHdoc:
		return StripTabs
	case syntax.HashHdoc:
		return StripBlanks
	}
	return StripNone
}

type Heredoc struct {
	Delimiter string
	Quoted    bool
	Strip     HeredocStrip
	Span      textspan.Span
	Body      textspan.Span
	Redirect  *syntax.Redirect
}

func HeredocDelimiter(w *syntax.Word) (string, bool) {
	if w == nil {
		return "", false
	}
	quoted := false
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			quoted = quoted || strings.Contains(p.Value, `\`)
		default:
			quoted = true
		}
	}
	delimiter, _ := Literal(w)
	return delimiter, quoted
}
