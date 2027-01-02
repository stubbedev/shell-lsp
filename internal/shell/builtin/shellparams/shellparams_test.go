package shellparams

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestAssociativeParametersFollowTheDialect(t *testing.T) {
	t.Parallel()

	if !IsAssociative(dialect.Zsh, "commands") || !IsAssociative(dialect.Zsh, "terminfo") {
		t.Error("commands and terminfo must be zsh associative arrays")
	}
	if IsAssociative(dialect.Bash, "commands") || IsAssociative(dialect.Zsh, "path") {
		t.Error("commands is not associative in bash, and zsh's path is an ordinary array")
	}
	if !slices.Contains(slices.Collect(Associative(dialect.Zsh)), "functions") || slices.Collect(Associative(dialect.Posix)) != nil {
		t.Error("the zsh list must hold functions, and sh has no associative parameters")
	}
}
