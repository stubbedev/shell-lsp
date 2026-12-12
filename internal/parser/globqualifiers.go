package parser

import (
	"strings"

	"github.com/stubbedev/shell-lsp/third_party/mvdan-sh/syntax"
)

const explicitQualifierPrefix = "(#q"

func GlobQualifiers(w *syntax.Word, bare bool) int {
	start := len(w.Parts)
	if bare && start > 0 && bareQualifier(w.Parts[start-1]) {
		start--
	}
	for start > 0 && explicitQualifier(w.Parts[start-1]) {
		start--
	}
	return start
}

func group(part syntax.WordPart) (string, bool) {
	lit, ok := part.(*syntax.Lit)
	if !ok || len(lit.Value) < 2 || lit.Value[0] != '(' || lit.Value[len(lit.Value)-1] != ')' {
		return "", false
	}
	return lit.Value, true
}

func explicitQualifier(part syntax.WordPart) bool {
	value, ok := group(part)
	return ok && strings.HasPrefix(value, explicitQualifierPrefix)
}

func bareQualifier(part syntax.WordPart) bool {
	value, ok := group(part)
	return ok && QualifierText(value[1:len(value)-1])
}

func QualifierText(text string) bool {
	var quote byte
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case quote == '\'':
			if c == quote {
				quote = 0
			}
		case c == '\\':
			i++
		case quote == '"':
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '|' || c == '(' || c == '~':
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
		case '\\':
			i++
		case '*', '?':
			if wildcards {
				return true, sawOpen
			}
		case '[':
			sawOpen = true
		case ']':
			if sawOpen {
				return true, sawOpen
			}
		}
	}
	return false, sawOpen
}
