package glob

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

func TestRegexErrorsPointInsideTheQuotes(t *testing.T) {
	t.Parallel()

	src := "[[ $v =~ 'ab(c' ]]\n"
	tree := parser.Parse(src, dialect.Zsh)
	sites := For(tree, shelloptions.Scan(tree, nil)).All()
	if len(sites) != 1 || len(sites[0].Pattern.Errors) != 1 {
		t.Fatalf("sites = %+v, want one site with one error", sites)
	}
	if at := sites[0].Pattern.Errors[0].Span; src[at.Start:at.End] != "(" {
		t.Errorf("error covers %q, want the opening parenthesis", src[at.Start:at.End])
	}
}

func TestResolvedValuesKeepToTheSpanOfTheirExpansion(t *testing.T) {
	t.Parallel()

	src := "[[ $v =~ $re ]]\n"
	tree := parser.Parse(src, dialect.Zsh)
	sites := For(tree, shelloptions.Scan(tree, nil))
	all := sites.All()
	if len(all) != 1 {
		t.Fatalf("sites = %+v, want one", all)
	}
	_, pattern, ok := sites.Pattern(all[0].Word, RoleRegex, func(syntax.WordPart) (string, bool) { return "^([a-z]+)x", true })
	if !ok {
		t.Fatal("the word with a resolved value is not a pattern")
	}
	for _, piece := range pattern.Pieces(src) {
		if piece.Text != "$re" {
			t.Errorf("piece %q at %+v, want the $re expansion", piece.Text, piece.Span)
		}
	}
}

func TestWordsWithOverlappingPartsAreNotPatterns(t *testing.T) {
	t.Parallel()

	for _, src := range []string{"$A[0[0[0[0 .#000", "$A[0[0[0[0 .#000\n"} {
		tree := parser.Parse(src, dialect.Zsh)
		if sites := For(tree, shelloptions.Scan(tree, nil)).All(); len(sites) != 0 {
			t.Errorf("%q: sites = %+v, want none", src, sites)
		}
	}
}

func TestOrderedWordsStayPatterns(t *testing.T) {
	t.Parallel()

	src := "print -l *.#000\n"
	tree := parser.Parse(src, dialect.Zsh)
	sites := For(tree, shelloptions.Scan(tree, nil)).All()
	if len(sites) != 1 || src[sites[0].Span.Start:sites[0].Span.End] != "*.#000" {
		t.Fatalf("sites = %+v, want the *.#000 word", sites)
	}
}

func TestExpansionsInsideExtendedGlobsAreDynamic(t *testing.T) {
	t.Parallel()

	ops := map[string]GroupOp{"?(": GroupZeroOrOne, "*(": GroupZeroOrMore, "+(": GroupOneOrMore, "@(": GroupOne, "!(": GroupNot}
	for op, want := range ops {
		src := "[[ $f == " + op + "${x}|y) ]]\n"
		tree := parser.Parse(src, dialect.Bash)
		sites := For(tree, shelloptions.Scan(tree, nil)).All()
		if len(sites) != 1 {
			t.Fatalf("%q: sites = %+v, want one", src, sites)
		}
		var groups []GroupOp
		var unknown []string
		var literals []string
		Walk(sites[0].Pattern.Root, func(n Node) bool {
			switch n := n.(type) {
			case *Group:
				groups = append(groups, n.Op)
			case *Unknown:
				unknown = append(unknown, src[n.At.Start:n.At.End])
			case *Literal:
				literals = append(literals, n.Text)
			}
			return true
		})
		if len(groups) != 1 || groups[0] != want {
			t.Errorf("%q: groups = %v, want one %v", src, groups, want)
		}
		if len(unknown) != 1 || unknown[0] != "${x}" {
			t.Errorf("%q: dynamic pieces = %q, want the ${x} expansion", src, unknown)
		}
		if len(literals) != 1 || literals[0] != "y" {
			t.Errorf("%q: literals = %q, want only y", src, literals)
		}
	}
}
