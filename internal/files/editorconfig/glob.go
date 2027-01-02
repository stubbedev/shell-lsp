package editorconfig

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/scan"
)

type numericRange struct {
	low, high int
}

type pattern struct {
	re     *regexp.Regexp
	ranges []numericRange
}

func compilePattern(glob, dir string) (pattern, error) {
	if !strings.Contains(glob, "/") {
		glob = "**/" + glob
	} else {
		glob = strings.TrimPrefix(glob, "/")
	}
	var ranges []numericRange
	body := translate(glob, &ranges)
	prefix := regexp.QuoteMeta(strings.TrimSuffix(dir, "/") + "/")
	re, err := regexp.Compile("^" + prefix + body + "$")
	if err != nil {
		return pattern{}, fmt.Errorf("section glob %q: %w", glob, err)
	}
	return pattern{re: re, ranges: ranges}, nil
}

func (p pattern) matches(path string) bool {
	groups := p.re.FindStringSubmatch(path)
	if groups == nil {
		return false
	}
	for i, r := range p.ranges {
		n, err := strconv.Atoi(groups[i+1])
		if err != nil || n < r.low || n > r.high {
			return false
		}
	}
	return true
}

func translate(glob string, ranges *[]numericRange) string {
	var out strings.Builder
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case char.Backslash:
			if i+1 < len(glob) {
				i++
				out.WriteString(regexp.QuoteMeta(glob[i : i+1]))
				continue
			}
			out.WriteString(`\\`)
		case char.Asterisk:
			if i+1 < len(glob) && glob[i+1] == char.Asterisk {
				i++
				if i+1 < len(glob) && glob[i+1] == char.Slash && (i == 1 || glob[i-2] == char.Slash) {
					i++
					out.WriteString(`(?:.*/)?`)
					continue
				}
				out.WriteString(`.*`)
				continue
			}
			out.WriteString(`[^/]*`)
		case char.Question:
			out.WriteString(`[^/]`)
		case char.LeftBracket:
			class, next, ok := bracket(glob, i)
			if !ok {
				out.WriteString(`\[`)
				continue
			}
			out.WriteString(class)
			i = next
		case char.LeftBrace:
			alternation, next, ok := brace(glob, i, ranges)
			if !ok {
				out.WriteString(`\{`)
				continue
			}
			out.WriteString(alternation)
			i = next
		default:
			out.WriteString(regexp.QuoteMeta(glob[i : i+1]))
		}
	}
	return out.String()
}

func bracket(glob string, open int) (string, int, bool) {
	end := strings.IndexByte(glob[open+1:], char.RightBracket)
	if end < 0 {
		return "", open, false
	}
	content := glob[open+1 : open+1+end]
	if strings.Contains(content, "/") {
		return "", open, false
	}
	negate := strings.HasPrefix(content, "!") || strings.HasPrefix(content, "^")
	if negate {
		content = content[1:]
	}
	var class strings.Builder
	class.WriteByte(char.LeftBracket)
	if negate {
		class.WriteString("^/")
	}
	for i := range len(content) {
		switch content[i] {
		case char.Backslash, char.LeftBracket, char.RightBracket, char.Caret:
			class.WriteByte(char.Backslash)
		}
		class.WriteByte(content[i])
	}
	class.WriteByte(char.RightBracket)
	return class.String(), open + 1 + end, true
}

func brace(glob string, open int, ranges *[]numericRange) (string, int, bool) {
	depth := 0
	for i := open; i < len(glob); i++ {
		switch glob[i] {
		case char.Backslash:
			i++
		case char.LeftBrace:
			depth++
		case char.RightBrace:
			depth--
			if depth == 0 {
				return braceBody(glob[open+1:i], ranges), i, true
			}
		}
	}
	return "", open, false
}

func braceBody(body string, ranges *[]numericRange) string {
	if r, ok := numericBrace(body); ok {
		*ranges = append(*ranges, r)
		return `([+-]?\d+)`
	}
	alternatives := splitTopLevel(body)
	if len(alternatives) == 1 {
		return `\{` + translate(body, ranges) + `\}`
	}
	parts := make([]string, len(alternatives))
	for i, alt := range alternatives {
		parts[i] = translate(alt, ranges)
	}
	return "(?:" + strings.Join(parts, "|") + ")"
}

func numericBrace(body string) (numericRange, bool) {
	first, second, ok := strings.Cut(body, "..")
	if !ok {
		return numericRange{}, false
	}
	low, okLow := braceInteger(first)
	high, okHigh := braceInteger(second)
	if !okLow || !okHigh {
		return numericRange{}, false
	}
	return numericRange{low: min(low, high), high: max(low, high)}, true
}

func braceInteger(s string) (int, bool) {
	digits := s
	if s != "" && (s[0] == char.Plus || s[0] == char.Minus) {
		digits = s[1:]
	}
	if digits == "" || !scan.All(digits, char.Digit) {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func splitTopLevel(body string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case char.Backslash:
			i++
		case char.LeftBrace:
			depth++
		case char.RightBrace:
			depth--
		case char.Comma:
			if depth == 0 {
				parts = append(parts, body[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, body[start:])
}
