package parser

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestFormsTheShellsAcceptParse(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		src  string
		in   []dialect.Dialect
	}{
		{"operator from a variable", "(( $count $condition ))\n((delta $expect))\n", []dialect.Dialect{dialect.Bash, dialect.Ksh}},
		{"command substitution opening with a subshell", "status=$((git status 2>/dev/null ||\n\tgit status) | summary)\nx=$((echo foo)|(cat))\n", []dialect.Dialect{dialect.Bash, dialect.Ksh, dialect.Zsh}},
		{"nested subshells of tests", "if (([ \"$a\" != \"$b\" ] || [ \"$c\" = \"$d\" ])) && [ \"$e\" = 1 ]; then :; fi\n", []dialect.Dialect{dialect.Bash, dialect.Posix, dialect.Ksh}},
		{"blank in the parentheses of a regex", "[[ \"$cmd\" =~ (^${match} ) ]] && echo y\n", []dialect.Dialect{dialect.Bash}},
		{"associative array keys which are not arithmetic", "declare -A aliases=(\n\t[8.4]='8'\n\t[9.7]='9 lts'\n)\nf() { local -A neg=([0]=f [:]=:); }\n", []dialect.Dialect{dialect.Bash}},
	} {
		for _, d := range tc.in {
			if tree := Parse(tc.src, d); len(tree.Errors) != 0 {
				t.Errorf("%s in %s: errors %v", tc.name, d, messages(tree))
			}
		}
	}
}
