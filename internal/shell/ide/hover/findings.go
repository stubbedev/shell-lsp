package hover

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const (
	sectionSeparator = "\n\n---\n\n"
	previewLines     = 6
	previewBytes     = 1 << 10
	ellipsis         = "…"
	exampleLines     = 6
	exampleLanguage  = "bash"
	diffLanguage     = "diff"
)

var fixLabels = map[finding.Safety]string{
	finding.Safe:   "**Fix** (safe):",
	finding.Review: "**Fix** (changes behaviour, review it):",
}

func WithFindings(in Input, r Result) Result {
	r, _ = newHoverer(in).withFindings(r, true)
	return r
}

func (h hoverer) withFindings(r Result, ok bool) (Result, bool) {
	findings := h.findingsAt()
	if len(findings) == 0 {
		return r, ok
	}
	sections := make([]string, 0, len(findings)+1)
	for _, f := range findings {
		sections = append(sections, h.findingDoc(f))
	}
	if !ok {
		return Result{Markdown: strings.Join(sections, sectionSeparator), Span: findings[0].Span}, true
	}
	sections = append(sections, r.Markdown)
	return Result{Markdown: strings.Join(sections, sectionSeparator), Span: r.Span}, true
}

func (h hoverer) findingsAt() []finding.Finding {
	if h.Lint == nil {
		return nil
	}
	report, enabled := h.Lint()
	if !enabled {
		return nil
	}
	var out []finding.Finding
	for _, f := range report.Findings {
		if f.Span.Covers(h.Offset) {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b finding.Finding) int {
		return cmp.Or(cmp.Compare(a.Span.Start, b.Span.Start), cmp.Compare(a.Code, b.Code))
	})
	return out
}

func (h hoverer) findingDoc(f finding.Finding) string {
	info, known := lint.Describe(f.Code)
	if !known {
		info = lint.CodeInfo{Code: f.Code, Severity: f.Severity}
	}
	parts := []string{codeHeader(info)}
	if len(f.Fixes) > 0 {
		parts = append(parts, h.fixPreview(f.Fixes[0]))
	}
	if info.Example != "" && strings.Count(info.Example, "\n") < exampleLines {
		parts = append(parts, "For example:\n\n"+fenced(exampleLanguage, info.Example))
	}
	parts = append(parts, "Silence it with `# shellcheck disable="+f.Code.String()+"` on the line above the command.", references(f.Code))
	return strings.Join(parts, "\n\n")
}

func (h hoverer) fixPreview(fix finding.Fix) string {
	label := fixLabels[fix.Safety] + " " + fix.Title
	before, after, ok := changedLines(h.text, fix.Edits)
	if !ok {
		return label
	}
	return label + "\n\n" + fenced(diffLanguage, lineDiff(before, after))
}

func changedLines(text string, edits []textedit.Edit) (before, after []string, ok bool) {
	if len(edits) == 0 {
		return nil, nil, false
	}
	lo, hi := edits[0].Start, edits[0].End
	for _, e := range edits[1:] {
		lo, hi = min(lo, e.Start), max(hi, e.End)
	}
	if lo < 0 || hi > len(text) {
		return nil, nil, false
	}
	shown := previewWindow(text, lo, hi)
	shifted := make([]textedit.Edit, 0, len(edits))
	for _, e := range edits {
		if e.Start > shown.span.End {
			continue
		}
		newText := e.NewText
		if e.End > shown.span.End {
			newText = newText[:runeStart(newText, min(len(newText), previewBytes))]
		}
		shifted = append(shifted, textedit.Edit{Start: e.Start - shown.span.Start, End: min(e.End, shown.span.End) - shown.span.Start, NewText: newText})
	}
	original := text[shown.span.Start:shown.span.End]
	before = shown.lines(original)
	after = shown.lines(textedit.Apply(original, shifted))
	if len(before) > previewLines || len(after) > previewLines {
		return nil, nil, false
	}
	return before, after, true
}

// window is the part of a text that a preview shows: whole lines, or what
// surrounds the start of the change when a line is too long to show.
type window struct {
	span                 textspan.Span
	cutBefore, cutBehind bool
}

func previewWindow(text string, lo, hi int) window {
	w := window{span: textspan.Span{Start: runeStart(text, max(0, lo-previewBytes)), End: runeStart(text, min(len(text), hi+previewBytes, lo+2*previewBytes))}}
	if at := strings.LastIndexByte(text[w.span.Start:lo], char.Newline); at >= 0 {
		w.span.Start += at + 1
	} else {
		w.cutBefore = w.span.Start > 0
	}
	if hi > w.span.End {
		w.cutBehind = true
		return w
	}
	if at := strings.IndexByte(text[hi:w.span.End], char.Newline); at >= 0 {
		w.span.End = hi + at
	} else {
		w.cutBehind = w.span.End < len(text)
	}
	return w
}

func (w window) lines(text string) []string {
	if w.cutBefore {
		text = ellipsis + text
	}
	if w.cutBehind {
		text += ellipsis
	}
	return strings.Split(text, "\n")
}

func runeStart(text string, at int) int {
	for at > 0 && at < len(text) && !utf8.RuneStart(text[at]) {
		at--
	}
	return at
}

func lineDiff(before, after []string) string {
	common := 0
	for common < min(len(before), len(after)) && before[common] == after[common] {
		common++
	}
	trailing := 0
	for trailing < min(len(before), len(after))-common && before[len(before)-1-trailing] == after[len(after)-1-trailing] {
		trailing++
	}
	var sb strings.Builder
	write := func(prefix string, lines []string) {
		for _, line := range lines {
			sb.WriteString(prefix + line + "\n")
		}
	}
	write(" ", before[:common])
	write("-", before[common:len(before)-trailing])
	write("+", after[common:len(after)-trailing])
	write(" ", before[len(before)-trailing:])
	return strings.TrimSuffix(sb.String(), "\n")
}

func fenced(language, body string) string {
	longest, run := 0, 0
	for i := range len(body) {
		if body[i] != char.Backtick {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	ticks := strings.Repeat("`", max(3, longest+1))
	return ticks + language + "\n" + body + "\n" + ticks
}
