package lint

import (
	"maps"
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

func calls(t *testing.T, src string) []*syntax.CallExpr {
	t.Helper()
	var out []*syntax.CallExpr
	parser.Walk(parser.Parse(src, dialect.Bash).File, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.CallExpr); ok {
			out = append(out, c)
		}
		return true
	})
	if len(out) == 0 {
		t.Fatalf("no simple command in %q", src)
	}
	return out
}

func firstCall(t *testing.T, src string) *syntax.CallExpr { return calls(t, src)[0] }

func TestCommandOf(t *testing.T) {
	t.Parallel()

	c, ok := commandOf(firstCall(t, "builtin read -r line\n"))
	if !ok || c.name != "read" || !c.builtin || len(c.args) != 2 || !c.is("read") || c.isBase("read") {
		t.Errorf("builtin read = %+v, %t", c, ok)
	}
	c, ok = commandOf(firstCall(t, "/usr/bin/grep -q x\n"))
	if !ok || c.is("grep") || !c.isBase("grep") {
		t.Errorf("path-qualified grep = %+v, %t", c, ok)
	}
	if _, ok := commandOf(firstCall(t, "$tool --help\n")); ok {
		t.Error("an expanded command name was treated as literal")
	}
	args, ok := c.literalArgs()
	if !ok || !slices.Equal(args, []string{"-q", "x"}) {
		t.Errorf("literalArgs = %v, %t", args, ok)
	}
}

func TestIsGlob(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]bool{
		"ls *.txt\n":                    true,
		"ls file?\n":                    true,
		"ls [ab]\n":                     true,
		"ls \\*.txt\n":                  false,
		"ls '*.txt'\n":                  false,
		"ls a[$i]\n":                    true,
		"ls plain\n":                    false,
		"shopt -s extglob\nls @(a|b)\n": true,
		"ls ${(M)x*}\n":                 false,
		"ls ${\"a[1]\"}\n":              false,
		"ls ${(M)x}*\n":                 true,
	} {
		tree := parser.Parse(src, dialect.Bash)
		var last *syntax.CallExpr
		parser.Walk(tree.File, func(n syntax.Node) bool {
			if c, ok := n.(*syntax.CallExpr); ok {
				last = c
			}
			return true
		})
		p := newPass(tree, nil, Options{})
		if got := p.isGlob(last.Args[len(last.Args)-1]); got != want {
			t.Errorf("isGlob(%q) = %t, want %t", src, got, want)
		}
	}
}

func TestPrecedingStage(t *testing.T) {
	t.Parallel()

	tree := parser.Parse("cat log | grep err | wc -l\necho alone\n{ sort | uniq; } | head\n", dialect.Bash)
	p := newPass(tree, nil, Options{})
	got := map[string]string{}
	parser.Walk(tree.File, func(n syntax.Node) bool {
		if n == nil {
			p.leave()
			return true
		}
		if call, ok := n.(*syntax.CallExpr); ok {
			name, _ := parser.Literal(call.Args[0])
			got[name] = ""
			if stage := p.precedingStage(); stage != nil {
				got[name] = p.nodeText(stage)
			}
		}
		p.enter(n, nodeKindOf(n))
		return true
	})
	want := map[string]string{"cat": "", "grep": "cat log", "wc": "grep err", "echo": "", "sort": "", "uniq": "sort", "head": "{ sort | uniq; }"}
	if !maps.Equal(got, want) {
		t.Errorf("preceding stages %q, want %q", got, want)
	}
}

func TestCommandDispatch(t *testing.T) {
	t.Parallel()

	var seen []string
	record := func(label string) func(*pass, command) {
		return func(_ *pass, c command) { seen = append(seen, label+":"+c.name) }
	}
	d := newCommandDispatch([]commandRule{
		{match: matchExact, names: []string{"echo", "local"}, check: record("exact")},
		{match: matchBase, names: []string{"echo"}, check: record("base")},
	})
	for src, want := range map[string][]string{
		"echo hi\n":          {"base:echo", "exact:echo"},
		"/bin/echo hi\n":     {"base:/bin/echo"},
		"builtin echo hi\n":  {"exact:echo"},
		"$cmd hi\n":          nil,
		"f() { local x; }\n": {"exact:local"},
	} {
		seen = nil
		parser.Walk(parser.Parse(src, dialect.Bash).File, func(n syntax.Node) bool {
			d.visit(nil, n)
			return true
		})
		if !slices.Equal(seen, want) {
			t.Errorf("dispatch(%q) = %v, want %v", src, seen, want)
		}
	}
}

func TestZshAtFlagKeepsElementsApart(t *testing.T) {
	t.Parallel()

	for script, want := range map[string]int{
		"typeset -A a\nfor k in \"${(@k)a}\"; do print -r -- \"$k\"; done\n": 0,
		"typeset -A a\nfor k in \"${(k)a}\"; do print -r -- \"$k\"; done\n":  1,
	} {
		count := 0
		for _, f := range Check(parser.Parse(script, dialect.Zsh), nil, Options{DialectSource: DialectDetected}) {
			if f.Code == 2066 {
				count++
			}
		}
		if count != want {
			t.Errorf("%q reports SC2066 %d times, want %d", script, count, want)
		}
	}
}
