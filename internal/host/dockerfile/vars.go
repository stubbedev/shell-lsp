package dockerfile

import (
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type VarRef struct {
	Name string
	Span Span
}

func nameEnd(s string, i int) int {
	if i >= len(s) || !char.NameStart(s[i]) {
		return i
	}
	for i < len(s) && char.NameChar(s[i]) {
		i++
	}
	return i
}

func paramEnd(s string, i int, braced bool) int {
	switch {
	case i >= len(s) || !char.Digit(s[i]):
		return nameEnd(s, i)
	case !braced:
		return i + 1
	}
	for i < len(s) && char.Digit(s[i]) {
		i++
	}
	return i
}

func (f *File) References(w Word) []VarRef {
	if f.Text[w.Span.Start:w.Span.End] == w.Text {
		return substitutions(w.Text, w.Span.Start, f.Escape)
	}
	refs := substitutions(w.Text, 0, f.Escape)
	for i := range refs {
		refs[i].Span = w.Span
	}
	return refs
}

func substitutions(s string, base int, escape byte) []VarRef {
	v := varScanner{text: s, base: base, escape: escape}
	v.scan(0, len(s))
	return v.out
}

type varScanner struct {
	text    string
	base    int
	escape  byte
	out     []VarRef
	closers map[int]int
}

func (v *varScanner) scan(from, to int) {
	var quote byte
	for i := from; i < to; i++ {
		c := v.text[i]
		switch {
		case c == v.escape && quote != char.SingleQuote && i+1 < to:
			i++
		case c == char.SingleQuote && quote != char.DoubleQuote:
			quote = toggle(quote, char.SingleQuote)
		case c == char.DoubleQuote && quote != char.SingleQuote:
			quote = toggle(quote, char.DoubleQuote)
		case c == char.Dollar && quote != char.SingleQuote && i+1 < to:
			i = v.substitution(i+1, to) - 1
		}
	}
}

func toggle(quote, q byte) byte {
	if quote == q {
		return 0
	}
	return q
}

func (v *varScanner) refer(start, end int) {
	v.out = append(v.out, VarRef{Name: v.text[start:end], Span: Span{Start: v.base + start, End: v.base + end}})
}

func (v *varScanner) substitution(start, to int) int {
	braced := v.text[start] == char.LeftBrace
	if braced {
		start++
	}
	end := paramEnd(v.text[:to], start, braced)
	if end == start {
		return start
	}
	v.refer(start, end)
	if !braced {
		return end
	}
	if end < to && v.text[end] == char.RightBrace {
		return end + 1
	}
	after := min(v.afterCloser(start-1), to)
	v.scan(end, after-1)
	return after
}

// afterCloser pairs the braces of the rest of the text when the first of them
// is asked about: an expansion nests, and each level would read it again.
func (v *varScanner) afterCloser(brace int) int {
	if v.closers == nil {
		v.closers = map[int]int{}
		var open []int
		for i := brace; i < len(v.text); i++ {
			switch c := v.text[i]; {
			case c == v.escape:
				i++
			case c == char.LeftBrace:
				open = append(open, i)
			case c == char.RightBrace && len(open) > 0:
				v.closers[open[len(open)-1]] = i + 1
				open = open[:len(open)-1]
			}
		}
	}
	if after, closed := v.closers[brace]; closed {
		return after
	}
	return len(v.text)
}
