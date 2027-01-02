package nix

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/directive"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/host/nix/scope"
	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckrc"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

func UnusedDirectivesCheck() string {
	return rule.OptionalUnusedDirectives.String()
}

func directiveFinding(code finding.Code, span syntax.Span, message string, fixes ...finding.Fix) finding.Finding {
	return finding.Finding{Code: code, Severity: rule.Directives[code].Severity, Span: span, Message: message, Fixes: fixes}
}

type suppression struct {
	scope   syntax.Span
	span    syntax.Span
	text    string
	codes   finding.CodeSet
	comment int
	listed  bool
	hits    int
}

func (s suppression) covers(f finding.Finding) bool {
	return s.scope.Start <= f.Span.Start && f.Span.Start <= s.scope.End && s.codes.Has(f.Code)
}

func unsuppressed(tree *syntax.File, findings []finding.Finding) []finding.Finding {
	all := suppressions(tree)
	kept := silence(silence(findings, foreignSkips(tree)), all)
	kept = append(kept, badCodes(tree)...)
	if optedIn(tree) {
		kept = append(kept, unusedDirectives(tree, all)...)
	}
	return kept
}

func silence(findings []finding.Finding, all []suppression) []finding.Finding {
	kept := make([]finding.Finding, 0, len(findings))
	for _, f := range findings {
		silenced := false
		for i := range all {
			if all[i].covers(f) {
				all[i].hits++
				silenced = true
			}
		}
		if !silenced {
			kept = append(kept, f)
		}
	}
	return kept
}

func parsedDirective(tree *syntax.File, comment syntax.Comment) (directive.Directive, bool) {
	if comment.Kind != syntax.LineComment {
		return directive.Directive{}, false
	}
	return directive.Parse(tree.Text[comment.Span.Start:comment.Span.End])
}

func suppressions(tree *syntax.File) []suppression {
	var out []suppression
	var starts map[int]syntax.Span
	for i, comment := range tree.Comments {
		parsed, ok := parsedDirective(tree, comment)
		if !ok {
			continue
		}
		items := disabledItems(comment, parsed)
		if len(items) == 0 {
			continue
		}
		if starts == nil {
			starts = outermostNodes(tree)
		}
		applied, applies := directiveScope(tree, i, starts)
		if !applies {
			continue
		}
		for _, item := range items {
			item.scope, item.comment = applied, i
			out = append(out, item)
		}
	}
	return out
}

func disabledItems(comment syntax.Comment, parsed directive.Directive) []suppression {
	var out []suppression
	for _, pair := range parsed.Pairs {
		if !pair.Is(directive.Disable) {
			continue
		}
		items := directive.Items(pair)
		listed := items != nil
		if !listed {
			for text := range strings.SplitSeq(pair.Value, ",") {
				items = append(items, directive.Item{Text: text, Offset: pair.ValueOffset, End: pair.ValueEnd})
			}
		}
		for _, item := range items {
			codes, err := finding.ParseCodeSet(item.Text)
			if err != nil {
				continue
			}
			span := syntax.Span{Start: comment.Span.Start + item.Offset, End: comment.Span.Start + item.End}
			out = append(out, suppression{span: span, text: item.Text, codes: codes, listed: listed})
		}
	}
	return out
}

func badCodes(tree *syntax.File) []finding.Finding {
	var out []finding.Finding
	for _, comment := range tree.Comments {
		parsed, ok := parsedDirective(tree, comment)
		if !ok {
			continue
		}
		for _, pair := range parsed.Pairs {
			if !pair.Is(directive.Disable) || pair.Value == "" {
				continue
			}
			if item, bad := firstBadCode(pair.Value); bad {
				span := syntax.Span{Start: comment.Span.Start + pair.ValueOffset, End: comment.Span.Start + pair.ValueEnd}
				out = append(out, directiveFinding(rule.CodeBadDisabledCode, span, fmt.Sprintf("%q is not a check code or range, so the directive does not silence it; write codes like SL8005 or ranges like SL8000-SL8099.", item)))
			}
		}
	}
	return out
}

func firstBadCode(value string) (string, bool) {
	for item := range strings.SplitSeq(value, ",") {
		if _, err := finding.ParseCodeSet(item); err != nil {
			return item, true
		}
	}
	return "", false
}

func optedIn(tree *syntax.File) bool {
	check := UnusedDirectivesCheck()
	for _, comment := range tree.Comments {
		if comment.Span.End > tree.Root.Span().Start {
			return false
		}
		parsed, ok := parsedDirective(tree, comment)
		if !ok {
			continue
		}
		for _, value := range parsed.Values(directive.Enable) {
			for name := range strings.SplitSeq(value, ",") {
				if name == check || name == finding.All {
					return true
				}
			}
		}
	}
	return false
}

func unusedDirectives(tree *syntax.File, all []suppression) []finding.Finding {
	var out []finding.Finding
	for i, item := range all {
		if item.hits > 0 || slices.ContainsFunc(all, func(other suppression) bool {
			return other.comment == item.comment && other.codes.Has(rule.CodeUnusedDirective)
		}) {
			continue
		}
		message := "Nothing here is silenced by disabling " + item.text + ", so it can be removed from the directive."
		out = append(out, directiveFinding(rule.CodeUnusedDirective, item.span, message, removeUnused(tree, all, i)...))
	}
	return out
}

func removeUnused(tree *syntax.File, all []suppression, i int) []finding.Fix {
	item := all[i]
	if !item.listed {
		return nil
	}
	comment := tree.Comments[item.comment]
	var same []suppression
	for _, other := range all {
		if other.comment == item.comment {
			same = append(same, other)
		}
	}
	parsed, _ := parsedDirective(tree, comment)
	allUnused := len(parsed.Pairs) == 1 && !slices.ContainsFunc(same, func(s suppression) bool { return s.hits > 0 })
	if allUnused && len(same) == strings.Count(parsed.Pairs[0].Value, ",")+1 {
		c := checker{tree: tree}
		return []finding.Fix{{Title: "Remove the unused directive", Safety: finding.Safe, Edits: []textedit.Edit{c.statementRemoval(comment.Span)}}}
	}
	j := slices.IndexFunc(same, func(s suppression) bool { return s.span == item.span })
	switch {
	case j+1 < len(same) && same[j+1].span.Start == item.span.End+1:
		return []finding.Fix{{Title: "Remove " + item.text + " from the directive", Safety: finding.Safe, Edits: []textedit.Edit{{Start: item.span.Start, End: same[j+1].span.Start}}}}
	case j > 0 && same[j-1].span.End == item.span.Start-1:
		return []finding.Fix{{Title: "Remove " + item.text + " from the directive", Safety: finding.Safe, Edits: []textedit.Edit{{Start: same[j-1].span.End, End: item.span.End}}}}
	}
	return nil
}

func UnusedDirectiveFindings(text string) []finding.Finding {
	tree := syntax.Parse(text)
	if len(tree.Errors) > 0 || optedIn(tree) {
		return nil
	}
	all := suppressions(tree)
	if len(all) == 0 {
		return nil
	}
	bare := *tree
	bare.Comments = nil
	table := scope.Resolve(tree)
	f := &file{src: text, tree: tree, table: table}
	f.discover()
	silence(check(&bare, table, f.quotingRisks()), all)
	return unusedDirectives(tree, all)
}

func (d *Document) IgnoreFixes(findings []finding.Finding) [][]finding.Fix {
	starts := outermostNodes(d.tree)
	inHeader := finding.PerCode(func(code finding.Code) (textedit.Edit, bool) {
		return shellcheckrc.HeaderDisableEdit(d.tree.Text, code)
	})
	out := make([][]finding.Fix, len(findings))
	for i, f := range findings {
		if !f.Code.Nix() || f.Code == hostcheck.CodeNixSyntax {
			continue
		}
		if edit, ok := d.ignoreHere(f, starts); ok {
			out[i] = append(out[i], finding.Fix{Title: "Ignore " + f.Code.String() + " here", Safety: finding.Review, Edits: []textedit.Edit{edit}})
		}
		if edit, ok := inHeader(f.Code); ok {
			out[i] = append(out[i], finding.Fix{Title: "Ignore " + f.Code.String() + " in this file", Safety: finding.Review, Edits: []textedit.Edit{edit}})
		}
	}
	return out
}

func (d *Document) ignoreHere(f finding.Finding, starts map[int]syntax.Span) (textedit.Edit, bool) {
	text := d.tree.Text
	lineStart := textline.Start(text, f.Span.Start)
	first := skipBlank(text, lineStart)
	if node, ok := starts[first]; ok && first > d.tree.Root.Span().Start && node.Start <= f.Span.Start && f.Span.Start <= node.End && d.betweenLines(lineStart) {
		return shellcheckrc.StatementDisableEdit(text, lineStart, textline.Indent(text, lineStart), f.Code)
	}
	lineEnd := textline.End(text, f.Span.Start)
	if !d.betweenLines(lineEnd+1) || slices.ContainsFunc(d.tree.TokensIn(syntax.Span{Start: lineStart, End: lineEnd}), func(t syntax.Token) bool {
		return t.Kind == syntax.TokLineComment || t.Kind == syntax.TokBlockComment
	}) {
		return textedit.Edit{}, false
	}
	return textedit.Edit{Start: lineEnd, End: lineEnd, NewText: " " + directive.Render(directive.Disable, f.Code.String())}, true
}

func (d *Document) betweenLines(lineStart int) bool {
	if lineStart == 0 {
		return true
	}
	tokens := d.tree.TokensIn(syntax.Span{Start: lineStart - 1, End: lineStart})
	return len(tokens) == 0 || tokens[0].Kind == syntax.TokWhitespace
}

func directiveScope(tree *syntax.File, i int, starts map[int]syntax.Span) (syntax.Span, bool) {
	text := tree.Text
	comment := tree.Comments[i].Span
	if comment.End <= tree.Root.Span().Start {
		return syntax.Span{End: len(text)}, true
	}
	lineStart := textline.Start(text, comment.Start)
	if strings.TrimSpace(text[lineStart:comment.Start]) != "" {
		return syntax.Span{Start: lineStart, End: comment.Start}, true
	}
	scope, ok := starts[nextCode(tree, i)]
	return scope, ok
}

func nextCode(tree *syntax.File, i int) int {
	at := skipBlank(tree.Text, tree.Comments[i].Span.End)
	for j := i + 1; j < len(tree.Comments) && tree.Comments[j].Span.Start == at; j++ {
		at = skipBlank(tree.Text, tree.Comments[j].Span.End)
	}
	return at
}

func outermostNodes(tree *syntax.File) map[int]syntax.Span {
	starts := map[int]syntax.Span{}
	syntax.Inspect(tree.Root, func(n syntax.Node) bool {
		span := n.Span()
		if _, known := starts[span.Start]; !known {
			starts[span.Start] = span
		}
		return true
	})
	return starts
}

var foreignMarkers = []struct {
	marker string
	codes  finding.CodeSet
}{
	{"deadnix: skip", hostcheck.DeadnixCodes()},
	{"statix: skip", hostcheck.StatixCodes()},
	{"statix skip", hostcheck.StatixCodes()},
}

func foreignSkips(tree *syntax.File) []suppression {
	var out []suppression
	for _, comment := range tree.Comments {
		body := tree.Text[comment.Span.Start:comment.Span.End]
		for _, m := range foreignMarkers {
			if strings.Contains(body, m.marker) {
				next := textline.Next(tree.Text, comment.Span.End)
				out = append(out, suppression{scope: syntax.Span{Start: comment.Span.End, End: textline.End(tree.Text, next)}, codes: m.codes})
			}
		}
	}
	return out
}
