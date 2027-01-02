package lint

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var charactersFamily = family{
	codes: map[finding.Code]rule.Spec{
		1017: {Severity: finding.SeverityError, Summary: "The file contains a literal carriage return, usually from Windows line endings."},
		1018: {Severity: finding.SeverityError, Summary: "A Unicode space is not a plain space, so the shell does not split words on it."},
		1077: {Severity: finding.SeverityError, Summary: "An acute accent is used where a backtick was meant."},
		1078: {Severity: finding.SeverityWarning, Summary: "A quote that spans several lines closes right before more text, which suggests it is unbalanced."},
		1079: {Severity: finding.SeverityInfo, Bug: true, Summary: "A quote that looks like it opens a new string closes an earlier multi-line one."},
		1083: {Severity: finding.SeverityWarning, Summary: "A brace here is a literal character, not part of an expansion or a block."},
		1087: {Severity: finding.SeverityError, Summary: "$name[ expands the variable and appends a literal bracket instead of indexing the array."},
		1101: {Severity: finding.SeverityError, Summary: "A backslash escapes trailing whitespace instead of the line break, so the command ends there."},
		1109: {Severity: finding.SeverityError, Summary: "An HTML entity copied from a web page is used instead of the character itself."},
		1110: {Severity: finding.SeverityWarning, Summary: "A curly quote is a literal character, not shell quoting."},
		1111: {Severity: finding.SeverityWarning, Summary: "A curly double quote is a literal character inside double quotes or a here-document."},
		1112: {Severity: finding.SeverityWarning, Summary: "A curly single quote is a literal character inside single quotes."},
		1132: {Severity: finding.SeverityWarning, Summary: "An unquoted & inside a word, such as in a URL, sends the command to the background."},
		1135: {Severity: finding.SeverityStyle, Summary: "Closing quotes right after $ only to keep it literal is confusing."},
		1143: {Severity: finding.SeverityError, Summary: "A commented-out line ends a continued command, so the lines below run separately."},
	},
	nodes: []nodeRule{
		onNode(checkUnicodeSpaces),
		onNodes(checkLiteralCharacters, &syntax.Lit{}, &syntax.SglQuoted{}),
		onNodes(checkSuspiciousClosingQuote, &syntax.DblQuoted{}, &syntax.SglQuoted{}, &syntax.CmdSubst{}),
		onNode(checkLiteralBraces),
		onNode(checkUnbracedSubscript),
		onNode(checkBackgroundAmpersand),
		onNode(checkQuotedDollar),
		onNode(checkCommentedContinuation),
	},
	finish: []func(*pass){checkCarriageReturns},
}

const noBreakSpace = ' '

func isUnicodeSpace(r rune) bool {
	return r == noBreakSpace || ' ' <= r && r <= ' ' || r == '​' || r == ' '
}

func checkUnicodeSpaces(p *pass, lit *syntax.Lit) {
	word, ok := p.enclosingShellWord()
	if !ok {
		return
	}
	span, ok := p.span(lit)
	if !ok {
		return
	}
	tokenStart := word.Parts[0] == lit
	for i, r := range p.spanText(span) {
		tokenStart = r == noBreakSpace || tokenStart && isUnicodeSpace(r)
		if !tokenStart {
			continue
		}
		at := span.Start + i
		p.report(1018, textspan.Span{Start: at, End: at + utf8.RuneLen(r)}, "This is a Unicode space, not a plain one, so the shell does not split words here; delete it and type a regular space.")
	}
}

func checkCarriageReturns(p *pass) {
	offsets := p.carriageReturnOffsets()
	if len(offsets) == 0 {
		return
	}
	verbatim := p.verbatimRegions()
	next := 0
	for _, i := range offsets {
		if i > 0 && p.text[i-1] == char.Backslash {
			continue
		}
		for next < len(verbatim) && verbatim[next].End <= i {
			next++
		}
		if next < len(verbatim) && verbatim[next].Start <= i {
			continue
		}
		p.report(1017, textspan.Span{Start: i, End: i + 1}, "Literal carriage return, typically from Windows line endings; convert the file to Unix line endings (for example with dos2unix).")
	}
}

func (sc *script) carriageReturnOffsets() []int {
	raw := strings.IndexByte(sc.text, char.CarriageReturn)
	if raw < 0 {
		return sc.normalized.CarriageReturns
	}
	offsets := slices.Clone(sc.normalized.CarriageReturns)
	for raw >= 0 {
		offsets = append(offsets, raw)
		next := strings.IndexByte(sc.text[raw+1:], char.CarriageReturn)
		if next < 0 {
			break
		}
		raw += next + 1
	}
	slices.Sort(offsets)
	return slices.Compact(offsets)
}

func (sc *script) verbatimRegions() []textspan.Span {
	var out []textspan.Span
	sc.tree.WalkExpanding(sc.tree.File, func(n syntax.Node) bool {
		switch n.(type) {
		case *syntax.SglQuoted, *syntax.DblQuoted:
			if span, ok := sc.span(n); ok {
				out = append(out, span)
			}
			return false
		}
		return true
	})
	for _, h := range sc.tree.Heredocs {
		start := h.Body.Start
		if h.Body.End == h.Body.Start {
			start = textline.Next(sc.text, h.Span.End)
		}
		out = append(out, textspan.Span{Start: start, End: textline.End(sc.text, max(start, h.Body.End))})
	}
	slices.SortFunc(out, func(a, b textspan.Span) int { return a.Start - b.Start })
	return out
}

const (
	batsTest          = "@test"
	acuteAccent       = '\u00b4'
	singleQuoteLike   = "\u2018\u2019"
	doubleQuoteLike   = "\u201c\u201d\u2033\u2036"
	htmlEntityMessage = "This looks like an HTML entity copied from a web page; write the character itself (& > or <) instead."
)

func checkLiteralCharacters(p *pass, n syntax.Node) {
	switch n := n.(type) {
	case *syntax.Lit:
		p.checkLitCharacters(n)
	case *syntax.SglQuoted:
		if span, ok := p.span(n); ok && !n.Dollar {
			p.reportCharacters(1112, span.Start+1, n.Value, singleQuoteLike, "This curly quote is a literal character inside single quotes; if it was meant to end the string, type a plain '.")
		}
	}
}

func (p *pass) checkLitCharacters(lit *syntax.Lit) {
	span, ok := p.span(lit)
	if !ok {
		return
	}
	switch parent := p.parent().(type) {
	case *syntax.DblQuoted:
		p.reportCharacters(1111, span.Start, lit.Value, doubleQuoteLike, "This curly quote is a literal character inside double quotes; if it was meant to end the string, type a plain \".")
	case *syntax.Word:
		if r, ok := p.heredocOf(parent); ok {
			if !p.quotedHeredoc(r) {
				p.reportCharacters(1111, span.Start, lit.Value, doubleQuoteLike, "This curly quote is a literal character in the here-document; type a plain \" if a real quote was intended.")
			}
			return
		}
		p.reportCharacters(1110, span.Start, lit.Value, singleQuoteLike+doubleQuoteLike, "This curly quote is a literal character, not shell quoting; type a plain ' or \" instead.")
		p.reportCharacters(1077, span.Start, lit.Value, string(acuteAccent), "This is an acute accent (´), not a backtick; use $(...) for command substitution.")
		p.checkEscapedTrailingSpace(span)
	}
}

func (sc *script) heredocOf(w *syntax.Word) (*syntax.Redirect, bool) {
	r, ok := sc.ancestor(1).(*syntax.Redirect)
	return r, ok && r.Hdoc == w
}

func (sc *script) quotedHeredoc(r *syntax.Redirect) bool {
	if sc.quotedHeredocs == nil {
		sc.quotedHeredocs = make(map[int]bool, len(sc.tree.Heredocs))
		for _, h := range sc.tree.Heredocs {
			sc.quotedHeredocs[h.Span.Start] = h.Quoted
		}
	}
	return sc.quotedHeredocs[parser.Offset(r.OpPos)]
}

func (r *reporter) reportCharacters(code finding.Code, start int, value, set, message string) {
	if isASCII(value) {
		return
	}
	for i := 0; i < len(value); {
		char, size := utf8.DecodeRuneInString(value[i:])
		if strings.ContainsRune(set, char) {
			r.report(code, textspan.Span{Start: start + i, End: start + i + size}, message)
		}
		i += size
	}
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func (p *pass) checkEscapedTrailingSpace(span textspan.Span) {
	end := span.End
	if end < 2 || p.text[end-1] != char.Space || p.text[end-2] != char.Backslash || escaped(p.text, end-2) {
		return
	}
	rest := strings.TrimLeft(p.text[end:], " \t")
	if rest == "" || rest[0] == char.Newline {
		p.report(1101, textspan.Span{Start: end - 2, End: end}, "This backslash escapes a space instead of the line break, so the command ends here; delete the whitespace after the backslash.")
	}
}

func checkSuspiciousClosingQuote(p *pass, n syntax.Node) {
	var open int
	var continues string
	switch n := n.(type) {
	case *syntax.DblQuoted:
		open, continues = 1, `$"`
		if n.Dollar {
			open = 2
		}
	case *syntax.SglQuoted:
		open, continues = 1, "'"
		if n.Dollar {
			open = 2
		}
	case *syntax.CmdSubst:
		if !n.Backquotes {
			return
		}
		open = 1
	default:
		return
	}
	span, ok := p.span(n)
	if !ok || span.End >= len(p.text) || span.End-span.Start < open+1 {
		return
	}
	if newline := strings.IndexByte(p.text[span.Start+open:span.End-1], char.Newline); newline <= 0 {
		return
	}
	next := p.text[span.End]
	if !char.NameChar(next) && next != char.Percent && strings.IndexByte(continues, next) < 0 {
		return
	}
	if _, single := n.(*syntax.SglQuoted); single && char.Letter(p.text[span.End-2]) && char.Letter(next) {
		return
	}
	p.report(1078, textspan.Span{Start: span.Start, End: span.Start + open}, "This quote spans several lines and is closed right before more text; check that it is closed where you meant.")
	p.report(1079, textspan.Span{Start: span.End - 1, End: span.End}, "This looks like it was meant to open a new quote, but it closes the multi-line one that started earlier.")
}

func checkLiteralBraces(p *pass, w *syntax.Word) {
	if p.dialect == dialect.Zsh {
		return
	}
	switch p.parent().(type) {
	case *syntax.CallExpr, *syntax.Assign, *syntax.WordIter, *syntax.ArrayElem:
	default:
		return
	}
	if !p.hasLiteralBrace(w) || p.onBatsTestLine(w) {
		return
	}
	shape, offsets := braceShape(p, w)
	var open []openBrace
	for i, c := range shape {
		if c == char.RightBrace && len(open) == 0 {
			p.reportLiteralBrace(offsets[i])
			continue
		}
		if c == char.LeftBrace {
			open = append(open, openBrace{at: i})
			continue
		}
		if len(open) == 0 {
			continue
		}
		innermost := &open[len(open)-1]
		switch c {
		case char.Comma:
			innermost.comma = true
		case char.Dot:
			if innermost.dots == 0 && i+1 < len(shape) && shape[i+1] == char.Dot {
				innermost.dots = i
			}
		case char.RightBrace:
			closed := *innermost
			open = open[:len(open)-1]
			if len(open) > 0 && open[len(open)-1].dots == 0 {
				open[len(open)-1].dots = closed.dots
			}
			if !closed.expandsUntil(i) {
				p.reportLiteralBrace(offsets[closed.at])
				p.reportLiteralBrace(offsets[i])
			}
		}
	}
	for _, brace := range open {
		p.reportLiteralBrace(offsets[brace.at])
	}
}

// openBrace is a brace which is not closed yet: whether a comma stands directly
// in it, and where the first `..` after it is, zero for none.
type openBrace struct {
	at    int
	dots  int
	comma bool
}

func (b openBrace) expandsUntil(end int) bool {
	return b.comma || end == b.at+1 || b.dots > b.at+1 && b.dots+len("..") < end
}

func (sc *script) hasLiteralBrace(w *syntax.Word) bool {
	for _, part := range w.Parts {
		lit, ok := part.(*syntax.Lit)
		if ok && (strings.IndexByte(lit.Value, char.LeftBrace) >= 0 || strings.IndexByte(lit.Value, char.RightBrace) >= 0) && !sc.tree.Unexpandable(lit) {
			return true
		}
	}
	return false
}

func (sc *script) literalPart(part syntax.WordPart) (*syntax.Lit, bool) {
	lit, ok := part.(*syntax.Lit)
	return lit, ok && !sc.tree.Unexpandable(lit)
}

func (sc *script) onBatsTestLine(w *syntax.Word) bool {
	start := parser.Offset(w.Pos())
	return strings.HasPrefix(strings.TrimLeft(sc.text[sc.tree.LineStart(start):start], " \t"), batsTest+" ")
}

func (p *pass) reportLiteralBrace(at int) {
	p.report(1083, textspan.Span{Start: at, End: at + 1}, "This "+p.text[at:at+1]+" is a literal character, not part of a brace expansion or block; quote or escape it if that is intended.")
}

func braceShape(p *pass, w *syntax.Word) ([]byte, []int) {
	var shape []byte
	var offsets []int
	for _, part := range w.Parts {
		span, ok := p.span(part)
		if !ok {
			continue
		}
		lit, isLit := p.literalPart(part)
		if !isLit {
			shape, offsets = append(shape, 'x'), append(offsets, span.Start)
			continue
		}
		for i := 0; i < len(lit.Value); i++ {
			c := lit.Value[i]
			if c == char.Backslash && i+1 < len(lit.Value) {
				c = 'x'
				shape, offsets = append(shape, c), append(offsets, span.Start+i)
				i++
				continue
			}
			shape, offsets = append(shape, c), append(offsets, span.Start+i)
		}
	}
	return shape, offsets
}

func checkUnbracedSubscript(p *pass, pe *syntax.ParamExp) {
	if !pe.Short || pe.Param == nil || !parser.IsName(pe.Param.Value) || p.dialect == dialect.Zsh {
		return
	}
	next, ok := nextPart(p.parent(), pe)
	if !ok {
		return
	}
	if lit, ok := next.(*syntax.Lit); !ok || !strings.HasPrefix(lit.Value, "[") {
		return
	}
	span, ok := p.span(pe)
	if !ok {
		return
	}
	name := pe.Param.Value
	p.report(1087, span, "$"+name+"[ expands $"+name+" and appends a literal [; write ${"+name+"[...]} to index the array.")
}

func nextPart(parent syntax.Node, part syntax.WordPart) (syntax.WordPart, bool) {
	var parts []syntax.WordPart
	switch parent := parent.(type) {
	case *syntax.Word:
		parts = parent.Parts
	case *syntax.DblQuoted:
		parts = parent.Parts
	default:
		return nil, false
	}
	next := partIndex(parts, part) + 1
	if next == len(parts) {
		return nil, false
	}
	return parts[next], true
}

func partIndex(parts []syntax.WordPart, part syntax.WordPart) int {
	at := parser.Offset(part.Pos())
	return sort.Search(len(parts), func(i int) bool { return parser.Offset(parts[i].Pos()) >= at })
}

func checkBackgroundAmpersand(p *pass, stmt *syntax.Stmt) {
	if !stmt.Background || !stmt.Semicolon.IsValid() {
		return
	}
	at := parser.Offset(stmt.Semicolon)
	if at+1 >= len(p.text) || p.text[at] != char.Ampersand {
		return
	}
	rest := p.text[at+1:]
	switch {
	case strings.HasPrefix(rest, "amp;"), strings.HasPrefix(rest, "gt;"), strings.HasPrefix(rest, "lt;"):
		p.report(1109, textspan.Span{Start: at, End: at + 1 + strings.IndexByte(rest, char.Semicolon) + 1}, htmlEntityMessage)
	case rest[0] == char.Underscore || char.Letter(rest[0]):
		p.report(1132, textspan.Span{Start: at, End: at + 1}, "This & runs the command in the background and starts a new one; quote the word if the & is part of it, such as in a URL.")
	}
}

func checkQuotedDollar(p *pass, dq *syntax.DblQuoted) {
	if dq.Dollar || len(dq.Parts) == 0 {
		return
	}
	last, ok := dq.Parts[len(dq.Parts)-1].(*syntax.Lit)
	if !ok || !strings.HasSuffix(last.Value, "$") || escaped(last.Value, len(last.Value)-1) {
		return
	}
	next, ok := nextPart(p.parent(), dq)
	if !ok || !startsParameter(next) {
		return
	}
	span, ok := p.span(last)
	if !ok {
		return
	}
	p.report(1135, textspan.Span{Start: span.End - 1, End: span.End}, "Ending the quotes right after $ only to keep it literal is confusing; escape it as \\$ inside the quotes instead.")
}

func startsParameter(part syntax.WordPart) bool {
	if dq, ok := part.(*syntax.DblQuoted); ok && !dq.Dollar && len(dq.Parts) > 0 {
		part = dq.Parts[0]
	}
	lit, ok := part.(*syntax.Lit)
	if !ok || lit.Value == "" {
		return false
	}
	c := lit.Value[0]
	return char.NameChar(c) || strings.IndexByte("@#?!-", c) >= 0
}

func checkCommentedContinuation(p *pass, call *syntax.CallExpr) {
	for i, arg := range call.Args {
		span, ok := p.span(arg)
		if !ok {
			continue
		}
		end := len(p.text)
		if i+1 < len(call.Args) {
			end = parser.Offset(call.Args[i+1].Pos())
		}
		if span.End <= end {
			p.checkContinuedComment(span.End, end)
		}
	}
}

func (p *pass) checkContinuedComment(start, end int) {
	gap := p.text[start:end]
	afterBlanks := strings.TrimLeft(gap, " \t")
	continued, ok := strings.CutPrefix(afterBlanks, "\\\n")
	if !ok || len(afterBlanks) == len(gap) {
		return
	}
	comment := strings.TrimLeft(continued, " \t")
	if !strings.HasPrefix(comment, "#") {
		return
	}
	commentEnd := strings.IndexByte(comment, char.Newline)
	if commentEnd < 1 || comment[commentEnd-1] != char.Backslash {
		return
	}
	at := end - len(comment) + commentEnd
	p.report(1143, textspan.Span{Start: at, End: at}, "This commented-out line ends the continued command: a comment cannot continue a line, so the lines below run as a separate command.")
}
