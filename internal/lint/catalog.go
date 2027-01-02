package lint

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/finding"
)

func Codes() []finding.Code {
	out := make([]finding.Code, 0, len(catalog))
	for code := range catalog {
		out = append(out, code)
	}
	slices.Sort(out)
	return out
}
