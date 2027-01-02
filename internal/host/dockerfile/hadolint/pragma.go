package hadolint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func lineAfter(text string, offset int) int {
	end := strings.IndexByte(text[offset:], char.Newline)
	if end < 0 {
		return len(text)
	}
	return offset + end + 1
}

func lineStart(text string, offset int) int {
	return strings.LastIndexByte(text[:offset], char.Newline) + 1
}

func (c *checker) pragmas() {
	if !c.enabled(hostcheck.DL1001) {
		return
	}
	for _, p := range c.File.Pragmas() {
		if p.Kind == dockerfile.PragmaIgnore {
			c.report(hostcheck.DL1001, p.Span, "this comment hides findings from %s; fix them, or ignore them in .hadolint.yaml", codeNames(p.Codes))
		}
	}
}

func codeNames(codes []finding.Code) string {
	names := make([]string, len(codes))
	for i, c := range codes {
		names[i] = c.String()
	}
	return strings.Join(names, ", ")
}
