package makefile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type ruleText struct {
	text      string
	at        int
	assigns   bool
	hasRecipe bool
}

func (p *reader) expandedSeparator(targets []Word, s ruleText) bool {
	separators := ":;"
	if s.hasRecipe {
		separators = ":"
	}
	var line strings.Builder
	for k, t := range targets {
		v := p.exprValue(t.Expr, t.Span.Start, nil)
		start := line.Len()
		line.WriteString(v.text)
		if !v.known || strings.ContainsAny(line.String(), `\#`) {
			return false
		}
		if i := strings.IndexAny(v.text, separators); t.Expr.Dynamic() && i >= 0 {
			if !p.allSure(targets[:k+1]) {
				return false
			}
			rest := expandedRest{text: line.String()[start+i+1:], targets: targets[k+1:], raw: s.text[t.Span.End-s.at:], assigns: s.assigns, hasRecipe: s.hasRecipe}
			return p.separatedBy(line.String()[start+i], t, line.String()[:start+i], rest)
		}
		line.WriteByte(char.Space)
	}
	return false
}

type expandedRest struct {
	text      string
	targets   []Word
	raw       string
	assigns   bool
	hasRecipe bool
}

func (p *reader) allSure(words []Word) bool {
	for _, w := range words {
		if !p.sure(w, p.exprValue(w.Expr, w.Span.Start, nil)) {
			return false
		}
	}
	return true
}

func (p *reader) separatedBy(separator byte, w Word, before string, rest expandedRest) bool {
	expands := p.expands(w)
	p.ignored = true
	switch {
	case blankText(before):
		return true
	case separator == char.Semicolon:
		p.fail(ErrSyntax, w.Span, "missing separator: "+expands+", which puts a `;` before the rule's `:`")
		return true
	}
	text, _ := strings.CutPrefix(rest.text, ":")
	if !rest.hasRecipe {
		if before, _, cut := strings.Cut(text, ";"); cut {
			text, rest.raw, rest.targets = before, "", nil
		}
	}
	if targetAssignment(text + rest.raw) {
		if namelessAssignment(text + rest.raw) {
			p.fail(ErrSyntax, w.Span, expands+", so make reads a target-specific assignment without a variable name")
			return true
		}
		p.ignored = false
		if rest.assigns {
			return false
		}
		p.assigned = ": " + expands + ", so make reads the line above as a target-specific assignment"
		return true
	}
	if problem := p.patternProblem(text, rest); problem != "" {
		p.fail(ErrSyntax, w.Span, expands+", so make reads a static pattern rule "+problem)
		return true
	}
	p.ignored = false
	return false
}

func namelessAssignment(s string) bool {
	i, _ := operator(s)
	name, _ := assignmentName(s, i)
	return blankText(name)
}

func (p *reader) patternProblem(text string, rest expandedRest) string {
	if !p.allSure(rest.targets) {
		return ""
	}
	for _, t := range rest.targets {
		v := p.exprValue(t.Expr, t.Span.Start, nil)
		if !v.known {
			return ""
		}
		if !rest.hasRecipe && strings.Contains(v.text, ";") {
			return ""
		}
		text += " " + v.text
	}
	pattern, _, static := strings.Cut(text, ":")
	if !static && rest.raw == "" {
		return ""
	}
	return patternFault(pattern)
}

func patternFault(pattern string) string {
	if strings.ContainsAny(pattern, `\#(`) {
		return ""
	}
	switch words := fileWords(pattern); {
	case len(words) == 0:
		return "without a target pattern"
	case len(words) > 1:
		return "with more than one target pattern"
	case !hasPercent(words[0]):
		return "whose target pattern has no `%`"
	}
	return ""
}

func (p *reader) expandedPattern(targets, deps []Word, hasRecipe bool) bool {
	var line strings.Builder
	for k, d := range deps {
		v := p.exprValue(d.Expr, d.Span.Start, nil)
		if !v.known {
			return false
		}
		text := v.text
		if !hasRecipe {
			text, _, _ = strings.Cut(text, ";")
		}
		if before, _, static := strings.Cut(text, ":"); static && d.Expr.Dynamic() {
			if !p.allSure(slices.Concat(targets, deps[:k+1])) {
				return false
			}
			if problem := patternFault(line.String() + before); problem != "" {
				p.fail(ErrSyntax, d.Span, p.expands(d)+", so make reads a static pattern rule "+problem)
			}
			return true
		}
		if len(text) < len(v.text) {
			return false
		}
		line.WriteString(text + " ")
	}
	return false
}

func (p *reader) expands(w Word) string {
	return fmt.Sprintf("`%s` expands to `%s`", w.Text, detail(p.exprValue(w.Expr, w.Span.Start, nil).text))
}
