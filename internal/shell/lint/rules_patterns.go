package lint

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/glob"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const (
	codePatternNeedsOption = finding.NativeBase + 2016
	codeUnsetCaptures      = finding.NativeBase + 2017
	codeReplacementMatch   = finding.NativeBase + 2018
	codeBadPattern         = finding.NativeBase + 2019
	codeRegexEscape        = finding.NativeBase + 2022
)

var patternsFamily = family{
	codes: map[finding.Code]rule.Spec{
		codePatternNeedsOption: {Severity: finding.SeverityWarning},
		codeUnsetCaptures:      {Severity: finding.SeverityWarning},
		codeReplacementMatch:   {Severity: finding.SeverityWarning},
		codeBadPattern:         {Severity: finding.SeverityError},
		codeRegexEscape:        {Severity: finding.SeverityWarning},
	},
	nodes:  []nodeRule{onNode(checkReplacementAmpersand), onNode(checkRegexEscapes)},
	finish: []func(*pass){checkPatterns, checkUnsetCaptures},
}

func (sc *script) patternSites() []glob.Site {
	if sc.sites == nil {
		sites := glob.For(sc.tree, sc.shellOptions()).All()
		sc.sites = &sites
	}
	return *sc.sites
}

func checkPatterns(p *pass) {
	for _, site := range p.patternSites() {
		p.checkBadPattern(site)
		if site.Options.Dynamic {
			continue
		}
		reported := map[glob.Option]bool{}
		for _, need := range site.Pattern.Needs {
			if !reported[need.Option] {
				reported[need.Option] = p.checkPatternNeed(site, need)
			}
		}
	}
}

func (p *pass) checkBadPattern(site glob.Site) {
	if p.dialect != dialect.Zsh {
		return
	}
	for _, e := range site.Pattern.Errors {
		p.report(codeBadPattern, e.Span, "zsh rejects this pattern with \"bad pattern\": "+e.Message+".")
	}
}

func (sc *script) hasShebang() bool { return strings.HasPrefix(sc.tree.Text(), "#!") }

func (p *pass) reportNeed(need glob.Need, message, standalone, sourced, enable string) {
	severity := specOf(codePatternNeedsOption).Severity
	if p.hasShebang() {
		message += standalone
	} else {
		message += sourced
		severity = finding.SeverityInfo
	}
	p.reportWithSeverity(codePatternNeedsOption, severity, need.Span, message, p.enableOptionFix(need, enable)...)
}

func parsedWithCommand(role glob.Role) bool {
	return role == glob.RoleFilenames || role == glob.RoleCase
}

func (p *pass) checkPatternNeed(site glob.Site, need glob.Need) bool {
	text := p.spanText(need.Span)
	enable := need.Option.Enable(p.dialect)
	if need.Option == glob.ExtGlob && parsedWithCommand(site.Role) {
		return p.checkParsedExtglob(need, text, enable)
	}
	if need.Option.On(site.Options) {
		return false
	}
	switch need.Option {
	case glob.ExtendedGlob:
		p.reportNeed(need, fmt.Sprintf("%s is an extended glob operator, and this file never runs `%s`", text, enable),
			", so zsh matches it literally.",
			"; unless whatever sources or autoloads this file has turned the option on, zsh matches it literally.", enable)
	case glob.ExtGlob:
		p.reportNeed(need, fmt.Sprintf("%s is an extended glob, and this file never runs `%s`", text, enable),
			", so bash matches it literally.",
			"; unless the script that sources this file has turned the option on, bash matches it literally.", enable)
	case glob.GlobStar:
		p.reportNeed(need, fmt.Sprintf("%s only descends into subdirectories with `%s`", text, enable),
			", which this file never runs; without it, it matches like *.",
			", which this file never runs; unless the script that sources it does, it matches like *.", enable)
	}
	return true
}

func (p *pass) checkParsedExtglob(need glob.Need, text, enable string) bool {
	top, ok := p.topLevelUnit(need.Span.Start)
	if !ok {
		return false
	}
	first, enabled := p.firstExtGlobEnabler(need.Span.Start)
	if enabled && first.Span.End <= top.Start {
		return false
	}
	if enabled && first.Span.End <= need.Span.Start {
		enabler := fmt.Sprintf("the `%s`", enable)
		if first.IsSourceBuiltin() {
			enabler = fmt.Sprintf("`%s`, which runs `%s`,", p.spanText(first.Span), enable)
		}
		p.report(codePatternNeedsOption, need.Span, fmt.Sprintf("bash reads %s together with %s before it, on one line or in one function, so the option is not on yet when bash parses the extended glob; enable it on a line of its own above.", text, enabler), p.enableOptionFix(need, enable)...)
		return true
	}
	p.reportNeed(need, fmt.Sprintf("%s is an extended glob, which bash rejects as a syntax error unless `%s` ran before it read this line", text, enable),
		".",
		", here or in the script that sources this file.", enable)
	return true
}

func (sc *script) firstExtGlobEnabler(offset int) (parser.Command, bool) {
	if sc.extGlobEnablers == nil {
		enablers := sc.shellOptions().Enablers(glob.ExtGlob.String())
		sc.extGlobEnablers = &enablers
	}
	return sc.extGlobEnablers.FirstAt(offset)
}

// topLevelStatement is a statement outside any other. unit is where the first
// statement of the lines which the shell reads together with it starts, and
// reach is how far it or any statement before it goes: a here-document ends
// after the statements that follow it on its line.
type topLevelStatement struct {
	span  textspan.Span
	unit  int
	reach int
}

func (sc *script) topLevelStatements() []topLevelStatement {
	if sc.topLevel != nil {
		return *sc.topLevel
	}
	written := sc.tree.WrittenStmts()
	statements := make([]topLevelStatement, 0, len(written))
	unit, previousEnd, reach := -1, -1, 0
	for _, stmt := range written {
		span, ok := sc.span(stmt)
		if !ok {
			continue
		}
		if unit < 0 || sc.tree.Line(span.Start) > sc.tree.Line(previousEnd) {
			unit = span.Start
		}
		previousEnd = max(span.End-1, span.Start)
		reach = max(reach, span.End)
		statements = append(statements, topLevelStatement{span: span, unit: unit, reach: reach})
	}
	sc.topLevel = &statements
	return statements
}

func (sc *script) topLevelUnit(offset int) (textspan.Span, bool) {
	statements := sc.topLevelStatements()
	i := sort.Search(len(statements), func(i int) bool { return statements[i].reach > offset })
	if i == len(statements) || statements[i].span.Start > offset {
		return textspan.Span{}, false
	}
	return textspan.Span{Start: statements[i].unit, End: statements[i].span.End}, true
}

func (sc *script) enableOptionFix(need glob.Need, enable string) []finding.Fix {
	at, ok := sc.topLevelUnit(need.Span.Start)
	if sc.dialect == dialect.Zsh {
		if fn, inFunction := sc.tree.EnclosingFunction(sc.tree.ScopeAt(need.Span.Start)); inFunction {
			at, ok = sc.firstStatementOf(fn.Decl)
			enable = "setopt local_options " + need.Option.String()
		}
	}
	if !ok || sc.tree.Synthetic(at.Start) || !textline.BlankBefore(sc.tree.Text(), at.Start) {
		return nil
	}
	start := textline.Start(sc.tree.Text(), at.Start)
	indent := textline.Indent(sc.tree.Text(), at.Start)
	return []finding.Fix{finding.ReviewFix("Run `"+enable+"` first", textedit.Edit{Start: start, End: start, NewText: indent + enable + "\n"})}
}

func (sc *script) firstStatementOf(fn *syntax.FuncDecl) (textspan.Span, bool) {
	if fn.Body == nil {
		return textspan.Span{}, false
	}
	block, ok := fn.Body.Cmd.(*syntax.Block)
	if !ok || len(block.Stmts) == 0 {
		return textspan.Span{}, false
	}
	return sc.span(block.Stmts[0])
}

var captureProducers = map[dialect.Dialect]map[string]func(glob.Pattern) bool{
	dialect.Zsh: {
		"match": capturesGroups, "mbegin": capturesGroups, "mend": capturesGroups,
		"MATCH": capturesWhole, "MBEGIN": capturesWhole, "MEND": capturesWhole,
	},
	dialect.Bash: {"BASH_REMATCH": nil},
}

func capturesGroups(p glob.Pattern) bool { return p.Captures > 0 }

func capturesWhole(p glob.Pattern) bool { return p.SetsMatch }

func checkUnsetCaptures(p *pass) {
	names, ok := captureProducers[p.dialect]
	if !ok {
		return
	}
	var unset []parser.Reference
	for _, ref := range p.tree.References {
		if _, watched := names[ref.Name]; watched && !p.tree.Defines(ref.Name) {
			unset = append(unset, ref)
		}
	}
	if len(unset) == 0 || p.matchesRegex() {
		return
	}
	reported := map[string]bool{}
	for _, ref := range unset {
		produced := names[ref.Name]
		if reported[ref.Name] || produced != nil && slices.ContainsFunc(p.patternSites(), func(s glob.Site) bool { return produced(s.Pattern) }) {
			continue
		}
		reported[ref.Name] = true
		p.report(codeUnsetCaptures, ref.Span, captureMessage(p.dialect, ref.Name))
	}
}

func captureMessage(d dialect.Dialect, name string) string {
	switch {
	case d == dialect.Bash:
		return "$" + name + " is only set by [[ string =~ regex ]], and nothing in this file runs one."
	case strings.ToUpper(name) == name:
		return "$" + name + " is only set by a pattern with (#m) or by =~, and nothing in this file uses either."
	}
	return "$" + name + " is only set by a pattern with (#b) or by =~, and nothing in this file uses either."
}

func (sc *script) matchesRegex() bool {
	found := false
	sc.tree.WalkExpanding(sc.tree.File, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.BinaryTest:
			found = found || n.Op == syntax.TsReMatch
		case *syntax.ModuleTest:
			found = found || slices.ContainsFunc(n.Args, func(w *syntax.Word) bool { return parser.LiteralIs(w, "-pcre-match") })
		case *syntax.CallExpr:
			name, _ := parser.CallName(n)
			found = found || name == "pcre_match" || name == "regexp-replace"
		}
		return !found
	})
	return found
}

func checkReplacementAmpersand(p *pass, pe *syntax.ParamExp) {
	if p.dialect != dialect.Bash || pe.Repl == nil || pe.Repl.With == nil || p.optionsAt(pe).NoPatsubAmp {
		return
	}
	for _, part := range pe.Repl.With.Parts {
		lit, ok := part.(*syntax.Lit)
		if !ok {
			continue
		}
		span, ok := p.span(lit)
		if !ok {
			continue
		}
		for i := 0; i < len(lit.Value); i++ {
			switch lit.Value[i] {
			case char.Backslash:
				i++
			case char.Ampersand:
				at := span.Start + i
				p.report(codeReplacementMatch, textspan.Span{Start: at, End: at + 1},
					"Since bash 5.2, an unquoted & in the replacement stands for the matched text; write \\& for a literal &, which every bash reads the same way.",
					finding.ReviewFix("Escape the &", textedit.Edit{Start: at, End: at, NewText: `\`}))
			}
		}
	}
}

var digitClasses = map[byte]string{'d': "[0-9]", 'D': "[^0-9]"}

const gnuEscapes = "wWsSbB"

func checkRegexEscapes(p *pass, test *syntax.BinaryTest) {
	w, ok := test.Y.(*syntax.Word)
	if test.Op != syntax.TsReMatch || !ok || p.dialect != dialect.Bash && p.dialect != dialect.Zsh {
		return
	}
	literalQuotes := p.tree.Features().QuotedRegexLiteral
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			p.checkRegexEscapesIn(part, part.Value, 0, false, literalQuotes)
		case *syntax.SglQuoted:
			if !part.Dollar {
				p.checkRegexEscapesIn(part, part.Value, len("'"), true, literalQuotes)
			}
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); ok {
					p.checkRegexEscapesIn(lit, lit.Value, 0, true, literalQuotes)
				}
			}
		}
	}
}

func (p *pass) checkRegexEscapesIn(node syntax.Node, text string, skip int, quoted, literalQuotes bool) {
	span, ok := p.span(node)
	if !ok {
		return
	}
	for i := 0; i+1 < len(text); i++ {
		if text[i] != char.Backslash {
			continue
		}
		c := text[i+1]
		at := textspan.Span{Start: span.Start + skip + i, End: span.Start + skip + i + 2}
		escape := "\\" + string(c)
		switch class, digits := digitClasses[c]; {
		case digits:
			matches := "the letter `" + string(c) + "`"
			if quoted && literalQuotes {
				matches = "a backslash followed by `" + string(c) + "`"
			}
			message := fmt.Sprintf("POSIX regular expressions have no `%s`, so =~ matches it as %s; write `%s` for a digit.", escape, matches, class)
			if c == 'D' {
				message = fmt.Sprintf("POSIX regular expressions have no `%s`, so =~ matches it as %s; write `%s` for a non-digit.", escape, matches, class)
			}
			var fixes []finding.Fix
			if !quoted || !literalQuotes {
				fixes = []finding.Fix{finding.ReviewFix("Replace "+escape+" with "+class, textedit.Edit{Start: at.Start, End: at.End, NewText: class})}
			}
			p.report(codeRegexEscape, at, message, fixes...)
		case literalQuotes && !quoted && strings.IndexByte(gnuEscapes, c) >= 0:
			p.report(codeRegexEscape, at, fmt.Sprintf("In bash a backslash in the =~ word quotes the next character, so `%s` matches the letter `%c`; to use the `%s` escape, keep the regular expression in a variable and match against `$re`.", escape, c, escape))
		}
		i++
	}
}
