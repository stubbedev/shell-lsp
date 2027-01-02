package lint

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func TestFileWideFactsReachInsideZshOnlyExpansions(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		script string
		shell  dialect.Dialect
		absent finding.Code
	}{
		{"indirect read", "x=1\nref=x\necho ${(f)\"${!ref}\"}\n", dialect.Bash, 2034},
		{"default assignment", "echo ${(f)\"${OSTYPE:=x}\"}\necho \"$OSTYPE\"\n", dialect.Posix, 3028},
		{"regex match", "echo \"${BASH_REMATCH[1]}\"\necho ${(f)\"$([[ a =~ $b ]])\"}\n", dialect.Bash, codeUnsetCaptures},
		{"popd", "f() {\n\tpushd /tmp || return\n}\necho ${(f)\"$(popd || exit)\"}\nf\n", dialect.Bash, codeUnbalancedPush},
		{"quoted carriage return", "echo ${(f)\"a\r\"}\n", dialect.Bash, 1017},
		{"popd in the same function", "f() {\n\tpushd /tmp || return\n\techo ${(f)\"$(popd)\"}\n}\nf\n", dialect.Bash, codeUnbalancedPush},
		{"temp file removal", "#!/bin/bash\nf=$(mktemp)\nsort \"$f\"\n: ${(f)\"$(rm -f \"$f\")\"}\n", dialect.Bash, codeLeakedTempFile},
		{"exit trap", "#!/bin/bash\nf=$(mktemp)\nsort \"$f\"\n: ${(f)\"$(trap 'rm -f \"$f\"' EXIT)\"}\n", dialect.Bash, codeLeakedTempFile},
		{"case validation", "name=$1\necho ${(f)\"$(case $name in a) ;; esac)\"}\neval \"echo hello $name\"\n", dialect.Bash, codeEvalInjection},
	} {
		for _, f := range Check(parser.Parse(tc.script, tc.shell), nil, Options{}) {
			if f.Code == tc.absent {
				t.Errorf("%s: %q reports %s at %s, want the fact inside the zsh-only expansion to count", tc.name, tc.script, f.Code, position(tc.script, f.Span.Start))
			}
		}
	}
}

type standInAt int

func (standInAt) ShellOf(int) int { return 0 }

func (standInAt) SourceLine(int) int { return 1 }

func (standInAt) Synthetic(int) bool { return false }

func (s standInAt) StandIn(offset int) bool { return offset == int(s) }

func TestAnUnseenCommandInsideAZshOnlyExpansionSilencesUnusedVariables(t *testing.T) {
	t.Parallel()

	const script = "x=1\necho ${(f)\"$(__hole__)\"}\n"
	shell := dialect.Shell{Dialect: dialect.Bash}
	tree := parser.ParseScripts(nil, script, []textspan.Span{{Start: 0, End: len(script)}}, shell, standInAt(strings.Index(script, "__hole__")))
	for _, f := range Check(tree, nil, Options{}) {
		if f.Code == 2034 {
			t.Errorf("%q reports SC2034 at %s, want the stand-in command inside the zsh-only expansion to count as unseen", script, position(script, f.Span.Start))
		}
	}
}
