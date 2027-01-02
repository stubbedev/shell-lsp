package lint

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
)

func TestZshArithmeticOperandsYieldNoFindings(t *testing.T) {
	t.Parallel()

	for _, src := range []string{
		"x=abc\n(( #x ))\n",
		"c=a\nprint $(( ##$c + #$c ))\n",
		"(( ? )) || print failed\n",
		"(( # > 2 )) && print many\n",
		"(( ? ? # : $ ))\n",
	} {
		for _, f := range Check(parser.Parse(src, dialect.Zsh), nil, Options{}) {
			t.Errorf("%q reports SC%d: %s", src, f.Code, f.Message)
		}
	}
}
