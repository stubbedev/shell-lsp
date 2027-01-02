package lint

import (
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
)

func checkSourcing(src, lib string, d dialect.Dialect) []finding.Finding {
	tree := parser.Parse(src, d)
	libTree := parser.Parse(lib, d)
	var sources []Source
	for _, c := range tree.Commands {
		if c.IsSourceBuiltin() {
			sources = append(sources, Source{Command: c.Span, Tree: libTree, Options: shelloptions.EffectOf(libTree)})
		}
	}
	return Check(tree, nil, Options{Profile: rule.ProfileStrict, Sources: sources})
}

func TestBashExtglobFromASourceOnTheSameLineIsNotOnYet(t *testing.T) {
	t.Parallel()

	lib := "shopt -s extglob\n"
	if got := checkSourcing("#!/bin/bash\nsource \"$(dirname \"$0\")/lib.sh\"\nrm -- !(keep).log\n", lib, dialect.Bash); len(got) != 0 {
		t.Errorf("findings with the source on the line before = %v, want none", got)
	}
	got := checkSourcing("#!/bin/bash\nsource \"$(dirname \"$0\")/lib.sh\"; rm -- !(keep).log\n", lib, dialect.Bash)
	if len(got) != 1 || got[0].Code != codePatternNeedsOption || !strings.Contains(got[0].Message, "together with `source \"$(dirname \"$0\")/lib.sh\"`, which runs `shopt -s extglob`, before it") {
		t.Errorf("findings with the source on the same line = %+v, want one SL2016 naming the source command", got)
	}
}

func TestBashExtglobWithAnExpansionNeedsTheOptionOutsideDoubleBrackets(t *testing.T) {
	t.Parallel()

	for _, src := range []string{
		"#!/bin/bash\nalts=a\ncase $1 in\n  @($alts|b)) echo hit ;;\nesac\n",
		"#!/bin/bash\nalts=a\nrm -- !($alts).log\n",
	} {
		got := Check(parser.Parse(src, dialect.Bash), nil, Options{Profile: rule.ProfileStrict})
		codes := make([]finding.Code, 0, len(got))
		for _, f := range got {
			codes = append(codes, f.Code)
		}
		if !slices.Contains(codes, codePatternNeedsOption) {
			t.Errorf("%q: findings = %+v, want SL2016", src, got)
		}
		fixed := "#!/bin/bash\nshopt -s extglob\n" + strings.TrimPrefix(src, "#!/bin/bash\n")
		for _, f := range Check(parser.Parse(fixed, dialect.Bash), nil, Options{Profile: rule.ProfileStrict}) {
			if f.Code == codePatternNeedsOption {
				t.Errorf("%q: SL2016 at %+v after shopt -s extglob", fixed, f.Span)
			}
		}
	}
	src := "#!/bin/bash\nalts=a\n[[ $1 == @($alts|b) ]] && echo hit\n"
	for _, f := range Check(parser.Parse(src, dialect.Bash), nil, Options{Profile: rule.ProfileStrict}) {
		if f.Code == codePatternNeedsOption {
			t.Errorf("%q: SL2016 at %+v, want none inside [[ ]]", src, f.Span)
		}
	}
}
