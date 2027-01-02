package lint

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/directive"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type placement uint8

const (
	placedBeforeCommand placement = iota
	placedAfterCommand
	placedInContinuation
	placedBeforeBranch
	placedBeforeCloser
	placedBeforeCaseBranch
)

func (pl placement) inert() bool { return pl == placedBeforeCloser || pl == placedBeforeCaseBranch }

type directiveComment struct {
	span        textspan.Span
	parsed      directive.Directive
	placement   placement
	interrupted textspan.Span
}

func (d directiveComment) at(offset int) int { return d.span.Start + offset }

func parseDirectives(tree *parser.Tree) []directiveComment {
	var out []directiveComment
	for _, c := range tree.Comments {
		parsed, ok := directive.Parse("#" + c.Text)
		if !ok {
			continue
		}
		out = append(out, directiveComment{span: c.Span, parsed: parsed, placement: lexicalPlacement(tree, c.Span)})
	}
	slices.SortFunc(out, func(a, b directiveComment) int { return cmp.Compare(a.span.Start, b.span.Start) })
	return out
}

func lexicalPlacement(tree *parser.Tree, comment textspan.Span) placement {
	text := tree.Text()
	start := logicalLineStart(tree, comment.Start)
	before := strings.TrimSpace(text[start:comment.Start])
	if before != "" && !opensCommand(tree, before, start+strings.Index(text[start:comment.Start], before)) {
		return placedAfterCommand
	}
	_, pl := followingKeyword(text[nextToken(text, comment.End):])
	return pl
}

func logicalLineStart(tree *parser.Tree, offset int) int {
	text := tree.Text()
	start := textline.Start(text, offset)
	for start > 1 && text[start-2] == char.Backslash && !escaped(text, start-2) && !insideComment(tree, start-2) {
		start = textline.Start(text, start-1)
	}
	return start
}

func escaped(text string, offset int) bool {
	backslashes := 0
	for i := offset - 1; i >= 0 && text[i] == char.Backslash; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func insideComment(tree *parser.Tree, offset int) bool {
	i := sort.Search(len(tree.Comments), func(i int) bool { return tree.Comments[i].Span.End > offset })
	return i < len(tree.Comments) && tree.Comments[i].Span.Start <= offset
}

var commandOpeningKeywords = setOf("then", "do", "else", "elif", "if", "while", "until")

func opensCommand(tree *parser.Tree, code string, start int) bool {
	last := len(code) - 1
	switch {
	case strings.HasSuffix(code, "&&"), strings.HasSuffix(code, "|&"), strings.HasSuffix(code, "=("):
		return false
	case code[last] == char.Semicolon || code[last] == char.Ampersand || code[last] == char.LeftParen:
		return !escaped(code, last)
	}
	field := code[strings.LastIndexAny(code, " \t\n;&|")+1:]
	if field == "{" {
		return true
	}
	return commandOpeningKeywords[field] && keywordAt(tree, field, start+len(code)-len(field))
}

func keywordAt(tree *parser.Tree, name string, offset int) bool {
	i := sort.Search(len(tree.Keywords), func(i int) bool { return tree.Keywords[i].Span.Start >= offset })
	return i < len(tree.Keywords) && tree.Keywords[i].Span.Start == offset && tree.Keywords[i].Name == name
}

func nextToken(text string, from int) int {
	for from < len(text) {
		switch text[from] {
		case char.Space, char.Tab, char.CarriageReturn, char.Newline:
			from++
		case char.Hash:
			from = textline.End(text, from)
		default:
			return from
		}
	}
	return from
}

var keywordPlacements = []struct {
	keyword   string
	placement placement
}{
	{"then", placedBeforeBranch},
	{"else", placedBeforeBranch},
	{"elif", placedBeforeBranch},
	{"do", placedBeforeBranch},
	{"fi", placedBeforeCloser},
	{"done", placedBeforeCloser},
	{"esac", placedBeforeCloser},
	{"}", placedBeforeCloser},
}

func followingKeyword(rest string) (string, placement) {
	for _, token := range []string{";;", ")"} {
		if strings.HasPrefix(rest, token) {
			return token, placedBeforeCloser
		}
	}
	for _, k := range keywordPlacements {
		if after, ok := strings.CutPrefix(rest, k.keyword); ok && (after == "" || strings.ContainsRune(" \t\r\n;&|()<>", rune(after[0]))) {
			return k.keyword, k.placement
		}
	}
	return "", placedBeforeCommand
}

type itemPlace struct {
	directive, pair, item int
}

type disabledItem struct {
	scope    textspan.Span
	span     textspan.Span
	text     string
	codes    finding.CodeSet
	place    itemPlace
	hits     int
	findings []int
}

func (d disabledItem) matches(code finding.Code, at int) bool {
	return at >= d.scope.Start && at <= d.scope.End && d.codes.Has(code)
}

type suppressions struct {
	items    []disabledItem
	heredocs []parser.Heredoc
}

func (s *suppressions) covers(f finding.Finding) bool {
	return len(s.cover(f, -1)) > 0
}

func (s *suppressions) cover(f finding.Finding, index int) []int {
	if len(s.items) == 0 {
		return nil
	}
	at := s.anchor(f.Span.Start)
	var matched []int
	for i := range s.items {
		item := &s.items[i]
		if !item.matches(f.Code, at) {
			continue
		}
		item.hits++
		if index >= 0 {
			item.findings = append(item.findings, index)
		}
		matched = append(matched, i)
	}
	return matched
}

func (s *suppressions) anchor(offset int) int {
	i := sort.Search(len(s.heredocs), func(i int) bool { return s.heredocs[i].Body.End > offset })
	if i < len(s.heredocs) && s.heredocs[i].Body.Start <= offset {
		return s.heredocs[i].Span.Start
	}
	return offset
}

func outermostHeredocs(all []parser.Heredoc) []parser.Heredoc {
	sorted := slices.SortedFunc(slices.Values(all), func(a, b parser.Heredoc) int { return cmp.Compare(a.Body.Start, b.Body.Start) })
	out := sorted[:0]
	for _, h := range sorted {
		if h.Body.Start == h.Body.End || len(out) > 0 && h.Body.Start < out[len(out)-1].Body.End {
			continue
		}
		out = append(out, h)
	}
	return out
}

func (r *reporter) silenced(s *suppressions, f finding.Finding) bool {
	r.probes = append(r.probes, f)
	return s.covers(f)
}

func (sc *script) suppressions() *suppressions {
	out := &suppressions{}
	for di, d := range sc.directives {
		scope, ok := sc.directiveScope(d)
		if !ok {
			continue
		}
		for pi, pair := range d.parsed.Pairs {
			if pair.Is(directive.Disable) {
				out.items = append(out.items, disabledItems(d, pair, scope, itemPlace{directive: di, pair: pi})...)
			}
		}
	}
	if len(out.items) > 0 {
		out.heredocs = outermostHeredocs(sc.tree.Heredocs)
	}
	return out
}

func disabledItems(d directiveComment, pair directive.Pair, scope textspan.Span, place itemPlace) []disabledItem {
	items := directive.Items(pair)
	if items == nil {
		place.item = -1
		for text := range strings.SplitSeq(pair.Value, ",") {
			items = append(items, directive.Item{Text: text, Offset: pair.ValueOffset, End: pair.ValueEnd})
		}
	}
	var out []disabledItem
	for i, item := range items {
		codes, err := finding.ParseCodeItem(item.Text)
		if err != nil {
			continue
		}
		at := place
		if at.item >= 0 {
			at.item = i
		}
		out = append(out, disabledItem{
			scope: scope, span: textspan.Span{Start: d.at(item.Offset), End: d.at(item.End)}, text: item.Text,
			codes: codes, place: at,
		})
	}
	return out
}

type fileWide struct {
	optional rule.OptionalSet
	profile  rule.Profile
	extended bool
	shell    bool
}

func fileWideSettings(directives []directiveComment, firstCommand int, opts Options) fileWide {
	out := fileWide{profile: opts.Profile, extended: !opts.NoExtendedAnalysis, shell: namesShell(directives)}
	for _, name := range opts.Optional {
		out.optional.Enable(name)
	}
	extendedSet := false
	for _, d := range directives {
		if d.span.End > firstCommand {
			continue
		}
		for _, value := range d.parsed.Values(directive.Enable) {
			for name := range strings.SplitSeq(value, ",") {
				out.optional.Enable(name)
			}
		}
		if value, found := d.parsed.Value(directive.ExtendedAnalysis); found && !extendedSet {
			if extended, ok := parseBool(value); ok {
				out.extended, extendedSet = extended, true
			}
		}
	}
	return out
}

func namesShell(directives []directiveComment) bool {
	return slices.ContainsFunc(directives, func(d directiveComment) bool {
		_, found := d.parsed.Value(directive.Shell)
		return found
	})
}

func parseBool(value string) (bool, bool) {
	switch value {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

func (f fileWide) runs(c rule.Optional) bool { return c == rule.NotOptional || f.enabled(c) }

func (f fileWide) enabled(c rule.Optional) bool { return f.chosen(c) || f.profile.Enables(c) }

func (f fileWide) chosen(c rule.Optional) bool { return f.optional.Has(c) }

func firstCommandStart(tree *parser.Tree) int {
	if len(tree.File.Stmts) > 0 {
		if span, ok := tree.NodeSpan(tree.File.Stmts[0]); ok {
			return span.Start
		}
	}
	return len(tree.Text())
}

func (sc *script) directiveScope(d directiveComment) (textspan.Span, bool) {
	switch {
	case d.placement.inert():
		return textspan.Span{}, false
	case d.span.End <= sc.firstCommand:
		return textspan.Span{Start: 0, End: len(sc.text)}, true
	case d.placement == placedAfterCommand:
		return textspan.Span{Start: logicalLineStart(sc.tree, d.span.Start), End: d.span.Start}, true
	case d.placement == placedInContinuation:
		return d.interrupted, true
	}
	i := sort.Search(len(sc.stmts), func(i int) bool { return sc.stmts[i].Start >= d.span.End })
	if i == len(sc.stmts) {
		return textspan.Span{}, false
	}
	return sc.stmts[i], true
}
