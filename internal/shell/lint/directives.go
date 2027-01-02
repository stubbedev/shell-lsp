package lint

import (
	"cmp"
	"iter"
	"slices"
	"sort"
	"strings"
	"unicode"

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
	lineStart   int
	next        int
}

func (d directiveComment) at(offset int) int { return d.span.Start + offset }

func parseDirectives(tree *parser.Tree) []directiveComment {
	var out []directiveComment
	around := surroundings{tree: tree}
	for _, c := range tree.Comments {
		parsed, ok := directive.Parse("#" + c.Text)
		if !ok {
			continue
		}
		d := directiveComment{span: c.Span, parsed: parsed, lineStart: around.logicalLineStart(c.Span.Start), next: around.nextToken(c.Span.End)}
		d.placement = d.lexicalPlacement(tree)
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b directiveComment) int { return cmp.Compare(a.span.Start, b.span.Start) })
	return out
}

func (d directiveComment) lexicalPlacement(tree *parser.Tree) placement {
	text := tree.Text()
	before := strings.TrimLeftFunc(text[d.lineStart:d.span.Start], unicode.IsSpace)
	start := d.span.Start - len(before)
	before = strings.TrimRightFunc(before, unicode.IsSpace)
	if before != "" && !opensCommand(tree, before, start) {
		return placedAfterCommand
	}
	_, pl := followingKeyword(text[d.next:])
	return pl
}

// surroundings finds what stands around one comment after another, and
// remembers the last answers so that comments which share a line or follow each
// other do not read the same text again.
type surroundings struct {
	tree *parser.Tree

	lineOffset, lineStart int
	blankFrom, blankEnd   int
}

func (s *surroundings) logicalLineStart(offset int) int {
	if offset < s.lineOffset {
		s.lineOffset, s.lineStart = 0, 0
	}
	text := s.tree.Text()
	var start int
	for end := offset; ; end = start - 1 {
		newline := strings.LastIndexByte(text[s.lineOffset:end], char.Newline)
		if newline < 0 {
			start = s.lineStart
			break
		}
		start = s.lineOffset + newline + 1
		if start < 2 || text[start-2] != char.Backslash || escaped(text, start-2) || insideComment(s.tree, start-2) {
			break
		}
	}
	s.lineOffset, s.lineStart = offset, start
	return start
}

func (s *surroundings) nextToken(from int) int {
	s.blankFrom, s.blankEnd = from, s.tokenAfter(from)
	return s.blankEnd
}

func (s *surroundings) tokenAfter(from int) int {
	text := s.tree.Text()
	for from < len(text) {
		switch text[from] {
		case char.Newline:
			if s.blankFrom <= from && from < s.blankEnd {
				return s.blankEnd
			}
			from++
		case char.Space, char.Tab, char.CarriageReturn:
			from++
		case char.Hash:
			from = textline.End(text, from)
		default:
			return from
		}
	}
	return from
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
	scope  textspan.Span
	span   textspan.Span
	text   string
	codes  finding.CodeSet
	place  itemPlace
	unused bool
}

type suppressions struct {
	items    []disabledItem
	heredocs []parser.Heredoc
	scopes   map[finding.Code][]textspan.Span
	silenced silencedFindings
}

func (s *suppressions) covers(f finding.Finding) bool {
	if len(s.items) == 0 {
		return false
	}
	return s.disabledAt(f.Code, s.anchor(f.Span.Start))
}

func (s *suppressions) silence(f finding.Finding, index int) bool {
	if len(s.items) == 0 {
		return false
	}
	at := s.anchor(f.Span.Start)
	if !s.disabledAt(f.Code, at) {
		return false
	}
	s.silenced[f.Code] = append(s.silenced[f.Code], silencedFinding{at: at, index: index})
	return true
}

func (s *suppressions) disabledAt(code finding.Code, at int) bool {
	scopes, known := s.scopes[code]
	if !known {
		scopes = s.scopesOf(code)
		s.scopes[code] = scopes
	}
	i := sort.Search(len(scopes), func(i int) bool { return scopes[i].End >= at })
	return i < len(scopes) && scopes[i].Start <= at
}

func (s *suppressions) scopesOf(code finding.Code) []textspan.Span {
	var scopes []textspan.Span
	for i := range s.items {
		if s.items[i].codes.Has(code) {
			scopes = append(scopes, s.items[i].scope)
		}
	}
	slices.SortFunc(scopes, func(a, b textspan.Span) int { return cmp.Compare(a.Start, b.Start) })
	joined := scopes[:0]
	for _, scope := range scopes {
		if last := len(joined) - 1; last >= 0 && scope.Start <= joined[last].End {
			joined[last].End = max(joined[last].End, scope.End)
			continue
		}
		joined = append(joined, scope)
	}
	return joined
}

const unreported = -1

type silencedFinding struct {
	at, index int
}

type silencedFindings map[finding.Code][]silencedFinding

func (s silencedFindings) sort() {
	for _, found := range s {
		slices.SortFunc(found, func(a, b silencedFinding) int {
			return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.index, b.index))
		})
	}
}

func (s silencedFindings) within(scope textspan.Span, codes finding.CodeSet) iter.Seq[silencedFinding] {
	return func(yield func(silencedFinding) bool) {
		for code, found := range s {
			if !codes.Has(code) {
				continue
			}
			first := sort.Search(len(found), func(i int) bool { return found[i].at >= scope.Start })
			for _, f := range found[first:] {
				if f.at > scope.End {
					break
				}
				if !yield(f) {
					return
				}
			}
		}
	}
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
		out.scopes, out.silenced = map[finding.Code][]textspan.Span{}, silencedFindings{}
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
		return textspan.Span{Start: d.lineStart, End: d.span.Start}, true
	case d.placement == placedInContinuation:
		return d.interrupted, true
	}
	i := sort.Search(len(sc.stmts), func(i int) bool { return sc.stmts[i].Start >= d.span.End })
	if i == len(sc.stmts) {
		return textspan.Span{}, false
	}
	return sc.stmts[i], true
}
