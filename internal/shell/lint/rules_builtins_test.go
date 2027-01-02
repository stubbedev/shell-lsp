package lint

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
)

func TestEmptyStatusIsNotAnInteger(t *testing.T) {
	t.Parallel()

	for script, want := range map[string]finding.Code{
		"f() {\n  return \"\"\n}\n": 2152,
		"exit ''\n":                 2242,
	} {
		var got []finding.Code
		for _, f := range Check(parser.Parse(script, dialect.Bash), nil, Options{}) {
			got = append(got, f.Code)
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("%q: codes %v, want [%s]", script, got, want)
		}
	}
}
