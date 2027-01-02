package lint

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var argumentsFamily = family{
	codes: map[finding.Code]rule.Spec{
		2035: {Severity: finding.SeverityInfo, Bug: true, Summary: "A file matched by a glob may start with a dash and be read as an option."},
		2101: {Severity: finding.SeverityWarning, Summary: "A character class like [:digit:] is not inside a second pair of brackets."},
		2102: {Severity: finding.SeverityInfo, Bug: true, Summary: "A bracket expression lists the same character twice, which suggests it was meant to match numbers."},
		2162: {Severity: finding.SeverityInfo, Bug: true, Summary: "read without -r treats backslashes as escapes and drops them."},
		2336: {Severity: finding.SeverityWarning, Summary: "cp -r is implementation-defined for special files."},
	},
	nodes: []nodeRule{
		onNode(checkLeadingGlobArguments),
		onNode(checkBracketGlobs),
		onNode(checkReadWithoutRaw),
		onNode(checkRecursiveCopy),
	},
}

var optionTerminators = setOf("--", ":::", "::::")

var outputCommands = setOf("echo", "printf", "print")

func (sc *script) namesTestedVariable(call *syntax.CallExpr, w *syntax.Word) bool {
	previous, ok := previousArgument(call, w)
	if !ok || previous.Lit() != "-v" {
		return false
	}
	command, ok := sc.resolved(call)
	return ok && command.name == "["
}

func previousArgument(call *syntax.CallExpr, w *syntax.Word) (*syntax.Word, bool) {
	i, found := slices.BinarySearchFunc(call.Args, w.Pos().Offset(), func(arg *syntax.Word, offset uint) int {
		return cmp.Compare(arg.Pos().Offset(), offset)
	})
	if !found || i == 0 || call.Args[i] != w {
		return nil, false
	}
	return call.Args[i-1], true
}

func checkLeadingGlobArguments(p *pass, call *syntax.CallExpr) {
	command, ok := p.resolved(call)
	if !ok || command.name == "[" || outputCommands[path.Base(command.name)] || p.optionsAt(call).Noglob {
		return
	}
	for _, arg := range command.args {
		if lit, _ := parser.Literal(arg); optionTerminators[lit] {
			return
		}
		first, ok := arg.Parts[0].(*syntax.Lit)
		if !ok || (!strings.HasPrefix(first.Value, "*") && !strings.HasPrefix(first.Value, "?")) {
			continue
		}
		if span, ok := p.span(arg); ok {
			text := p.spanText(span)
			p.report(2035, textspan.Span{Start: span.Start, End: span.Start + 1}, "A file matched by "+text+" may start with a dash and be read as an option; use ./"+text+" or put -- before it.")
		}
	}
}

func checkBracketGlobs(p *pass, w *syntax.Word) {
	if !p.expandsGlobs(w) {
		return
	}
	for _, part := range w.Parts[:parser.GlobQualifiers(w, true)] {
		lit, ok := part.(*syntax.Lit)
		if !ok {
			continue
		}
		start := parser.Offset(lit.Pos())
		for _, b := range bracketExpressions(lit.Value) {
			p.checkBracketExpression(lit.Value[b.start+1:b.end], textspan.Span{Start: start + b.start, End: start + b.end + 1})
		}
	}
}

func (r *reporter) checkBracketExpression(content string, span textspan.Span) {
	inner := content
	if strings.HasPrefix(inner, "!") || strings.HasPrefix(inner, "^") {
		inner = inner[1:]
	}
	if len(inner) > 1 && strings.HasPrefix(inner, ":") && strings.HasSuffix(inner, ":") {
		r.report(2101, span, "A character class needs double brackets: [["+inner+"]] instead of ["+inner+"].")
		return
	}
	if strings.Contains(inner, "[") {
		return
	}
	chars := strings.ReplaceAll(unescapeGlob(inner), "-", "")
	for i := range len(chars) {
		if strings.IndexByte(chars[i+1:], chars[i]) >= 0 {
			r.report(2102, span, "A bracket expression matches single characters, so "+string(chars[i])+" is listed twice in ["+content+"]; ranges like [10-15] do not match numbers.")
			return
		}
	}
}

func unescapeGlob(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == char.Backslash && i+1 < len(s) {
			i++
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

type bracketRange struct{ start, end int }

func bracketExpressions(s string) []bracketRange {
	var out []bracketRange
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case char.Backslash:
			i++
		case char.LeftBracket:
			if end := bracketEnd(s, i); end > 0 {
				out = append(out, bracketRange{start: i, end: end})
				i = end
			}
		}
	}
	return out
}

func bracketEnd(s string, open int) int {
	i := open + 1
	if i < len(s) && (s[i] == char.Bang || s[i] == char.Caret) {
		i++
	}
	if i < len(s) && s[i] == char.RightBracket {
		i++
	}
	for ; i < len(s); i++ {
		switch s[i] {
		case char.Backslash:
			i++
		case char.LeftBracket:
			if i+1 < len(s) && (s[i+1] == char.Colon || s[i+1] == char.Dot || s[i+1] == char.Equals) {
				if close := strings.Index(s[i+2:], string(s[i+1])+"]"); close >= 0 {
					i += close + 3
				}
			}
		case char.RightBracket:
			return i
		}
	}
	return -1
}

func (sc *script) expandsGlobs(w *syntax.Word) bool {
	switch owner := sc.parent().(type) {
	case *syntax.CallExpr:
		command, ok := sc.resolved(owner)
		if ok && (command.name == "tr" || command.name == "read") {
			return false
		}
		return !sc.namesTestedVariable(owner, w)
	case *syntax.UnaryTest:
		return owner.Op != syntax.TsVarSet
	case *syntax.BinaryTest:
		return testOperators[owner.Op.String()].kind != arithmeticTest
	case *syntax.Redirect:
		return owner.Word == w
	case *syntax.ParamExp:
		return false
	}
	return true
}

func checkReadWithoutRaw(p *pass, call *syntax.CallExpr) {
	command, ok := p.resolved(call)
	if !ok || command.name != "read" {
		return
	}
	args := command.args
	flags := parseOptions("read", args)
	if !flags.Complete || flags.Has("-r") || pollsInput(args) || p.readsWithoutEscapes(flags) {
		return
	}
	if span, ok := p.span(command.word); ok {
		p.report(2162, span, "read without -r treats backslashes as escapes and drops them; use read -r unless that is intended.",
			finding.ReviewFix("Add -r", textedit.Edit{Start: span.End, End: span.End, NewText: " -r"}))
	}
}

var dialectUnescapedReads = map[dialect.Dialect][]string{dialect.Zsh: {"-q", "-k", "-z", "-e", "-c", "-l"}}

func (sc *script) readsWithoutEscapes(flags options) bool {
	return flags.Has(dialectUnescapedReads[sc.dialect]...)
}

func pollsInput(args []*syntax.Word) bool {
	polls := false
	for i := 0; i < len(args); i++ {
		lit, ok := parser.Literal(args[i])
		if !ok || !strings.HasPrefix(lit, "-") || lit == "-" {
			continue
		}
		if lit == "--" {
			break
		}
		for j := 1; j < len(lit); j++ {
			switch {
			case strings.IndexByte("sre", lit[j]) >= 0:
				continue
			case strings.IndexByte("unNipat", lit[j]) < 0:
				return false
			}
			value := lit[j+1:]
			if value == "" {
				i++
				if i >= len(args) {
					return false
				}
				value, _ = parser.Literal(args[i])
			}
			if lit[j] == 't' {
				if value != "0" {
					return false
				}
				polls = true
			}
			break
		}
	}
	return polls
}

func checkRecursiveCopy(p *pass, call *syntax.CallExpr) {
	command, ok := p.resolved(call)
	if !ok || command.name != "cp" {
		return
	}
	for _, arg := range command.args {
		lit, ok := parser.Literal(arg)
		if !ok || lit == "--" {
			return
		}
		if !strings.HasPrefix(lit, "-") || strings.HasPrefix(lit, "--") || !strings.Contains(lit, "r") {
			continue
		}
		span, ok := p.span(arg)
		if !ok {
			return
		}
		at := span.Start + strings.IndexByte(p.spanText(span), 'r')
		p.report(2336, span, "cp -r is implementation-defined for special files; use the portable -R.", finding.SafeFix("Replace -r with -R", textedit.Edit{Start: at, End: at + 1, NewText: "R"}))
		return
	}
}
