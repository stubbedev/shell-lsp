package hover

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/directive"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const suppressedSampleSize = 5

func OptionalCheckDoc(name string) string {
	if name == finding.All {
		return "Every optional check."
	}
	checks := lint.OptionalChecks()
	i := slices.IndexFunc(checks, func(check lint.OptionalCheck) bool { return check.Name == name })
	if i < 0 {
		return ""
	}
	check := checks[i]
	if len(check.Codes) == 0 {
		return check.Summary
	}
	codes := make([]string, len(check.Codes))
	for j, code := range check.Codes {
		codes[j] = "`" + code.String() + "`"
	}
	return "Turns on " + strings.Join(codes, ", ") + "."
}

func (h hoverer) directive() (Result, bool) {
	for _, comment := range h.Tree.Comments {
		if !comment.Span.Covers(h.Offset) {
			continue
		}
		d, ok := directive.Parse(h.text[comment.Span.Start:comment.Span.End])
		if !ok {
			return Result{}, false
		}
		at := h.Offset - comment.Span.Start
		for _, pair := range d.Pairs {
			key, known := pair.Key()
			if !known {
				continue
			}
			keySpan := textspan.Span{Start: comment.Span.Start + pair.KeyOffset, End: comment.Span.Start + pair.KeyOffset + len(pair.Name)}
			if keySpan.Covers(h.Offset) {
				return Result{Markdown: "**" + key.String() + "**\n\n" + key.Doc(), Span: keySpan}, true
			}
			if !(textspan.Span{Start: pair.ValueOffset, End: pair.ValueEnd}).Touches(at) {
				continue
			}
			for _, item := range directive.Items(pair) {
				span := textspan.Span{Start: comment.Span.Start + item.Offset, End: comment.Span.Start + item.End}
				if span.Covers(h.Offset) {
					return h.directiveValue(key, item.Text, span)
				}
			}
		}
		return Result{}, false
	}
	return Result{}, false
}

func (h hoverer) directiveValue(key directive.Key, value string, span textspan.Span) (Result, bool) {
	switch key.Value() {
	case directive.Codes:
		return Result{Markdown: h.disabledDoc(value, span), Span: span}, value != ""
	case directive.OptionalChecks:
		return Result{Markdown: "**" + value + "**\n\n" + OptionalCheckDoc(value), Span: span}, value != ""
	case directive.File, directive.Directory, directive.ShellName, directive.Boolean:
		return Result{}, false
	}
	panic(fmt.Sprintf("hover: directive key %s has no value kind", key))
}

func (h hoverer) disabledDoc(value string, span textspan.Span) string {
	var sb strings.Builder
	switch code, err := finding.ParseCode(value); {
	case value == finding.All:
		sb.WriteString("**all**\n\nEvery check.")
	case err == nil:
		info, known := lint.Describe(code)
		if !known {
			return "**" + code.String() + "** is not a check shell-lsp runs.\n\n[" + referenceTitle(code) + "](" + code.Reference() + ")"
		}
		sb.WriteString(CodeDoc(info))
	default:
		sb.WriteString("**" + value + "**\n\nEvery check in this range.")
	}
	if h.Lint == nil {
		return sb.String()
	}
	if report, ok := h.Lint(); ok {
		sb.WriteString("\n\n" + h.silenced(report, span))
	}
	return sb.String()
}

func (h hoverer) silenced(report lint.Report, span textspan.Span) string {
	for _, d := range report.Disabled {
		if d.Span != span {
			continue
		}
		switch suppressed := d.Suppressed(); len(suppressed) {
		case 0:
			return "Silences nothing here."
		default:
			n := len(suppressed)
			var sb strings.Builder
			sb.WriteString("Silences " + plural(n, "finding") + " here:")
			for _, i := range suppressed[:min(n, suppressedSampleSize)] {
				f := report.Suppressed[i]
				fmt.Fprintf(&sb, "\n- line %d, %s: %s", h.Tree.SourceLine(f.Span.Start), f.Code, f.Message)
			}
			if n > suppressedSampleSize {
				sb.WriteString("\n- and " + strconv.Itoa(n-suppressedSampleSize) + " more")
			}
			return sb.String()
		}
	}
	return "Silences nothing here."
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
