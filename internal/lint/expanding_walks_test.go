package lint

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/dialect"
	"github.com/stubbedev/shell-lsp/internal/parser"
)

func TestFileWideFactsReachInsideZshOnlyExpansions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		script string
		shell  dialect.Dialect
		absent Code
	}{
		{"indirect read", "x=1\nref=x\necho ${(f)\"${!ref}\"}\n", dialect.Bash, 2034},
		{"default assignment", "echo ${(f)\"${OSTYPE:=x}\"}\necho \"$OSTYPE\"\n", dialect.Posix, 3028},
		{"regex match", "echo \"${BASH_REMATCH[1]}\"\necho ${(f)\"$([[ a =~ $b ]])\"}\n", dialect.Bash, codeUnsetCaptures},
		{"popd", "f() {\n\tpushd /tmp || return\n}\necho ${(f)\"$(popd || exit)\"}\nf\n", dialect.Bash, codeUnbalancedPush},
		{"quoted carriage return", "echo ${(f)\"a\r\"}\n", dialect.Bash, 1017},
	} {
		for _, f := range Check(parser.Parse(tc.script, tc.shell), nil, Options{}) {
			if f.Code == tc.absent {
				t.Errorf("%s: %q reports %s at %s, want the fact inside the zsh-only expansion to count", tc.name, tc.script, f.Code, position(tc.script, f.Span.Start))
			}
		}
	}
}
