package format

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/stubbedev/shell-lsp/internal/host/hcl/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const indentWidth = 2

type token struct {
	kind   syntax.Kind
	text   string
	spaces int
}

type cells []*token

type line struct {
	lead    cells
	assign  cells
	comment cells
}

var nothing = &token{kind: syntax.TokEOF}

func Format(src string) (string, error) {
	f := syntax.Parse(src)
	if len(f.Errors) > 0 {
		return "", fmt.Errorf("formatting HCL: %w", errors.New(position(src, f.Errors[0])))
	}
	toks := make([]*token, 0, len(f.Tokens))
	for _, t := range f.Tokens {
		if t.Kind != syntax.TokEOF {
			toks = append(toks, &token{kind: t.Kind, text: t.Text(src)})
		}
	}
	lines := split(toks)
	indent(lines)
	space(lines)
	align(lines)
	var sb strings.Builder
	sb.Grow(len(src))
	for _, t := range toks {
		sb.WriteString(strings.Repeat(" ", t.spaces))
		sb.WriteString(t.text)
	}
	return sb.String(), nil
}

func position(src string, e syntax.Error) string {
	before := src[:e.Span.Start]
	return fmt.Sprintf("line %d, column %d: %s", strings.Count(before, "\n")+1, len([]rune(before[strings.LastIndexByte(before, char.Newline)+1:]))+1, e.Message)
}

func endsLine(t *token) bool {
	return t.kind == syntax.TokNewline || t.kind == syntax.TokComment && strings.HasSuffix(t.text, "\n")
}

func split(toks []*token) []line {
	var out []line
	start := 0
	for i, t := range toks {
		if endsLine(t) {
			out = append(out, line{lead: toks[start : i+1]})
			start = i + 1
		}
	}
	if start < len(toks) {
		out = append(out, line{lead: toks[start:]})
	}
	for i := range out {
		l := &out[i]
		if n := len(l.lead); n > 1 && l.lead[n-1].kind == syntax.TokComment {
			l.lead, l.comment = l.lead[:n-1], l.lead[n-1:]
		}
		for at, t := range l.lead {
			if at == 0 || t.kind != syntax.TokEqual {
				continue
			}
			if balance(l.lead[at:]) == 0 {
				l.lead, l.assign = l.lead[:at], l.lead[at:]
			}
			break
		}
	}
	return out
}

func bracketChange(t *token) int {
	switch t.kind {
	case syntax.TokOBrace, syntax.TokOBrack, syntax.TokOParen, syntax.TokTemplateInterp, syntax.TokTemplateControl:
		return 1
	case syntax.TokCBrace, syntax.TokCBrack, syntax.TokCParen, syntax.TokTemplateSeqEnd:
		return -1
	default:
		return 0
	}
}

func balance(toks cells) int {
	net := 0
	for _, t := range toks {
		net += bracketChange(t)
		if t.kind == syntax.TokOHeredoc {
			break
		}
	}
	return net
}

func indent(lines []line) {
	var levels []int
	for _, l := range lines {
		if len(l.lead) == 0 {
			continue
		}
		if l.lead[0].kind == syntax.TokNewline {
			l.lead[0].spaces = 0
			continue
		}
		net := balance(l.lead) + balance(l.assign)
		if net > 0 {
			l.lead[0].spaces = indentWidth * len(levels)
			levels = append(levels, net)
			continue
		}
		for closed := -net; closed > 0 && len(levels) > 0; {
			top := &levels[len(levels)-1]
			if closed < *top {
				*top -= closed
				break
			}
			closed -= *top
			levels = levels[:len(levels)-1]
		}
		l.lead[0].spaces = indentWidth * len(levels)
	}
}

func space(lines []line) {
	for _, l := range lines {
		spaceCells(l.lead)
		if len(l.assign) > 0 {
			l.assign[0].spaces = 1
			spaceCells(l.assign)
		}
	}
}

func spaceCells(c cells) {
	for i, subject := range c[:max(len(c)-1, 0)] {
		before := nothing
		if i > 0 {
			before = c[i-1]
		}
		after := c[i+1]
		after.spaces = 0
		if spaced(subject, before, after) {
			after.spaces = 1
		}
	}
}

func templateText(k syntax.Kind) bool {
	switch k {
	case syntax.TokQuotedLit, syntax.TokStringLit:
		return true
	default:
		return false
	}
}

func negationContext(k syntax.Kind) bool {
	switch k {
	case syntax.TokEOF, syntax.TokOParen, syntax.TokOBrace, syntax.TokOBrack, syntax.TokEqual, syntax.TokColon, syntax.TokComma, syntax.TokQuestion,
		syntax.TokPlus, syntax.TokStar, syntax.TokSlash, syntax.TokPercent, syntax.TokMinus,
		syntax.TokEqualOp, syntax.TokNotEqual, syntax.TokGreater, syntax.TokGreaterEq, syntax.TokLess, syntax.TokLessEq,
		syntax.TokAnd, syntax.TokOr, syntax.TokBang:
		return true
	default:
		return false
	}
}

func spaced(subject, before, after *token) bool {
	s, a := subject.kind, after.kind
	switch {
	case a == syntax.TokNewline || a == syntax.TokEOF:
		return false
	case s == syntax.TokIdent && a == syntax.TokOParen:
		return false
	case s == syntax.TokIdent && a == syntax.TokDoubleColon, s == syntax.TokDoubleColon && a == syntax.TokIdent:
		return false
	case s == syntax.TokDot || a == syntax.TokDot:
		return false
	case a == syntax.TokComma || a == syntax.TokEllipsis:
		return false
	case s == syntax.TokComma:
		return true
	case templateText(s) || s == syntax.TokOQuote || s == syntax.TokOHeredoc || templateText(a) || a == syntax.TokCQuote || a == syntax.TokCHeredoc:
		return false
	case s == syntax.TokIdent && subject.text == "in" && a == syntax.TokOBrack:
		return true
	case a == syntax.TokOBrack && (s == syntax.TokIdent || s == syntax.TokNumber || bracketChange(subject) < 0):
		return false
	case s == syntax.TokMinus:
		return !negationContext(before.kind)
	case s == syntax.TokBang:
		return false
	case s == syntax.TokOBrace && a == syntax.TokCBrace:
		return false
	case s == syntax.TokOBrace || a == syntax.TokCBrace:
		return true
	case (s == syntax.TokTemplateInterp || s == syntax.TokTemplateControl) && a == syntax.TokOBrace:
		return true
	case s == syntax.TokCBrace && a == syntax.TokTemplateSeqEnd:
		return true
	case s == syntax.TokTemplateSeqEnd && (a == syntax.TokTemplateInterp || a == syntax.TokTemplateControl):
		return false
	case bracketChange(subject) > 0 || bracketChange(after) < 0:
		return false
	default:
		return true
	}
}

func width(c cells) int {
	n := 0
	for _, t := range c {
		n += t.spaces
		for _, r := range t.text {
			if !unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Me, r) && r != '‍' {
				n++
			}
		}
	}
	return n
}

func align(lines []line) {
	alignRuns(lines, func(l line) cells { return l.assign }, func(l line) int { return width(l.lead) })
	alignRuns(lines, func(l line) cells { return l.comment }, func(l line) int { return width(l.lead) + width(l.assign) })
}

func alignRuns(lines []line, cell func(line) cells, columns func(line) int) {
	start := -1
	for i := 0; i <= len(lines); i++ {
		if i < len(lines) && len(cell(lines[i])) > 0 {
			if start < 0 {
				start = i
			}
			continue
		}
		if start < 0 {
			continue
		}
		widest := 0
		for _, l := range lines[start:i] {
			widest = max(widest, columns(l))
		}
		for _, l := range lines[start:i] {
			cell(l)[0].spaces = widest - columns(l) + 1
		}
		start = -1
	}
}
