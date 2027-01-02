package finding

import (
	"cmp"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Tag uint8

const (
	TagNone Tag = iota
	TagUnnecessary
	TagDeprecated
)

type Finding struct {
	Code     Code
	Severity Severity
	Tag      Tag
	Span     textspan.Span
	Message  string
	Fixes    []Fix
}

func Sort(findings []Finding) {
	slices.SortStableFunc(findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Span.Start, b.Span.Start), cmp.Compare(a.Code, b.Code), cmp.Compare(a.Span.End, b.Span.End))
	})
}
