package lint

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const codeTruncatingNul = finding.NativeBase + 2010

var escapesFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeTruncatingNul: {Severity: finding.SeverityWarning},
		1001:              {Severity: finding.SeverityInfo, Summary: "A backslash before an ordinary character outside quotes does nothing."},
		1003:              {Severity: finding.SeverityInfo, Bug: true, Summary: "A backslash cannot escape a single quote inside single quotes, so the quote ends the string."},
		1011:              {Severity: finding.SeverityWarning, Summary: "An apostrophe inside single quotes closes the string, leaving the rest outside the quotes."},
		1012:              {Severity: finding.SeverityWarning, Summary: "An escape like \\n or \\t outside quotes is just the letter, not a control character."},
	},
	nodes: []nodeRule{
		onNode(checkUnquotedEscapes),
		onNode(checkSingleQuoteEnding),
		onNode(checkTruncatingNul),
	},
}

const meaningfulEscapes = " \t\n\r|&;<>()\\'\"$`?*@!+[]{}.,~#\u00a0"

var controlEscapes = map[rune]string{
	'n': "`\\n` outside quotes is just the letter n; to embed a line feed, put a literal line break inside quotes.",
	't': "`\\t` outside quotes is just the letter t; to embed a tab, use \"$(printf '\\t')\".",
	'r': "`\\r` outside quotes is just the letter r; to embed a carriage return, use \"$(printf '\\r')\".",
}

func checkUnquotedEscapes(p *pass, lit *syntax.Lit) {
	word, ok := p.enclosingShellWord()
	if !ok {
		return
	}
	span, ok := p.span(lit)
	if !ok {
		return
	}
	aliasEscape := word.Parts[0] == lit && p.isCommandName(word)
	raw := p.spanText(span)
	for i := 0; i+1 < len(raw); i++ {
		if raw[i] != char.Backslash {
			continue
		}
		r, size := utf8.DecodeRuneInString(raw[i+1:])
		escape := textspan.Span{Start: span.Start + i, End: span.Start + i + 1 + size}
		i += size
		switch message, control := controlEscapes[r]; {
		case escape.Start == span.Start && aliasEscape && isAliasEscaped(r):
		case control:
			p.report(1012, escape, message)
		case strings.ContainsRune(meaningfulEscapes, r):
		default:
			p.report(1001, escape, "This backslash does nothing: outside quotes \\"+string(r)+" is just "+string(r)+".",
				finding.SafeFix("Remove the backslash", textedit.Edit{Start: escape.Start, End: escape.Start + 1}))
		}
	}
}

func (sc *script) isCommandName(word *syntax.Word) bool {
	call, ok := sc.ancestor(1).(*syntax.CallExpr)
	return ok && len(call.Args) > 0 && call.Args[0] == word
}

func isAliasEscaped(r rune) bool {
	return char.Alnum(r) || r == char.Underscore || r == char.Colon || r == char.Dot
}

func checkSingleQuoteEnding(p *pass, sq *syntax.SglQuoted) {
	if sq.Dollar || !sq.Right.IsValid() {
		return
	}
	closing := parser.Offset(sq.Right)
	if endsInEscapingBackslash(sq.Value) {
		p.report(1003, textspan.Span{Start: closing - 1, End: closing + 1}, `A backslash does not escape inside single quotes, so this quote ends the string; to embed a single quote write '\'' (close, escaped quote, reopen).`)
		return
	}
	last, _ := utf8.DecodeLastRuneInString(sq.Value)
	if !unicode.IsLetter(last) {
		return
	}
	next, ok := p.nextWordPart(sq).(*syntax.Lit)
	if !ok || parser.Offset(next.ValuePos) != closing+1 {
		return
	}
	if first, _ := utf8.DecodeRuneInString(next.Value); unicode.IsLetter(first) {
		p.report(1011, textspan.Span{Start: closing, End: closing + 1}, "This apostrophe closes the single-quoted string, so "+next.Value+" is outside the quotes; write '\\'' for a literal apostrophe or use double quotes.")
	}
}

func endsInEscapingBackslash(value string) bool {
	trailing := len(value) - len(strings.TrimRight(value, `\`))
	return trailing%2 == 1 && trailing < len(value)
}

func checkTruncatingNul(p *pass, sq *syntax.SglQuoted) {
	if !sq.Dollar || p.dialect == dialect.Zsh {
		return
	}
	start, end, found := parser.ANSICNul(sq.Value)
	if !found {
		return
	}
	body := parser.Offset(sq.Left) + len("$'")
	escape := sq.Value[start:end]
	p.report(codeTruncatingNul, textspan.Span{Start: body + start, End: body + end},
		"A shell string cannot hold a NUL byte, so "+escape+" ends this $'...' string and everything after it is dropped; write NUL bytes with printf '\\0' into a file or pipe instead.")
}

func (sc *script) nextWordPart(part syntax.WordPart) syntax.WordPart {
	word, ok := sc.parent().(*syntax.Word)
	if !ok {
		return nil
	}
	for i, candidate := range word.Parts[:len(word.Parts)-1] {
		if candidate == part {
			return word.Parts[i+1]
		}
	}
	return nil
}
