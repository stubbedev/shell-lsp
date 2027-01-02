package format

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var ErrNotIdempotent = errors.New("formatter output is not stable")

type settings[B, U any] struct {
	Indent           U
	BinaryNextLine   B
	SwitchCaseIndent B
	SpaceRedirects   B
	KeepPadding      B
	FunctionNextLine B
	Simplify         B
	Minify           B
}

func (s settings[B, U]) zip[B2, U2 any](other settings[B, U], flag func(B, B) B2, size func(U, U) U2) settings[B2, U2] {
	return settings[B2, U2]{
		Indent:           size(s.Indent, other.Indent),
		BinaryNextLine:   flag(s.BinaryNextLine, other.BinaryNextLine),
		SwitchCaseIndent: flag(s.SwitchCaseIndent, other.SwitchCaseIndent),
		SpaceRedirects:   flag(s.SpaceRedirects, other.SpaceRedirects),
		KeepPadding:      flag(s.KeepPadding, other.KeepPadding),
		FunctionNextLine: flag(s.FunctionNextLine, other.FunctionNextLine),
		Simplify:         flag(s.Simplify, other.Simplify),
		Minify:           flag(s.Minify, other.Minify),
	}
}

type Options settings[bool, uint]

type Style settings[*bool, *uint]

func (s Style) Over(base Style) Style {
	return Style(settings[*bool, *uint](s).zip(settings[*bool, *uint](base), firstSet[bool], firstSet[uint]))
}

func (s Style) Options() Options {
	return Options(settings[*bool, *uint](s).zip(settings[*bool, *uint]{}, orZero[bool], orZero[uint]))
}

func firstSet[T any](preferred, fallback *T) *T {
	if preferred != nil {
		return preferred
	}
	return fallback
}

func orZero[T any](preferred, fallback *T) T {
	if set := firstSet(preferred, fallback); set != nil {
		return *set
	}
	var zero T
	return zero
}

func Format(script *parser.Parsed, opts Options) (string, error) {
	if len(script.Errors) > 0 {
		first := script.Errors[0]
		return "", fmt.Errorf("cannot format a document with syntax errors: line %d: %s", script.Line(first.Span.Start), first.Message)
	}
	file := script.File
	if opts.Simplify {
		fresh, err := parse(script.Text(), script.Lang(), true)
		if err != nil {
			return "", err
		}
		file = fresh
	}
	once, err := render(file, script.Shell, opts, len(script.Text()))
	if err != nil {
		return "", err
	}
	if once == script.Text() {
		return once, nil
	}
	reparsed, err := parse(once, script.Lang(), opts.Simplify)
	if err != nil {
		return "", fmt.Errorf("%w: the formatted %s no longer parses: %w", ErrNotIdempotent, script.Dialect, err)
	}
	twice, err := render(reparsed, script.Shell, opts, len(once))
	if err != nil {
		return "", err
	}
	if once != twice {
		return "", fmt.Errorf("%w for this %s document; refusing to format", ErrNotIdempotent, script.Dialect)
	}
	return once, nil
}

func parse(text string, lang dialect.Language, simplify bool) (*syntax.File, error) {
	file, err := syntax.NewParser(syntax.Variant(lang), syntax.KeepComments, syntax.SharedText(text, 0)).Parse(strings.NewReader(text))
	if err != nil {
		return nil, fmt.Errorf("parsing %s for formatting: %w", lang, err)
	}
	if simplify {
		syntax.Simplify(file)
	}
	return file, nil
}

func render(file *syntax.File, shell dialect.Shell, opts Options, sizeHint int) (string, error) {
	printer := syntax.NewPrinter(
		syntax.PrinterVariant(shell.Lang()),
		syntax.Indent(opts.Indent),
		syntax.BinaryNextLine(opts.BinaryNextLine),
		syntax.SwitchCaseIndent(opts.SwitchCaseIndent),
		syntax.SpaceRedirects(opts.SpaceRedirects),
		syntax.KeepPadding(opts.KeepPadding), //nolint:staticcheck // shfmt still honours keep_padding from .editorconfig, so matching its output needs it
		syntax.FunctionNextLine(opts.FunctionNextLine),
		syntax.Minify(opts.Minify),
	)
	var out strings.Builder
	out.Grow(sizeHint)
	if err := printer.Print(&out, file); err != nil {
		return "", fmt.Errorf("printing formatted %s: %w", shell.Dialect, err)
	}
	return out.String(), nil
}

func RangeEdits(text string, edits []textedit.Edit, selection, together []textspan.Span) []textedit.Edit {
	var out []textedit.Edit
	first, reach, next := 0, 0, 0
	flush := func(end int) {
		group := edits[first:end]
		if slices.ContainsFunc(group, func(e textedit.Edit) bool { return touchesAny(e, selection) }) {
			out = append(out, group...)
		}
		first = end
	}
	aligned := alignedAfter(text, edits)
	for i, e := range edits {
		if e.Start >= reach && (i == 0 || aligned[i-1]) {
			flush(i)
		}
		for next < len(together) && together[next].Start < extent(e.Start, e.End) {
			reach = max(reach, together[next].End)
			next++
		}
	}
	flush(len(edits))
	return out
}

func alignedAfter(text string, edits []textedit.Edit) []bool {
	moved := diff(wordsOf(text), wordsOf(textedit.Apply(text, edits)))
	out := make([]bool, len(edits))
	x, y, delta, last := 0, 0, 0, 0
	for i, e := range edits {
		kept := len(wordsOf(text[last:e.Start]))
		x += kept + len(wordsOf(text[e.Start:e.End]))
		y += kept + len(wordsOf(e.NewText))
		last = e.End
		for len(moved) > 0 && moved[0].aEnd <= x && moved[0].bEnd <= y {
			delta = moved[0].bEnd - moved[0].aEnd
			moved = moved[1:]
		}
		out[i] = y-x == delta && (len(moved) == 0 || x <= moved[0].aStart && y <= moved[0].bStart)
	}
	return out
}

func wordsOf(s string) []string {
	var out []string
	for start := 0; start < len(s); {
		c := s[start]
		if c <= char.Space {
			start++
			continue
		}
		end := start + 1
		for wordByte(c) && end < len(s) && wordByte(s[end]) {
			end++
		}
		out = append(out, s[start:end])
		start = end
	}
	return out
}

func wordByte(c byte) bool {
	return c >= utf8.RuneSelf || c == char.Underscore || char.Digit(c) || char.Letter(c)
}

func touchesAny(e textedit.Edit, spans []textspan.Span) bool {
	return slices.ContainsFunc(spans, func(s textspan.Span) bool {
		return e.Start < extent(s.Start, s.End) && s.Start < extent(e.Start, e.End)
	})
}

func extent(start, end int) int { return max(end, start+1) }
