package makefile

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/model/rangemin"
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

func (f *File) alternatives() []model.Branches {
	var out []model.Branches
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

// Removed tells where each variable is made undefined.
func (f *File) removed() map[string][]int32 {
	out := map[string][]int32{}
	for _, d := range f.Directives {
		if d.Keyword.Text != undefineWord {
			continue
		}
		for _, n := range d.Names {
			out[n.Text] = append(out[n.Text], model.Narrow(d.Span.Start))
		}
	}
	return out
}

// Conditional lists the outermost conditionals.
func (f *File) conditional() []Span {
	spans := make([]Span, len(f.Conditionals))
	for i, c := range f.Conditionals {
		spans[i] = c.Span
		if c.End == nil {
			spans[i].End = len(f.Text)
		}
	}
	slices.SortFunc(spans, func(a, b Span) int { return cmp.Compare(a.Start, b.Start) })
	out := spans[:0]
	for _, s := range spans {
		if last := len(out) - 1; last < 0 || out[last].End <= s.Start {
			out = append(out, s)
		}
	}
	return out
}

type replacement struct {
	prior, later namedFile
	rule         *Rule
	order        int
}

func (f *File) replacements(arms *model.Arms) []replacement {
	type key struct {
		name     string
		symbolic bool
	}
	recipes := map[key][]recipe{}
	evaluator := f.evaluator()
	order := 0
	for _, r := range f.Rules {
		if r.DoubleColon || len(r.Recipe) == 0 {
			continue
		}
		named, _ := evaluator.recipeTargets(r.Targets)
		for _, n := range named {
			k := key{n.name, n.symbolic}
			recipes[k] = append(recipes[k], recipe{n, r, order})
			order++
		}
	}
	var out []replacement
	for k, written := range recipes {
		if k.symbolic {
			out = append(out, evaluator.replacedExpansions(written, arms)...)
		} else {
			out = append(out, replaced(written, arms)...)
		}
	}
	slices.SortFunc(out, func(a, b replacement) int { return cmp.Compare(a.order, b.order) })
	return out
}

type recipe struct {
	target namedFile
	rule   *Rule
	order  int
}

func (r recipe) start() int { return r.target.word.Span.Start }

func (r recipe) replacedBy(later recipe) replacement {
	return replacement{prior: r.target, later: later.target, rule: r.rule, order: later.order}
}

// Replaced finds for each recipe the one it replaces: of those that stand and
// may be read along with it, the one whose target was first given a recipe.
func replaced(written []recipe, arms *model.Arms) []replacement {
	if len(written) < 2 {
		return nil
	}
	sorted := slices.SortedStableFunc(slices.Values(written), func(a, b recipe) int { return cmp.Compare(a.start(), b.start()) })
	startingAt := func(offset int) int {
		return sort.Search(len(sorted), func(i int) bool { return sorted[i].start() >= offset })
	}
	standing := rangemin.New(len(sorted), func(int) int32 { return rangemin.None })
	holders := make([]int, 0, len(written))
	var out []replacement
	for at, r := range sorted {
		slot := int32(rangemin.None)
		for _, span := range arms.Together(r.start()) {
			slot = min(slot, standing.Least(startingAt(span.Start), startingAt(span.End)))
		}
		if slot == rangemin.None {
			slot = model.Narrow(len(holders))
			holders = append(holders, at)
		} else {
			prior := holders[slot]
			out = append(out, sorted[prior].replacedBy(r))
			standing.Set(prior, rangemin.None)
			holders[slot] = at
		}
		standing.Set(at, slot)
	}
	return out
}

func (p *reader) replacedExpansions(written []recipe, arms *model.Arms) []replacement {
	var out []replacement
	var standing []recipe
	for _, r := range written {
		prior := slices.IndexFunc(standing, func(s recipe) bool {
			return !arms.Exclusive(s.start(), r.start()) && p.sameExpansion(r.target.word, s.start(), r.start())
		})
		if prior < 0 {
			standing = append(standing, r)
			continue
		}
		out = append(out, standing[prior].replacedBy(r))
		standing[prior] = r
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
