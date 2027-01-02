package manpage

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/scan"
)

func validName(name string) bool {
	return name != "" && (char.Alnum(name[0]) || name[0] == char.Underscore) && scan.All(name[1:], func(c byte) bool {
		return char.Alnum(c) || strings.IndexByte("._+-", c) >= 0
	})
}

func isBareWord(word string) bool {
	last := len(word) - 1
	return last > 0 && char.Lower(word[0]) && char.LowerOrDigit(word[last]) && scan.All(word[1:last], func(c byte) bool {
		return char.LowerOrDigit(c) || c == char.Underscore || c == char.Minus
	})
}

func splitReference(word string) (string, bool) {
	name, rest, opened := strings.Cut(word, "(")
	section, closed := strings.CutSuffix(rest, ")")
	if !opened || !closed || name == "" || strings.IndexByte(name, char.RightParen) >= 0 || !manSection(section) {
		return word, false
	}
	return name, true
}

func manSection(s string) bool { return s != "" && char.Digit(s[0]) && scan.All(s[1:], char.Letter) }

func optionName(part string) string {
	dashes := len(part) - len(strings.TrimPrefix(strings.TrimPrefix(part, "-"), "-"))
	if dashes == 0 || len(part) == dashes || !optionStart(part[dashes]) {
		return ""
	}
	return part[:dashes+1+scan.While(part[dashes+1:], optionChar)]
}

func optionStart(c byte) bool {
	return char.Alnum(c) || c == char.Question || c == char.Hash || c == char.At
}

func optionChar(c byte) bool { return char.Alnum(c) || c == char.Underscore || c == char.Minus }
