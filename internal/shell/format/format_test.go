package format

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func TestEditsReproduceTarget(t *testing.T) {
	t.Parallel()

	words := []string{"a\n", "b\n", "c\n", "\tif x\n", "fi\n", "echo\n", "", "z"}
	for seed := range 500 {
		rng := rand.New(rand.NewPCG(uint64(seed), 7))
		build := func() string {
			var sb strings.Builder
			for range rng.IntN(30) {
				sb.WriteString(words[rng.IntN(len(words)-2)])
			}
			if rng.IntN(3) == 0 {
				sb.WriteString(words[len(words)-1])
			}
			return sb.String()
		}
		before, after := build(), build()
		edits := Edits(before, after)
		if got := textedit.Apply(before, edits); got != after {
			t.Fatalf("seed %d: textedit.Apply(Edits) = %q, want %q (edits %+v)", seed, got, after, edits)
		}
		for i := 1; i < len(edits); i++ {
			if edits[i].Start < edits[i-1].End {
				t.Fatalf("seed %d: overlapping edits %+v", seed, edits)
			}
		}
	}
}

func TestEditsAreMinimalForLocalChanges(t *testing.T) {
	t.Parallel()

	before := "a\nb\nc\nd\ne\n"
	after := "a\nB\nc\nd\nE\n"
	edits := Edits(before, after)
	if len(edits) != 2 || before[edits[0].Start:edits[0].End] != "b\n" || edits[1].NewText != "E\n" {
		t.Errorf("Edits = %+v, want two single-line replacements", edits)
	}
	if len(Edits(before, before)) != 0 {
		t.Error("identical texts produced edits")
	}
}

func TestUnified(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ before, after, want string }{
		"identical": {"a\nb\n", "a\nb\n", ""},
		"one hunk": {
			"#!/bin/bash\necho $1\nfoo=bar\ncd /tmp\nif [ $x == y ]; then echo a; fi\n",
			"#!/bin/bash\necho \"$1\"\nfoo=bar\ncd /tmp || exit\nif [ \"$x\" == y ]; then echo a; fi\n",
			"--- a/x\n+++ b/x\n@@ -1,5 +1,5 @@\n #!/bin/bash\n-echo $1\n+echo \"$1\"\n foo=bar\n-cd /tmp\n-if [ $x == y ]; then echo a; fi\n+cd /tmp || exit\n+if [ \"$x\" == y ]; then echo a; fi\n",
		},
		"two hunks": {
			"1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n",
			"one\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\ntwelve\n",
			"--- a/x\n+++ b/x\n@@ -1,4 +1,4 @@\n-1\n+one\n 2\n 3\n 4\n@@ -9,4 +9,4 @@\n 9\n 10\n 11\n-12\n+twelve\n",
		},
		"insertion into empty":  {"", "echo\n", "--- a/x\n+++ b/x\n@@ -0,0 +1,1 @@\n+echo\n"},
		"missing final newline": {"a\nb", "a\nc", "--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+c\n\\ No newline at end of file\n"},
	} {
		if got := Unified("a/x", "b/x", c.before, c.after); got != c.want {
			t.Errorf("%s: Unified =\n%s\nwant\n%s", name, got, c.want)
		}
	}
}

func TestUnifiedHunksReproduceBothSides(t *testing.T) {
	t.Parallel()

	words := []string{"a\n", "b\n", "c\n", "d\n", "e\n"}
	for seed := range 300 {
		rng := rand.New(rand.NewPCG(uint64(seed), 11))
		build := func() []string {
			out := make([]string, rng.IntN(40))
			for i := range out {
				out[i] = words[rng.IntN(len(words))]
			}
			return out
		}
		a, b := build(), build()
		patch := Unified("a", "b", strings.Join(a, ""), strings.Join(b, ""))
		if got, want := applyUnified(t, patch, a), strings.Join(b, ""); got != want {
			t.Fatalf("seed %d: applying\n%s\nto %q gave %q, want %q", seed, patch, a, got, want)
		}
	}
}

func applyUnified(t *testing.T, patch string, a []string) string {
	t.Helper()
	var out strings.Builder
	at := 0
	for line := range strings.SplitSeq(strings.TrimSuffix(patch, "\n"), "\n") {
		switch {
		case line == "" || strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++"):
		case strings.HasPrefix(line, "@@"):
			var from, count, to, toCount int
			if _, err := fmt.Sscanf(line, "@@ -%d,%d +%d,%d @@", &from, &count, &to, &toCount); err != nil {
				t.Fatalf("hunk header %q: %v", line, err)
			}
			start := max(from-1, 0)
			if count == 0 {
				start = from
			}
			for ; at < start; at++ {
				out.WriteString(a[at])
			}
		case line[0] == ' ' || line[0] == '-':
			if a[at] != line[1:]+"\n" {
				t.Fatalf("line %d is %q, the patch expects %q", at+1, a[at], line[1:])
			}
			if line[0] == ' ' {
				out.WriteString(a[at])
			}
			at++
		case line[0] == '+':
			out.WriteString(line[1:] + "\n")
		default:
			t.Fatalf("unexpected patch line %q", line)
		}
	}
	for ; at < len(a); at++ {
		out.WriteString(a[at])
	}
	return out.String()
}

func TestFormat(t *testing.T) {
	t.Parallel()

	src := "if true;then\necho  hi\nfi\nf(){\nx=1\n}\n"
	got, err := Format(&parser.Parse(src, dialect.Bash).Parsed, Options{})
	if err != nil {
		t.Fatalf("Format() error = %v", err)
	}
	want := "if true; then\n\techo hi\nfi\nf() {\n\tx=1\n}\n"
	if got != want {
		t.Errorf("Format() = %q, want %q", got, want)
	}
	spaces, err := Format(&parser.Parse(src, dialect.Bash).Parsed, Options{Indent: 2, FunctionNextLine: true})
	if err != nil {
		t.Fatalf("Format(spaces) error = %v", err)
	}
	if !strings.Contains(spaces, "  echo hi") || !strings.Contains(spaces, "f()\n{") {
		t.Errorf("Format(spaces) = %q", spaces)
	}
}

func TestFormatFunctionBodies(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		dialect   dialect.Dialect
		src, want string
	}{
		{dialect.Bash, "f()   { :; } && g\n", "f() { :; } && g\n"},
		{dialect.Bash, "function f   { :; } || g\n", "function f { :; } || g\n"},
		{dialect.Bash, "function f   if a; then b; fi\n", "function f if a; then b; fi\n"},
		{dialect.Bash, "function f   [[ a = b ]]\n", "function f [[ a = b ]]\n"},
		{dialect.Zsh, "function f;   if a; then b; fi\n", "function f; if a; then b; fi\n"},
		{dialect.Zsh, "function f\necho   x\n", "function f; echo x\n"},
		{dialect.Zsh, "function f   { :; } | g\n", "function f { :; } | g\n"},
	} {
		got, err := Format(parser.ParseOnly(tc.src, dialect.ShellOf(tc.dialect, dialect.Input{Text: tc.src})), Options{})
		if err != nil || got != tc.want {
			t.Errorf("%s: Format(%q) = %q, %v, want %q", tc.dialect, tc.src, got, err, tc.want)
		}
	}
}

func TestFormatOptions(t *testing.T) {
	t.Parallel()

	src := "case $x in\na) ls >out && echo `date` ;;\nesac\n"
	got, err := Format(&parser.Parse(src, dialect.Bash).Parsed, Options{SwitchCaseIndent: true, SpaceRedirects: true, Simplify: true})
	if err != nil {
		t.Fatalf("Format() error = %v", err)
	}
	for _, want := range []string{"\ta)", "> out"} {
		if !strings.Contains(got, want) {
			t.Errorf("Format() = %q, lacks %q", got, want)
		}
	}
	minified, err := Format(&parser.Parse("f() {\n\techo hi\n}\n", dialect.Bash).Parsed, Options{Minify: true})
	if err != nil || strings.Contains(minified, "\t") {
		t.Errorf("Format(minify) = %q, %v", minified, err)
	}
}

func TestFormatLeavesTheTreeUntouched(t *testing.T) {
	t.Parallel()

	tree := parser.Parse("echo $(( $x + 1 ))\n", dialect.Bash)
	simplified, err := Format(&tree.Parsed, Options{Simplify: true})
	if err != nil || simplified != "echo $((x + 1))\n" {
		t.Fatalf("Format(simplify) = %q, %v", simplified, err)
	}
	plain, err := Format(&tree.Parsed, Options{})
	if err != nil || plain != "echo $(($x + 1))\n" {
		t.Errorf("Format after a simplifying format = %q, %v", plain, err)
	}
}

func TestFormatRefusesBrokenInput(t *testing.T) {
	t.Parallel()

	if _, err := Format(&parser.Parse("if true; then\n", dialect.Bash).Parsed, Options{}); err == nil || !strings.Contains(err.Error(), "syntax errors") {
		t.Errorf("Format(broken) error = %v", err)
	}
	if _, err := Format(&parser.Parse("echo ${name@Q}\n", dialect.Ksh).Parsed, Options{}); err == nil {
		t.Error("Format accepted a bash expansion operator in ksh")
	}
}

func TestFormatZsh(t *testing.T) {
	t.Parallel()

	got, err := Format(&parser.Parse("for f in **/*(.); do\nprint -r -- ${(U)f:t}\ndone\n", dialect.Zsh).Parsed, Options{})
	if err != nil {
		t.Fatalf("Format(zsh) error = %v", err)
	}
	if !strings.Contains(got, "\tprint -r -- ${(U)f:t}") {
		t.Errorf("Format(zsh) = %q", got)
	}
}

func TestCorpusFormatsIdempotently(t *testing.T) {
	t.Parallel()

	fixtures, err := filepath.Glob(filepath.Join("..", "parser", "testdata", "corpus", "*", "*"))
	if err != nil {
		t.Fatalf("listing the parser corpus: %v", err)
	}
	styles := []Options{
		{},
		{Simplify: true},
		{Minify: true},
		{Indent: 2, BinaryNextLine: true, SwitchCaseIndent: true, SpaceRedirects: true, FunctionNextLine: true},
	}
	for _, fixture := range fixtures {
		if filepath.Ext(fixture) == ".golden" {
			continue
		}
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()

			d, ok := dialect.FromName(filepath.Base(filepath.Dir(fixture)))
			if !ok {
				t.Fatalf("corpus directory %s is not a dialect name", filepath.Dir(fixture))
			}
			src, err := os.ReadFile(fixture)
			if err != nil {
				t.Fatalf("reading fixture: %v", err)
			}
			tree := parser.Parse(string(src), d)
			if name := strings.TrimSuffix(filepath.Base(fixture), filepath.Ext(fixture)); name == "errors" || name == "broken" {
				return
			}
			if len(tree.Errors) > 0 {
				t.Fatalf("syntax errors %v", tree.Errors)
			}
			for _, opts := range styles {
				got, err := Format(&tree.Parsed, opts)
				if err != nil {
					t.Fatalf("Format(%+v) error = %v", opts, err)
				}
				if reparsed := parser.Parse(got, d); len(reparsed.Errors) > 0 {
					t.Errorf("Format(%+v) output has syntax errors %v:\n%s", opts, reparsed.Errors, got)
				}
			}
		})
	}
}

func TestRangeEdits(t *testing.T) {
	t.Parallel()

	edits := []textedit.Edit{{Start: 0, End: 4}, {Start: 10, End: 14}, {Start: 20, End: 24}}
	got := RangeEdits(strings.Repeat(" ", 30), edits, []textspan.Span{{Start: 11, End: 12}}, nil)
	if len(got) != 1 || got[0].Start != 10 {
		t.Errorf("RangeEdits = %+v", got)
	}
}

func TestEditsScaleToLargeReformats(t *testing.T) {
	t.Parallel()

	var before, after strings.Builder
	for i := range 20000 {
		line := fmt.Sprintf("echo %d\n", i%50)
		before.WriteString(line)
		if i%3 == 0 {
			after.WriteString("\t" + line)
		} else {
			after.WriteString(line)
		}
	}
	edits := Edits(before.String(), after.String())
	if got := textedit.Apply(before.String(), edits); got != after.String() {
		t.Fatal("large diff does not reproduce the target")
	}
}

func TestRangeEditsKeepEditsThatMoveTogether(t *testing.T) {
	t.Parallel()

	edits := []textedit.Edit{{Start: 0, End: 4}, {Start: 10, End: 14}, {Start: 20, End: 24}, {Start: 30, End: 34}}
	span := func(start, end int) []textspan.Span { return []textspan.Span{{Start: start, End: end}} }
	for _, tt := range []struct {
		name             string
		selection, spans []textspan.Span
		want             []int
	}{
		{"nothing binds them", span(21, 22), nil, []int{20}},
		{"a span binds two", span(21, 22), span(12, 22), []int{10, 20}},
		{"a span binds from either end", span(11, 12), span(12, 22), []int{10, 20}},
		{"an edit outside the span stays out", span(31, 32), span(12, 22), []int{30}},
		{"an edit in two spans joins them", span(1, 2), []textspan.Span{{Start: 2, End: 11}, {Start: 12, End: 21}}, []int{0, 10, 20}},
		{"an edit ending where a span starts stays out", span(1, 2), span(4, 11), []int{0}},
		{"an edit starting where a span ends stays out", span(11, 12), span(4, 20), []int{10}},
		{"a span with no edit in it binds nothing", span(1, 2), span(5, 9), []int{0}},
		{"no selection selects nothing", nil, span(0, 40), nil},
	} {
		var got []int
		for _, e := range RangeEdits(strings.Repeat(" ", 40), edits, tt.selection, tt.spans) {
			got = append(got, e.Start)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: starts = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestRangeEditsNeverLoseTextTheDiffAnchoredAcrossAnEdit(t *testing.T) {
	t.Parallel()

	const (
		before = "if a; then\n  if b; then\n      c\n    fi\n  fi\n"
		after  = "if a; then\n  if b; then\n    c\n  fi\nfi\n"
	)
	edits := Edits(before, after)
	if len(edits) < 2 {
		t.Fatalf("the diff was to anchor on the shared `  fi` line and leave two hunks: %+v", edits)
	}
	selection := []textspan.Span{{Start: strings.Index(before, "c"), End: strings.Index(before, "c") + 1}}
	if got := textedit.Apply(before, RangeEdits(before, edits, selection, nil)); got != after {
		t.Errorf("after the edits of the selection = %q, want %q", got, after)
	}
}

func TestRangeEditsStaySmallWhenTheFormatterChangesWords(t *testing.T) {
	t.Parallel()

	const before = "if a\nthen\nb\nfi\n\nf() {\necho a ;\n}\n"
	tree := parser.Parse(before, dialect.Bash)
	after, err := Format(&tree.Parsed, Options{Indent: 2})
	if err != nil {
		t.Fatal(err)
	}
	edits := Edits(before, after)
	selection := []textspan.Span{{Start: strings.Index(before, "b"), End: strings.Index(before, "b") + 1}}
	got := textedit.Apply(before, RangeEdits(before, edits, selection, nil))
	if strings.Contains(got, "  echo a") || !strings.Contains(got, "  b\n") {
		t.Errorf("after the edits of the selection = %q, want only the lines of b changed", got)
	}
}
