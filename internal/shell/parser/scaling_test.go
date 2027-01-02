package parser

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestParseTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name    string
		dialect dialect.Dialect
		base    int
		head    string
		unit    string
		tail    string
	}{
		{"a long name expanded after an unfinished if", dialect.Bash, 1_000, "if $", "x0", "=(1)\n"},
		{"nested short loops before a stray done", dialect.Zsh, 150, "", "for x (a) ", "b\ndone\n"},
		{"one test with many expansions", dialect.Bash, 300, "[ ", `"$a" = 1 -o `, "x ]\n"},
		{"functions that share a local name", dialect.Bash, 300, "", "f() { local v=1; echo $v; }\n", ""},
		{"a chain of commands past the nesting limit", dialect.Bash, 2_000, "", "a && \\\n", "b\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "parsing "+tc.name, tc.base, func(n int) func() {
				src := tc.head + strings.Repeat(tc.unit, n) + tc.tail
				return func() { Parse(src, tc.dialect) }
			})
		})
	}
}

func TestQuestionsToTheIndexTakeTimeLinearInTheInput(t *testing.T) {
	const line = `a[k]=1; echo "$x"` + "\n"
	cases := []struct {
		name string
		src  func(n int) string
		ask  func(tree *Tree)
	}{
		{"the nodes at every line", func(n int) string { return strings.Repeat(line, n) }, func(tree *Tree) {
			for at := 0; at < len(tree.Text()); at += len(line) {
				tree.PathAt(at)
			}
		}},
		{"the keys of an array", func(n int) string {
			var src strings.Builder
			for i := range n {
				fmt.Fprintf(&src, "a[k%d]=1\n", i)
			}
			return src.String()
		}, func(tree *Tree) { tree.LiteralKeys("a") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "asking for "+tc.name, 300, func(n int) func() {
				tree := Parse(tc.src(n), dialect.Bash)
				return func() { tc.ask(tree) }
			})
		})
	}
}

func TestLookingUpImportsTakesTimeLinearInTheirNumber(t *testing.T) {
	scalingtest.Linear(t, "looking up names in imports", 200, func(n int) func() {
		imports := numberedImports(n)
		return func() {
			lookup := NewImportLookup(imports)
			for i := range imports {
				lookup.Function("f" + strconv.Itoa(i))
				lookup.Global("v" + strconv.Itoa(i))
			}
		}
	})
}

func numberedImports(n int) []Import {
	imports := make([]Import, n)
	for i := range imports {
		src := fmt.Sprintf("f%d() { local l%d=1; }; v%d=1; both() { :; }; both=1\n", i, i, i)
		imports[i] = Import{Name: strconv.Itoa(i), Tree: Parse(src, dialect.Bash)}
	}
	return imports
}

func TestImportLookupsFindTheFirstDefinition(t *testing.T) {
	t.Parallel()

	for _, count := range []int{scannedImports, scannedImports + 1} {
		imports := numberedImports(count)
		lookup := NewImportLookup(imports)
		for _, name := range []string{"f0", "v0", "f60", "v60", "l3", "both", "missing"} {
			imp, _, ok := lookup.Function(name)
			if want, _, known := ImportedFunction(imports, name); ok != known || imp.Name != want.Name {
				t.Errorf("function %s of %d imports is in %q (%t), want %q (%t)", name, count, imp.Name, ok, want.Name, known)
			}
			imp, ok = lookup.Global(name)
			if want, known := ImportedGlobal(imports, name); ok != known || imp.Name != want.Name {
				t.Errorf("global %s of %d imports is in %q (%t), want %q (%t)", name, count, imp.Name, ok, want.Name, known)
			}
		}
	}
}
