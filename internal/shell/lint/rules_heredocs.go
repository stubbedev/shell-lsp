package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var heredocsFamily = family{
	codes: map[finding.Code]rule.Spec{
		1039: {Severity: finding.SeverityError, Summary: "An indented terminator does not end the here-document."},
		1040: {Severity: finding.SeverityError, Summary: "A terminator indented with spaces does not end a <<- here-document, which strips only tabs."},
		1118: {Severity: finding.SeverityError, Summary: "A here-document terminator followed by whitespace does not end the here-document."},
		1119: {Severity: finding.SeverityError, Summary: "A here-document terminator followed by ) does not end the here-document."},
		1120: {Severity: finding.SeverityError, Summary: "A here-document terminator followed by a comment does not end the here-document."},
		1121: {Severity: finding.SeverityError, Summary: "A here-document terminator followed by an operator does not end the here-document."},
		1122: {Severity: finding.SeverityError, Summary: "A here-document terminator followed by more text does not end the here-document."},
	},
	finish: []func(*pass){checkHeredocEnds},
}

var endTokenCodes = map[parser.EndTokenMistake]finding.Code{
	parser.TrailingWhitespace: 1118,
	parser.ClosingParenthesis: 1119,
	parser.TrailingComment:    1120,
	parser.TrailingOperator:   1121,
	parser.TrailingText:       1122,
}

func checkHeredocEnds(p *pass) {
	for _, h := range p.tree.Heredocs {
		token := strings.TrimLeft(h.Delimiter, " \t")
		start := h.Body.Start
		for line := range strings.Lines(p.spanText(h.Body)) {
			line = strings.TrimSuffix(line, "\n")
			p.indentedHeredocEnd(h, token, start, line)
			p.nearMissHeredocEnd(h, start, line)
			start += len(line) + 1
		}
	}
}

func (r *reporter) indentedHeredocEnd(h parser.Heredoc, token string, start int, line string) {
	content := strings.TrimLeft(line, " \t")
	indent := line[:len(line)-len(content)]
	if indent == "" || strings.TrimRight(content, " \t\r") != token {
		return
	}
	at := textspan.Span{Start: start, End: start + len(line)}
	switch {
	case h.Strip == parser.StripNone:
		r.report(1039, at, "This line is not the end of the here-document because "+h.Delimiter+" is indented; remove the indentation, or use <<- and indent with tabs only.")
	case h.Strip == parser.StripTabs && strings.Contains(indent, " "):
		r.report(1040, at, "This line is not the end of the here-document because <<- strips only leading tabs, not spaces; indent "+h.Delimiter+" with tabs.")
	}
}

func (r *reporter) nearMissHeredocEnd(h parser.Heredoc, start int, line string) {
	indent := 0
	switch h.Strip {
	case parser.StripTabs:
		indent = len(line) - len(strings.TrimLeft(line, "\t"))
	case parser.StripBlanks:
		indent = len(line) - len(strings.TrimLeft(line, " \t"))
	case parser.StripNone:
	}
	mistake, at, ok := parser.NearMissEndToken(line[indent:], h.Delimiter)
	if !ok {
		return
	}
	span := textspan.Span{Start: start + indent + at, End: start + len(line)}
	r.report(endTokenCodes[mistake], span, "This line does not end the here-document: "+h.Delimiter+" "+mistake.String()+". The end token must stand alone on its line.")
}
