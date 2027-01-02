package makefile

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/model"
)

var errorCodes = map[ErrorKind]finding.Code{
	ErrSyntax:            hostcheck.CodeMakeSyntax,
	ErrConditional:       hostcheck.CodeMakeConditional,
	ErrDefine:            hostcheck.CodeMakeDefine,
	ErrRecipePrefix:      hostcheck.CodeMakeRecipePrefix,
	ErrRecipeOutsideRule: hostcheck.CodeMakeRecipeOutsideRule,
	ErrUnterminated:      hostcheck.CodeMakeUnterminatedReference,

	ErrPatternUnterminated: hostcheck.CodeMakeDeferredUnterminatedReference,
	ErrPatternMismatch:     hostcheck.CodeMakePatternMismatch,
}

func (f *File) check(replacements []replacement, replaced map[*Rule]bool) []finding.Finding {
	var out []finding.Finding
	recipes := sync.OnceValue(f.recipeLines)
	for _, e := range f.Errors {
		switch e.Kind {
		case ErrDeferredUnterminated:
		case ErrUnterminated:
			switch r := recipes().ruleAt(e.Span.Start); {
			case r != nil && replaced[r]:
				out = append(out, hostcheck.Finding(hostcheck.CodeMakeDeferredUnterminatedReference, e.Span, e.Message+"; a later recipe replaces this one, so make never expands it"))
			case r != nil && r.NoTargets:
				out = append(out, hostcheck.Finding(hostcheck.CodeMakeDeferredUnterminatedReference, e.Span, e.Message+"; the targets of this rule expand to nothing, so make never runs this recipe"))
			case r != nil && r.MayBeUpToDate:
				out = append(out, hostcheck.Finding(hostcheck.CodeMakeDeferredUnterminatedReference, e.Span, e.Message+"; every target of this rule may already exist, so make may never run this recipe"))
			default:
				out = append(out, hostcheck.Finding(errorCodes[e.Kind], e.Span, e.Message))
			}
		case ErrPatternUnterminated:
			if name, used := f.patternUsed(e.Span); used {
				out = append(out, hostcheck.Finding(hostcheck.CodeMakeUnterminatedReference, e.Span, strings.TrimSuffix(e.Message, patternUse)+fmt.Sprintf("; make uses this pattern rule for `%s`", name)))
				continue
			}
			out = append(out, hostcheck.Finding(errorCodes[e.Kind], e.Span, e.Message))
		default:
			out = append(out, hostcheck.Finding(errorCodes[e.Kind], e.Span, e.Message))
		}
	}
	return append(out, f.duplicateRecipes(replacements)...)
}

type ruledLine struct {
	span Span
	rule *Rule
}

type recipeLines []ruledLine

func (f *File) recipeLines() recipeLines {
	var out recipeLines
	for _, r := range f.Rules {
		for _, l := range r.Recipe {
			out = append(out, ruledLine{span: l.Span, rule: r})
		}
	}
	return out
}

func (lines recipeLines) ruleAt(offset int) *Rule {
	i := sort.Search(len(lines), func(i int) bool { return lines[i].span.End >= offset })
	if i == len(lines) || lines[i].span.Start > offset {
		return nil
	}
	return lines[i].rule
}

func (f *File) patternUsed(at Span) (string, bool) {
	i := slices.IndexFunc(f.Rules, func(r *Rule) bool { return r.Span.Start <= at.Start && at.End <= r.Span.End })
	if i < 0 {
		return "", false
	}
	return f.usedPattern(i)
}

func (f *File) usedPatterns() map[*Rule]bool {
	out := map[*Rule]bool{}
	for i, r := range f.Rules {
		if _, used := f.usedPattern(i); used {
			out[r] = true
		}
	}
	return out
}

func (f *File) usedPattern(i int) (string, bool) {
	if !f.Rules[i].Pattern() || len(f.Rules[i].Prereqs) > 0 || len(f.Rules[i].OrderOnly) > 0 || f.redefinedPattern(i) {
		return "", false
	}
	for _, name := range f.recipeless() {
		for _, t := range f.Rules[i].Targets {
			if !t.Expr.Dynamic() && model.MatchesRulePattern(t.Text, name) {
				return name, true
			}
		}
	}
	return "", false
}

func (f *File) redefinedPattern(i int) bool {
	texts := func(ws []Word) []string {
		out := make([]string, len(ws))
		for k, w := range ws {
			out[k] = w.Text
		}
		return out
	}
	r := f.Rules[i]
	return slices.ContainsFunc(f.Rules[i+1:], func(later *Rule) bool {
		return later.Pattern() && slices.Equal(texts(later.Targets), texts(r.Targets)) && slices.Equal(texts(later.Prereqs), texts(r.Prereqs))
	})
}

func (f *File) recipeless() []string {
	var out []string
	for _, r := range f.Rules {
		if len(r.Recipe) > 0 || r.DoubleColon {
			continue
		}
		for _, t := range r.Targets {
			if !strings.HasPrefix(t.Text, ".") && literal(t) {
				out = append(out, t.Text)
			}
		}
	}
	return out
}

func (f *File) alternatives() model.Alternatives {
	var out model.Alternatives
	for _, c := range f.Conditionals {
		if len(c.Else) == 0 || c.Broken || c.End == nil {
			continue
		}
		directives := slices.Concat([]Directive{c.Open}, c.Else, []Directive{*c.End})
		arms := make(model.Branches, 0, len(directives)-1)
		for i, d := range directives[:len(directives)-1] {
			arms = append(arms, Span{Start: d.Span.End, End: directives[i+1].Span.Start})
		}
		out = append(out, arms)
	}
	return out
}

type replacement struct {
	prior, later namedFile
	rule         *Rule
}

func (f *File) replacements() []replacement {
	type recipe struct {
		target namedFile
		rule   *Rule
	}
	type key struct {
		name     string
		symbolic bool
	}
	var out []replacement
	alternatives := f.alternatives()
	evaluator := f.evaluator()
	earlier := map[key][]recipe{}
	replaces := func(prior, later namedFile) bool {
		if alternatives.Exclusive(prior.word.Span.Start, later.word.Span.Start) {
			return false
		}
		return !later.symbolic || evaluator.sameExpansion(later.word, prior.word.Span.Start, later.word.Span.Start)
	}
	for _, r := range f.Rules {
		if r.DoubleColon || len(r.Recipe) == 0 {
			continue
		}
		named, _ := evaluator.recipeTargets(r.Targets)
		for _, n := range named {
			k := key{n.name, n.symbolic}
			prior := slices.IndexFunc(earlier[k], func(e recipe) bool { return replaces(e.target, n) })
			if prior < 0 {
				earlier[k] = append(earlier[k], recipe{n, r})
				continue
			}
			out = append(out, replacement{prior: earlier[k][prior].target, later: n, rule: earlier[k][prior].rule})
			earlier[k][prior] = recipe{n, r}
		}
	}
	return out
}

func (f *File) duplicateRecipes(replacements []replacement) []finding.Finding {
	out := make([]finding.Finding, 0, len(replacements))
	for _, r := range replacements {
		if r.prior.assumed || r.later.assumed || r.later.symbolic {
			continue
		}
		out = append(out, hostcheck.Finding(hostcheck.CodeMakeDuplicateRecipe, r.later.word.Span, fmt.Sprintf("this recipe for `%s` replaces the one on line %d", r.later.name, f.line(r.prior.word.Span.Start))))
	}
	return out
}

func (f *File) overridden(replacements []replacement) map[*Rule]bool {
	replaced := map[*Rule]int{}
	for _, r := range replacements {
		replaced[r.rule]++
	}
	evaluator := f.evaluator()
	out := make(map[*Rule]bool, len(replaced))
	for r, n := range replaced {
		named, known := evaluator.recipeTargets(r.Targets)
		out[r] = known && n == len(named)
	}
	return out
}
