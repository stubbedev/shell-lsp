package lint

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

var getoptsFamily = family{
	codes: map[finding.Code]rule.Spec{
		2213: {Severity: finding.SeverityWarning, Summary: "getopts accepts an option that the case statement has no branch for."},
		2214: {Severity: finding.SeverityWarning, Summary: "A case branch handles an option that is not in the getopts string."},
		2220: {Severity: finding.SeverityWarning, Summary: "A case statement handling getopts options has no *) branch for invalid options."},
	},
	commands: []commandRule{
		{match: matchExact, names: []string{"getopts"}, check: checkGetoptsCase},
	},
}

type patternKind uint8

const (
	patternUnknown patternKind = iota
	patternWildcard
	patternLiteral
)

type casePattern struct {
	word  *syntax.Word
	kind  patternKind
	value string
}

func checkGetoptsCase(p *pass, c command) {
	if len(c.args) < 2 {
		return
	}
	optstring, ok := parser.Literal(c.args[0])
	variable, named := parser.Literal(c.args[1])
	if !ok || !named {
		return
	}
	loop := p.whiles.along(p.stack, innermostWhile)
	if loop == nil {
		return
	}
	cc := firstCase(loop.Do)
	if cc == nil || !examines(cc.Word, variable) || p.assignsWithin(variable, loop.Do) {
		return
	}
	letters := strings.ReplaceAll(optstring, ":", "")
	patterns := p.caseItemPatterns(cc)
	complete, wildcard, catchAll := true, false, false
	for _, pat := range patterns {
		switch {
		case pat.kind == patternUnknown:
			complete = false
		case pat.kind == patternWildcard:
			wildcard, catchAll = true, true
		case pat.value == "?":
			catchAll = true
		case pat.value != ":" && (len(pat.value) != 1 || !strings.Contains(letters, pat.value)):
			p.reportNode(2214, pat.word, "This case branch handles "+pat.value+", which is not an option in the getopts string '"+optstring+"'.")
		}
	}
	if !complete {
		return
	}
	if !wildcard {
		reportUnhandledOptions(p, cc, letters, patterns)
	}
	if !catchAll {
		p.reportNode(2220, cc, "Add a *) branch to this case to handle invalid options reported by getopts.")
	}
}

func reportUnhandledOptions(p *pass, cc *syntax.CaseClause, letters string, patterns []casePattern) {
	handled := make(map[string]bool, len(patterns))
	for _, pat := range patterns {
		handled[pat.value] = true
	}
	for _, letter := range letters {
		if !handled[string(letter)] {
			p.reportNode(2213, cc, "getopts accepts -"+string(letter)+", but this case has no branch for it.")
			return
		}
	}
}

func innermostWhile(outer *syntax.WhileClause, path []syntax.Node) *syntax.WhileClause {
	if loop, ok := above(path, 0).(*syntax.WhileClause); ok && !loop.Until {
		return loop
	}
	return outer
}

func firstCase(body []*syntax.Stmt) *syntax.CaseClause {
	for _, stmt := range body {
		if cc, ok := stmt.Cmd.(*syntax.CaseClause); ok {
			return cc
		}
	}
	return nil
}

func examines(w *syntax.Word, variable string) bool {
	pe, ok := soleBareExpansion(w)
	return ok && pe.Param.Value == variable
}

func (sc *script) assignsWithin(variable string, body []*syntax.Stmt) bool {
	if len(body) == 0 {
		return false
	}
	start, end := parser.Offset(body[0].Pos()), parser.Offset(body[len(body)-1].End())
	starts := sc.definitionStarts(variable)
	i, _ := slices.BinarySearch(starts, start)
	return i < len(starts) && starts[i] < end
}

func (sc *script) caseItemPatterns(cc *syntax.CaseClause) []casePattern {
	var out []casePattern
	for _, item := range cc.Items {
		for _, w := range item.Patterns {
			kind, value := sc.classifyPattern(w)
			out = append(out, casePattern{word: w, kind: kind, value: value})
		}
	}
	return out
}

func (sc *script) classifyPattern(w *syntax.Word) (patternKind, string) {
	if isUnquotedLiteral(w, "*") || isUnquotedLiteral(w, "?") {
		return patternWildcard, ""
	}
	if len(w.Parts) == 1 {
		if lit, ok := w.Parts[0].(*syntax.Lit); ok && len(lit.Value) == 3 && lit.Value[0] == char.LeftBracket && lit.Value[2] == char.RightBracket {
			return patternLiteral, lit.Value[1:2]
		}
	}
	if sc.isGlob(w) {
		return patternUnknown, ""
	}
	if lit, ok := parser.Literal(w); ok {
		return patternLiteral, lit
	}
	return patternUnknown, ""
}

// definitionStarts gives where the definitions of a variable start, in order.
func (sc *script) definitionStarts(name string) []int {
	if sc.definedAt == nil {
		sc.definedAt = map[string][]int{}
		for i := range sc.tree.Definitions {
			def := &sc.tree.Definitions[i]
			sc.definedAt[def.Name] = append(sc.definedAt[def.Name], def.Span.Start)
		}
		for _, starts := range sc.definedAt {
			slices.Sort(starts)
		}
	}
	return sc.definedAt[name]
}
