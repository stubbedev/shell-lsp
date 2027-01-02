package parser

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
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

func TestQuotedLetIndexesItsNamesLikeUnquotedLet(t *testing.T) {
	t.Parallel()

	quoted := "let 'x=i+1' \"y+=a[j]\" 'n++'\n"
	unquoted := "let x=i+1 y+=a[j] n++\n"
	if got, want := referenceTexts(quoted, dialect.Bash), referenceTexts(unquoted, dialect.Bash); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("references = %q, want %q as in %q", got, want, unquoted)
	}
	if got, want := definitionTexts(quoted), definitionTexts(unquoted); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("definitions = %q, want %q as in %q", got, want, unquoted)
	}
}

func definitionTexts(src string) []string {
	var got []string
	for _, d := range Parse(src, dialect.Bash).Definitions {
		got = append(got, fmt.Sprintf("%s %s %v", src[d.NameSpan.Start:d.NameSpan.End], strings.Trim(src[d.Span.Start:d.Span.End], `'"`), d.Kind))
	}
	return got
}

func TestLiteralKeysOfBuiltinAssociativeParameters(t *testing.T) {
	t.Parallel()

	cases := []struct {
		src  string
		d    dialect.Dialect
		want []string
	}{
		{"aliases=(ll 'ls -l' la 'ls -a')\n", dialect.Zsh, []string{"ll", "la"}},
		{"typeset -a aliases\naliases=(ll la)\n", dialect.Zsh, nil},
		{"declare -A m\nm=(k v)\n", dialect.Bash, []string{"k"}},
	}
	for _, c := range cases {
		name := "aliases"
		if c.d == dialect.Bash {
			name = "m"
		}
		if got := Parse(c.src, c.d).LiteralKeys(name); !slices.Equal(got, c.want) {
			t.Errorf("%s %q: LiteralKeys(%s) = %q, want %q", c.d, c.src, name, got, c.want)
		}
	}
}
