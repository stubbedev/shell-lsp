package parser

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestErrorInAMultilineArrayDoesNotCascade(t *testing.T) {
	t.Parallel()

	src := "arr=(one\n\ttwo ;; three)\necho a\nfor ((i = 0; i < 3; i++)); do\n\techo \"$i\" >&2\ndone\nf() { ls; }\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Errors) != 1 {
		t.Fatalf("Errors = %v, want only the one in the array", messages(tree))
	}
	if line := strings.Count(src[:tree.Errors[0].Span.Start], "\n"); line != 1 {
		t.Errorf("error on line %d, want 1", line)
	}
	if len(tree.Functions) != 1 || tree.Functions[0].Name != "f" {
		t.Errorf("Functions = %+v, want f after the broken array", tree.Functions)
	}
}
