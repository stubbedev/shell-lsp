package parser

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/dialect"
)

func referenceTexts(src string, d dialect.Dialect) []string {
	tree := Parse(src, d)
	var got []string
	for _, r := range tree.References {
		got = append(got, src[r.Span.Start:r.Span.End])
	}
	return got
}

func TestSubscriptsOutsideArithmeticReadTheirPlainNames(t *testing.T) {
	t.Parallel()

	src := "declare -A m\necho ${a[i]} ${#b[j]}\nc[k]=1\nd=([l]=1)\nm[key]=1\necho ${m[other]}\nm=([pair]=1)\n"
	want := []string{"a", "i", "b", "j", "k", "l", "m"}
	if got := referenceTexts(src, dialect.Bash); !slices.Equal(got, want) {
		t.Errorf("references = %q, want %q: plain subscript names are read, keys of the associative m are not", got, want)
	}
}

func TestKeysOfBuiltinAssociativeParametersAreNotReferences(t *testing.T) {
	t.Parallel()

	cases := []struct {
		src  string
		d    dialect.Dialect
		want []string
	}{
		{"echo ${commands[git]} ${terminfo[smkx]}\n", dialect.Zsh, []string{"commands", "terminfo"}},
		{"commands[git]=/bin/git\n", dialect.Zsh, nil},
		{"typeset -a commands\necho ${commands[i]}\n", dialect.Zsh, []string{"commands", "i"}},
		{"echo ${commands[git]}\n", dialect.Bash, []string{"commands", "git"}},
	}
	for _, c := range cases {
		if got := referenceTexts(c.src, c.d); !slices.Equal(got, c.want) {
			t.Errorf("%s %q: references = %q, want %q", c.d, c.src, got, c.want)
		}
	}
}

func TestLiteralArithmeticReadsSubscripts(t *testing.T) {
	t.Parallel()

	src := "f() {\n  return a[i]\n}\nrepeat commands[n]; do :; done\n"
	want := []string{"a", "i", "commands"}
	if got := referenceTexts(src, dialect.Zsh); !slices.Equal(got, want) {
		t.Errorf("references = %q, want %q: a subscript in a literal arithmetic word is read, unless it keys a built-in associative parameter", got, want)
	}
}
