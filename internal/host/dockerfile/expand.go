package dockerfile

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// maxGrowth bounds how much longer than its text a value may be: each variable
// may double the one before it.
const maxGrowth = 4096

type expander struct {
	text     string
	escape   byte
	env      environment
	at       int
	known    bool
	declared bool
	literal  bool
}

func (f *File) evaluate(text string, env environment) (string, bool) {
	return f.run(&expander{env: env}, text)
}

func (f *File) evaluateDeclared(text string, env environment) (string, bool) {
	return f.run(&expander{env: env, declared: true}, text)
}

func (f *File) unquote(text string) string {
	out, _ := f.run(&expander{literal: true}, text)
	return out
}

func (f *File) run(e *expander, text string) (string, bool) {
	e.text, e.escape, e.known = text, f.Escape, true
	out := e.word(func(byte) bool { return false })
	if len(out) > len(text)+maxGrowth {
		return "", false
	}
	return out, e.known
}

func (e *expander) more() bool { return e.at < len(e.text) }

func (e *expander) word(stop func(byte) bool) string {
	var sb strings.Builder
	for e.more() && !stop(e.text[e.at]) {
		c := e.text[e.at]
		switch c {
		case e.escape:
			e.at++
			if !e.more() {
				sb.WriteByte(c)
				break
			}
			sb.WriteByte(e.text[e.at])
			e.at++
		case char.SingleQuote:
			e.at++
			end := strings.IndexByte(e.text[e.at:], char.SingleQuote)
			if end < 0 {
				sb.WriteString(e.text[e.at:])
				e.at = len(e.text)
				break
			}
			sb.WriteString(e.text[e.at : e.at+end])
			e.at += end + 1
		case char.DoubleQuote:
			e.at++
			sb.WriteString(e.doubleQuoted())
		case char.Dollar:
			sb.WriteString(e.dollar())
		default:
			sb.WriteByte(c)
			e.at++
		}
	}
	return sb.String()
}

func (e *expander) doubleQuoted() string {
	var sb strings.Builder
	for e.more() && e.text[e.at] != char.DoubleQuote {
		c := e.text[e.at]
		switch {
		case c == e.escape && e.at+1 < len(e.text):
			next := e.text[e.at+1]
			if next != char.DoubleQuote && next != char.Dollar && next != e.escape {
				sb.WriteByte(c)
			}
			sb.WriteByte(next)
			e.at += 2
		case c == char.Dollar:
			sb.WriteString(e.dollar())
		default:
			sb.WriteByte(c)
			e.at++
		}
	}
	if e.more() {
		e.at++
	}
	return sb.String()
}

func (e *expander) lookup(name string) (string, bool) {
	b, set := e.env.lookup(name)
	if set && !b.known || !set && e.declared {
		e.known = false
	}
	return b.value, set
}

func (e *expander) dollar() string {
	e.at++
	if !e.more() || e.literal {
		return "$"
	}
	if e.text[e.at] != char.LeftBrace {
		end := paramEnd(e.text, e.at, false)
		if end == e.at {
			return "$"
		}
		value, _ := e.lookup(e.text[e.at:end])
		e.at = end
		return value
	}
	e.at++
	end := paramEnd(e.text, e.at, true)
	if end == e.at {
		e.known = false
		e.skipBraced()
		return ""
	}
	name := e.text[e.at:end]
	e.at = end
	value, set := e.lookup(name)
	if !e.more() {
		e.known = false
		return value
	}
	op := e.text[e.at]
	if op == char.RightBrace {
		e.at++
		return value
	}
	colon := op == char.Colon
	if colon {
		e.at++
		if !e.more() {
			e.known = false
			return value
		}
		op = e.text[e.at]
	}
	if !slices.Contains([]byte("-+?#%/"), op) || colon && !slices.Contains([]byte("-+?"), op) {
		e.known = false
		e.skipBraced()
		return value
	}
	e.at++
	if op == char.Hash || op == char.Percent || op == char.Slash {
		e.known = false
		e.skipBraced()
		return value
	}
	present := set && (!colon || value != "")
	saved := e.known
	arg := e.word(func(c byte) bool { return c == char.RightBrace })
	if e.more() {
		e.at++
	} else {
		e.known = false
	}
	switch op {
	case char.Minus:
		if present {
			e.known = saved
			return value
		}
		return arg
	case char.Plus:
		if present {
			return arg
		}
		e.known = saved
		return ""
	}
	e.known = saved && present
	return value
}

func (e *expander) skipBraced() {
	for depth := 1; e.more() && depth > 0; e.at++ {
		switch e.text[e.at] {
		case char.LeftBrace:
			depth++
		case char.RightBrace:
			depth--
		}
	}
}

func (f *File) Expand(at *Instruction, text string) (string, bool) {
	return f.evaluate(text, f.environmentAt(at))
}

func (f *File) ExpandDeclared(at *Instruction, text string) (string, bool) {
	return f.evaluateDeclared(text, f.environmentAt(at))
}
