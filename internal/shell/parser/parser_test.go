package parser

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var allDialects = []dialect.Dialect{dialect.Bash, dialect.Zsh, dialect.Posix, dialect.Dash, dialect.Ksh, dialect.Busybox}

func messages(tree *Tree) []string {
	out := make([]string, 0, len(tree.Errors))
	for _, e := range tree.Errors {
		out = append(out, e.Message)
	}
	return out
}

func TestUnexpandableExpansionsParseAsTheirText(t *testing.T) {
	t.Parallel()

	src := "#!/bin/sh\necho ${.sh.file} \"${(%):-%x}\"y ${@tpl@} ${x} '${q}' \\${e}\ncat <<'EOF'\n${body}\nEOF\n"
	for _, d := range []dialect.Dialect{dialect.Bash, dialect.Posix, dialect.Dash} {
		tree := Parse(src, d)
		if len(tree.Errors) != 0 {
			t.Errorf("%s: errors = %v, want none", d, messages(tree))
		}
		var got []string
		Walk(tree.File, func(n syntax.Node) bool {
			if lit, ok := n.(*syntax.Lit); ok && tree.Unexpandable(lit) {
				got = append(got, lit.Value)
			}
			return true
		})
		if want := []string{"${.sh.file}", "${(%):-%x}", "${@tpl@}"}; !slices.Equal(got, want) {
			t.Errorf("%s: unexpandable = %q, want %q", d, got, want)
		}
	}
}

func TestUnexpandableExpansionsIndexTheWordsInside(t *testing.T) {
	t.Parallel()

	src := "#!/bin/sh\necho ${(f)\"$(_z --complete \"$compl\")\"} \"${(j:,:)${list}}${(f)'$quoted'}${(j: :)${=name}}\"\n"
	for _, d := range []dialect.Dialect{dialect.Bash, dialect.Posix, dialect.Dash} {
		tree := Parse(src, d)
		if len(tree.Errors) != 0 {
			t.Errorf("%s: errors = %v, want none", d, messages(tree))
		}
		var got []string
		for _, r := range tree.References {
			got = append(got, src[r.Span.Start:r.Span.End])
		}
		if want := []string{"compl", "list"}; !slices.Equal(got, want) {
			t.Errorf("%s: references = %q, want %q", d, got, want)
		}
		var commands []string
		for _, c := range tree.Commands {
			commands = append(commands, c.Name)
		}
		if !slices.Contains(commands, "_z") {
			t.Errorf("%s: commands = %q, want _z among them", d, commands)
		}
	}
}

func TestWalkExpandingVisitsTheWordsInsideUnexpandableExpansions(t *testing.T) {
	t.Parallel()

	src := "echo ${(f)\"$(cat \"$compl\")\"}\n"
	tree := Parse(src, dialect.Bash)
	var lit *syntax.Lit
	var substitutions int
	tree.WalkExpanding(tree.File, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Lit:
			if tree.Unexpandable(n) {
				lit = n
			}
		case *syntax.CmdSubst:
			substitutions++
		}
		return true
	})
	if lit == nil || substitutions != 1 {
		t.Fatalf("unexpandable literal %v, %d command substitutions: want the literal and the substitution inside it", lit, substitutions)
	}
	if word, ok := tree.ExpansionWord(lit); !ok || !Any(word, func(n syntax.Node) bool { _, ok := n.(*syntax.CmdSubst); return ok }) {
		t.Errorf("ExpansionWord(%q) = %v, %t, want the parsed word holding the substitution", lit.Value, word, ok)
	}
	if Any(tree.File, func(n syntax.Node) bool { _, ok := n.(*syntax.CmdSubst); return ok }) {
		t.Error("Walk reached the substitution inside the literal, want only WalkExpanding to")
	}
}

func TestValidScriptHasNoErrors(t *testing.T) {
	t.Parallel()

	tree := Parse("#!/bin/bash\nf() { echo \"$1\"; }\nf x\n", dialect.Bash)
	if len(tree.Errors) != 0 {
		t.Errorf("Errors = %v, want none", messages(tree))
	}
	if len(tree.File.Stmts) != 2 {
		t.Errorf("statements = %d, want 2", len(tree.File.Stmts))
	}
}

func TestHashContinuesAWordInsideCommandSubstitutions(t *testing.T) {
	t.Parallel()

	src := "x=\"$(nix eval \"$dir\"#attr)\"\ny=$(#a comment\necho \"$dir\"#b) `echo \"$dir\"#c`\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Errors) != 0 {
		t.Fatalf("Errors = %v, want none", messages(tree))
	}
	if len(tree.File.Stmts) != 2 {
		t.Errorf("statements = %d, want 2", len(tree.File.Stmts))
	}
	var comments []string
	Walk(tree.File, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.Comment); ok {
			comments = append(comments, c.Text)
		}
		return true
	})
	if len(comments) != 1 || comments[0] != "a comment" {
		t.Errorf("comments = %q, want only the one after $(", comments)
	}
}

func TestByteOrderMarkIsNotPartOfTheShebang(t *testing.T) {
	t.Parallel()

	tree := Parse("\xef\xbb\xbf#!/bin/sh\necho hi\n", dialect.Posix)
	if len(tree.Commands) != 1 || tree.Commands[0].Name != "echo" {
		t.Errorf("commands = %+v, want only echo", tree.Commands)
	}
	if len(tree.Comments) != 1 || tree.Comments[0].Span.Start != 3 {
		t.Errorf("comments = %+v, want the shebang after the byte order mark", tree.Comments)
	}
}

func TestRecoveredClosersReportMissingTokens(t *testing.T) {
	t.Parallel()

	tests := []struct {
		src     string
		message string
		at      string
	}{
		{src: "if true; then\n  echo x\n", message: "missing `fi` to match `if`", at: "if"},
		{src: "while true; do\n  echo x\n", message: "missing `done` to match `while`", at: "while"},
		{src: "f() {\n  ls\n", message: "missing `}` to match `{`", at: "{"},
		{src: "echo $(date\n", message: "missing `)` to match `$(`", at: "$(date"},
		{src: "echo \"open\n", message: "missing `\"` to match `\"`", at: "\"open"},
		{src: "case x in\n", message: "missing `esac` to match `case`", at: "case"},
		{src: "true &&\n", message: "expected a command after `&&`", at: "&&"},
		{src: "if true; then\n", message: "expected a command after `then`", at: "then"},
		{src: "while true; do\n", message: "expected a command after `do`", at: "do"},
	}
	for _, tc := range tests {
		tree := Parse(tc.src, dialect.Bash)
		found := false
		for _, e := range tree.Errors {
			if e.Message == tc.message && tc.src[e.Span.Start:e.Span.End] == tc.at {
				found = true
			}
		}
		if !found {
			t.Errorf("Parse(%q) errors = %+v, want %q at %q", tc.src, tree.Errors, tc.message, tc.at)
		}
	}
}

func TestUnrecoverableErrorsKeepParsingLaterLines(t *testing.T) {
	t.Parallel()

	src := "echo ok\necho ${bad\nf() { ls; }\necho )\necho end\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Errors) != 2 {
		t.Fatalf("Errors = %v, want 2", messages(tree))
	}
	if line := strings.Count(src[:tree.Errors[0].Span.Start], "\n"); line != 1 {
		t.Errorf("first error on line %d, want 1", line)
	}
	if line := strings.Count(src[:tree.Errors[1].Span.Start], "\n"); line != 3 {
		t.Errorf("second error on line %d, want 3", line)
	}
	if len(tree.Functions) != 1 || tree.Functions[0].Name != "f" {
		t.Errorf("Functions = %+v, want f after the broken line", tree.Functions)
	}
	names := map[string]bool{}
	for _, c := range tree.Commands {
		names[src[c.NameSpan.Start:c.NameSpan.End]] = true
	}
	if !names["ls"] {
		t.Errorf("commands after errors missing: %v", names)
	}
}

func TestNestingErrorsAreReportedOncePerNest(t *testing.T) {
	const over = syntax.MaxNesting * 3 / 2
	chain := func(link string) string { return strings.Repeat(link, over) + "b\n" }
	cases := []struct {
		name   string
		src    string
		errors int
		last   bool
	}{
		{"continued lines", chain("a && \\\n"), 1, true},
		{"lines ending in an operator", chain("a &&\n"), 1, true},
		{"pipelines", chain("a |\n"), 1, true},
		{"lines starting with an operator", chain("a \\\n|| "), 1, true},
		{"one line", chain("a && "), 1, true},
		{"two chains", chain("a &&\n") + chain("a || \\\n"), 2, true},
		{"subshells", strings.Repeat("(\n", over) + strings.Repeat(")\n", over), 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := Parse("#!/bin/bash\n"+tc.src+"last\n", dialect.Bash)
			if len(tree.Errors) != tc.errors {
				t.Errorf("got %d errors, want %d: %v", len(tree.Errors), tc.errors, tree.Errors[:min(3, len(tree.Errors))])
			}
			stmts := tree.File.Stmts
			if last := len(stmts) > 0 && int(stmts[len(stmts)-1].Pos().Offset()) == len(tree.Text())-len("last\n"); last != tc.last {
				t.Errorf("the command after the nest is parsed: %v, want %v", last, tc.last)
			}
		})
	}
}

func TestDialectErrorsAreTyped(t *testing.T) {
	t.Parallel()

	tree := Parse("echo ${name@Q}\n", dialect.Ksh)
	if len(tree.Errors) == 0 {
		t.Fatal("no errors for a bash expansion operator in ksh")
	}
	if tree.Errors[0].Kind != ErrDialect {
		t.Errorf("Kind = %d, want ErrDialect: %s", tree.Errors[0].Kind, tree.Errors[0].Message)
	}
	for _, d := range []dialect.Dialect{dialect.Bash, dialect.Posix, dialect.Dash} {
		if got := Parse("arr=(1 2)\n[[ -n $x ]]\n", d); len(got.Errors) != 0 {
			t.Errorf("%s rejected bash syntax that linting reports instead: %v", d, messages(got))
		}
	}
}

func TestZshConstructsParse(t *testing.T) {
	t.Parallel()

	for _, src := range []string{
		"print -l *(.)\n",
		"x=${(j:,:)arr}\n",
		"diff =(sort a) =(sort b)\n",
		"echo ${var:t:r}\n",
		"repeat 3 echo hi\n",
		"function { echo anon }\n",
		"echo $arr[1]\n",
	} {
		if tree := Parse(src, dialect.Zsh); len(tree.Errors) != 0 {
			t.Errorf("Parse(%q, zsh) errors = %v", src, messages(tree))
		}
	}
}

func TestScopesAndLocals(t *testing.T) {
	t.Parallel()

	src := "g=1\nf() {\n  local l=2\n  declare d=3\n  declare -g G=4\n  h=5\n  echo $l $g\n}\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Functions) != 1 {
		t.Fatalf("Functions = %+v", tree.Functions)
	}
	body := tree.Functions[0].Body
	want := map[string]struct {
		local  bool
		within ScopeID
	}{
		"g": {false, FileScope}, "l": {true, body}, "d": {true, body}, "G": {false, body}, "h": {false, body},
	}
	for _, def := range tree.Definitions {
		w, ok := want[def.Name]
		if !ok {
			t.Errorf("unexpected definition %s", def.Name)
			continue
		}
		if def.Local != w.local || def.Within != w.within {
			t.Errorf("definition %s local=%t within=%d, want local=%t within=%d", def.Name, def.Local, def.Within, w.local, w.within)
		}
	}
	refs := 0
	for _, ref := range tree.References {
		if ref.Within == body && (ref.Name == "l" || ref.Name == "g") {
			refs++
		}
	}
	if refs != 2 {
		t.Errorf("references in body = %d, want 2: %+v", refs, tree.References)
	}
}

func TestScopeAt(t *testing.T) {
	t.Parallel()

	src := "a=1\nouter() {\n  inner() { echo in; }\n  echo mid\n}\nb=2\nnext() { echo nx; }\nc=3\n"
	tree := Parse(src, dialect.Bash)
	body := map[string]ScopeID{}
	for _, fn := range tree.Functions {
		body[fn.Name] = fn.Body
	}
	for _, tc := range []struct {
		at   string
		want ScopeID
	}{
		{"a=1", FileScope},
		{"in;", body["inner"]},
		{"mid", body["outer"]},
		{"b=2", FileScope},
		{"nx", body["next"]},
		{"c=3", FileScope},
	} {
		if got := tree.ScopeAt(strings.Index(src, tc.at)); got != tc.want {
			t.Errorf("ScopeAt(%q) = %d, want %d", tc.at, got, tc.want)
		}
	}
	if got := tree.ScopeAt(-1); got != FileScope {
		t.Errorf("ScopeAt(-1) = %d, want FileScope", got)
	}
}

func TestShellsOfSeparateProcesses(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		dialect dialect.Dialect
		src     string
		from    string
		at      string
		sees    bool
	}{
		{dialect.Bash, "x=1; (echo in)", "x=1", "in", true},
		{dialect.Bash, "(x=1); echo out", "x=1", "out", false},
		{dialect.Bash, "(x=1; (echo in))", "x=1", "in", true},
		{dialect.Bash, "(x=1); (echo in)", "x=1", "in", false},
		{dialect.Bash, "y=$(x=1); echo out", "x=1", "out", false},
		{dialect.Bash, "y=`x=1`; echo out", "x=1", "out", false},
		{dialect.Bash, "cat <(x=1); echo out", "x=1", "out", false},
		{dialect.Bash, "x=1 & echo out", "x=1", "out", false},
		{dialect.Bash, "coproc { x=1; }; echo out", "x=1", "out", false},
		{dialect.Bash, "x=1 | cat; echo out", "x=1", "out", false},
		{dialect.Bash, "echo | x=1; echo out", "x=1", "out", false},
		{dialect.Zsh, "echo | x=1; echo out", "x=1", "out", true},
		{dialect.Ksh, "echo | x=1; echo out", "x=1", "out", true},
		{dialect.Zsh, "x=1 | cat; echo out", "x=1", "out", false},
		{dialect.Bash, "y=${ x=1; }; echo out", "x=1", "out", true},
		{dialect.Ksh, "y=${ x=1; }; echo out", "x=1", "out", true},
		{dialect.Bash, "{ x=1; }; echo out", "x=1", "out", true},
		{dialect.Bash, "f() { x=1; }; echo out", "x=1", "out", true},
	} {
		tree := Parse(tc.src, tc.dialect)
		from, at := tree.ShellAt(strings.Index(tc.src, tc.from)), tree.ShellAt(strings.Index(tc.src, tc.at))
		if got := tree.Inherits(at, from); got != tc.sees {
			t.Errorf("%v %q: %q sees the shell of %q = %v, want %v", tc.dialect, tc.src, tc.at, tc.from, got, tc.sees)
		}
	}
}

func TestShellOfABracketedCommandStartsInsideIt(t *testing.T) {
	t.Parallel()

	src := "(x=1); cat $(y=2) <(z=3)"
	tree := Parse(src, dialect.Bash)
	for _, opener := range []string{"(x", "$(y", "<(z"} {
		start := strings.Index(src, opener)
		if got := tree.ShellAt(start); got != FileShell {
			t.Errorf("ShellAt(%q) = %d, want the file's shell", opener, got)
		}
		if got := tree.ShellAt(start + len(opener)); got == FileShell {
			t.Errorf("the inside of %q runs in the file's shell", opener)
		}
	}
}

func TestDefinitionBeforeSkipsShellsThatExited(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		src  string
		want string
	}{
		{"x=outer\n(x=inner)\necho $x\n", "outer"},
		{"x=outer\necho | x=inner\necho $x\n", "outer"},
		{"(x=inner)\necho $x\n", ""},
		{"x=outer\n(x=inner; echo $x)\n", "inner"},
		{"x=outer\n(echo $x)\n", "outer"},
		{"x=outer\n{ x=inner; }\necho $x\n", "inner"},
	} {
		tree := Parse(tc.src, dialect.Bash)
		def, ok := tree.DefinitionBefore("x", strings.LastIndex(tc.src, "$x"))
		got := ""
		if ok {
			got, _ = Literal(def.Value)
		}
		if got != tc.want {
			t.Errorf("%q: the definition of x before $x is %q, want %q", tc.src, got, tc.want)
		}
	}
}

func TestPathValueSkipsShellsThatExited(t *testing.T) {
	t.Parallel()

	src := "dir=/a\n(dir=/b)\nsource \"$dir/x.sh\"\n"
	tree := Parse(src, dialect.Bash)
	arg := tree.File.Stmts[2].Cmd.(*syntax.CallExpr).Args[1]
	if got, ok := tree.PathValue(arg, offset(arg.Pos()), PathEnv{}); !ok || got != "/a/x.sh" {
		t.Errorf("PathValue = %q, %v, want /a/x.sh", got, ok)
	}
}

func TestUnclosedExtendedGlobsParseWithoutAPattern(t *testing.T) {
	t.Parallel()

	for _, src := range []string{"ls *(", "echo @(", "[[ $x == +(", "echo ?(a|"} {
		tree := Parse(src, dialect.Bash)
		globs := 0
		Walk(tree.File, func(n syntax.Node) bool {
			if _, ok := n.(*syntax.ExtGlob); ok {
				globs++
			}
			return true
		})
		if globs != 1 {
			t.Errorf("%q: walked %d extended globs, want 1", src, globs)
		}
	}
}

func TestExtendedGlobPatternsReferenceTheirExpansions(t *testing.T) {
	t.Parallel()

	for _, src := range []string{
		"#!/bin/bash\n\nignore_this_type() { [[ $(lowercase \"$1\") == @(xml|rels|fntdata) ]] ;}\n\nIGNORE_TYPES_GLOB=\"xml|rels|fntdata\"\n\nignore_this_type2() { [[ $(lowercase \"$1\") == @(${IGNORE_TYPES_GLOB}) ]] ;}\n\nignore_this_type RELS && echo success\nignore_this_type2 RELS && echo success\n",
		"[[ $x == ?($a) ]]\n",
		"[[ $x != *(\"$a\") ]]\n",
		"[[ $x == +(y|${a}) ]]\n",
		"[[ $x == !(@($a)) ]]\n",
		"case $x in @(y|$a)) ;; esac\n",
		"echo @($a)\n",
	} {
		tree := Parse(src, dialect.Bash)
		if len(tree.Errors) != 0 {
			t.Errorf("%q: errors = %v, want none", src, messages(tree))
		}
		Walk(tree.File, func(n syntax.Node) bool {
			if lit, ok := n.(*syntax.Lit); ok && tree.Unexpandable(lit) {
				t.Errorf("%q: %s parsed as unexpandable text", src, lit.Value)
			}
			return true
		})
		var got []string
		for _, r := range tree.References {
			if r.Name == "IGNORE_TYPES_GLOB" || r.Name == "a" {
				got = append(got, src[r.Span.Start:r.Span.End])
			}
		}
		if len(got) != 1 {
			t.Errorf("%q: references = %q, want one", src, got)
		}
	}
}

func TestArithmeticDefinitionsAndReferences(t *testing.T) {
	t.Parallel()

	tree := Parse("(( a = b + 1 ))\n(( c += 1 ))\n(( d++ ))\n(( e[i] = 1 ))\n(( f[1] += 1 ))\n(( g[1]-- ))\n", dialect.Bash)
	defs := map[string]bool{}
	for _, d := range tree.Definitions {
		defs[d.Name] = true
	}
	refs := map[string]bool{}
	for _, r := range tree.References {
		refs[r.Name] = true
	}
	for _, name := range []string{"a", "c", "d", "e", "f", "g"} {
		if !defs[name] {
			t.Errorf("missing arithmetic definition of %s", name)
		}
	}
	for _, name := range []string{"a", "e"} {
		if refs[name] {
			t.Errorf("plain assignment target %s recorded as a read", name)
		}
	}
	for _, name := range []string{"b", "c", "d", "f", "g"} {
		if !refs[name] {
			t.Errorf("missing arithmetic reference to %s", name)
		}
	}
}

func TestArithmeticSubscriptsReadTheirPlainNames(t *testing.T) {
	t.Parallel()

	src := "declare -A m\n(( a[i] = 1 ))\n(( b[j]++ ))\necho $(( c[k] )) ${d:o:l}\n(( m[key] = 1 ))\n(( m[x+1] ))\n"
	tree := Parse(src, dialect.Bash)
	var got []string
	for _, r := range tree.References {
		got = append(got, src[r.Span.Start:r.Span.End])
	}
	if want := []string{"i", "b", "j", "c", "k", "d", "o", "l", "m"}; !slices.Equal(got, want) {
		t.Errorf("references = %q, want %q: plain subscript names are read, keys of the associative m are not", got, want)
	}
}

func TestBatsFilesParseTestBlocks(t *testing.T) {
	t.Parallel()

	src := "#!/usr/bin/env bats\n@test \"works\" {\n  run true\n}\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Errors) != 0 {
		t.Fatalf("bats file has errors: %v", messages(tree))
	}
	if _, ok := tree.File.Stmts[0].Cmd.(*syntax.TestDecl); !ok {
		t.Errorf("first statement = %T, want a Bats test block", tree.File.Stmts[0].Cmd)
	}
	if !tree.Bats() || Parse("#!/bin/bash\necho\n", dialect.Bash).Bats() {
		t.Errorf("Bats() = %t for a Bats file, want only Bats files flagged", tree.Bats())
	}
}

func TestTestBlocksParseInEveryShellButZsh(t *testing.T) {
	t.Parallel()

	for _, d := range []dialect.Dialect{dialect.Posix, dialect.Bash, dialect.Dash, dialect.Ksh, dialect.Busybox} {
		tree := Parse("@test \"works\" {\n  [ 1 = 1 ]\n}\n", d)
		if len(tree.Errors) != 0 || len(tree.Tests) != 1 || !tree.Bats() || tree.Shell.Bats() {
			t.Errorf("%s: errors %v, tests %+v, Bats() %t: want one test block making the %s script a Bats one", d, messages(tree), tree.Tests, tree.Bats(), d)
		}
		if missing := Parse("@test works\n", d); len(missing.Errors) == 0 {
			t.Errorf("%s: a @test without a { } body parsed", d)
		}
		for _, command := range []string{"@test() { :; }\n@test\n", "@test\tworks\n"} {
			if plain := Parse(command, d); len(plain.Tests) != 0 || plain.Bats() {
				t.Errorf("%s: %q made a Bats script: %+v", d, command, plain.Tests)
			}
		}
	}
	if zsh := Parse("@test works\n", dialect.Zsh); len(zsh.Errors) != 0 || zsh.Bats() {
		t.Errorf("zsh: @test is a command there, got %v", messages(zsh))
	}
}

func TestBatsTestsAreIndexed(t *testing.T) {
	t.Parallel()

	src := "#!/usr/bin/env bats\n@test \"adds 'one'\" {\n  run true\n}\n\n@test \"uses $HOME\" {\n  :\n}\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Tests) != 2 {
		t.Fatalf("tests = %+v, want two", tree.Tests)
	}
	first, second := tree.Tests[0], tree.Tests[1]
	if first.Name != "adds 'one'" || !first.Literal() || src[first.NameSpan.Start:first.NameSpan.End] != `"adds 'one'"` || src[first.Span.Start:first.Span.End] != "@test \"adds 'one'\" {\n  run true\n}" {
		t.Errorf("first test = %+v", first)
	}
	if second.Name != `"uses $HOME"` || second.Literal() || !slices.Equal(second.Segments, []string{"uses ", ""}) {
		t.Errorf("a test name with an expansion = %+v, want its source text and the literal segments around the expansion", second)
	}
	mixed := Parse("#!/usr/bin/env bats\n"+`@test 'it'\''s '"${kind} \"x\""-$(date)-end { :; }`+"\n", dialect.Bash).Tests[0]
	if !slices.Equal(mixed.Segments, []string{"it's ", ` "x"-`, "-end"}) {
		t.Errorf("segments = %q", mixed.Segments)
	}
}

func TestBatsTestNamesSpanEveryWordUpToTheBrace(t *testing.T) {
	t.Parallel()

	src := "#!/usr/bin/env bats\n@test adds   two 'numbers' {\n  :\n}\n@test x$y z {\n  :\n}\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Errors) != 0 || len(tree.Tests) != 2 {
		t.Fatalf("errors %v, tests %+v: want two tests and no errors", messages(tree), tree.Tests)
	}
	literal, expanded := tree.Tests[0], tree.Tests[1]
	if literal.Name != "adds   two numbers" || !literal.Literal() || src[literal.NameSpan.Start:literal.NameSpan.End] != "adds   two 'numbers'" {
		t.Errorf("multi-word test = %+v, want the words joined by the blanks between them", literal)
	}
	if expanded.Name != "x$y z" || expanded.Literal() || !slices.Equal(expanded.Segments, []string{"x", " z"}) {
		t.Errorf("multi-word test with an expansion = %+v, want its source text and the literal segments around the expansion", expanded)
	}
}

func TestBatsTestBodyStartsAtTheLastBraceOnTheLine(t *testing.T) {
	t.Parallel()

	src := "#!/usr/bin/env bats\n@test a { b {\n  :\n}\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Errors) != 0 || len(tree.Tests) != 1 {
		t.Fatalf("errors %v, tests %+v: want one test and no errors", messages(tree), tree.Tests)
	}
	if got := tree.Tests[0].Name; got != "a { b" {
		t.Errorf("test name = %q, want %q, the text before the last { as bats reads it", got, "a { b")
	}
}

func TestAttrsAnywhereIgnoresScopes(t *testing.T) {
	t.Parallel()

	tree := Parse("f() { declare -A seen; }\ng() { seen[$1]=1; }\nlist=(a)\n", dialect.Bash)
	if !tree.AttrsAnywhere("seen").Has(AttrAssoc) {
		t.Error("an associative declaration inside one function is not visible by name")
	}
	if tree.VisibleAttrs("seen", FileScope).Has(AttrAssoc) {
		t.Error("the function-local declaration leaked into the file scope binding")
	}
	if got := tree.AttrsAnywhere("list"); !got.Has(AttrArray) || got.Has(AttrAssoc) {
		t.Errorf("list attrs = %b, want an indexed array", got)
	}
}

func TestPosixDeclarationBuiltins(t *testing.T) {
	t.Parallel()

	tree := Parse("f() { local a=1 b; }\nexport X=1 Y\nreadonly R=2\n", dialect.Dash)
	got := map[string]Definition{}
	for _, d := range tree.Definitions {
		got[d.Name] = d
	}
	if !got["a"].Local || !got["b"].Local {
		t.Errorf("dash local not marked local: %+v", got)
	}
	if !got["X"].Attrs.Has(AttrExport) || !got["Y"].Attrs.Has(AttrExport) {
		t.Errorf("export attrs missing: %+v", got)
	}
	if !got["R"].Attrs.Has(AttrReadonly) {
		t.Errorf("readonly attr missing: %+v", got["R"])
	}
}

func TestDefines(t *testing.T) {
	t.Parallel()

	tree := Parse("f() { local inner=1; }\nread -r line\necho \"$used\"\n", dialect.Bash)
	for name, want := range map[string]bool{"inner": true, "line": true, "used": false, "f": false} {
		if got := tree.Defines(name); got != want {
			t.Errorf("Defines(%q) = %t, want %t", name, got, want)
		}
	}
}

func TestFunctionDocComment(t *testing.T) {
	t.Parallel()

	src := "#!/bin/bash\n# shellcheck disable=SC2034\n# First line.\n#  indented\nf() { :; }\n\n# detached\n\ng() { :; }\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Functions) != 2 {
		t.Fatalf("Functions = %+v", tree.Functions)
	}
	if got := tree.Functions[0].Doc; got != "First line.\n indented" {
		t.Errorf("f doc = %q", got)
	}
	if got := tree.Functions[1].Doc; got != "" {
		t.Errorf("g doc = %q, want empty for a comment separated by a blank line", got)
	}
}

func TestDefinitionDocComment(t *testing.T) {
	t.Parallel()

	src := "#!/bin/sh\n# Successful result\n#  of the run\nRESULT=0\n\n# detached\n\nDETACHED=1\nTRAILING=1 # the trailing note\n" +
		"# shellcheck disable=SC2034\nDIRECTIVE=1 # shellcheck disable=SC2154\nA=1 B=2 # only B\nf() {\n  # counter\n  local n=0 #\n}\n" +
		"# loop\nfor i in 1; do :; done\n# environment\nENV=1 cmd\nreadonly LIMIT=3 # cap\n"
	tree := Parse(src, dialect.Posix)
	want := map[string]string{
		"RESULT": "Successful result\n of the run", "DETACHED": "", "TRAILING": "the trailing note", "DIRECTIVE": "",
		"A": "", "B": "only B", "n": "counter", "i": "", "ENV": "", "LIMIT": "cap",
	}
	seen := map[string]bool{}
	for _, d := range tree.Definitions {
		w, ok := want[d.Name]
		if !ok {
			continue
		}
		seen[d.Name] = true
		if got := tree.DefinitionDoc(d); got != w {
			t.Errorf("DefinitionDoc(%s) = %q, want %q", d.Name, got, w)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("no definition of %s", name)
		}
	}
}

func TestHeredocs(t *testing.T) {
	t.Parallel()

	src := "cat <<EOF\n$x\nEOF\ncat <<-'Q'\n\tbody\n\tQ\ncat <<E2\nE2\n"
	tree := Parse(src, dialect.Bash)
	if len(tree.Heredocs) != 3 {
		t.Fatalf("Heredocs = %+v", tree.Heredocs)
	}
	first, second, empty := tree.Heredocs[0], tree.Heredocs[1], tree.Heredocs[2]
	if first.Delimiter != "EOF" || first.Quoted || src[first.Body.Start:first.Body.End] != "$x\n" {
		t.Errorf("first heredoc = %+v", first)
	}
	if second.Delimiter != "Q" || !second.Quoted || second.Strip != StripTabs {
		t.Errorf("second heredoc = %+v", second)
	}
	if empty.Body.Start != empty.Body.End {
		t.Errorf("empty heredoc body = %+v", empty.Body)
	}
}

func TestLiteral(t *testing.T) {
	t.Parallel()

	tests := []struct {
		src  string
		want string
		ok   bool
	}{
		{src: `plain`, want: "plain", ok: true},
		{src: `'single $x'`, want: "single $x", ok: true},
		{src: `"dq \$ \a"`, want: `dq $ \a`, ok: true},
		{src: `es\ caped`, want: "es caped", ok: true},
		{src: `mix'ed'"parts"`, want: "mixedparts", ok: true},
		{src: `"$HOME/x"`, ok: false},
		{src: `$'ansi'`, ok: false},
	}
	for _, tc := range tests {
		file, err := syntax.NewParser().Parse(strings.NewReader("echo " + tc.src))
		if err != nil {
			t.Fatalf("parsing %q: %v", tc.src, err)
		}
		call, isCall := file.Stmts[0].Cmd.(*syntax.CallExpr)
		if !isCall {
			t.Fatalf("parsing %q: not a simple command", tc.src)
		}
		got, ok := Literal(call.Args[1])
		if ok != tc.ok || got != tc.want {
			t.Errorf("Literal(%s) = %q, %t; want %q, %t", tc.src, got, ok, tc.want, tc.ok)
		}
	}
}

func TestIsDigits(t *testing.T) {
	t.Parallel()

	for s, want := range map[string]bool{"0": true, "2024": true, "": false, "1a": false, "-1": false, "١": false} {
		if got := IsDigits(s); got != want {
			t.Errorf("IsDigits(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestLiteralChars(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]string{
		`plain`:            "plain",
		`$dir/"$name".log`: "/.log",
		`'a b'\ c"\$d"`:    "a b c$d",
		`$x$(y)`:           "",
	} {
		file, err := syntax.NewParser().Parse(strings.NewReader("echo " + src))
		if err != nil {
			t.Fatalf("parsing %q: %v", src, err)
		}
		call, isCall := file.Stmts[0].Cmd.(*syntax.CallExpr)
		if !isCall {
			t.Fatalf("parsing %q: not a simple command", src)
		}
		if got := LiteralChars(call.Args[1]); got != want {
			t.Errorf("LiteralChars(%s) = %q, want %q", src, got, want)
		}
	}
}

func TestText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		src     string
		want    string
		literal bool
	}{
		{src: `plain`, want: "plain", literal: true},
		{src: `"a $x b"`, want: "a _ b"},
		{src: `pre$(cmd)'post'`, want: "pre_post"},
		{src: `$'tab\there\x41\101é\cA\q'`, want: "tab\there" + "AA" + "é" + "\x01" + `\q`, literal: true},
		{src: `$'\xzz'`, want: `\xzz`, literal: true},
		{src: `$'\777\x4142\0'`, want: "\xff" + "A42" + "\x00", literal: true},
	}
	for _, tc := range tests {
		file, err := syntax.NewParser().Parse(strings.NewReader("echo " + tc.src))
		if err != nil {
			t.Fatalf("parsing %q: %v", tc.src, err)
		}
		call, isCall := file.Stmts[0].Cmd.(*syntax.CallExpr)
		if !isCall {
			t.Fatalf("parsing %q: not a simple command", tc.src)
		}
		got, literal := Text(call.Args[1], "_")
		if literal != tc.literal || got != tc.want {
			t.Errorf("Text(%s) = %q, %t; want %q, %t", tc.src, got, literal, tc.want, tc.literal)
		}
	}
}

func TestDecodeANSIC(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		`\t`:       "\t",
		`a\nb`:     "a\nb",
		`\x41\101`: "AA",
		`\q`:       `\q`,
		`\\n`:      `\n`,
	}
	for in, want := range tests {
		if got := decodeANSIC(in); got != want {
			t.Errorf("decodeANSIC(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestANSICNul(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in         string
		start, end int
		found      bool
	}{
		{in: `ab\x00cd`, start: 2, end: 6, found: true},
		{in: `\0`, start: 0, end: 2, found: true},
		{in: `x\u0000`, start: 1, end: 7, found: true},
		{in: `\c@`, start: 0, end: 3, found: true},
		{in: `\\0\x0a\101`},
		{in: `\x`},
	}
	for _, tc := range tests {
		start, end, found := ANSICNul(tc.in)
		if start != tc.start || end != tc.end || found != tc.found {
			t.Errorf("ANSICNul(%q) = %d, %d, %t; want %d, %d, %t", tc.in, start, end, found, tc.start, tc.end, tc.found)
		}
	}
}

func TestArgumentTexts(t *testing.T) {
	t.Parallel()

	tree := Parse(`tool -v 'sub' "$x" --to=$HOME`+"\n", dialect.Bash)
	got := ArgumentTexts(tree.Commands[0].Args)
	if want := []string{"-v", "sub", "$", "--to=$"}; !slices.Equal(got, want) {
		t.Errorf("ArgumentTexts = %q, want %q", got, want)
	}
}

func FuzzParse(f *testing.F) {
	for _, seed := range []string{
		"echo ${bad\n", "if true; then\n", "f() {", "cat <<EOF\n", "echo \"x", "(( a = ",
		"for f (*.txt); do; done", "case $x in (a) ;; esac", "${(j:,:)a}", "a=(1 2", "echo $(\n)\n)",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		for _, d := range allDialects {
			assertSpansInText(t, d, src, Parse(src, d))
		}
	})
}

func assertSpansInText(t testing.TB, d dialect.Dialect, src string, tree *Tree) {
	t.Helper()
	check := func(what string, s textspan.Span) {
		if s.Start < 0 || s.End > len(src) || s.Start > s.End {
			t.Fatalf("%s %q: %s span %+v out of bounds for %d bytes", d, src, what, s, len(src))
		}
	}
	for _, e := range tree.Errors {
		check("error", e.Span)
	}
	for _, def := range tree.Definitions {
		check("definition", def.NameSpan)
	}
	for _, ref := range tree.References {
		check("reference", ref.Span)
	}
	for _, fn := range tree.Functions {
		check("function", fn.Span)
	}
	for _, c := range tree.Commands {
		check("command", c.Span)
	}
}

func TestBuiltinAssignments(t *testing.T) {
	t.Parallel()

	src := "read -r line\nread -rp 'Name: ' name rest\nread -a parts\nmapfile -t lines < f\nprintf -v out '%s' x\ngetopts 'ab:' opt\nread -r \"$dynamic\"\nwait -n -p done %1\n" +
		"mapfile --weird-option chunks < f\nmapfile -t rows extra < f\nprintf -v 'cells[2]' '%s' x\ncoproc reader { cat; }\n"
	tree := Parse(src, dialect.Bash)
	got := map[string]Attr{}
	for _, d := range tree.Definitions {
		if d.Kind == DefBuiltin {
			got[d.Name] = d.Attrs
		}
	}
	want := map[string]Attr{
		"line": 0, "name": 0, "rest": 0, "parts": AttrArray, "lines": AttrArray, "out": 0, "opt": 0, "done": 0,
		"chunks": AttrArray, "rows": AttrArray, "cells": AttrArray, "reader": AttrArray,
	}
	if len(got) != len(want) {
		t.Fatalf("builtin definitions = %v, want %v", got, want)
	}
	for name, attrs := range want {
		if a, ok := got[name]; !ok || a != attrs {
			t.Errorf("%s: attrs = %v, %t; want %v", name, a, ok, attrs)
		}
	}
}

func TestBuiltinAssignmentNameSpans(t *testing.T) {
	t.Parallel()

	src := "printf -v 'cells[2]' x\nread -r plain\n"
	tree := Parse(src, dialect.Bash)
	var got []string
	for _, d := range tree.Definitions {
		got = append(got, src[d.NameSpan.Start:d.NameSpan.End])
	}
	if want := []string{"cells", "plain"}; !slices.Equal(got, want) {
		t.Errorf("name spans = %q, want %q", got, want)
	}
}

func TestAttachedOptionValuesDefine(t *testing.T) {
	t.Parallel()

	src := "printf -vout x\nread -aarr\nread -ar\nwait -pjob\ncommand -p read via\ngetopts \"$spec\" flag\nread name -r\n"
	tree := Parse(src, dialect.Bash)
	var got []string
	for _, d := range tree.Definitions {
		got = append(got, src[d.NameSpan.Start:d.NameSpan.End]+":"+strconv.FormatBool(d.Attrs&AttrArray != 0))
	}
	want := []string{"out:false", "arr:true", "r:true", "job:false", "via:false", "flag:false", "name:false"}
	if !slices.Equal(got, want) {
		t.Errorf("definitions = %q, want %q", got, want)
	}
}

func TestDeclarationsThroughWrappersAndInspectionModes(t *testing.T) {
	t.Parallel()

	src := "builtin export shipped=1\ncommand readonly sealed=2\ndeclare -f fn1\nexport -f fn2\ndeclare -F fn3\ntypeset -fx fn4\nbuiltin declare -f fn5\ndeclare +f kept\nreadonly 'quoted' plain=1\ndeclare -p shown\n"
	tree := Parse(src, dialect.Bash)
	var got []string
	for _, d := range tree.Definitions {
		got = append(got, d.Name)
	}
	if want := []string{"shipped", "sealed", "kept", "quoted", "plain"}; !slices.Equal(got, want) {
		t.Errorf("definitions = %v, want %v", got, want)
	}
}

func TestDefinitionsRecordTheirWriter(t *testing.T) {
	t.Parallel()

	src := "declare -i count=1\ndeclare +i count\nexec {log}>out.txt\nexec {log}>&-\nfor item in a b; do :; done\n(( total += 2 ))\n"
	tree := Parse(src, dialect.Bash)
	type summary struct {
		kind    DefinitionKind
		attrs   Attr
		cleared Attr
		writer  string
	}
	var got []summary
	for _, d := range tree.Definitions {
		got = append(got, summary{kind: d.Kind, attrs: d.Attrs, cleared: d.Cleared, writer: fmt.Sprintf("%T", d.Node)})
	}
	want := []summary{
		{DefDeclare, AttrInteger, 0, "*syntax.Assign"},
		{DefDeclare, 0, AttrInteger, "*syntax.Assign"},
		{DefDescriptor, 0, 0, "*syntax.Redirect"},
		{DefLoop, 0, 0, "*syntax.WordIter"},
		{DefArithmetic, 0, 0, "*syntax.BinaryArithm"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("definitions = %+v\nwant %+v", got, want)
	}
	if refs := tree.Visible("log", FileScope); refs.Len() != 1 {
		t.Errorf("closing a descriptor defined it again: %d definitions", refs.Len())
	}
}

func TestPrefixAssignmentsDefineCommandEnvironment(t *testing.T) {
	t.Parallel()

	for _, src := range []string{"f() { tmp=1 cmd; }\n", "f() { tmp=1 local x; }\n", "tmp=1 export x\n", "tmp=1 declare -r x=2\n"} {
		tree := Parse(src, dialect.Bash)
		var kinds []DefinitionKind
		for _, d := range tree.Definitions {
			if d.Name == "tmp" {
				kinds = append(kinds, d.Kind)
			}
		}
		if want := []DefinitionKind{DefCommandEnv}; !slices.Equal(kinds, want) {
			t.Errorf("%q: definitions of tmp = %v, want %v", src, kinds, want)
		}
	}
}

func TestAssignmentsToALocalBindToIt(t *testing.T) {
	t.Parallel()

	tree := Parse("x=global\nf() {\n\tlocal x\n\tx=1\n\tfor x in a b; do :; done\n}\n", dialect.Bash)
	body := tree.Functions[0].Body
	if got := tree.Visible("x", body).Len(); got != 3 {
		t.Errorf("x inside f has %d definitions, want 3: local x, x=1 and the loop", got)
	}
	if got := tree.Visible("x", FileScope).Len(); got != 1 {
		t.Errorf("global x has %d definitions, want 1", got)
	}
}

func TestLine(t *testing.T) {
	t.Parallel()

	tree := Parse("a\nbb\n\nc", dialect.Bash)
	for offset, want := range map[int]int{0: 1, 1: 1, 2: 2, 4: 2, 5: 3, 6: 4, 7: 4} {
		if got := tree.Line(offset); got != want {
			t.Errorf("Line(%d) = %d, want %d", offset, got, want)
		}
	}
}

func TestErrorsWithoutPositionAreKept(t *testing.T) {
	t.Parallel()

	err := errors.New("reader failed")
	got, located := convertError(err, "echo\n", dialect.Bash.Shell())
	if located || got.Message != "reader failed" || got.Kind != ErrSyntax {
		t.Errorf("convertError = %+v, %t", got, located)
	}
}

func TestSpanPredicates(t *testing.T) {
	t.Parallel()

	type answers struct{ touches, byteAt, byteBefore, covers bool }
	tests := []struct {
		span   textspan.Span
		offset int
		want   answers
	}{
		{textspan.Span{Start: 2, End: 4}, 1, answers{}},
		{textspan.Span{Start: 2, End: 4}, 2, answers{touches: true, byteAt: true, covers: true}},
		{textspan.Span{Start: 2, End: 4}, 3, answers{touches: true, byteAt: true, byteBefore: true, covers: true}},
		{textspan.Span{Start: 2, End: 4}, 4, answers{touches: true, byteBefore: true}},
		{textspan.Span{Start: 2, End: 4}, 5, answers{}},
		{textspan.Span{Start: 2, End: 2}, 2, answers{touches: true, covers: true}},
		{textspan.Span{Start: 2, End: 2}, 3, answers{}},
	}
	for _, tc := range tests {
		got := answers{tc.span.Touches(tc.offset), tc.span.HasByteAt(tc.offset), tc.span.HasByteBefore(tc.offset), tc.span.Covers(tc.offset)}
		if got != tc.want {
			t.Errorf("%+v at %d = %+v, want %+v", tc.span, tc.offset, got, tc.want)
		}
	}
}

func TestParamKindOf(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]ParamKind{
		"0": ParamZero, "1": ParamPositional, "10": ParamPositional, "@": ParamAll, "*": ParamAll, "#": ParamCount,
		"?": ParamSpecial, "$": ParamSpecial, "!": ParamSpecial, "-": ParamSpecial, "x": ParamName, "_": ParamName,
	} {
		if got, ok := ParamKindOf(name); !ok || got != want {
			t.Errorf("ParamKindOf(%q) = %d, %t; want %d", name, got, ok, want)
		}
	}
	for _, name := range []string{"", "a-b", "1x", "@@"} {
		if got, ok := ParamKindOf(name); ok {
			t.Errorf("ParamKindOf(%q) = %d, want no parameter", name, got)
		}
	}
}

func TestSymbolAt(t *testing.T) {
	t.Parallel()

	src := "deploy() { :; }\ncount=1\ndeploy \"$count\" \"$1\"\n"
	tree := Parse(src, dialect.Bash)
	tests := []struct {
		needle string
		nth    int
		want   Hit
		found  bool
	}{
		{needle: "deploy", want: Hit{Kind: HitFunction, Name: "deploy"}, found: true},
		{needle: "deploy", nth: 1, want: Hit{Kind: HitCommand, Name: "deploy"}, found: true},
		{needle: "count", want: Hit{Kind: HitVariable, Name: "count"}, found: true},
		{needle: "count", nth: 1, want: Hit{Kind: HitVariable, Name: "count"}, found: true},
		{needle: "1\"", want: Hit{Kind: HitVariable, Name: "1"}, found: true},
		{needle: "{"},
	}
	for _, tc := range tests {
		at := -1
		for range tc.nth + 1 {
			at += strings.Index(src[at+1:], tc.needle) + 1
		}
		got, found := tree.SymbolAt(at)
		if found != tc.found {
			t.Errorf("SymbolAt(%q #%d) found = %t, want %t", tc.needle, tc.nth, found, tc.found)
			continue
		}
		if !found {
			continue
		}
		if got.Kind != tc.want.Kind || got.Name != tc.want.Name || got.Span.Start != at {
			t.Errorf("SymbolAt(%q #%d) = %+v, want %+v starting at %d", tc.needle, tc.nth, got, tc.want, at)
		}
	}
}

func TestSoleParam(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]string{"echo $x\n": "x", "echo \"$1\"\n": "1", "echo \"${a[@]}\"\n": "a", "echo x$y\n": "", "echo \"$x y\"\n": "", "echo $(x)\n": ""} {
		call, ok := Parse(src, dialect.Bash).File.Stmts[0].Cmd.(*syntax.CallExpr)
		if !ok {
			t.Fatalf("%q does not parse to a call", src)
		}
		got := ""
		if pe, ok := SoleParam(call.Args[1]); ok {
			got = pe.Param.Value
		}
		if got != want {
			t.Errorf("SoleParam(%q) = %q, want %q", src, got, want)
		}
	}
}
