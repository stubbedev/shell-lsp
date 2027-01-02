package lint

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/directive"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var sourceDependentCodes = []finding.Code{1090, 1091, 1094, 2154}

func (s *suppressions) disabledCodes() []DisabledCode {
	if len(s.items) == 0 {
		return nil
	}
	s.silenced.sort()
	out := make([]DisabledCode, len(s.items))
	for i, item := range s.items {
		out[i] = DisabledCode{Span: item.span, Text: item.text, scope: item.scope, codes: item.codes, silenced: s.silenced}
	}
	return out
}

func (s *suppressions) used(item disabledItem) bool {
	for range s.silenced.within(item.scope, item.codes) {
		return true
	}
	return false
}

func (p *pass) reportUnusedDirectives(suppressed *suppressions) {
	if !p.active(rule.CodeUnusedDirective) {
		return
	}
	suppressed.silenced.sort()
	for items := range runsOf(suppressed.items, func(item disabledItem) int { return item.place.directive }) {
		if slices.ContainsFunc(items, func(item disabledItem) bool { return item.codes.Has(rule.CodeUnusedDirective) }) {
			continue
		}
		for i := range items {
			items[i].unused = !suppressed.used(items[i]) && p.reportableWhenUnused(items[i])
		}
		p.reportUnusedItems(items)
	}
}

func runsOf[T any](items []T, key func(T) int) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		for start := 0; start < len(items); {
			end := start + 1
			for end < len(items) && key(items[end]) == key(items[start]) {
				end++
			}
			if !yield(items[start:end]) {
				return
			}
			start = end
		}
	}
}

func (p *pass) reportUnusedItems(items []disabledItem) {
	d := p.directives[items[0].place.directive]
	commentUnused := d.parsed.Problem == nil && allUnused(items) &&
		!slices.ContainsFunc(d.parsed.Pairs, func(pair directive.Pair) bool { return !pair.Is(directive.Disable) })
	for list := range runsOf(items, func(item disabledItem) int { return item.place.pair }) {
		pair := d.parsed.Pairs[list[0].place.pair]
		use := listUse{directive: d, pair: pair, listed: directive.Items(pair), commentUnused: commentUnused, unused: allUnused(list)}
		for _, item := range list {
			if !item.unused {
				continue
			}
			var fixes []finding.Fix
			if item.place.item >= 0 {
				fixes = append(fixes, p.removeDisabled(use, item))
			}
			p.report(rule.CodeUnusedDirective, item.span, unusedMessage(item), fixes...)
		}
	}
}

func allUnused(items []disabledItem) bool {
	return !slices.ContainsFunc(items, func(item disabledItem) bool { return !item.unused })
}

type listUse struct {
	directive     directiveComment
	pair          directive.Pair
	listed        []directive.Item
	commentUnused bool
	unused        bool
}

func (p *pass) reportableWhenUnused(item disabledItem) bool {
	if p.directives[item.place.directive].placement != placedBeforeCommand {
		return false
	}
	if slices.ContainsFunc(sourceDependentCodes, item.codes.Has) {
		return false
	}
	code, single := item.codes.Single()
	if !single {
		return true
	}
	m, known := catalog[code]
	if !known {
		return !code.Parser()
	}
	return p.settings.runs(m.Optional)
}

func unusedMessage(item disabledItem) string {
	name := item.text
	if code, single := item.codes.Single(); single {
		name = code.String()
		if _, known := catalog[code]; !known {
			return name + " is not a check shell-lsp runs, so disabling it silences nothing here."
		}
	}
	return "Nothing here is silenced by disabling " + name + ", so it can be removed from the directive."
}

func (sc *script) removeDisabled(use listUse, item disabledItem) finding.Fix {
	d, listed := use.directive, use.listed
	switch {
	case use.commentUnused:
		return finding.SafeFix("Remove the unused directive", sc.removeComment(d.span))
	case use.unused || len(listed) == 1:
		start := d.at(use.pair.KeyOffset)
		for start > d.span.Start && char.Blank(sc.text[start-1]) {
			start--
		}
		return finding.SafeFix("Remove the unused disable list", textedit.Edit{Start: start, End: d.at(use.pair.ValueEnd)})
	}
	k := item.place.item
	title := "Remove " + item.text + " from the directive"
	if k+1 < len(listed) {
		return finding.SafeFix(title, textedit.Edit{Start: d.at(listed[k].Offset), End: d.at(listed[k+1].Offset)})
	}
	return finding.SafeFix(title, textedit.Edit{Start: d.at(listed[k-1].End), End: d.at(listed[k].End)})
}

func (sc *script) removeComment(span textspan.Span) textedit.Edit {
	start := textline.Start(sc.text, span.Start)
	if strings.TrimLeft(sc.text[start:span.Start], " \t") == "" {
		end := span.End
		if end < len(sc.text) && sc.text[end] == char.Newline {
			end++
		}
		return textedit.Edit{Start: start, End: end}
	}
	start = span.Start
	for start > 0 && char.Blank(sc.text[start-1]) {
		start--
	}
	return textedit.Edit{Start: start, End: span.End}
}
