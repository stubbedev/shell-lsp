package manpage

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type blockKind uint8

const (
	paragraphBlock blockKind = iota
	taggedBlock
	literalBlock
	headingBlock
)

type block struct {
	kind  blockKind
	tag   string
	text  rich
	depth int
}

type section struct {
	name   string
	blocks []block
}

type document struct {
	sections []section
}

func (d document) section(name string) (section, bool) {
	for _, s := range d.sections {
		if strings.EqualFold(s.name, name) {
			return s, true
		}
	}
	return section{}, false
}

var specialChars = map[string]string{
	"em": "—", "en": "–", "hy": "-", "mi": "-", "aq": "'", "dq": "\"", "lq": "“", "rq": "”",
	"oq": "‘", "cq": "’", "bu": "•", "co": "©", "rg": "®", "tm": "™", "de": "°",
	"ga": "`", "aa": "´", "ti": "~", "ha": "^", "rs": "\\", "sl": "/", "ba": "|", "br": "|", "or": "|",
	"at": "@", "sh": "#", "Do": "$", "Eu": "€", "Po": "£", "ct": "¢", "sc": "§", "ps": "¶",
	"dg": "†", "dd": "‡", ">=": "≥", "<=": "≤", "!=": "≠", "+-": "±", "mu": "×",
	"di": "÷", "->": "→", "<-": "←", "<>": "↔", "ua": "↑", "da": "↓", "ss": "ß",
	"Fo": "«", "Fc": "»", "fo": "‹", "fc": "›", "lB": "[", "rB": "]", "lC": "{", "rC": "}",
	"la": "⟨", "ra": "⟩", "pl": "+", "eq": "=", "sq": "□", "ul": "_", "rn": "‾", "bv": "|",
	"a:": "ä", "o:": "ö", "u:": "ü", "A:": "Ä", "O:": "Ö", "U:": "Ü", "e'": "é",
	"e`": "è", "a'": "á", "a`": "à", "o'": "ó", "i'": "í", "n~": "ñ", "c,": "ç",
}

var predefinedStrings = map[string]string{
	"lq": "“", "rq": "”", "R": "®", "Tm": "™", "S": "", "Lq": "“", "Rq": "”",
}

var escapesTakingDelimitedArgument = "XhvwoDlLbZSxR"

type roffState struct {
	strings map[string]string
}

func (st *roffState) inline(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != char.Backslash || i+1 == len(s) {
			out.WriteByte(c)
			continue
		}
		i++
		switch e := s[i]; {
		case e == char.DoubleQuote:
			return strings.TrimRight(out.String(), " \t")
		case e == char.Minus:
			out.WriteByte(char.Minus)
		case e == 'e', e == char.Backslash:
			out.WriteByte(char.Backslash)
		case e == char.Space, e == char.Tilde, e == char.DigitZero:
			out.WriteByte(char.Space)
		case e == 't':
			out.WriteByte(char.Space)
		case e == char.Backtick:
			out.WriteByte(char.Backtick)
		case e == char.SingleQuote:
			out.WriteString("´")
		case e == char.Dot:
			out.WriteByte(char.Dot)
		case strings.IndexByte("&|^,/:%c{}a)!", e) >= 0:
		case e == 'f':
			name, next := escapeName(s, i)
			out.WriteRune(fontNamed(name).marker())
			i = next
		case e == 'F' || e == 'n' || e == 'm' || e == 'M' || e == 'g' || e == 'k' || e == char.Dollar || e == 's':
			i = skipEscapeName(s, i, e == 's')
		case e == char.LeftParen:
			if i+2 < len(s) {
				out.WriteString(special(s[i+1 : i+3]))
				i += 2
			}
		case e == char.LeftBracket:
			end := strings.IndexByte(s[i:], char.RightBracket)
			if end < 0 {
				return out.String()
			}
			out.WriteString(special(s[i+1 : i+end]))
			i += end
		case e == char.Asterisk:
			name, next := escapeName(s, i)
			out.WriteString(st.lookupString(name))
			i = next
		case e == 'N':
			arg, next := delimited(s, i)
			if n, err := strconv.Atoi(arg); err == nil && n > 0 && n < utf8.MaxRune {
				out.WriteRune(literalRune(rune(n)))
			} else {
				out.WriteString(s[i-1 : next+1])
			}
			i = next
		case strings.IndexByte(escapesTakingDelimitedArgument, e) >= 0:
			_, i = delimited(s, i)
		default:
			out.WriteByte(e)
		}
	}
	return out.String()
}

func special(name string) string {
	if c, ok := specialChars[name]; ok {
		return c
	}
	if hex, ok := strings.CutPrefix(name, "u"); ok {
		if n, err := strconv.ParseUint(strings.SplitN(hex, "_", 2)[0], 16, 32); err == nil && n <= unicode.MaxRune {
			return string(literalRune(rune(n)))
		}
	}
	return name
}

func (st *roffState) lookupString(name string) string {
	if v, ok := st.strings[name]; ok {
		return v
	}
	return predefinedStrings[name]
}

func escapeName(s string, at int) (string, int) {
	if at+1 >= len(s) {
		return "", at
	}
	switch s[at+1] {
	case char.LeftParen:
		if at+3 < len(s) {
			return s[at+2 : at+4], at + 3
		}
		return "", len(s) - 1
	case char.LeftBracket:
		end := strings.IndexByte(s[at+1:], char.RightBracket)
		if end < 0 {
			return "", len(s) - 1
		}
		return s[at+2 : at+1+end], at + 1 + end
	}
	return s[at+1 : at+2], at + 1
}

func skipEscapeName(s string, at int, signed bool) int {
	if signed && at+1 < len(s) && (s[at+1] == char.Plus || s[at+1] == char.Minus) {
		at++
	}
	if signed && at+1 < len(s) && char.Digit(s[at+1]) {
		at++
		if at+1 < len(s) && char.Digit(s[at+1]) && s[at] < '4' {
			at++
		}
		return at
	}
	_, next := escapeName(s, at)
	return next
}

func delimited(s string, at int) (string, int) {
	if at+1 >= len(s) {
		return "", at
	}
	delim := s[at+1]
	end := strings.IndexByte(s[at+2:], delim)
	if end < 0 {
		return "", len(s) - 1
	}
	return s[at+2 : at+2+end], at + 2 + end
}

func requestArgs(line string) []string {
	var args []string
	for i := 0; i < len(line); {
		for i < len(line) && (line[i] == char.Space || line[i] == char.Tab) {
			i++
		}
		if i == len(line) {
			break
		}
		if line[i] == char.DoubleQuote {
			var arg strings.Builder
			i++
			for i < len(line) {
				if line[i] == char.DoubleQuote {
					if i+1 < len(line) && line[i+1] == char.DoubleQuote {
						arg.WriteByte(char.DoubleQuote)
						i += 2
						continue
					}
					i++
					break
				}
				arg.WriteByte(line[i])
				i++
			}
			args = append(args, arg.String())
			continue
		}
		start := i
		for i < len(line) && line[i] != char.Space && line[i] != char.Tab {
			if line[i] == char.Backslash && i+1 < len(line) {
				i++
			}
			i++
		}
		args = append(args, line[start:i])
	}
	return args
}

func splitRequest(line string) (string, string) {
	body := strings.TrimLeft(line[1:], " \t")
	if strings.HasPrefix(body, `\"`) {
		return `\"`, ""
	}
	end := strings.IndexAny(body, " \t\\")
	if end < 0 {
		return body, ""
	}
	return body[:end], strings.TrimLeft(body[end:], " \t")
}
