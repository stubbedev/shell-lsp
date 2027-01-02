package lint

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

func TestFunctionNamesOtherThanOneWord(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		script string
		want   []string
	}{
		{"expansions in the name are reads", "pfx=a\n${pfx}::x() { print -r -- hi; }\n", nil},
		{"quoted expansions in the name are reads", "pfx=a\nfunction x\"$pfx\"() { print -r -- hi; }\n", nil},
		{"a computed name may be any command", "pfx=a\n$pfx-run() { print -r -- hi; }\na-run\nexit 0\n", nil},
		{"the plain name beside a computed one", "pfx=a\nfoo $pfx() { print -r -- hi; }\n", nil},
		{"the body is analysed", "pfx=a\n$pfx-run() { return 0; print -r -- hi; }\n", []string{"SC2317 3:24"}},
		{"what a computed name defines is not out of reach", "pfx=a\n$pfx-run() { run() { print -r -- hi; }; }\na-run\nexit 0\n", []string{"SL2001 3:14"}},
		{"names in braces", "function {start,stop}_it { print -r -- hi; }\nstart_it\n", nil},
		{"a name with a blank is called", "'a b'() { print -r -- hi; }\n'a b'\n", nil},
		{"a quoted name is not called", "\"f\"() { print -r -- hi; }\nprint -r -- ready\n", []string{"SL2001 2:1"}},
		{"a declaration word is a name", "local f() { print -r -- hi; }\nf\n", nil},
		{"pushd in an anonymous function", "() { pushd /tmp; }\n", []string{"SL2007 2:6"}},
	} {
		var got []string
		script := "#!/usr/bin/env zsh\n" + tc.script
		for _, f := range Check(parser.Parse(script, dialect.Zsh), nil, Options{DialectSource: DialectDetected}) {
			got = append(got, f.Code.String()+" "+position(script, f.Span.Start))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v\n%s", tc.name, got, tc.want, script)
		}
	}
}

func TestComputedFunctionsAreNeverDead(t *testing.T) {
	t.Parallel()

	tree := parser.Parse("$1() { :; }\nexit 0\n", dialect.Zsh)
	flow := analyzeFlow(tree, nil, false, nil)
	decl := tree.File.Stmts[0].Cmd.(*syntax.FuncDecl)
	if flow.deadFunctions[decl] {
		t.Error("a function with a computed name is reported dead")
	}
	if body := decl.Body.Cmd.(*syntax.Block).Stmts[0]; !flow.reached[body] {
		t.Error("the body of a function with a computed name is not analysed")
	}
}
