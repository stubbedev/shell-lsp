package parser

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const explicitQualifierPrefix = "(#q"

func GlobQualifiers(w *syntax.Word, bare bool) int {
	end := len(w.Parts)
	if start := GroupStart(w.Parts); bare && start >= 0 && bareQualifier(w.Parts[start:]) {
		end = start
	}
	for {
		start := GroupStart(w.Parts[:end])
		if start < 0 || !litEdge(w.Parts[start], strings.HasPrefix, explicitQualifierPrefix) {
			return end
		}
		end = start
	}
}

// GroupStart returns the index of the part which opens the zsh group that the
// last of parts closes, like the (N) in *(N), or -1 if it closes none. A group
// with quotes or expansions in it, like (e:'cmd':), takes several parts.
func GroupStart(parts []syntax.WordPart) int {
	if len(parts) == 0 || !litEdge(parts[len(parts)-1], strings.HasSuffix, ")") {
		return -1
	}
	depth := 0
	for i, part := range slices.Backward(parts) {
		if lit, ok := part.(*syntax.Lit); ok {
			depth += unopenedParens(lit.Value)
		}
		if depth <= 0 {
			if depth < 0 || !litEdge(part, strings.HasPrefix, "(") {
				return -1
			}
			return i
		}
	}
	return -1
}

// litEdge reports whether part is a literal with the text at the edge which has
// looks at.
func litEdge(part syntax.WordPart, has func(s, edge string) bool, text string) bool {
	lit, ok := part.(*syntax.Lit)
	return ok && has(lit.Value, text)
}

func unopenedParens(text string) int {
	count := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case char.Backslash:
			i++
		case char.LeftParen:
			count--
		case char.RightParen:
			count++
		}
	}
	return count
}

func bareQualifier(group []syntax.WordPart) bool {
	for i, part := range group {
		lit, ok := part.(*syntax.Lit)
		if !ok {
			continue
		}
		text := lit.Value
		if i == 0 {
			text = text[1:]
		}
		if i == len(group)-1 {
			text = text[:len(text)-1]
		}
		if !QualifierText(text) {
			return false
		}
	}
	return true
}

func QualifierText(text string) bool {
	var quote byte
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case quote == char.SingleQuote:
			if c == quote {
				quote = 0
			}
		case c == char.Backslash:
			i++
		case quote == char.DoubleQuote:
			if c == quote {
				quote = 0
			}
		case c == char.SingleQuote || c == char.DoubleQuote:
			quote = c
		case c == char.VerticalBar || c == char.LeftParen || c == char.Tilde:
			return false
		}
	}
	return quote == 0
}

func HasGlob(parts []syntax.WordPart, wildcards bool) bool {
	sawOpen := false
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.ExtGlob:
			return wildcards
		case *syntax.Lit:
			var found bool
			if found, sawOpen = literalGlob(p.Value, wildcards, sawOpen); found {
				return true
			}
		}
	}
	return false
}

func HasLiteralGlob(parts []syntax.WordPart) bool {
	for _, part := range parts {
		switch p := part.(type) {
		case *syntax.ExtGlob:
			return true
		case *syntax.Lit:
			if found, _ := literalGlob(p.Value, true, false); found {
				return true
			}
		}
	}
	return false
}

func literalGlob(value string, wildcards, sawOpen bool) (found, open bool) {
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case char.Backslash:
			i++
		case char.Asterisk, char.Question:
			if wildcards {
				return true, sawOpen
			}
		case char.LeftBracket:
			sawOpen = true
		case char.RightBracket:
			if sawOpen {
				return true, sawOpen
			}
		}
	}
	return false, sawOpen
}
