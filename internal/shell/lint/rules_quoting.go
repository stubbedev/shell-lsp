package lint

import (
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

var quotingFamily = family{
	codes: map[finding.Code]rule.Spec{
		2006: {Severity: finding.SeverityStyle, Tag: finding.TagDeprecated, Summary: "Backtick command substitution is legacy syntax that nests and escapes poorly."},
		2046: {Severity: finding.SeverityWarning, Summary: "An unquoted command substitution is split into words and expanded as a glob."},
		2048: {Severity: finding.SeverityWarning, Summary: "An unquoted $@ or ${array[@]} joins the elements and splits them again."},
		2068: {Severity: finding.SeverityError, Summary: "An unquoted array expansion splits its elements again."},
		2086: {Severity: finding.SeverityInfo, Bug: true, Summary: "An unquoted expansion is split on whitespace and expanded as a glob."},
		2206: {Severity: finding.SeverityWarning, Summary: "An unquoted expansion is split into words and globbed when building an array."},
		2207: {Severity: finding.SeverityWarning, Summary: "Command output is split on whitespace and globbed when building an array."},
		2223: {Severity: finding.SeverityInfo, Bug: true, Summary: "An unquoted ${var:=default} is globbed on every run."},
		2248: {Severity: finding.SeverityStyle, Optional: rule.OptionalQuoteSafeVariables, Summary: "A variable that holds no spaces or globs today is expanded unquoted."},
	},
	nodes: []nodeRule{
		onNode(checkUnquotedExpansion),
		onNode(checkUnquotedUnparsedExpansion),
		onNode(checkUnquotedSubstitution),
	},
}

var spacelessSpecials = setOf("-", "$", "?", "!", "#")

func (sc *script) quoteFix(span textspan.Span, safety finding.Safety) finding.Fix {
	return finding.Fix{Title: "Double-quote " + snippet(sc.spanText(span)), Safety: safety, Edits: []textedit.Edit{
		{Start: span.Start, End: span.Start, NewText: `"`},
		{Start: span.End, End: span.End, NewText: `"`},
	}}
}

func (sc *script) soleExpansionQuoteFix(w *syntax.Word, span textspan.Span) []finding.Fix {
	switch parser.SolePart(w).(type) {
	case *syntax.ParamExp, *syntax.CmdSubst:
		return []finding.Fix{sc.quoteFix(span, finding.Review)}
	}
	return nil
}

func checkUnquotedExpansion(p *pass, pe *syntax.ParamExp) {
	if pe.Param == nil || !p.tree.Features().SplitsUnquoted {
		return
	}
	span, ok := p.span(pe)
	if !ok {
		return
	}
	context := p.contextOf(pe)
	if context == contextArrayElement {
		if !pe.Length && !isAlternativeExpansion(pe) && !spacelessVariables[pe.Param.Value] {
			p.reportArrayElementSplit(span)
		}
		return
	}
	if context == contextQuoted || pe.Length || isAlternativeExpansion(pe) {
		return
	}
	switch kindOf(pe) {
	case expandsElements:
		if p.firstArrayPart(pe) {
			p.reportUnquotedElements(span, finding.Safe)
		}
		return
	case expandsJoined:
		if p.soleWordPart(pe) {
			p.reportUnquotedJoined(span)
		}
	case expandsScalar:
	}
	if context != contextSplit || spacelessSpecials[pe.Param.Value] || p.namesAssignment(pe) {
		return
	}
	defaultAssignment := assignsParameter(pe) && p.isArgumentOf(":")
	p.withFlow(func(flow *flowResult) {
		if defaultAssignment && !flow.expansion(pe).clean() {
			p.report(2223, span, "This default assignment is expanded unquoted, so its value is globbed on every run; quote it.", p.quoteFix(span, finding.Safe))
			return
		}
		p.reportUnquotedScalar(span, flow.expansion(pe))
	})
}

func (p *pass) reportArrayElementSplit(span textspan.Span) {
	p.report(2206, span, p.spanText(span)+" is split into words and globbed when building this array; quote it, or split it deliberately with read -a or mapfile.")
}

func (p *pass) reportUnquotedElements(span textspan.Span, safety finding.Safety) {
	p.report(2068, span, "Quote this array expansion so each element stays one word: \""+p.spanText(span)+"\".", p.quoteFix(span, safety))
}

func (p *pass) reportUnquotedJoined(span textspan.Span) {
	text := p.spanText(span)
	p.report(2048, span, "Unquoted "+text+" joins the elements and splits them again; use \"$@\" or \"${array[@]}\" to keep them intact.",
		finding.ReviewFix("Expand each element: \""+strings.Replace(text, "*", "@", 1)+"\"", textedit.Edit{Start: span.Start, End: span.End, NewText: `"` + strings.Replace(text, "*", "@", 1) + `"`}))
}

func checkUnquotedUnparsedExpansion(p *pass, lit *syntax.Lit) {
	if !p.tree.Features().SplitsUnquoted {
		return
	}
	e, ok := unparsedExpansionOf(p.tree, lit)
	if !ok {
		return
	}
	span, ok := p.span(lit)
	if !ok {
		return
	}
	context := p.contextOf(lit)
	if context == contextArrayElement {
		if !e.counting() && !e.alternative() && !spacelessVariables[e.name] {
			p.reportArrayElementSplit(span)
		}
		return
	}
	if context == contextQuoted {
		return
	}
	switch e.kind() {
	case expandsElements:
		if p.firstArrayPart(lit) {
			p.reportUnquotedElements(span, finding.Review)
		}
		return
	case expandsJoined:
		if p.soleWordPart(lit) {
			p.reportUnquotedJoined(span)
		}
	case expandsScalar:
	}
	if !e.needsQuoting() || context != contextSplit || p.namesAssignment(lit) {
		return
	}
	p.withFlow(func(flow *flowResult) { p.reportUnquotedScalar(span, flow.unparsedExpansion(lit)) })
}

func (sc *script) arrayPart(part syntax.WordPart) bool {
	switch part := part.(type) {
	case *syntax.ParamExp:
		return isArrayExpansion(part)
	case *syntax.Lit:
		e, ok := unparsedExpansionOf(sc.tree, part)
		return ok && e.kind() == expandsElements && !e.alternative()
	}
	return false
}

func (p *pass) reportUnquotedScalar(span textspan.Span, value space) {
	text := p.spanText(span)
	if value.clean() {
		p.report(2248, span, text+" holds no spaces or globs today, but quoting it keeps it safe if that changes: \""+text+"\".", p.quoteFix(span, finding.Safe))
		return
	}
	p.report(2086, span, "Unquoted "+text+" is split on whitespace and expanded as a glob; double-quote it.", p.quoteFix(span, finding.Review))
}

func (sc *script) firstArrayPart(part syntax.WordPart) bool {
	word, ok := sc.parent().(*syntax.Word)
	if !ok {
		return false
	}
	for _, other := range word.Parts {
		if sc.arrayPart(other) {
			return other == part
		}
	}
	return false
}

func (sc *script) soleWordPart(part syntax.WordPart) bool {
	word, ok := sc.parent().(*syntax.Word)
	return ok && len(word.Parts) == 1 && word.Parts[0] == part
}

func (sc *script) namesAssignment(part syntax.WordPart) bool {
	word, ok := sc.parent().(*syntax.Word)
	if !ok || len(word.Parts) < 2 || word.Parts[0] != part {
		return false
	}
	if call, ok := sc.ancestor(1).(*syntax.CallExpr); !ok || call.Args[0] != word {
		return false
	}
	lit, ok := word.Parts[1].(*syntax.Lit)
	return ok && strings.HasPrefix(lit.Value, "=")
}

func checkUnquotedSubstitution(p *pass, cs *syntax.CmdSubst) {
	if len(cs.Stmts) == 0 {
		return
	}
	span, ok := p.span(cs)
	if !ok {
		return
	}
	if cs.Backquotes {
		fix := backtickFix(p, cs, span)
		at := span
		if at.Start > 0 && p.text[at.Start-1] == char.Backslash {
			at.Start--
		}
		p.report(2006, at, "Backtick command substitution is legacy syntax that nests and escapes poorly; use $(...).", fix...)
	}
	switch p.contextOf(cs) {
	case contextSplit:
		if !producesSafeWords(cs) {
			p.report(2046, span, "The output of this command substitution is "+p.substitutionFate(cs, "split into words")+"; quote it.", p.quoteFix(span, finding.Review))
		}
	case contextArrayElement:
		if producesSafeWords(cs) {
			return
		}
		advice := "read it with mapfile or read -a instead"
		if p.dialect == dialect.Zsh {
			advice = `split it explicitly instead, such as into lines with ${(f)"$(...)"}`
		}
		p.report(2207, span, "Command output is "+p.substitutionFate(cs, "split on whitespace")+" when building this array; "+advice+".", p.lineArrayFix(cs, span)...)
	default:
	}
}

func (sc *script) lineArrayFix(cs *syntax.CmdSubst, span textspan.Span) []finding.Fix {
	word, ok := sc.parent().(*syntax.Word)
	if !ok || len(word.Parts) != 1 || cs.Backquotes || cs.TempFile || cs.ReplyVar || !cs.Right.IsValid() {
		return nil
	}
	elem, ok := sc.ancestor(1).(*syntax.ArrayElem)
	array, arrayOK := sc.ancestor(2).(*syntax.ArrayExpr)
	assign, assignOK := sc.ancestor(3).(*syntax.Assign)
	call, callOK := sc.ancestor(4).(*syntax.CallExpr)
	if !ok || !arrayOK || !assignOK || !callOK || elem.Index != nil || len(array.Elems) != 1 || assign.Append || assign.Index != nil || len(call.Args) > 0 || len(call.Assigns) != 1 {
		return nil
	}
	inner := sc.text[parser.Offset(cs.Left)+len("$(") : parser.Offset(cs.Right)]
	switch sc.dialect {
	case dialect.Bash:
		callSpan, ok := sc.span(call)
		if !ok {
			return nil
		}
		return []finding.Fix{finding.ReviewFix("Read the lines with mapfile", textedit.Edit{Start: callSpan.Start, End: callSpan.End, NewText: "mapfile -t " + assign.Name.Value + " < <(" + inner + ")"})}
	case dialect.Zsh:
		return []finding.Fix{finding.ReviewFix("Split the output into lines", textedit.Edit{Start: span.Start, End: span.End, NewText: `${(f)"` + sc.spanText(span) + `"}`})}
	default:
	}
	return nil
}

func (sc *script) substitutionFate(cs *syntax.CmdSubst, split string) string {
	if sc.globSubstituted(cs) {
		return split + " and globbed"
	}
	return split
}

func producesSafeWords(cs *syntax.CmdSubst) bool {
	if len(cs.Stmts) != 1 {
		return false
	}
	call, ok := cs.Stmts[0].Cmd.(*syntax.CallExpr)
	if !ok {
		return false
	}
	c, ok := commandOf(call)
	if !ok {
		return false
	}
	return c.isBase("seq", "pgrep") || c.is("compgen") && compgenProducesWords(c.args)
}

var (
	compgenWordActions     = "bekguv"
	compgenWordActionsLong = setOf("arrayvar", "builtin", "disabled", "enabled", "export", "group", "keyword", "setopt", "shopt", "signal", "user", "variable")
	compgenHarmlessOptions = setOf("nosort", "nospace", "noquote", "plusdirs")
)

func compgenProducesWords(args []*syntax.Word) bool {
	actions := 0
	for i := 0; i < len(args); i++ {
		flag, literal := parser.Literal(args[i])
		if !literal || !strings.HasPrefix(flag, "-") {
			return actions > 0 && i == len(args)-1
		}
		if flag == "--" {
			return actions > 0 && i >= len(args)-2
		}
		for j := 1; j < len(flag); j++ {
			letter := flag[j]
			if strings.IndexByte(compgenWordActions, letter) >= 0 {
				actions++
				continue
			}
			value := flag[j+1:]
			if value == "" {
				i++
				if i == len(args) {
					return false
				}
				if value, literal = parser.Literal(args[i]); !literal {
					return false
				}
			}
			switch {
			case letter == 'A' && compgenWordActionsLong[value]:
				actions++
			case letter == 'W' && plainWords(value):
				actions++
			case letter == 'o' && compgenHarmlessOptions[value]:
			case letter == 'X':
			case (letter == 'P' || letter == 'S') && plainWords(value) && !strings.ContainsAny(value, " \t\n"):
			default:
				return false
			}
			break
		}
	}
	return actions > 0
}

func plainWords(s string) bool {
	return !strings.ContainsAny(s, "$`\\'\"*?[")
}

func backtickFix(p *pass, cs *syntax.CmdSubst, span textspan.Span) []finding.Fix {
	replacement, ok := parser.DollarSubstitution(p.text, cs, p.stack)
	if !ok {
		return nil
	}
	return []finding.Fix{finding.SafeFix("Replace the backticks with $(...)", textedit.Edit{Start: span.Start, End: span.End, NewText: replacement})}
}

func (sc *script) isArgumentOf(name string) bool {
	for depth := 1; ; depth++ {
		switch n := sc.ancestor(depth).(type) {
		case *syntax.Word, *syntax.DblQuoted:
			continue
		case *syntax.CallExpr:
			c, ok := commandOf(n)
			return ok && c.is(name)
		}
		return false
	}
}
