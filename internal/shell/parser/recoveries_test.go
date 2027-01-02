package parser

import (
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestAnArrayLeftOpenIsBlankedFromItsStart(t *testing.T) {
	t.Parallel()

	for _, opening := range []string{"a=(", "a+=(", "a=\\\n("} {
		text := "echo one\n" + opening + "1 2\n;;\necho two\n"
		tree := Parse(text, dialect.Bash)
		if len(tree.Errors) == 0 {
			t.Errorf("%q: no errors", text)
		}
		if !slices.ContainsFunc(tree.Commands, func(c Command) bool { return c.Name == "echo" && c.Span.Start == strings.LastIndex(text, "echo") }) {
			t.Errorf("%q: the command after the array is lost, commands = %v", text, tree.Commands)
		}
	}
}
