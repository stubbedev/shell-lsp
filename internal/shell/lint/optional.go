package lint

import (
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
)

type OptionalCheck struct {
	Name    string
	Summary string
	Codes   []finding.Code
}

func OptionalChecks() []OptionalCheck {
	out := make([]OptionalCheck, 0, rule.OptionalCount-1)
	for c := rule.NotOptional + 1; c < rule.OptionalCount; c++ {
		check := OptionalCheck{Name: c.String(), Summary: c.Changes()}
		for _, code := range Codes() {
			if catalog[code].Optional == c {
				check.Codes = append(check.Codes, code)
			}
		}
		out = append(out, check)
	}
	return out
}
