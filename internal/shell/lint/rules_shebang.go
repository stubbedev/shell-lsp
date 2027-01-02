package lint

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const byteOrderMark = "\xef\xbb\xbf"

var shebangFamily = family{
	codes: map[finding.Code]rule.Spec{
		1082: {Severity: finding.SeverityError, Summary: "A UTF-8 byte order mark at the start of the file makes the shell misread the first line."},
		1084: {Severity: finding.SeverityError, Summary: "The shebang is written !# instead of #!."},
		1104: {Severity: finding.SeverityError, Summary: "A first line that looks like a shebang is missing its #."},
		1113: {Severity: finding.SeverityError, Summary: "A first line that looks like a shebang is missing its !."},
		1114: {Severity: finding.SeverityError, Summary: "Whitespace before #! keeps the shebang from working."},
		1115: {Severity: finding.SeverityError, Summary: "Whitespace between # and ! keeps the shebang from working."},
		1128: {Severity: finding.SeverityError, Summary: "A shebang that is not on the first line has no effect."},
		2096: {Severity: finding.SeverityError, Summary: "The kernel passes everything after the shebang interpreter as a single argument."},
		2148: {Severity: finding.SeverityError, Summary: "Nothing names the shell the script targets."},
		2187: {Severity: finding.SeverityWarning, Summary: "ash has no specification of its own, so the script is checked as dash."},
		2239: {Severity: finding.SeverityError, Summary: "The shebang interpreter is not an absolute path."},
		2246: {Severity: finding.SeverityError, Summary: "The shebang interpreter ends in a slash, so it names a directory."},
	},
	finish: []func(*pass){checkShebangShape, checkShebang},
}

func checkShebang(p *pass) {
	first, _, _ := strings.Cut(p.text, "\n")
	line := textspan.Span{Start: 0, End: len(first)}
	shebang, ok := dialect.ParseShebang(p.text)
	if !ok {
		if p.dialectGuessed {
			p.report(2148, line, "Nothing names the shell this script targets; add a shebang such as #!/bin/sh or #!/usr/bin/env bash, or a '# shellcheck shell=' directive.")
		}
		return
	}
	interpreter := shebang.Interpreter
	if len(shebang.Arguments) > 1 && !kernelSplitsArguments(shebang) {
		p.report(2096, line, "The kernel passes everything after "+interpreter+" as one argument, so "+strings.Join(shebang.Arguments, " ")+" arrives as a single word; use 'env -S' or set options in the script.")
	}
	if p.settings.shell {
		return
	}
	if strings.HasSuffix(interpreter, "/") {
		p.report(2246, line, "The interpreter "+interpreter+" ends in a slash, so it names a directory rather than a shell.")
	}
	if !strings.HasPrefix(interpreter, "/") {
		p.report(2239, line, "The interpreter "+interpreter+" is not an absolute path, so the kernel cannot run this script directly; use e.g. #!/bin/sh or #!/usr/bin/env "+interpreter+".")
	}
	if name, ok := dialect.Interpreter(p.text); ok && name == "ash" && !p.shellChosen {
		p.report(2187, line, "ash has no specification of its own, so this script is checked as dash; add '# shellcheck shell=dash' to say so explicitly.")
	}
}

func kernelSplitsArguments(shebang dialect.Shebang) bool {
	written, ok := dialect.Invoke(append([]string{shebang.Interpreter}, shebang.Arguments...))
	if !ok {
		return false
	}
	received, ok := dialect.Invoke([]string{shebang.Interpreter, strings.Join(shebang.Arguments, " ")})
	return ok && received.Interpreter == written.Interpreter && slices.Equal(received.Arguments, written.Arguments)
}

func checkShebangShape(p *pass) {
	start := 0
	if strings.HasPrefix(p.text, byteOrderMark) {
		start = len(byteOrderMark)
	}
	if start > 0 || p.normalized.ByteOrderMark {
		p.report(1082, textspan.Span{Start: 0, End: start}, "The file starts with a UTF-8 byte order mark, which makes the shell misread the first line; save the file without it.")
	}
	for first := true; start < len(p.text); first = false {
		end := textline.End(p.text, start)
		line := p.text[start:end]
		if p.checkShebangLine(start, line, first) {
			if !first {
				p.report(1128, textspan.Span{Start: start, End: end}, "The shebang only works on the very first line of the file; move it there and remove what comes before it.")
			}
			return
		}
		if trimmed := strings.TrimLeft(line, " \t\r"); trimmed != "" && trimmed[0] != char.Hash {
			return
		}
		start = end + 1
	}
}

func (r *reporter) checkShebangLine(start int, line string, first bool) bool {
	indent := len(line) - len(strings.TrimLeft(line, " \t"))
	rest := line[indent:]
	switch {
	case strings.HasPrefix(rest, "#"):
		gap := len(rest) - 1 - len(strings.TrimLeft(rest[1:], " \t"))
		switch after := rest[1+gap:]; {
		case strings.HasPrefix(after, "!"):
			if indent > 0 {
				r.report(1114, textspan.Span{Start: start, End: start + indent}, "Remove the whitespace before #!; the shebang must start at the beginning of the line.",
					finding.ReviewFix("Remove the whitespace before #!", textedit.Edit{Start: start, End: start + indent}))
			}
			if gap > 0 {
				r.report(1115, textspan.Span{Start: start + indent + 1, End: start + indent + 1 + gap}, "Remove the whitespace between # and !; the shebang must start with #! exactly.",
					finding.ReviewFix("Remove the whitespace between # and !", textedit.Edit{Start: start + indent + 1, End: start + indent + 1 + gap}))
			}
			return true
		case first && indent == 0 && strings.HasPrefix(after, "/"):
			r.report(1113, textspan.Span{Start: start + 1, End: start + 1 + gap}, "This looks like a shebang missing its !; write #!"+strings.TrimSpace(after)+".",
				finding.ReviewFix("Add the !", textedit.Edit{Start: start + 1, End: start + 1 + gap, NewText: "!"}))
			return true
		}
	case indent == 0 && strings.HasPrefix(rest, "!#"):
		r.report(1084, textspan.Span{Start: start, End: start + 2}, "The shebang is written !# instead of #!; swap the two characters.",
			finding.ReviewFix("Swap !# to #!", textedit.Edit{Start: start, End: start + 2, NewText: "#!"}))
		return true
	case indent == 0 && strings.HasPrefix(rest, "!") && strings.HasPrefix(strings.TrimLeft(rest[1:], " \t"), "/"):
		r.report(1104, textspan.Span{Start: start, End: start + 1}, "This looks like a shebang missing its #; start the line with #!.")
		return true
	}
	return false
}
