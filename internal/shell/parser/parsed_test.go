package parser

import (
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

var brokenScripts = []string{
	"", "echo hi\n", "if true; then\n", "while true; do echo\n", "echo |\n", "a && \n", "case x in\n", "case x in a) echo\n",
	"f() {\n", "{ echo\n", "( echo\n", "echo $(ls\n", "echo ${a\n", "echo \"a\n", "echo 'a\n", "cat <<EOF\nhi\n", "done\n",
	"for i in a b do\necho\ndone\n", "a=(1 2\necho )x\nfi\n", "a=\\\n(1 2\n;;\necho\n", "a=(1\nb=)\n)\necho (\n", "[[ a\n", "[[ a && \n", "((1 +\n",
	"echo >\n", "echo > |\n", "select x in\n", "if; then :; fi\n", "! \n", "fi\necho $(\n", "echo ${x:\n", "$((\n", "a[1\n", "esac; (\n",
}

func TestParsingAloneReportsTheErrorsOfTheTree(t *testing.T) {
	t.Parallel()

	for _, d := range []dialect.Dialect{dialect.Bash, dialect.Posix, dialect.Ksh, dialect.Zsh} {
		for _, first := range brokenScripts {
			for _, second := range brokenScripts {
				text := first + second
				shell := dialect.ShellOf(d, dialect.Input{Text: text})
				tree, parsed := ParseEdit(nil, text, shell), ParseOnly(text, shell)
				if !slices.Equal(parsed.Errors, tree.Errors) {
					t.Fatalf("%s %q:\nparsed %v\ntree   %v", d, text, parsed.Errors, tree.Errors)
				}
			}
		}
	}
}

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
