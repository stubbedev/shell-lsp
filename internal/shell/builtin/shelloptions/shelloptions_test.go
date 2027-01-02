package shelloptions

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func sourcing(tree *parser.Tree, lib Effect) map[textspan.Span]Effect {
	out := map[textspan.Span]Effect{}
	for _, c := range tree.Commands {
		if c.IsSourceBuiltin() {
			out[c.Span] = lib
		}
	}
	return out
}

func TestScan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		dialect dialect.Dialect
		src     string
		want    Options
	}{
		{dialect.Bash, "#!/bin/bash -e\nset -o pipefail\nshopt -s extglob globstar nocasematch\n", Options{Errexit: true, Pipefail: true, ExtGlob: true, GlobStar: true, NoCaseMatch: true}},
		{dialect.Bash, "shopt -u patsub_replacement\nshopt -s nullglob\n", Options{NoPatsubAmp: true, NullGlob: true}},
		{dialect.Zsh, "setopt extended_glob KSH_GLOB\nunsetopt case_glob\n", Options{ExtendedGlob: true, KshGlob: true, NoCaseGlob: true}},
		{dialect.Zsh, "f() { emulate -L zsh -o extendedglob -o nullglob; }\n", Options{ExtendedGlob: true, NullGlob: true}},
		{dialect.Zsh, "emulate ksh\n", Options{GlobSubst: true, ShWordSplit: true, KshGlob: true, NoBareGlobQual: true}},
		{dialect.Zsh, "emulate -R sh -c 'true'\n", Options{GlobSubst: true, ShWordSplit: true, NoBareGlobQual: true}},
		{dialect.Zsh, "#compdef foo\n_foo() { :; }\n", Options{ExtendedGlob: true}},
		{dialect.Bash, "#compdef foo\n", Options{}},
		{dialect.Zsh, "f() { builtin emulate -L zsh -o EXTENDED_GLOB; }\n", Options{ExtendedGlob: true}},
		{dialect.Bash, "command shopt -s extglob\n", Options{ExtGlob: true}},
		{dialect.Ksh, "#!/bin/ksh\nset -G\n", Options{GlobStar: true}},
		{dialect.Ksh, "#!/bin/mksh\nset -G\n", Options{}},
		{dialect.Zsh, "set -G\n", Options{NullGlob: true}},
		{dialect.Zsh, "opts=(extendedglob)\nsetopt $opts\n", Options{Dynamic: true}},
	}
	for _, tt := range tests {
		if got := Scan(parser.Parse(tt.src, tt.dialect), nil).At(len(tt.src)); got != tt.want {
			t.Errorf("Scan(%q) = %+v, want %+v", tt.src, got, tt.want)
		}
	}
}

func TestEnablersNameTheFirstCommandOfTheShellsThatRunHere(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		src  string
		line int
	}{
		{"the first of several", "shopt -u extglob\nshopt -s extglob\nf() { shopt -s nullglob extglob; }\necho in\n", 2},
		{"another option", "shopt -s nullglob\necho in\n", 0},
		{"a shell beside this one", "(shopt -s extglob)\nshopt -s extglob\n(echo in)\n", 2},
		{"a shell inside this one", "(shopt -s extglob)\necho in\n", 0},
		{"its own shell before the outer one", "(shopt -s extglob\necho in)\nshopt -s extglob\n", 1},
		{"the outer shell before its own", "shopt -s extglob\n(shopt -s extglob; (echo in))\n", 1},
	} {
		tree := parser.Parse(tt.src, dialect.Bash)
		got, ok := Scan(tree, nil).Enablers("extglob").FirstAt(strings.Index(tt.src, "in"))
		if ok != (tt.line > 0) || ok && tree.Line(got.Span.Start) != tt.line {
			t.Errorf("%s: FirstAt = %+v, %v, want the command on line %d", tt.name, got, ok, tt.line)
		}
	}
}

func TestOptionsStayInTheirShell(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		src  string
		at   string
		want Options
	}{
		{"(shopt -s nullglob)\necho out\n", "out", Options{}},
		{"(shopt -s nullglob; echo in)\n", "in", Options{NullGlob: true}},
		{"shopt -s nullglob\n(echo in)\n", "in", Options{NullGlob: true}},
		{"shopt -s nullglob\n(shopt -s extglob; (echo in))\n", "in", Options{NullGlob: true, ExtGlob: true}},
		{"(shopt -s nullglob)\n(echo in)\n", "in", Options{}},
		{"x=$(set -o pipefail)\necho out\n", "out", Options{}},
		{"shopt -s extglob | cat\necho out\n", "out", Options{}},
		{"(opts=x; shopt -s $opts)\necho out\n", "out", Options{}},
		{"(opts=x; shopt -s $opts; echo in)\n", "in", Options{Dynamic: true}},
		{"f() { shopt -s nullglob; }\necho out\n", "out", Options{NullGlob: true}},
	} {
		tree := parser.Parse(tt.src, dialect.Bash)
		if got := Scan(tree, nil).At(strings.Index(tt.src, tt.at)); got != tt.want {
			t.Errorf("%q: options at %q = %+v, want %+v", tt.src, tt.at, got, tt.want)
		}
	}
}

func TestSourcedFilesChangeTheOptionsOfTheShellThatRunsThem(t *testing.T) {
	t.Parallel()

	lib := EffectOf(parser.Parse("#!/bin/zsh -e\nsetopt pipe_fail\nf() { setopt extended_glob; }\n(setopt no_case_match)\n", dialect.Zsh))
	for _, tt := range []struct {
		src  string
		at   string
		want Options
	}{
		{"source ./lib.zsh\necho out\n", "out", Options{Pipefail: true, ExtendedGlob: true}},
		{". ./lib.zsh\necho out\n", "out", Options{Pipefail: true, ExtendedGlob: true}},
		{"(source ./lib.zsh)\necho out\n", "out", Options{}},
		{"(source ./lib.zsh; echo in)\n", "in", Options{Pipefail: true, ExtendedGlob: true}},
		{"x=$(source ./lib.zsh)\necho out\n", "out", Options{}},
	} {
		tree := parser.Parse(tt.src, dialect.Zsh)
		if got := Scan(tree, sourcing(tree, lib)).At(strings.Index(tt.src, tt.at)); got != tt.want {
			t.Errorf("%q: options at %q = %+v, want %+v", tt.src, tt.at, got, tt.want)
		}
	}
}

func TestEffectsCountEachChangeOnce(t *testing.T) {
	t.Parallel()

	lib := parser.Parse("setopt pipe_fail extended_glob\nsetopt pipe_fail\n", dialect.Zsh)
	if got := EffectOf(lib, lib, lib).changes; len(got) != 2 {
		t.Errorf("changes of a file counted three times = %v, want pipefail and extendedglob once each", got)
	}
}

func TestSourcingAFileThatSetsOptionsFromAVariableMakesThemUnknown(t *testing.T) {
	t.Parallel()

	lib := EffectOf(parser.Parse("opts=extended_glob\nsetopt $opts\n", dialect.Zsh))
	tree := parser.Parse("source ./lib.zsh\necho out\n", dialect.Zsh)
	if got := Scan(tree, sourcing(tree, lib)).At(strings.Index(tree.Text(), "out")); !got.Dynamic {
		t.Errorf("options after the source = %+v, want Dynamic", got)
	}
}

func TestEnablersNameTheSourceCommand(t *testing.T) {
	t.Parallel()

	src := "setopt pipe_fail\nsource ./lib.zsh\necho in\n"
	tree := parser.Parse(src, dialect.Zsh)
	lib := EffectOf(parser.Parse("setopt extended_glob\n", dialect.Zsh))
	got, ok := Scan(tree, sourcing(tree, lib)).Enablers("extendedglob").FirstAt(strings.Index(src, "in"))
	if !ok || !got.IsSourceBuiltin() {
		t.Fatalf("FirstAt = %+v, %v, want the source command", got, ok)
	}
}

func TestOptionsComeFromTheEnclosingShellsInSourceOrder(t *testing.T) {
	t.Parallel()

	src := "(\n  set -o pipefail\n  echo first\n)\nset -e\n(\n  echo second\n)\necho third\n"
	tree := parser.Parse(src, dialect.Bash)
	options := Scan(tree, nil)
	for _, tc := range []struct {
		word              string
		errexit, pipefail bool
	}{
		{word: "first", errexit: true, pipefail: true},
		{word: "second", errexit: true},
		{word: "third", errexit: true},
	} {
		got := options.At(strings.Index(src, tc.word))
		if got.Errexit != tc.errexit || got.Pipefail != tc.pipefail {
			t.Errorf("at %q: errexit %v, pipefail %v, want %v and %v", tc.word, got.Errexit, got.Pipefail, tc.errexit, tc.pipefail)
		}
	}
}

func BenchmarkOptionsAtWithAChangePerScript(b *testing.B) {
	src := strings.Repeat("set -eu\necho hi\n", 2000)
	tree := parser.Parse(src, dialect.Bash)
	options := Scan(tree, nil)
	b.ReportAllocs()
	for b.Loop() {
		_ = options.At(len(src) / 2)
	}
}
