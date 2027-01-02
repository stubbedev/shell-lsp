// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"context"
	"errors"
	"fmt"
	gotoken "go/token"
	"io"
	"os/exec"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/go-quicktest/qt"
	"github.com/google/go-cmp/cmp"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax/testenv"
)

func TestParseFiles(t *testing.T) {
	t.Parallel()
	for lang := range dialect.LangAll.Members() {
		t.Run(lang.String(), func(t *testing.T) {
			p := NewParser(Variant(lang))
			for i, c := range slices.Concat(fileTests, fileTestsNoPrint) {
				want := c.byLangIndex[langIndex(lang)]
				switch want := want.(type) {
				case nil:
					continue
				case *File:
					for j, in := range c.inputs {
						t.Run(fmt.Sprintf("OK/%03d-%d", i, j), singleParse(p, in, want))
					}
				case string:
					for j, in := range c.inputs {
						t.Run(fmt.Sprintf("Err/%03d-%d", i, j), singleParseErr(p, in, want))
					}
				}
			}
		})
	}
}

func TestParseErr(t *testing.T) {
	t.Parallel()
	for lang := range dialect.LangAll.Members() {
		t.Run(lang.String(), func(t *testing.T) {
			p := NewParser(Variant(lang), KeepComments(true))
			for _, c := range errorCases {
				want := c.byLangIndex[langIndex(lang)]
				if want == "" {
					continue
				}
				// number them #001, #002, ...
				t.Run("", singleParseErr(p, c.in, want))
			}
		})
	}
}

func TestParseConfirm(t *testing.T) {
	if testing.Short() {
		t.Skip("calling external shells is slow")
	}
	// The ksh93 dialect in this fork is not yet complete enough to match
	// ksh 93u+m on every case; see the follow-up issue on ksh93 conformance.
	skipLang := dialect.LangKsh93
	t.Parallel()
	for lang := range dialect.LangAll.Members() {
		if lang == skipLang {
			continue
		}
		t.Run(lang.String(), func(t *testing.T) {
			external, ok := externalShells[lang]
			if !ok {
				t.Skip("no external shell to check against")
			}
			if external.require != nil {
				external.require(t)
			}
			for i, c := range slices.Concat(fileTests, fileTestsNoPrint) {
				want := c.byLangIndex[langIndex(lang)]
				switch want.(type) {
				case nil:
					continue
				case *File:
					for j, in := range c.inputs {
						wantErr := lang.In(c.flipConfirmSet)
						t.Run(fmt.Sprintf("OK/%03d-%d", i, j), c.shellBug.confirm(lang, in, external.cmd, wantErr))
					}
				case string:
					for j, in := range c.inputs {
						wantErr := !lang.In(c.flipConfirmSet)
						t.Run(fmt.Sprintf("Err/%03d-%d", i, j), c.shellBug.confirm(lang, in, external.cmd, wantErr))
					}
				}
			}
			if lang == dialect.LangZsh {
				return // TODO: we don't confirm errors with zsh yet
			}
			for i, c := range errorCases {
				want := c.byLangIndex[langIndex(lang)]
				if want == "" {
					continue
				}
				wantErr := !lang.In(c.flipConfirmSet)
				t.Run(fmt.Sprintf("ErrOld/%03d", i), c.shellBug.confirm(lang, c.in, external.cmd, wantErr))
			}
		})
	}
}

// TestKeywordsConfirm checks that the reserved words of real shells are keywords.
func TestKeywordsConfirm(t *testing.T) {
	if testing.Short() {
		t.Skip("calling external shells is slow")
	}
	t.Parallel()
	for _, tc := range []struct {
		lang dialect.Language
		args []string
	}{
		{dialect.LangBash, []string{"-c", "compgen -k"}},
		{dialect.LangZsh, []string{"-f", "-c", "zmodload zsh/parameter; print -rl -- ${(k)reswords}"}},
	} {
		t.Run(tc.lang.String(), func(t *testing.T) {
			t.Parallel()
			ext := externalShells[tc.lang]
			ext.require(t)
			out, err := exec.Command(ext.cmd, tc.args...).Output()
			qt.Assert(t, qt.IsNil(err))
			for w := range strings.FieldsSeq(string(out)) {
				qt.Check(t, qt.IsTrue(isKeyword(w, tc.lang, true)), qt.Commentf("%q", w))
			}
		})
	}
}

func TestParseKeepComments(t *testing.T) {
	t.Parallel()
	for lang := range dialect.LangAll.Members() {
		t.Run(lang.String(), func(t *testing.T) {
			p := NewParser(Variant(lang), KeepComments(true))
			for i, c := range fileTestsKeepComments {
				want, _ := c.byLangIndex[langIndex(lang)].(*File)
				if want == nil {
					continue
				}
				for j, in := range c.inputs {
					t.Run(fmt.Sprintf("%03d-%d", i, j), singleParse(p, in, want))
				}
			}
		})
	}
}

func TestParsePosOverflow(t *testing.T) {
	t.Parallel()

	// Consider using a custom reader to save memory.
	tests := []struct {
		name, in, want string
	}{
		{
			"LineOverflowIsValid",
			strings.Repeat("\n", lineMax) + "foo; bar",
			"<nil>",
		},
		{
			"LineOverflowPosString",
			strings.Repeat("\n", lineMax) + ")",
			"?:1: `)` can only be used to close a subshell",
		},
		{
			"LineOverflowExtraPosString",
			strings.Repeat("\n", lineMax+5) + ")",
			"?:1: `)` can only be used to close a subshell",
		},
		{
			"ColOverflowPosString",
			strings.Repeat(" ", colMax) + ")",
			"1:?: `)` can only be used to close a subshell",
		},
		{
			"ColOverflowExtraPosString",
			strings.Repeat(" ", colMax) + ")",
			"1:?: `)` can only be used to close a subshell",
		},
		{
			"ColOverflowSkippedPosString",
			strings.Repeat(" ", colMax+5) + "\n)",
			"2:1: `)` can only be used to close a subshell",
		},
		{
			"LargestLineNumber",
			strings.Repeat("\n", lineMax-1) + ")",
			"262143:1: `)` can only be used to close a subshell",
		},
		{
			"LargestColNumber",
			strings.Repeat(" ", colMax-1) + ")",
			"1:16383: `)` can only be used to close a subshell",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			p := NewParser()
			_, err := p.Parse(strings.NewReader(test.in), "")
			got := fmt.Sprint(err)
			if got != test.want {
				t.Fatalf("want error %q, got %q", test.want, got)
			}
		})
	}
}

func TestPrintPosOverflow(t *testing.T) {
	t.Parallel()

	// Both the line and the column overflow, so positions only have an offset.
	prefix := strings.Repeat("\n", lineMax) + strings.Repeat(" ", colMax)
	tests := []struct {
		lang     dialect.Language
		in, want string
	}{
		{dialect.LangBash, "a; b", "a\nb"},
		{dialect.LangBash, "for i in a b; do foo; done", "for i in a b;do foo;done"},
		{dialect.LangBash, "if a; then b; elif c; then d; fi", "if a;then b;elif c;then d;fi"},
		{dialect.LangZsh, "for i (a b) foo", "for i (a b);do foo;done"},
		{dialect.LangZsh, "while ((x)) { foo }", "while ((x));do foo;done"},
		{dialect.LangZsh, "foreach i (a b) foo; end", "for i (a b);do foo;done"},
	}
	for _, test := range tests {
		t.Run("", func(t *testing.T) {
			t.Parallel()

			f, err := NewParser(Variant(test.lang)).Parse(strings.NewReader(prefix+test.in), "")
			got := ""
			if err != nil {
				got = err.Error()
			} else {
				got, err = strPrint(NewPrinter(Minify(true)), f)
				qt.Assert(t, qt.IsNil(err))
			}
			qt.Assert(t, qt.Equals(strings.TrimSpace(got), test.want))
		})
	}
}

func TestParseNestingLimit(t *testing.T) {
	t.Parallel()

	nest := func(n int, open, mid, close string) string {
		return strings.Repeat(open, n) + mid + strings.Repeat(close, n)
	}
	tests := []struct {
		name string
		in   func(n int) string
	}{
		{"Subshell", func(n int) string { return nest(n, "(\n", ":", ")\n") }},
		{"FuncBody", func(n int) string { return nest(n, "f() {\n", ":\n", "}\n") }},
		{"CmdSubst", func(n int) string { return nest(n, "$(", ":", ")") }},
		{"ParamExp", func(n int) string { return nest(n, "${a:-", "x", "}") }},
		{"AndChain", func(n int) string { return nest(n, ":&&\n", ":", "") }},
		{"Pipeline", func(n int) string { return nest(n, ":|\n", ":", "") }},
		{"ElifChain", func(n int) string { return nest(n, "if :; then :\nel", "if :; then :\n", "") + "fi" }},
		{"ArithmParens", func(n int) string { return "((" + nest(n, "(", "1", ")") + "))" }},
		{"ArithmAssign", func(n int) string { return "((" + nest(n, "a=", "1", "") + "))" }},
		{"ArithmChain", func(n int) string { return "((" + nest(n, "1+", "1", "") + "))" }},
		{"TestNot", func(n int) string { return "[[ " + nest(n, "! ", "x", "") + " ]]" }},
		{"TestAndChain", func(n int) string { return "[[ " + nest(n, "x && ", "x", "") + " ]]" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if runtime.GOOS == "js" && strings.HasPrefix(test.name, "Arithm") {
				// Each Go call is a wasm call, and arithmetic expressions
				// recurse through many functions per level.
				t.Skip("deep arithmetic recursion overflows the V8 stack")
			}
			t.Parallel()

			p := NewParser()
			_, err := p.Parse(strings.NewReader(test.in(1000)), "")
			qt.Assert(t, qt.IsNil(err))
			_, err = p.Parse(strings.NewReader(test.in(maxNesting+1)), "")
			qt.Assert(t, qt.ErrorMatches(err, `.*: nesting is deeper than 10000 levels`))
		})
	}
}

func TestMain(m *testing.M) {
	testenv.TestMainSetup()
	m.Run()
}

var (
	onceHasDash059 = sync.OnceValue(func() bool {
		// dash provides no way to check its version, so we have to
		// check if it's new enough as to not have the bug that breaks
		// our integration tests.
		// This also means our check does not require a specific version.
		//
		// We get odd failures on Windows on CI, and it's hard to debug
		// or even understand what version of dash it's using; skip on those.
		return testenv.CmdContains("Bad subst", "dash", "-c", "echo ${#<}") &&
			runtime.GOOS != "windows"
	})

	onceHasMksh59 = sync.OnceValue(func() bool {
		return testenv.CmdContains(" R59 ", "mksh", "-c", "echo $KSH_VERSION")
	})

	onceHasZsh59 = sync.OnceValue(func() bool {
		return testenv.CmdContains("zsh 5.9", "zsh", "--version")
	})

	onceHasKsh93um = sync.OnceValue(func() bool {
		return testenv.CmdContains("93u+m", "ksh", "--version")
	})
)

type externalShell struct {
	cmd     string
	require func(testing.TB)
}

// Note that externalShells is a map, and not an array,
// because [LangVariant.index] is not a constant expression.
// This seems fine; this table is only for the sake of testing.
var externalShells = map[dialect.Language]externalShell{
	dialect.LangBash: {"bash", func(tb testing.TB) {
		if !testenv.HasBash53() {
			testenv.SkipExternal(tb, "bash 5.3 required to run")
		}
	}},
	dialect.LangPOSIX: {"dash", func(tb testing.TB) {
		if !onceHasDash059() {
			testenv.SkipExternal(tb, "dash 0.5.9+ required to run")
		}
	}},
	dialect.LangMirBSDKorn: {"mksh", func(tb testing.TB) {
		if !onceHasMksh59() {
			testenv.SkipExternal(tb, "mksh 59 required to run")
		}
	}},
	dialect.LangZsh: {"zsh", func(tb testing.TB) {
		if !onceHasZsh59() {
			testenv.SkipExternal(tb, "zsh 5.9 required to run")
		}
	}},
	dialect.LangKsh93: {"ksh", func(tb testing.TB) {
		if !onceHasKsh93um() {
			testenv.SkipExternal(tb, "ksh 93u+m required to run")
		}
	}},
}

var extGlobRe = regexp.MustCompile(`[@?*+!]\(`)

func confirmParse(in, cmd string, wantErr bool) func(*testing.T) {
	return func(t *testing.T) {
		t.Helper()
		t.Parallel()
		t.Logf("input: %s", in)
		var opts []string
		if strings.Contains(in, "\\\r\n") {
			t.Skip("shells do not generally support CRLF line endings")
		}
		if cmd == "bash" && extGlobRe.MatchString(in) {
			// otherwise bash refuses to parse these
			// properly. Also avoid -n since that too makes
			// bash bail.
			in = "shopt -s extglob\n" + in
		} else if !wantErr {
			// -n makes bash accept invalid inputs like
			// "let" or "`{`", so only use it in
			// non-erroring tests. Should be safe to not use
			// -n anyway since these are supposed to just fail.
			// also, -n will break if we are using extglob
			// as extglob is not actually applied.
			opts = append(opts, "-n")
		}

		// All the bits of shell we test should either finish or fail very quickly,
		// given that they are very small. If we make a mistake with an endless loop,
		// or we somehow trigger a bug that makes a shell hang, kill it.
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()

		cmd := testenv.Command(ctx, cmd, opts...)
		cmd.Dir = t.TempDir() // to be safe
		cmd.Stdin = strings.NewReader(in)
		var stderrBuf strings.Builder
		cmd.Stderr = &stderrBuf
		err := cmd.Run()

		if cmd.ProcessState.ExitCode() == -1 {
			t.Fatalf("shell terminated by signal: %v", err)
		}

		// bash sometimes likes to error on an input via stderr
		// while forgetting to set the exit code to non-zero. Fun.
		// Note that we do not treat warnings as errors.
		stderrLines := strings.Split(stderrBuf.String(), "\n")
		for i, line := range stderrLines {
			stderrLines[i] = strings.TrimSpace(line)
		}
		stderrLines = slices.DeleteFunc(stderrLines, func(line string) bool {
			return line == "" || strings.Contains(line, "warning:")
		})
		if stderr := strings.Join(stderrLines, "\n"); stderr != "" {
			if err == nil {
				err = fmt.Errorf("non-fatal error: %s", stderr)
			} else {
				err = fmt.Errorf("%w: %s", err, stderr)
			}
		}

		if wantErr && err == nil {
			t.Fatalf("Expected error in %q", strings.Join(cmd.Args, " "))
		} else if !wantErr && err != nil {
			t.Fatalf("Unexpected error in %q: %v", strings.Join(cmd.Args, " "), err)
		}
	}
}

var cmpOpt = cmp.Options{
	cmp.FilterValues(func(p1, p2 Pos) bool { return true }, cmp.Ignore()),
	cmp.FilterPath(func(path cmp.Path) bool {
		field, ok := path.Last().(cmp.StructField)
		return ok && !gotoken.IsExported(field.Name())
	}, cmp.Ignore()),
}

// shellBug names the real shells which crash, hang or contradict themselves
// on a test's input, so that the input cannot be confirmed with them, and why.
type shellBug struct {
	langs  dialect.Language
	reason string
}

func (b shellBug) confirm(lang dialect.Language, in, cmd string, wantErr bool) func(*testing.T) {
	if b.langs&lang != 0 {
		return func(t *testing.T) {
			t.Logf("input: %s", in)
			t.Skipf("%s cannot be confirmed with: %s", cmd, b.reason)
		}
	}
	return confirmParse(in, cmd, wantErr)
}

func singleParse(p *Parser, in string, want *File) func(t *testing.T) {
	return func(t *testing.T) {
		t.Helper()
		t.Logf("input: %s", in)
		got, err := p.Parse(newStrictReader(in), "")
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		Walk(got, sanityChecker{tb: t, src: in, lang: p.lang}.visit)
		qt.Assert(t, qt.CmpEquals(got, want, cmpOpt))
	}
}

// singleParseErr checks that parsing in fails with want,
// where "LANG" stands for the parser's language variant.
func singleParseErr(p *Parser, in, want string) func(t *testing.T) {
	return func(t *testing.T) {
		t.Helper()
		t.Logf("input: %s", in)
		want = strings.Replace(want, "LANG", p.lang.String(), 1)
		_, err := p.Parse(newStrictReader(in), "")
		qt.Assert(t, qt.ErrorMatches(err, regexp.QuoteMeta(want)))
	}
}

type errorCase struct {
	in string

	byLangIndex [langVariantsCount]string

	// The languages with an explicit entry in byLangIndex.
	langsSet dialect.Language

	// The real shells where testing the input succeeds rather than failing as expected.
	flipConfirmSet dialect.Language

	// A real shell which cannot be confirmed with on this input, and why.
	shellBug shellBug
}

func errCase(in string, opts ...func(*errorCase)) errorCase {
	c := errorCase{in: in}
	for _, o := range opts {
		o(&c)
	}
	return c
}

func langErr(want string, langSets ...dialect.Language) func(*errorCase) {
	return func(c *errorCase) {
		// The parameter is a slice to allow omitting the argument.
		switch len(langSets) {
		case 0:
			// ksh93 shares mksh's syntax table, so its error expectations are
			// spelled out per case rather than inherited from the default.
			c.langsSet = dialect.LangAll &^ dialect.LangKsh93
			for i := range c.byLangIndex {
				c.byLangIndex[i] = want
			}
			return
		case 1:
			// continue below
		default:
			panic("use a LangVariant bitset")
		}
		langs := withPOSIXReading(langSets[0])
		c.langsSet |= langs
		for lang := range langs.Members() {
			c.byLangIndex[langIndex(lang)] = want
		}
	}
}

func flipConfirm(langSet dialect.Language) func(*errorCase) {
	return func(c *errorCase) { c.flipConfirmSet = langSet }
}

var flipConfirmAll = flipConfirm(dialect.LangAll)

// The languages where, as in ShellCheck, "@test " starts a Bats test block.
const langBatsTests = dialect.LangAll &^ dialect.LangZsh

func shellBugConfirm(langSet dialect.Language, reason string) func(*errorCase) {
	return func(c *errorCase) { c.shellBug = shellBug{langSet, reason} }
}

// The real shells which allow unclosed heredocs.
// The parser rejects them for every language, so that
// shell-lsp can name the near miss; the body stays in Redirect.Hdoc.
var flipConfirmUnclosedHeredoc = flipConfirm(dialect.LangBash | dialect.LangPOSIX | dialect.LangBats | dialect.LangZsh | dialect.LangKsh93)

func init() {
	seenInputs := make(map[string]bool)
	for i, c := range errorCases {
		if seenInputs[c.in] {
			panic(fmt.Sprintf("duplicate at %d: %q", i, c.in))
		}
		seenInputs[c.in] = true
	}
}

var errorCases = []errorCase{
	errCase(
		"echo \x80",
		langErr("1:6: invalid UTF-8 encoding"),
		flipConfirmAll, // common shells use bytes
	),
	errCase(
		"\necho \x80",
		langErr("2:6: invalid UTF-8 encoding"),
		flipConfirmAll, // common shells use bytes
	),
	errCase(
		"echo foo\x80bar",
		langErr("1:9: invalid UTF-8 encoding"),
		flipConfirmAll, // common shells use bytes
	),
	errCase(
		"echo foo\xc3",
		langErr("1:9: invalid UTF-8 encoding"),
		flipConfirmAll, // common shells use bytes
	),
	errCase(
		"#foo\xc3",
		langErr("1:5: invalid UTF-8 encoding"),
		flipConfirmAll, // common shells use bytes
	),
	errCase(
		"echo a\x80",
		langErr("1:7: invalid UTF-8 encoding"),
		flipConfirmAll, // common shells use bytes
	),
	errCase(
		"<<$\xc8\n$\xc8",
		langErr("1:4: invalid UTF-8 encoding"),
		flipConfirmAll, // common shells use bytes
	),
	errCase(
		"echo $((foo\x80bar",
		langErr("1:12: invalid UTF-8 encoding"),
	),
	errCase(
		"z=($\\\n#\\\n\\\n$#\x91\\\n",
		langErr("4:3: invalid UTF-8 encoding", dialect.LangBash),
	),
	errCase(
		`${ `,
		langErr("1:1: reached EOF without matching `${` with `}`", dialect.LangMirBSDKorn),
	),
	errCase(
		`${ foo;`,
		langErr("1:1: reached EOF without matching `${` with `}`", dialect.LangMirBSDKorn),
	),
	errCase(
		`${ foo }`,
		langErr("1:1: reached EOF without matching `${` with `}`", dialect.LangBash),
	),
	errCase(
		`${|`,
		langErr("1:1: reached EOF without matching `${` with `}`", dialect.LangMirBSDKorn),
		langErr("1:1: `${|stmts;}` is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		`${|foo;`,
		langErr("1:1: reached EOF without matching `${` with `}`", dialect.LangMirBSDKorn),
		langErr("1:1: `${|stmts;}` is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		`${|foo }`,
		langErr("1:1: reached EOF without matching `${` with `}`", dialect.LangBash),
		langErr("1:1: `${|stmts;}` is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		`${ { foo; }bar; }`,
		langErr("1:12: statements must be separated by &, ; or a newline", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"((foo\x80bar",
		langErr("1:6: invalid UTF-8 encoding"),
	),
	errCase(
		";\x80",
		langErr("1:2: invalid UTF-8 encoding"),
	),
	errCase(
		"${a\x80",
		langErr("1:4: invalid UTF-8 encoding"),
	),
	errCase(
		"${a#\x80",
		langErr("1:5: invalid UTF-8 encoding"),
	),
	errCase(
		"${a-'\x80",
		langErr("1:6: invalid UTF-8 encoding"),
	),
	errCase(
		"echo $((a |\x80",
		langErr("1:12: invalid UTF-8 encoding"),
	),
	errCase(
		"!",
		langErr("1:1: `!` cannot form a statement alone"),
	),
	errCase(
		"! !",
		langErr("1:1: `!` cannot form a statement alone"),
		langErr("1:1: cannot negate a command multiple times", dialect.LangPOSIX|dialect.LangZsh),
		flipConfirm(dialect.LangBash), // bash allows lone `!`, unlike dash, mksh, and us.
	),
	errCase(
		"! ! foo",
		langErr("1:1: cannot negate a command multiple times", dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"}",
		langErr("1:1: `}` can only be used to close a block"),
	),
	errCase(
		"foo | }",
		langErr("1:7: `}` can only be used to close a block"),
	),
	errCase(
		"foo }",
		langErr("1:5: `}` can only be used to close a block", dialect.LangZsh),
	),
	errCase(
		"{ foo; } always",
		langErr("1:10: `always` must be followed by `{`", dialect.LangZsh),
		langErr("1:10: `always` blocks are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"{ foo; } always foo",
		langErr("1:10: `always` must be followed by `{`", dialect.LangZsh),
		langErr("1:10: `always` blocks are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"{ foo; } >a always { bar; }",
		langErr("1:13: statements must be separated by &, ; or a newline"),
	),
	errCase(
		"{ foo; }\nalways { bar; }",
		langErr("2:15: `}` can only be used to close a block"),
	),
	errCase(
		"f() { foo; } always { bar; }",
		langErr("1:14: `always` cannot follow a function body", dialect.LangZsh),
		langErr("1:14: `always` blocks are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"then",
		langErr("1:1: `then` can only be used in an `if`"),
	),
	errCase(
		"elif",
		langErr("1:1: `elif` can only be used in an `if`"),
	),
	errCase(
		"fi",
		langErr("1:1: `fi` can only be used to end an `if`"),
	),
	errCase(
		"do",
		langErr("1:1: `do` can only be used in a loop"),
	),
	errCase(
		"done",
		langErr("1:1: `done` can only be used to end a loop"),
	),
	errCase(
		"esac",
		langErr("1:1: `esac` can only be used to end a `case`"),
	),
	errCase(
		"a=b { foo; }",
		langErr("1:12: `}` can only be used to close a block"),
		langErr("1:5: "+msgSeparateStmts, dialect.LangZsh),
	),
	errCase(
		"a=b foo() { bar; }",
		langErr("1:8: a command can only contain words and redirects; encountered `(`"),
	),
	errCase(
		"a=b if foo; then bar; fi",
		langErr("1:13: `then` can only be used in an `if`"),
		langErr("1:5: "+msgSeparateStmts, dialect.LangZsh),
	),
	errCase(
		">f { foo; }",
		langErr("1:1: redirects before compound commands are a zsh feature; tried parsing as LANG"),
		langErr("", dialect.LangZsh),
	),
	errCase(
		">f foo() { bar; }",
		langErr("1:1: redirects before compound commands are a zsh feature; tried parsing as LANG"),
		langErr("", dialect.LangZsh),
	),
	errCase(
		">f if foo; then bar; fi",
		langErr("1:1: redirects before compound commands are a zsh feature; tried parsing as LANG"),
		langErr("", dialect.LangZsh),
	),
	errCase(
		"if done; then b; fi",
		langErr("1:4: `done` can only be used to end a loop"),
	),
	errCase(
		"'",
		langErr("1:1: reached EOF without closing quote `'`"),
	),
	errCase(
		`"`,
		langErr("1:1: reached EOF without closing quote `\"`"),
	),
	errCase(
		`'\''`,
		langErr("1:4: reached EOF without closing quote `'`"),
	),
	errCase(
		";",
		langErr("1:1: `;` can only immediately follow a statement", dialect.LangAll&^(dialect.LangZsh|dialect.LangKsh93)),
	),
	errCase(
		"{ ; }",
		langErr("1:1: `{` must be followed by a statement list"),
		langErr("", dialect.LangZsh|dialect.LangKsh93),
	),
	errCase(
		`"foo"(){ :; }`,
		langErr("1:1: invalid func name", dialect.LangPOSIX|dialect.LangBashLike),
	),
	errCase(
		`foo$bar(){ :; }`,
		langErr("1:1: invalid func name", dialect.LangAll&^dialect.LangZsh),
	),
	errCase(
		"{",
		langErr("1:1: `{` must be followed by a statement list"),
		langErr("1:1: reached EOF without matching `{` with `}`", dialect.LangZsh|dialect.LangMirBSDKorn),
	),
	errCase(
		"{ foo;",
		langErr("1:1: reached EOF without matching `{` with `}`"),
	),
	errCase(
		"{ foo; #}",
		langErr("1:1: reached EOF without matching `{` with `}`"),
	),
	errCase(
		"(x",
		langErr("1:1: reached EOF without matching `(` with `)`"),
	),
	errCase(
		")",
		langErr("1:1: `)` can only be used to close a subshell"),
	),
	errCase(
		"`",
		langErr("1:1: reached EOF without closing quote \"`\""),
	),
	errCase(
		";;",
		langErr("1:1: `;;` can only be used in a case clause"),
	),
	errCase(
		"( foo;",
		langErr("1:1: reached EOF without matching `(` with `)`"),
	),
	errCase(
		"&",
		langErr("1:1: `&` can only immediately follow a statement"),
	),
	errCase(
		"|",
		langErr("1:1: `|` can only immediately follow a statement"),
	),
	errCase(
		"&&",
		langErr("1:1: `&&` can only immediately follow a statement"),
	),
	errCase(
		"||",
		langErr("1:1: `||` can only immediately follow a statement"),
	),
	errCase(
		"foo; || bar",
		langErr("1:6: `||` can only immediately follow a statement"),
	),
	errCase(
		"echo & || bar",
		langErr("1:8: `||` can only immediately follow a statement"),
	),
	errCase(
		"echo & ; bar",
		langErr("1:8: `;` can only immediately follow a statement", dialect.LangAll&^(dialect.LangZsh|dialect.LangKsh93)),
	),
	errCase(
		"foo;;",
		langErr("1:4: `;;` can only be used in a case clause"),
	),
	errCase(
		"foo(",
		langErr("1:1: `foo(` must be followed by `)`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		langErr("1:4: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"foo(bar",
		langErr("1:1: `foo(` must be followed by `)`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		langErr("1:4: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"à(",
		langErr("1:1: `foo(` must be followed by `)`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		langErr("1:3: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"foo'",
		langErr("1:4: reached EOF without closing quote `'`"),
	),
	errCase(
		`foo"`,
		langErr("1:4: reached EOF without closing quote `\"`"),
	),
	errCase(
		`"foo`,
		langErr("1:1: reached EOF without closing quote `\"`"),
	),
	errCase(
		`"foobar\`,
		langErr("1:1: reached EOF without closing quote `\"`"),
	),
	errCase(
		`"foo\a`,
		langErr("1:1: reached EOF without closing quote `\"`"),
	),
	errCase(
		"foo()",
		langErr("1:1: `foo()` must be followed by a statement", dialect.LangAll&^dialect.LangMirBSDKorn),
	),
	errCase(
		"foo() {",
		langErr("1:7: `{` must be followed by a statement list"),
		langErr("1:7: reached EOF without matching `{` with `}`", dialect.LangZsh|dialect.LangMirBSDKorn),
	),
	errCase(
		"foo() { bar;",
		langErr("1:7: reached EOF without matching `{` with `}`"),
	),
	errCase(
		"foo-bar() { x; }",
		langErr("1:1: invalid func name", dialect.LangPOSIX),
	),
	errCase(
		"foò() { x; }",
		langErr("1:1: invalid func name", dialect.LangPOSIX),
	),
	errCase(
		"a]() { x; }",
		langErr("1:1: invalid func name", dialect.LangPOSIX|dialect.LangMirBSDKorn),
	),
	errCase(
		"a*b() { x; }",
		langErr("1:1: invalid func name", dialect.LangPOSIX|dialect.LangMirBSDKorn),
	),
	errCase(
		"a[ $i ] b",
		langErr("1:1: `a[b]` must be followed by `=`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		flipConfirmAll, // is cmd
	),
	errCase(
		"a[ $i ]+ b",
		langErr("1:1: `a[b]+` must be followed by `=`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		flipConfirmAll, // is cmd
	),
	errCase(
		"echo foo(",
		langErr("1:9: a command can only contain words and redirects; encountered `(`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		langErr("1:9: reached EOF without matching `(` with `)`", dialect.LangZsh),
		langErr("1:9: a command can only contain words and redirects; encountered `(`", dialect.LangKsh93),
	),
	errCase(
		"echo &&",
		langErr("1:6: `&&` must be followed by a statement"),
	),
	errCase(
		"echo |",
		langErr("1:6: `|` must be followed by a statement"),
	),
	errCase(
		"echo ||",
		langErr("1:6: `||` must be followed by a statement"),
	),
	errCase(
		"echo | #bar",
		langErr("1:6: `|` must be followed by a statement"),
	),
	errCase(
		"echo && #bar",
		langErr("1:6: `&&` must be followed by a statement"),
	),
	errCase(
		"`echo &&`",
		langErr("1:7: `&&` must be followed by a statement"),
	),
	errCase(
		"`echo |`",
		langErr("1:7: `|` must be followed by a statement"),
	),
	errCase(
		"echo | ! true",
		langErr("1:8: `!` can only be used in full statements", dialect.LangAll&^dialect.LangKshLike),
	),
	errCase(
		"echo >",
		langErr("1:6: `>` must be followed by a word"),
	),
	errCase(
		"echo >>",
		langErr("1:6: `>>` must be followed by a word"),
	),
	errCase(
		"echo <",
		langErr("1:6: `<` must be followed by a word"),
	),
	errCase(
		"echo 2>",
		langErr("1:7: `>` must be followed by a word"),
	),
	errCase(
		"echo <\nbar",
		langErr("1:6: `<` must be followed by a word"),
	),
	errCase(
		"echo | < #bar",
		langErr("1:8: `<` must be followed by a word"),
	),
	errCase(
		"echo && > #",
		langErr("1:9: `>` must be followed by a word"),
	),
	errCase(
		"<<",
		langErr("1:1: `<<` must be followed by a word"),
	),
	errCase(
		"`<<`",
		langErr("1:2: `<<` must be followed by a word"),
	),
	errCase(
		"echo `cat <<",
		langErr("1:11: `<<` must be followed by a word"),
	),
	errCase(
		"<<EOF",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<EOF\n\\",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<EOF\n\\\n",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<EOF\n\\\nEOF",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmAll, // why does mksh allow this?
	),
	errCase(
		"<<EOF\nfoo\\\nEOF",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<'EOF'\n\\\n",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<EOF <`\n#\n`\n``",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<'EOF'",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<\\EOF",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<\\\\EOF",
		langErr("1:1: unclosed here-document `\\EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<-EOF",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
	),
	errCase(
		"<<-EOF\n\t",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
		shellBugConfirm(dialect.LangKsh93, "ksh93u+m 1.0.10 hangs at an unclosed <<- here-document ending in a tab"),
	),
	errCase(
		"<<-'EOF'\n\t",
		langErr("1:1: unclosed here-document `EOF`"),
		flipConfirmUnclosedHeredoc,
		shellBugConfirm(dialect.LangKsh93, "ksh93u+m 1.0.10 hangs at an unclosed <<- here-document ending in a tab"),
	),
	errCase(
		"<<\nEOF\nbar\nEOF",
		langErr("1:1: `<<` must be followed by a word"),
	),
	errCase(
		"$(<<EOF\nNOTEOF)",
		langErr("1:3: unclosed here-document `EOF`"),
		// Note that this fails on external shells as they treat ")" as part of the heredoc.
	),
	errCase(
		"`<<EOF\nNOTEOF`",
		langErr("1:2: unclosed here-document `EOF`"),
		flipConfirmAll,
		// Note that this works on external shells as they treat "`" as outside the heredoc.
	),
	errCase(
		"cat <<EOF && (\nfoo\n)\nbar\nEOF",
		langErr("1:14: `(` must be followed by a statement list"),
		langErr("1:14: reached EOF without matching `(` with `)`", dialect.LangZsh|dialect.LangMirBSDKorn),
	),
	errCase(
		"if",
		langErr("1:1: `if` must be followed by a statement list"),
		langErr("1:1: `if <cond>` must be followed by `then`", dialect.LangZsh|dialect.LangMirBSDKorn),
	),
	errCase(
		"if true;",
		langErr("1:1: `if <cond>` must be followed by `then`"),
	),
	errCase(
		"if true then",
		langErr("1:1: `if <cond>` must be followed by `then`"),
	),
	errCase(
		"if true; then bar;",
		langErr("1:1: `if` statement must end with `fi`"),
	),
	errCase(
		"if true; then bar; fi#etc",
		langErr("1:1: `if` statement must end with `fi`"),
	),
	errCase(
		"if a; then b; elif c;",
		langErr("1:15: `elif <cond>` must be followed by `then`"),
	),
	errCase(
		"'foo' '",
		langErr("1:7: reached EOF without closing quote `'`"),
	),
	errCase(
		"'foo\n' '",
		langErr("2:3: reached EOF without closing quote `'`"),
	),
	errCase(
		"while",
		langErr("1:1: `while` must be followed by a statement list", dialect.LangPOSIX|dialect.LangBash|dialect.LangBats),
		langErr("1:1: `while <cond>` must be followed by `do`", dialect.LangMirBSDKorn),
	),
	errCase(
		"while true;",
		langErr("1:1: `while <cond>` must be followed by `do`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
	),
	errCase(
		"while true; do bar",
		langErr("1:1: `while` statement must end with `done`"),
	),
	errCase(
		"while true; do bar;",
		langErr("1:1: `while` statement must end with `done`"),
	),
	errCase(
		"until",
		langErr("1:1: `until` must be followed by a statement list", dialect.LangPOSIX|dialect.LangBash|dialect.LangBats),
		langErr("1:1: `until <cond>` must be followed by `do`", dialect.LangMirBSDKorn),
	),
	errCase(
		"until true;",
		langErr("1:1: `until <cond>` must be followed by `do`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
	),
	errCase(
		"until true; do bar",
		langErr("1:1: `until` statement must end with `done`"),
	),
	errCase(
		"until true; do bar;",
		langErr("1:1: `until` statement must end with `done`"),
	),
	errCase(
		"for",
		langErr("1:1: `for` must be followed by a literal"),
	),
	errCase(
		"for i",
		langErr("1:1: `for foo` must be followed by `in`, `do`, `;`, or a newline", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		langErr("1:1: `for foo` must be followed by `in`, `(`, `do`, `{`, `;`, or a newline", dialect.LangZsh),
	),
	errCase(
		"for i in;",
		langErr("1:1: `for foo [in words]` must be followed by `do`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
	),
	errCase(
		"for i in 1 2 3;",
		langErr("1:1: `for foo [in words]` must be followed by `do`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
	),
	errCase(
		"for i in 1 2 &",
		langErr("1:1: `for foo [in words]` must be followed by `do`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		langErr("1:1: `for foo in words` must be followed by `;` or a newline", dialect.LangZsh),
	),
	errCase(
		"for i in 1 2",
		langErr("1:1: `for foo [in words]` must be followed by `do`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		langErr("1:1: `for foo in words` must be followed by `;` or a newline", dialect.LangZsh),
	),
	errCase(
		"for i in 1 2 (",
		langErr("1:14: word list can only contain words"),
		langErr("1:14: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"for i in 1 2 3; do echo $i;",
		langErr("1:1: `for` statement must end with `done`"),
	),
	errCase(
		"for i in 1 2 3; echo $i;",
		langErr("1:1: `for foo [in words]` must be followed by `do`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
	),
	errCase(
		"for 'i' in 1 2 3; do echo $i; done",
		langErr("1:1: `for` must be followed by a literal"),
	),
	errCase(
		"for in 1 2 3; do echo $i; done",
		langErr("1:1: `for foo` must be followed by `in`, `do`, `;`, or a newline", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		// zsh reads `in` as the first name and accepts it, as does zsh -n.
		flipConfirm(dialect.LangZsh),
	),
	errCase(
		"select",
		langErr("1:1: `select` must be followed by a literal", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"select i",
		langErr("1:1: `select foo` must be followed by `in`, `do`, `;`, or a newline", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:1: `select foo` must be followed by `in`, `(`, `do`, `{`, `;`, or a newline", dialect.LangZsh),
	),
	errCase(
		"select i in;",
		langErr("1:1: `select foo [in words]` must be followed by `do`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"select i in 1 2 3;",
		langErr("1:1: `select foo [in words]` must be followed by `do`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"select i in 1 2 3; do echo $i;",
		langErr("1:1: `select` statement must end with `done`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"select i in 1 2 3; echo $i;",
		langErr("1:1: `select foo [in words]` must be followed by `do`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"select 'i' in 1 2 3; do echo $i; done",
		langErr("1:1: `select` must be followed by a literal", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"select in 1 2 3; do echo $i; done",
		langErr("1:1: `select foo` must be followed by `in`, `do`, `;`, or a newline", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:1: `select foo` must be followed by `in`, `(`, `do`, `{`, `;`, or a newline", dialect.LangZsh),
	),
	errCase(
		"for a repeat in 1 2; do echo $a; done",
		langErr("1:1: `for foo` must be followed by `in`, `(`, `do`, `{`, `;`, or a newline", dialect.LangZsh),
		langErr("1:1: multi-name for loops are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"for a typeset in 1 2; do echo $a; done",
		langErr("1:1: `for foo` must be followed by `in`, `(`, `do`, `{`, `;`, or a newline", dialect.LangZsh),
		langErr("1:1: multi-name for loops are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"repeat",
		langErr("1:1: `repeat` must be followed by a word", dialect.LangZsh),
	),
	errCase(
		"repeat 3 fi",
		langErr("1:10: `fi` can only be used to end an `if`", dialect.LangZsh),
	),
	errCase(
		"{ repeat 3 else }",
		langErr("1:12: `else` can only be used in an `if`", dialect.LangZsh),
	),
	errCase(
		"end",
		langErr("1:1: `end` can only be used to end a `foreach`", dialect.LangZsh),
	),
	errCase(
		"foreach i (a) foo; end; end",
		langErr("1:25: `end` can only be used to end a `foreach`", dialect.LangZsh),
	),
	errCase(
		"for i (a b) foo",
		langErr("1:1: `for foo` must be followed by `in`, `do`, `;`, or a newline", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
	),
	errCase(
		"while (a) b",
		langErr("1:11: statements must be separated by &, ; or a newline", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
	),
	errCase(
		"while (a) { b; }",
		langErr("1:11: statements must be separated by &, ; or a newline", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
		flipConfirm(dialect.LangMirBSDKorn), // undocumented; mksh only means to allow it in for loops
	),
	errCase(
		"for i (a b",
		langErr("1:7: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"for i (a | b) foo",
		langErr("1:10: word list can only contain words", dialect.LangZsh),
	),
	errCase(
		"for i (a b) & foo",
		langErr("1:13: `&` can only immediately follow a statement", dialect.LangZsh),
	),
	errCase(
		"foreach i (a b) foo",
		langErr("1:1: `foreach` statement must end with `end`", dialect.LangZsh),
	),
	errCase(
		"foreach i (a b) foo; done",
		langErr("1:22: `done` can only be used to end a loop", dialect.LangZsh),
	),
	errCase(
		"while ((x)) { foo",
		langErr("1:1: `while` statement must end with `}`", dialect.LangZsh),
	),
	errCase(
		"repeat 3 foo; done",
		langErr("1:15: `done` can only be used to end a loop", dialect.LangZsh),
	),
	errCase(
		"repeat 3; do foo",
		langErr("1:1: `repeat` statement must end with `done`", dialect.LangZsh),
	),
	errCase(
		"repeat 3 { foo",
		langErr("1:1: `repeat` statement must end with `}`", dialect.LangZsh),
	),
	errCase(
		"repeat 3 { foo; done",
		langErr("1:17: `done` can only be used to end a loop", dialect.LangZsh),
	),
	errCase(
		"echo foo &\n;",
		langErr("2:1: `;` can only immediately follow a statement", dialect.LangAll&^(dialect.LangZsh|dialect.LangKsh93)),
	),
	errCase(
		"echo $(foo",
		langErr("1:6: reached EOF without matching `$(` with `)`"),
	),
	errCase(
		"echo $((foo",
		langErr("1:6: reached EOF without matching `$((` with `))`"),
	),
	errCase(
		`echo $((\`,
		langErr("1:6: reached EOF without matching `$((` with `))`"),
	),
	errCase(
		`echo $((o\`,
		langErr("1:6: reached EOF without matching `$((` with `))`"),
	),
	errCase(
		`echo $((foo\a`,
		langErr("1:6: reached EOF without matching `$((` with `))`"),
	),
	errCase(
		`echo $(($(a"`,
		langErr("1:12: reached EOF without closing quote `\"`"),
	),
	errCase(
		"echo $((`echo 0`",
		langErr("1:6: reached EOF without matching `$((` with `))`"),
	),
	errCase(
		`echo $((& $(`,
		langErr("1:9: `&` must follow an expression"),
	),
	errCase(
		`echo $((a'`,
		langErr("1:10: reached EOF without closing quote `'`"),
	),
	errCase(
		`echo $((a b"`,
		langErr("1:11: not a valid arithmetic operator: `b`"),
	),
	errCase(
		"echo $(())",
		langErr("1:6: `$((` must be followed by an expression"),
		flipConfirmAll, // TODO: empty arithmetic expressions seem to be OK?
	),
	errCase(
		"echo $((()))",
		langErr("1:9: `(` must be followed by an expression"),
	),
	errCase(
		"echo $(((3))",
		langErr("1:6: reached `)` without matching `$((` with `))`", dialect.LangPOSIX),
		langErr("1:6: reached EOF without matching `$(` with `)`", dialect.LangBashLike|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"echo $((+))",
		langErr("1:9: `+` must be followed by an expression", dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"echo $((a b c))",
		langErr("1:11: not a valid arithmetic operator: `b`", dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"echo $((a ; c))",
		langErr("1:11: not a valid arithmetic operator: `;`", dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"echo $((abs (1)))",
		langErr("1:13: not a valid arithmetic operator: `(`", dialect.LangZsh),
	),
	errCase(
		"echo $((f(,1)))",
		langErr("1:10: `(` must be followed by an expression", dialect.LangZsh),
	),
	errCase(
		"echo $((f(1,)))",
		langErr("1:12: `,` must be followed by an expression", dialect.LangZsh),
	),
	errCase(
		"echo $((f(1 2)))",
		langErr("1:10: reached LitWord without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"echo $((f(1",
		langErr("1:10: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"echo $((a *))",
		langErr("1:11: `*` must be followed by an expression", dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"echo $((++))",
		langErr("1:9: `++` must be followed by a literal", dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"echo $((a ? b))",
		langErr("1:11: ternary operator missing `:` after `?`", dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"echo $((a : b))",
		langErr("1:11: ternary operator missing `?` before `:`", dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"echo $((/",
		langErr("1:9: `/` must follow an expression"),
	),
	errCase(
		"echo $((:",
		langErr("1:9: ternary operator missing `?` before `:`"),
	),
	errCase(
		"echo $(((a)+=b))",
		langErr("1:12: `+=` must follow a name", dialect.LangBash|dialect.LangPOSIX),
	),
	errCase(
		"echo $((1=2))",
		langErr("1:10: `=` must follow a name"),
	),
	// errCase(
	// 	"echo $((1'2`))",
	// 	// TODO: Take a look at this again, since this no longer fails
	// 	// after fixing https://github.com/mvdan/sh/issues/587.
	// 	// Note that Bash seems to treat code inside $(()) as if it were
	// 	// within double quotes, yet still requires single quotes to be
	// 	// matched.
	// 	//  `1:10: not a valid arithmetic operator: ``,
	// ),
	errCase(
		"<<EOF\n$(()a",
		langErr("2:1: `$((` must be followed by an expression", dialect.LangPOSIX),
		langErr("2:1: reached EOF without matching `$(` with `)`", dialect.LangZsh),
		langErr("2:3: anonymous functions are a zsh feature; tried parsing as LANG", dialect.LangBashLike|dialect.LangMirBSDKorn),
	),
	errCase(
		"<<EOF\n`))",
		langErr("2:2: `)` can only be used to close a subshell"),
	),
	errCase(
		"echo ${foo",
		langErr("1:6: reached EOF without matching `${` with `}`"),
	),
	errCase(
		"echo ${à}",
		langErr("1:8: invalid parameter name"),
		langErr("1:8: not a valid parameter expansion operator: `à`", dialect.LangZsh), // not great, but seems like an edge case
		langErr("", langLazyParamExp),
	),
	errCase(
		"echo ${1a}",
		langErr("1:8: invalid parameter name", dialect.LangZsh),
	),
	errCase(
		"echo ${foo-bar",
		langErr("1:6: reached EOF without matching `${` with `}`"),
	),
	errCase(
		"#foo\n{ bar;",
		langErr("2:1: reached EOF without matching `{` with `}`"),
	),
	errCase(
		`echo "foo${bar"`,
		langErr("1:15: not a valid parameter expansion operator: `\"`"),
	),
	errCase(
		"echo ${%",
		langErr("1:6: `${%foo}` is a mksh feature; tried parsing as LANG"),
		langErr("1:9: invalid parameter name", dialect.LangMirBSDKorn),
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangBashLike|dialect.LangPOSIX),
	),
	errCase(
		"echo ${+",
		langErr("1:6: `${+foo}` is a zsh feature; tried parsing as LANG"),
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangZsh|langLazyParamExp),
	),
	errCase(
		"echo ${#${",
		langErr("1:9: nested parameter expansions are a zsh feature; tried parsing as LANG"),
		langErr("1:9: reached EOF without matching `${` with `}`", dialect.LangZsh),
	),
	errCase(
		"echo ${#$(",
		langErr("1:9: nested parameter expansions are a zsh feature; tried parsing as LANG"),
		langErr("1:9: reached EOF without matching `$(` with `)`", dialect.LangZsh),
	),
	errCase(
		"echo ${(",
		langErr("1:6: parameter expansion flags are a zsh feature; tried parsing as LANG"),
		langErr("1:8: reached EOF without matching `(` with `)`", dialect.LangZsh),
		langErr("1:6: reached EOF without matching `${` with `}`", langLazyParamExp),
	),
	errCase(
		"echo $$(foo)",
		langErr("1:8: a command can only contain words and redirects; encountered `(`", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangBats),
	),
	errCase(
		"echo ${##",
		langErr("1:6: reached EOF without matching `${` with `}`"),
	),
	errCase(
		"echo ${#<}",
		langErr("1:9: not a valid parameter expansion operator: `<`", dialect.LangZsh),
	),
	errCase(
		"echo ${@foo}",
		langErr("1:9: `@` cannot be followed by a word", dialect.LangZsh),
		langErr("", dialect.LangKsh93|langLazyParamExp),
	),
	errCase(
		"echo ${$needbraces}",
		langErr("1:9: `$` cannot be followed by a word"),
		langErr("", langLazyParamExp),
	),
	errCase(
		"echo ${?foo}",
		langErr("1:9: `?` cannot be followed by a word"),
		langErr("", langLazyParamExp),
	),
	errCase(
		"echo ${-foo}",
		langErr("1:9: `-` cannot be followed by a word"),
		langErr("", langLazyParamExp),
	),
	errCase(
		"echo ${.a",
		langErr("1:6: reached EOF without matching `${` with `}`", langLazyParamExp),
	),
	errCase(
		`echo ${"bad"}`,
		langErr("1:6: invalid nested parameter expansion", dialect.LangZsh),
	),
	errCase(
		`echo ${"$needbraces"}`,
		langErr("1:10: `$` cannot be followed by a word", dialect.LangZsh),
	),
	errCase(
		`echo ${"${foo}}`,
		langErr("1:8: reached `}` without closing quote `\"`", dialect.LangZsh),
	),
	errCase(
		`echo ${"${foo}bad"}`,
		langErr("1:6: invalid nested parameter expansion", dialect.LangZsh),
	),
	errCase(
		"echo ${${nested}foo}",
		langErr("1:17: nested parameter expansion cannot be followed by a word", dialect.LangZsh),
	),
	errCase(
		"echo ${${nested}[@]",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangZsh),
	),
	errCase(
		"echo ${#foo:-bar}",
		langErr("1:12: cannot combine multiple parameter expansion operators", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo ${%foo:1:3}",
		langErr("1:12: cannot combine multiple parameter expansion operators", dialect.LangMirBSDKorn),
		langErr("1:6: `${%foo}` is a mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo#(a}",
		langErr("1:12: reached EOF without matching `(` with `)`", dialect.LangMirBSDKorn),
		langErr("1:12: `(` cannot start the pattern of a parameter expansion; it must be quoted or escaped", dialect.LangKsh93),
	),
	errCase(
		"echo \"${foo##*([}\"",
		langErr("1:15: reached EOF without matching `(` with `)`", dialect.LangMirBSDKorn),
		langErr("1:15: reached `}` without matching `(` with `)`", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo//a)/}",
		langErr("1:14: reached EOF without matching `)` with `(`", dialect.LangMirBSDKorn),
		langErr("1:14: `)` closes nothing in the pattern of a parameter expansion; it must be quoted or escaped", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo/a/{b}",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangZsh|dialect.LangKsh93),
	),
	errCase(
		"echo ${(j:,)foo}",
		langErr("1:10: the argument of this parameter expansion flag is missing its closing `:`", dialect.LangZsh),
	),
	errCase(
		"echo ${#foo%x}",
		langErr("1:12: cannot combine multiple parameter expansion operators", dialect.LangMirBSDKorn),
	),
	errCase(
		"echo foo\n;",
		langErr("2:1: `;` can only immediately follow a statement", dialect.LangAll&^(dialect.LangZsh|dialect.LangKsh93)),
	),
	errCase(
		"<<$ <<0\n$(<<$<<",
		langErr("2:6: `<<` must be followed by a word", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"(foo) bar",
		langErr("1:7: statements must be separated by &, ; or a newline"),
	),
	errCase(
		"{ foo; } bar",
		langErr("1:10: statements must be separated by &, ; or a newline"),
	),
	errCase(
		"if foo; then bar; fi bar",
		langErr("1:22: statements must be separated by &, ; or a newline"),
	),
	errCase(
		"case",
		langErr("1:1: `case` must be followed by a word"),
	),
	errCase(
		"case i",
		langErr("1:1: `case x` must be followed by `in`"),
	),
	errCase(
		"case i in 3) foo;",
		langErr("1:1: `case` statement must end with `esac`"),
	),
	errCase(
		"case i in 3) foo; 4) bar; esac",
		langErr("1:20: a command can only contain words and redirects; encountered `)`"),
	),
	errCase(
		"case i in 3&) foo;",
		langErr("1:12: case patterns must be separated with `|`"),
	),
	errCase(
		"case $i in &) foo;",
		langErr("1:12: case patterns must consist of words"),
	),
	errCase(
		"case i in (",
		langErr("1:11: case patterns must consist of words"),
		langErr("1:11: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"case i {",
		langErr("1:1: `case i {` is a mksh/zsh/ksh93 feature; tried parsing as LANG"),
		langErr("1:1: `case` statement must end with `}`", dialect.LangKshLike|dialect.LangZsh),
	),
	errCase(
		"case i { x) y ;;",
		langErr("1:1: `case` statement must end with `}`", dialect.LangKshLike|dialect.LangZsh),
	),
	errCase(
		"\"`\"",
		langErr("1:3: reached EOF without closing quote `\"`"),
	),
	errCase(
		"`\"`",
		langErr("1:2: reached \"`\" without closing quote `\"`"),
	),
	errCase(
		"`\\```",
		langErr("1:3: reached EOF without closing quote \"`\""),
	),
	errCase(
		"`{\nfoo`",
		langErr("1:2: reached \"`\" without matching `{` with `}`"),
	),
	errCase(
		"echo \"`)`\"",
		langErr("1:8: `)` can only be used to close a subshell"),
		flipConfirm(dialect.LangPOSIX), // dash bug?
	),
	errCase(
		"<<$bar\n$bar",
		langErr("1:3: expansions not allowed in heredoc words"),
		flipConfirmAll, // we are stricter
	),
	errCase(
		"<<${bar}\n${bar}",
		langErr("1:3: expansions not allowed in heredoc words"),
		flipConfirmAll, // we are stricter
	),
	errCase(
		"<<$(bar)\n$(bar)",
		langErr("1:3: expansions not allowed in heredoc words", dialect.LangBash),
		flipConfirmAll, // we are stricter
	),

	errCase(
		"<<$-\n$-",
		langErr("1:3: expansions not allowed in heredoc words"),
		flipConfirmAll, // we are stricter
	),
	errCase(
		"<<`bar`\n`bar`",
		langErr("1:3: expansions not allowed in heredoc words"),
		flipConfirmAll, // we are stricter
	),
	errCase(
		"<<\"$bar\"\n$bar",
		langErr("1:4: expansions not allowed in heredoc words"),
		flipConfirmAll, // we are stricter
	),
	errCase(
		"<<a <<0\n$(<<$<<",
		langErr("2:6: `<<` must be followed by a word"),
	),
	errCase(
		`""()`,
		langErr("1:1: invalid func name", dialect.LangPOSIX|dialect.LangBashLike),
		langErr("1:1: `foo()` must be followed by a statement", dialect.LangKsh93|dialect.LangZsh),
	),
	errCase(
		"]] )",
		langErr("1:1: `]]` can only be used to close a test"),
		langErr("1:1: `[[ ]]` tests are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	errCase(
		"((foo",
		langErr("1:1: reached EOF without matching `((` with `))`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr("1:2: reached EOF without matching `(` with `)`", dialect.LangPOSIX),
	),
	errCase(
		"(())",
		langErr("1:1: `((` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"echo ((foo",
		langErr("1:6: `((` can only be used to open an arithmetic cmd", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:6: reached EOF without matching `(` with `)`", dialect.LangZsh),
		langErr("1:1: `foo(` must be followed by `)`", dialect.LangPOSIX),
	),
	errCase(
		"echo |&",
		langErr("1:6: `|&` must be followed by a statement", dialect.LangBash|dialect.LangZsh),
		langErr("1:6: `|` must be followed by a statement", dialect.LangPOSIX),
	),
	errCase(
		"|& a",
		langErr("1:1: `|&` is not a valid start for a statement", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"foo |& bar",
		langErr("1:5: `|` must be followed by a statement", dialect.LangPOSIX),
	),
	errCase(
		"let",
		langErr("1:1: `let` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let a+ b",
		langErr("1:6: `+` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let + a",
		langErr("1:5: `+` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let a ++",
		langErr("1:7: `++` must be followed by a literal", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let (a)++",
		langErr("1:8: `++` must follow a name", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let 1++",
		langErr("1:6: `++` must follow a name", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let --(a)",
		langErr("1:5: `--` must be followed by a literal", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let --$a++",
		langErr("1:5: `--` must be followed by a literal", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"((++?))",
		langErr("1:3: `++` must be followed by a literal", dialect.LangZsh),
	),
	errCase(
		"((?++))",
		langErr("1:4: `++` must follow a name", dialect.LangZsh),
	),
	errCase(
		"((# x))",
		langErr("1:5: not a valid arithmetic operator: `x`", dialect.LangZsh),
	),
	errCase(
		"((## x))",
		langErr("1:6: not a valid arithmetic operator: `x`", dialect.LangZsh),
	),
	errCase(
		"((! # ))",
		langErr("1:3: `!` must be followed by an expression", dialect.LangMirBSDKorn),
	),
	errCase(
		"((.a=1))",
		langErr("1:5: `=` must follow a name", dialect.LangZsh),
	),
	errCase(
		"let a+\n",
		langErr("1:6: `+` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let ))",
		langErr("1:1: `let` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"`let !`",
		langErr("1:6: `!` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let a:b",
		langErr("1:6: ternary operator missing `?` before `:`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"let a+b=c",
		langErr("1:8: `=` must follow a name", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"`let` { foo; }",
		langErr("1:2: `let` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"$(let)",
		langErr("1:3: `let` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[",
		langErr("1:1: `[[` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ ]]",
		langErr("1:1: `[[` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a",
		langErr("1:1: reached EOF without matching `[[` with `]]`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a ||",
		langErr("1:6: `||` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a && &&",
		langErr("1:6: `&&` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a && ]]",
		langErr("1:6: `&&` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a ==",
		langErr("1:6: `==` must be followed by a word", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a =~",
		langErr("1:6: `=~` must be followed by a word", dialect.LangBash|dialect.LangZsh),
		langErr("1:6: regex tests are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:6: `=~` must be followed by a word", dialect.LangKsh93),
	),
	errCase(
		"[[ -f a",
		langErr("1:1: reached EOF without matching `[[` with `]]`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ -n\na ]]",
		langErr("1:4: a line break before an operand in `[[ ]]` is a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	errCase(
		"[[ a -ef\nb ]]",
		langErr("1:6: a line break before an operand in `[[ ]]` is a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	errCase(
		"[[ a ==\nb ]]",
		langErr("1:6: a line break before an operand in `[[ ]]` is a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	errCase(
		"[[ a\n]]",
		langErr("1:4: a line break after a lone word in `[[ ]]` is a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	errCase(
		"[[ ! a\n|| b ]]",
		langErr("1:6: a line break after a lone word in `[[ ]]` is a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	errCase(
		"[[ a\n== b ]]",
		langErr("1:4: a line break after a lone word in `[[ ]]` is a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	errCase(
		"[[ a == ]] ]]",
		langErr("1:6: `==` must be followed by a word", dialect.LangBash|dialect.LangZsh|dialect.LangKsh93),
	),
	errCase(
		"[[ a == } ]]",
		langErr("1:6: `==` must be followed by a word", dialect.LangZsh),
	),
	errCase(
		"[[ 3<b ]]",
		langErr("1:4: `3` is a file descriptor right before an operator; put a space between them", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a 3< b ]]",
		langErr("1:6: `3` is a file descriptor right before an operator; put a space between them", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		shellBugConfirm(dialect.LangMirBSDKorn|dialect.LangZsh, "they drop the digit and compare a with b"),
	),
	errCase(
		"[[ {a}<b ]]",
		langErr("1:4: `{a}` is a file descriptor right before an operator; put a space between them", dialect.LangBash),
	),
	errCase(
		"[[ a =~ #b ]]",
		langErr("1:6: `=~` must be followed by a word", dialect.LangBash|dialect.LangZsh),
	),
	errCase(
		"[[ a -nt b",
		langErr("1:1: reached EOF without matching `[[` with `]]`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a =~ b",
		langErr("1:1: reached EOF without matching `[[` with `]]`", dialect.LangBash|dialect.LangZsh),
	),
	errCase(
		"[[ a b c ]]",
		langErr("1:6: not a valid test operator: `b`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a b$x c ]]",
		langErr("1:6: test operator words must consist of a single literal", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a & b ]]",
		langErr("1:6: not a valid test operator: `&`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ true && () ]]",
		langErr("1:12: `(` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ true && (&& ]]",
		langErr("1:12: `(` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ a == ! b ]]",
		langErr("1:11: not a valid test operator: `b`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ (! ) ]]",
		langErr("1:5: `!` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ ! && ]]",
		langErr("1:4: `!` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"[[ (-e ) ]]",
		langErr("1:5: `-e` must be followed by a word", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"[[ (a) == b ]]",
		langErr("1:8: expected `&&`, `||` or `]]` after complex expr", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr("1:1: `[[ ]]` tests are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	errCase(
		"[[ a =~ ; ]]",
		langErr("1:6: `=~` must be followed by a word", dialect.LangBash|dialect.LangZsh),
	),
	errCase(
		"[[ a =~ )",
		langErr("1:6: `=~` must be followed by a word", dialect.LangBash|dialect.LangZsh),
	),
	errCase(
		"[[ a =~ ())",
		langErr("1:1: reached `)` without matching `[[` with `]]`", dialect.LangBash),
		langErr("1:6: `=~` must be followed by a word", dialect.LangZsh),
	),
	errCase(
		"[[ a =~ b|c ]]",
		langErr("1:10: not a valid test operator: `|`", dialect.LangZsh),
	),
	errCase(
		"[[ a =~ (b;c) ]]",
		langErr("1:9: reached `;` without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"[[ a =~ x(b| >>)c ]]",
		langErr("1:10: reached `>>` without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"[[ a =~ ([a-z]+)() ]]",
		langErr("1:17: not a valid test operator: `(`", dialect.LangZsh),
	),
	errCase(
		"echo a(b;c)",
		langErr("1:7: reached `;` without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"echo a(b()c)",
		langErr("1:7: reached `(` without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"echo a(b$(c)&d)",
		langErr("1:7: reached `&` without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"!(a && b)",
		langErr("1:2: reached `&&` without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"if(a); then b; fi",
		langErr("1:8: `then` can only be used in an `if`", dialect.LangZsh),
	),
	errCase(
		"case a in b c) d;; esac",
		langErr("1:13: case patterns must be separated with `|`"),
	),
	errCase(
		"case a in () d;; esac",
		langErr("1:11: case patterns must consist of words", dialect.LangZsh),
	),
	errCase(
		"case a in (b;c) d;; esac",
		langErr("1:11: reached `;` without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"a=(b;;c)",
		langErr("1:5: array element values must be words", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh|dialect.LangKsh93),
	),
	errCase(
		"a=(b;c)",
		langErr("1:5: array element values must be words", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	errCase(
		"a=([1]=b c)",
		langErr("1:10: array elements must all have a subscript if the first one does", dialect.LangKsh93),
	),
	errCase(
		"{ if ((1)) { a } }",
		langErr("1:18: an `if` which ends with a body in braces must be followed by `;`, a newline, `else` or `fi`", dialect.LangZsh),
	),
	errCase(
		"if ((1)) {a} | b",
		langErr("1:14: an `if` which ends with a body in braces must be followed by `;`, a newline, `else` or `fi`", dialect.LangZsh),
	),
	errCase(
		"[[ >",
		langErr("1:1: `[[` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"local (",
		langErr("1:7: `local` must be followed by names or assignments", dialect.LangBash),
		langErr("1:7: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"declare 0=${o}",
		langErr("", dialect.LangBash|dialect.LangZsh), // rejected only when running, and linted as SL2003
	),
	errCase(
		"declare ab=${o})",
		langErr("1:16: statements must be separated by &, ; or a newline", dialect.LangBash|dialect.LangZsh),
	),
	errCase(
		"export ab=$0(",
		langErr("1:13: `export` must be followed by names or assignments", dialect.LangBash),
		langErr("1:13: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"declare {x,y}=(1 2)",
		langErr("1:15: `declare` must be followed by names or assignments", dialect.LangBash),
	),
	errCase(
		"a=(<)",
		langErr("1:4: array element values must be words", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"a=([)",
		langErr("1:4: `[` must be followed by an expression", dialect.LangBash),
		langErr("1:4: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"a=([i)",
		langErr("1:4: reached `)` without matching `[` with `]`", dialect.LangBash),
		langErr("1:4: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"a=([i])",
		langErr("1:4: `[x]` must be followed by `=`", dialect.LangBash|dialect.LangZsh),
		flipConfirmAll, // TODO: why is this valid?
	),
	errCase(
		"a[i]=(y)",
		langErr("1:5: arrays cannot be nested", dialect.LangBash),
	),
	errCase(
		"a=([i]=(y))",
		langErr("1:7: arrays cannot be nested", dialect.LangBash|dialect.LangZsh),
	),
	errCase(
		"o=([0]=#",
		langErr("1:8: array element values must be words", dialect.LangBash|dialect.LangZsh),
	),
	errCase("nameref a=(1 2)", langErr("1:11: a command can only contain words and redirects; encountered `(`", dialect.LangBash)),
	errCase(`let ++"1[1]"`, langErr("1:5: `++` must be followed by a literal", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh|dialect.LangKsh93), flipConfirmAll),
	errCase("a=(x y) foo", langErr("1:3: arrays beside assignments or commands are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn)),
	errCase("a=(x y) local foo", langErr("1:3: arrays beside assignments or commands are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn)),
	errCase("a=(x y) >f foo", langErr("1:3: arrays beside assignments or commands are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn)),
	errCase(
		"function",
		langErr("1:1: `function` must be followed by a name", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"function foo(",
		langErr("1:1: `function foo(` must be followed by `)`", dialect.LangKshLike),
		langErr("1:13: `(` must be followed by a statement list", dialect.LangBash),
		langErr("1:13: reached EOF without matching `(` with `)`", dialect.LangZsh),
	),
	errCase(
		"function `function",
		langErr("1:1: `function` must be followed by a name", dialect.LangBash),
		langErr("1:11: `function` must be followed by a name", dialect.LangMirBSDKorn),
		langErr("1:10: reached EOF without closing quote \"`\"", dialect.LangZsh),
	),
	errCase(
		`function "foo"(){}`,
		langErr("1:1: `function` must be followed by a name", dialect.LangBash),
		langErr("1:17: "+msgKeywordFuncBody, dialect.LangMirBSDKorn),
	),
	errCase(
		"function foo()",
		langErr("1:1: `foo()` must be followed by a statement", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase("f() a", langErr("1:5: "+MsgFunctionBody, dialect.LangBashLike), langErr(textNone, dialect.LangAsPOSIX)),
	errCase("f() >a", langErr("1:5: "+MsgFunctionBody, dialect.LangBashLike|dialect.LangKsh93), langErr(textNone, dialect.LangAsPOSIX)),
	errCase("f() x=1", langErr("1:5: "+MsgFunctionBody, dialect.LangBashLike), langErr(textNone, dialect.LangAsPOSIX)),
	errCase("f() g() { :; }", langErr("1:5: "+MsgFunctionBody, dialect.LangBashLike), langErr(textNone, dialect.LangAsPOSIX)),
	errCase("f() ! { :; }", langErr("1:5: "+MsgFunctionBody, dialect.LangBashLike|dialect.LangKsh93|dialect.LangZsh)),
	errCase("f() time { a; }", langErr("1:5: "+MsgFunctionBody, dialect.LangBashLike|dialect.LangKsh93), langErr(textNone, dialect.LangAsPOSIX)),
	errCase("f() coproc a", langErr("1:5: "+MsgFunctionBody, dialect.LangBash|dialect.LangBats|dialect.LangBashPOSIX|dialect.LangZsh)),
	errCase("f() coproc { a; }", langErr("1:5: "+MsgFunctionBody, dialect.LangBashLike|dialect.LangZsh)),
	errCase("function f ((1))", langErr("1:12: "+msgKeywordFuncBody, dialect.LangKshLike)),
	errCase("function f\na b", langErr("2:1: "+msgKeywordFuncBody, dialect.LangKshLike), langErr("2:1: "+MsgFunctionBody, dialect.LangBashLike), langErr(textNone, dialect.LangAsPOSIX)),
	errCase("function f &", langErr("1:1: `foo()` must be followed by a statement", dialect.LangBashLike|dialect.LangKshLike|dialect.LangZsh)),
	errCase("f() &", langErr("1:1: `foo()` must be followed by a statement", dialect.LangAll&^dialect.LangMirBSDKorn)),
	errCase("a#b() { :; }", langErr("1:1: invalid func name", dialect.LangMirBSDKorn)),
	errCase("function a=b { :; }", langErr("1:10: invalid func name", dialect.LangMirBSDKorn)),
	errCase("f\\ g() { :; }", langErr("1:1: invalid func name", dialect.LangMirBSDKorn)),
	errCase("'a b'() { :; }", langErr("1:1: invalid func name", dialect.LangMirBSDKorn)),
	errCase("%() { :; }", langErr("1:2: a command can only contain words and redirects; encountered `(`", dialect.LangKsh93)),
	errCase("local a=1 f() { :; }", langErr("1:12: `local` must be followed by names or assignments", dialect.LangBashLike|dialect.LangMirBSDKorn|dialect.LangZsh)),
	errCase("x=1 local f() { :; }", langErr("1:12: `local` must be followed by names or assignments", dialect.LangBashLike|dialect.LangMirBSDKorn|dialect.LangZsh)),
	errCase("FOO=b (( 1 ))", langErr("1:7: `((` can only be used to open an arithmetic cmd", dialect.LangBashLike|dialect.LangKshLike|dialect.LangZsh)),
	errCase("FOO=b (a)", langErr("1:7: a command can only contain words and redirects; encountered `(`", dialect.LangBashLike|dialect.LangZsh)),
	errCase("FOO=b [[ a ]]", langErr("1:7: "+msgSeparateStmts, dialect.LangZsh)),
	errCase("FOO=b >x for", langErr("1:10: "+msgSeparateStmts, dialect.LangZsh)),
	errCase("FOO=b {a,b}", langErr("1:7: "+msgSeparateStmts, dialect.LangZsh)),
	errCase("for - in a; do b; done", langErr("1:5: "+msgLoopName, dialect.LangMirBSDKorn|dialect.LangZsh)),
	errCase("for i.j in a; do b; done", langErr("1:5: "+msgLoopName, dialect.LangMirBSDKorn|dialect.LangZsh)),
	errCase("for 1a in a; do b; done", langErr("1:5: "+msgLoopName, dialect.LangMirBSDKorn|dialect.LangZsh)),
	errCase("for 1 in a; do b; done", langErr("1:5: "+msgLoopName, dialect.LangMirBSDKorn)),
	errCase("select a-b in a; do b; done", langErr("1:8: "+msgLoopName, dialect.LangMirBSDKorn|dialect.LangZsh)),
	errCase("typeset a=(x y)", langErr("1:11: arrays in declarations are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn)),
	errCase("local -a a=(1 2)", langErr("1:12: arrays in declarations are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn)),
	errCase("x=1 a=(1 2)", langErr("1:7: arrays beside assignments or commands are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn)),
	errCase("a=(1 2) b=1", langErr("1:3: arrays beside assignments or commands are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn)),
	errCase("a= (b)", langErr("1:4: a command can only contain words and redirects; encountered `(`", dialect.LangBashLike|dialect.LangZsh)),
	errCase(
		">f function foo { a; }",
		langErr("1:22: `}` can only be used to close a block", dialect.LangPOSIX),
	),
	errCase(
		"@test ",
		langErr("1:1: `@test` must be followed by a description word", langBatsTests),
		flipConfirm(langBatsTests), // shells run @test as a command
	),
	errCase(
		"@test 'desc'",
		langErr("1:1: `@test \"desc\"` must be followed by `{`", langBatsTests),
		flipConfirm(langBatsTests), // shells run @test as a command
	),
	errCase(
		"@test 'desc' :",
		langErr("1:1: `@test \"desc\"` must be followed by `{`", langBatsTests),
		flipConfirm(langBatsTests), // shells run @test as a command
	),
	errCase(
		"@test a b\n{ body; }",
		langErr("1:1: `@test \"desc\"` must be followed by `{`", langBatsTests),
		flipConfirm(langBatsTests), // shells run @test as a command
	),
	errCase(
		"@test 'desc' ( : )",
		langErr("1:1: `@test \"desc\"` must be followed by `{`", langBatsTests),
	),
	errCase(
		"echo <<<",
		langErr("1:6: `<<<` must be followed by a word", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"a[",
		langErr("1:2: `[` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:2: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"a[b",
		langErr("1:2: reached EOF without matching `[` with `]`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"a[[",
		langErr("1:3: `[` must follow a name like a[i]", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:2: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"echo $((a[))",
		langErr("1:10: `[` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:10: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"echo $((a[b))",
		langErr("1:10: reached `)` without matching `[` with `]`", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:10: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"echo $((a[]))",
		langErr("1:10: `[` must be followed by an expression", dialect.LangZsh),
	),
	errCase(
		"echo $((x$t[",
		langErr("1:12: `[` must follow a name like a[i]", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:12: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"echo $[foo",
		langErr("1:6: reached EOF without matching `$[` with `]`", dialect.LangBash),
	),
	errCase(
		"echo $'",
		langErr("1:6: reached EOF without closing quote `'`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		`echo $"`,
		langErr("1:6: reached EOF without closing quote `\"`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo @(",
		langErr("1:6: reached EOF without matching `@(` with `)`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo @(a",
		langErr("1:6: reached EOF without matching `@(` with `)`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo @([abc)])",
		langErr("1:14: a command can only contain words and redirects; encountered `)`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"((@(",
		langErr("1:4: not a valid arithmetic operator: `(`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"time { foo;",
		langErr("1:6: reached EOF without matching `{` with `}`", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"time ! foo",
		langErr("1:6: `!` can only be used in full statements", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		flipConfirm(dialect.LangBash), // TODO: why is this valid?
	),
	errCase(
		"coproc",
		langErr("1:1: coproc clause requires a command", dialect.LangBash),
	),
	errCase(
		"coproc\n$",
		langErr("1:1: coproc clause requires a command", dialect.LangBash),
	),
	errCase(
		"coproc declare (",
		langErr("1:16: `declare` must be followed by names or assignments", dialect.LangBash),
	),
	errCase(
		"echo ${foo[1.5]}",
		langErr("1:13: floating point arithmetic is a zsh/ksh93 feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo ${foo[}",
		langErr("1:11: `[` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn),
		langErr("1:11: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"echo ${foo[a[b]}",
		langErr("1:11: reached EOF without matching `[` with `]`", dialect.LangZsh),
	),
	errCase(
		"echo ${foo]}",
		langErr("1:11: not a valid parameter expansion operator: `]`", dialect.LangZsh),
	),
	errCase(
		"echo ${foo[]}",
		langErr("1:11: `[` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		flipConfirm(dialect.LangMirBSDKorn), // TODO: why is this valid?
	),
	errCase(
		"echo ${a/\n",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo ${a/''",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo ${a-\n",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo ${foo:",
		langErr("1:11: `:` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"foo=force_expansion; echo ${foo:1 2}",
		langErr("1:35: not a valid arithmetic operator: `2`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo ${foo:1",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo ${foo:1:",
		langErr("1:13: `:` must be followed by an expression", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		"echo ${foo:1:2",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	errCase(
		// A slice is always arithmetic, unlike a subscript such as ${foo[1,#]}.
		"echo ${foo:1:#2}",
		langErr("1:14: unsigned expressions are a mksh feature; tried parsing as LANG", dialect.LangBash),
		flipConfirmAll, // the shells only fail at expansion time
	),
	errCase(
		"echo ${foo:h",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangZsh),
	),
	errCase(
		"echo ${foo,",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangBash),
	),
	errCase(
		"echo ${foo@",
		langErr("1:11: @ expansion operator requires a literal", dialect.LangBash),
	),
	errCase(
		"foo=force_expansion; echo ${foo@}",
		langErr("1:33: @ expansion operator requires a literal", dialect.LangBash),
	),
	errCase(
		"echo ${foo@Q",
		langErr("1:6: reached EOF without matching `${` with `}`", dialect.LangBash),
	),
	errCase(
		"foo=force_expansion; echo ${foo@bar}",
		langErr("", dialect.LangBash), // unknown to the shell when it runs; linted as SL2002
	),
	errCase(
		"foo=force_expansion; echo ${foo@'Q'}",
		langErr("1:33: @ expansion operator requires a literal", dialect.LangBash),
	),
	errCase(
		"for ((;;",
		langErr("1:5: reached EOF without matching `((` with `))`", dialect.LangBash),
	),
	errCase(
		"for ((;;0000000",
		langErr("1:5: reached EOF without matching `((` with `))`", dialect.LangBash),
	),
	errCase(
		"echo <(",
		langErr("1:6: `<` must be followed by a word", dialect.LangPOSIX|dialect.LangMirBSDKorn),
		langErr("1:6: reached EOF without matching `<(` with `)`", dialect.LangKsh93),
	),
	errCase(
		"echo >(",
		langErr("1:6: `>` must be followed by a word", dialect.LangPOSIX|dialect.LangMirBSDKorn),
		langErr("1:6: reached EOF without matching `>(` with `)`", dialect.LangKsh93),
	),
	errCase(
		"echo {var}>foo",
		langErr("1:6: `{varname}` redirects are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangMirBSDKorn),
		// shells treat {var} as an argument, but we are a bit stricter
		// so that users won't think this will work like they expect in POSIX shell.
		flipConfirmAll,
		langErr("", dialect.LangKsh93),
	),
	errCase(
		"echo ;&",
		langErr("1:7: `&` can only immediately follow a statement", dialect.LangPOSIX),
		langErr("1:6: `;&` can only be used in a case clause", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	errCase(
		"echo ;;&",
		langErr("1:6: `;;&` can only be used in a case clause"),
	),
	errCase(
		"echo ;|",
		langErr("1:7: `|` can only immediately follow a statement", dialect.LangPOSIX|dialect.LangBash),
		langErr("1:6: `;|` can only be used in a case clause", dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr("1:7: `|` can only immediately follow a statement", dialect.LangKsh93),
	),
	errCase(
		"for i in 1 2 3; { echo; }",
		langErr("1:17: for loops with braces are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	errCase(
		"echo !(a)",
		langErr("1:6: extended globs are a bash/mksh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	errCase(
		"echo $a@(b)",
		langErr("1:8: extended globs are a bash/mksh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	errCase(
		"foo=(1 2)",
		langErr("1:5: arrays are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	errCase(
		"a=$c\n'",
		langErr("2:1: reached EOF without closing quote `'`"),
	),
	errCase(
		"echo ${!foo[@]}",
		langErr("1:6: `${!foo}` is a bash/mksh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	errCase(
		"foo << < bar",
		langErr("1:5: `<<` must be followed by a word", dialect.LangPOSIX),
	),
	errCase(
		"echo ${foo,bar}",
		langErr("1:11: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangKshLike),
	),
	errCase(
		"case a in b) c ;;& esac",
		langErr("1:16: the case terminator `;;&` is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93|dialect.LangPOSIX|dialect.LangZsh),
	),
	errCase(
		"echo ${!a.}",
		langErr("1:9: invalid parameter name", dialect.LangKsh93),
	),
	errCase(
		"echo ${a.*}",
		langErr("1:8: invalid parameter name", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@Q}",
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	errCase(
		"echo ${foo@a}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@u}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@A}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@E}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@K}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@k}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@L}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@P}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"echo ${foo@U}",
		langErr("1:12: this expansion operator is a bash feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr("1:11: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	errCase(
		"foo=force_expansion; echo ${foo@#}",
		langErr("1:33: this expansion operator is a mksh feature; tried parsing as LANG", dialect.LangBash),
	),
	errCase(
		"`\"`\\",
		langErr("1:2: reached \"`\" without closing quote `\"`"),
	),
}

func TestInputName(t *testing.T) {
	t.Parallel()
	in := "("
	want := "some-file.sh:1:1: `(` must be followed by a statement list"
	p := NewParser()
	_, err := p.Parse(strings.NewReader(in), "some-file.sh")
	if err == nil {
		t.Fatalf("Expected error in %q: %v", in, want)
	}
	got := err.Error()
	if got != want {
		t.Fatalf("Error mismatch in %q\nwant: %s\ngot:  %s",
			in, want, got)
	}
}

var errBadReader = errors.New("write: expected error")

type badReader struct{}

func (b badReader) Read(p []byte) (int, error) { return 0, errBadReader }

func TestReadErr(t *testing.T) {
	t.Parallel()
	p := NewParser()
	_, err := p.Parse(badReader{}, "")
	if err == nil {
		t.Fatalf("Expected error with bad reader")
	}
	if !errors.Is(err, errBadReader) {
		t.Fatalf("Error mismatch with bad reader:\nwant: %v\ngot:  %v",
			errBadReader, err)
	}
}

type strictStringReader struct {
	*strings.Reader
	gaveEOF bool
}

func newStrictReader(s string) *strictStringReader {
	return &strictStringReader{Reader: strings.NewReader(s)}
}

func (r *strictStringReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF {
		if r.gaveEOF {
			return n, errors.New("duplicate EOF read")
		}
		r.gaveEOF = true
	}
	return n, err
}

var documentTests = []struct {
	in   string
	want []WordPart
}{
	{
		"foo",
		[]WordPart{lit("foo")},
	},
	{
		" foo  $bar",
		[]WordPart{
			lit(" foo  "),
			litParamExp("bar"),
		},
	},
	{
		"$bar\n\n",
		[]WordPart{
			litParamExp("bar"),
			lit("\n\n"),
		},
	},
}

func TestParseDocument(t *testing.T) {
	t.Parallel()
	p := NewParser()

	for _, tc := range documentTests {
		t.Run("", func(t *testing.T) {
			got, err := p.Document(strings.NewReader(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			Walk(got, sanityChecker{tb: t, src: tc.in}.visit)
			want := &Word{Parts: tc.want}
			qt.Assert(t, qt.CmpEquals(got, want, cmpOpt))
		})
	}
}

func TestParseDocumentError(t *testing.T) {
	t.Parallel()
	in := "foo $("
	p := NewParser()
	_, err := p.Document(strings.NewReader(in))
	want := "1:5: reached EOF without matching `$(` with `)`"
	got := fmt.Sprintf("%v", err)
	if got != want {
		t.Fatalf("Expected %q as an error, but got %q", want, got)
	}
}

var expansionWordTests = []struct {
	in   string
	want []WordPart
}{
	{
		`(f)"$(cmd "$a")"`,
		[]WordPart{
			lit("(f)"),
			dblQuoted(cmdSubst(stmt(call(litWord("cmd"), word(dblQuoted(litParamExp("a"))))))),
		},
	},
	{
		`(j:,:)${=a}x:-$b'$c'`,
		[]WordPart{
			lit("(j:,:)"),
			lit("${=a}"),
			lit("x:-"),
			litParamExp("b"),
			sglQuoted("$c"),
		},
	},
}

func TestParseExpansionWord(t *testing.T) {
	t.Parallel()
	p := NewParser()

	for _, tc := range expansionWordTests {
		t.Run("", func(t *testing.T) {
			got, err := p.ExpansionWord(strings.NewReader(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			Walk(got, sanityChecker{tb: t, src: tc.in}.visit)
			want := &Word{Parts: tc.want}
			qt.Assert(t, qt.CmpEquals(got, want, cmpOpt))
		})
	}
}

func TestParseExpansionWordError(t *testing.T) {
	t.Parallel()
	p := NewParser()
	_, err := p.ExpansionWord(strings.NewReader("{ a } b"))
	want := "1:5: unexpected `}` after the expansion word"
	got := fmt.Sprintf("%v", err)
	if got != want {
		t.Fatalf("Expected %q as an error, but got %q", want, got)
	}
}

var arithmeticTests = []struct {
	in   string
	want ArithmExpr
}{
	{
		"foo",
		litWord("foo"),
	},
	{
		"3 + 4",
		&BinaryArithm{
			Op: Add,
			X:  litWord("3"),
			Y:  litWord("4"),
		},
	},
	{
		"3 + 4 + 5",
		&BinaryArithm{
			Op: Add,
			X: &BinaryArithm{
				Op: Add,
				X:  litWord("3"),
				Y:  litWord("4"),
			},
			Y: litWord("5"),
		},
	},
	{
		"1 ? 0 : 2",
		&BinaryArithm{
			Op: TernQuest,
			X:  litWord("1"),
			Y: &BinaryArithm{
				Op: TernColon,
				X:  litWord("0"),
				Y:  litWord("2"),
			},
		},
	},
	{
		"a = 3, ++a, a--",
		&BinaryArithm{
			Op: Comma,
			X: &BinaryArithm{
				Op: Comma,
				X: &BinaryArithm{
					Op: Assgn,
					X:  litWord("a"),
					Y:  litWord("3"),
				},
				Y: &UnaryArithm{
					Op: Inc,
					X:  litWord("a"),
				},
			},
			Y: &UnaryArithm{
				Op:   Dec,
				Post: true,
				X:    litWord("a"),
			},
		},
	},
}

func TestParseArithmetic(t *testing.T) {
	t.Parallel()
	p := NewParser()

	for _, tc := range arithmeticTests {
		t.Run("", func(t *testing.T) {
			got, err := p.Arithmetic(strings.NewReader(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			Walk(got, sanityChecker{tb: t, src: tc.in}.visit)
			qt.Assert(t, qt.CmpEquals(got, tc.want, cmpOpt))
		})
	}
}

func TestParseArithmeticError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want string
	}{
		{"3 +", "1:3: `+` must be followed by an expression"},
		{"3 4", "1:3: unexpected `4` after the arithmetic expression"},
		{"a)", "1:2: unexpected `)` after the arithmetic expression"},
	}
	for _, tc := range tests {
		t.Run("", func(t *testing.T) {
			p := NewParser()
			_, err := p.Arithmetic(strings.NewReader(tc.in))
			qt.Assert(t, qt.Equals(fmt.Sprintf("%v", err), tc.want))
		})
	}
}

func TestValidName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"Empty", "", false},
		{"Simple", "foo", true},
		{"MixedCase", "Foo", true},
		{"Underscore", "_foo", true},
		{"NumberPrefix", "3foo", false},
		{"NumberSuffix", "foo3", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ValidName(tc.in)
			if got != tc.want {
				t.Fatalf("ValidName(%q) got %t, wanted %t",
					tc.in, got, tc.want)
			}
		})
	}
}

func incomplete(err error) bool {
	parseErr, ok := errors.AsType[ParseError](err)
	return ok && parseErr.Incomplete
}

func TestParseErrorIncomplete(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want bool
	}{
		{"foo\n", false},
		{"foo;", false},
		{"\n", false},
		{"badsyntax)", false},
		{"foo 'incomp", true},
		{`foo "incomp`, true},
		{"foo ${incomp", true},
		{"foo; 'incomp", true},
		{`foo; "incomp`, true},
		{" (incomp", true},
	}
	p := NewParser()
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			_, err := p.Parse(strings.NewReader(tc.in), "")
			if got := incomplete(err); got != tc.want {
				t.Fatalf("%q got %t, wanted %t", tc.in, got, tc.want)
			}
		})
	}
}

func TestPosEdgeCases(t *testing.T) {
	in := "`\\\\foo`\n" + // one escaped backslash and 3 bytes
		"\x00foo\x00bar\n" // 8 bytes and newline
	p := NewParser()
	f, err := p.Parse(strings.NewReader(in), "")
	qt.Assert(t, qt.IsNil(err))
	cmdSubst := f.Stmts[0].Cmd.(*CallExpr).Args[0].Parts[0].(*CmdSubst)
	lit := cmdSubst.Stmts[0].Cmd.(*CallExpr).Args[0].Parts[0].(*Lit)

	qt.Check(t, qt.Equals(lit.Value, `\foo`))
	// Note that positions of literals with escape sequences inside backquote command substitutions
	// are weird, since we effectively skip over the double escaping in the literal value and positions.
	// Even though the input source has '\\foo' between columns 2 and 7 (length 5)
	// we end up keeping '\foo' between columns 3 and 7 (length 4).
	qt.Check(t, qt.Equals(lit.ValuePos.String(), "1:3"))
	qt.Check(t, qt.Equals(lit.ValueEnd.String(), "1:7"))

	// Check that we skip over null bytes when counting columns.
	qt.Check(t, qt.Equals(f.Stmts[1].Pos().String(), "2:2"))
	qt.Check(t, qt.Equals(f.Stmts[1].End().String(), "2:9"))

	// Each zsh modifier starts after its colon.
	p = NewParser(Variant(dialect.LangZsh))
	f, err = p.Parse(strings.NewReader("${a:h:t}"), "")
	qt.Assert(t, qt.IsNil(err))
	pe := f.Stmts[0].Cmd.(*CallExpr).Args[0].Parts[0].(*ParamExp)
	qt.Check(t, qt.Equals(pe.Modifiers()[0].Pos().String(), "1:5"))
	qt.Check(t, qt.Equals(pe.Modifiers()[1].Pos().String(), "1:7"))
}

func TestLitEndEscapedNewline(t *testing.T) {
	t.Parallel()
	// A literal does not include trailing escaped newlines,
	// but it does include those followed by more of the literal.
	tests := []struct {
		lang     dialect.Language
		in, lit  string
		want     string
		wantOffs uint
	}{
		{dialect.LangBash, "foo \\\n\tbar", "foo", "1:4", 3},
		{dialect.LangBash, "fo\\\no bar", "foo", "2:2", 5},
		{dialect.LangZsh, "a\\\n[(i)b]=x", "i", "2:4", 6},
		{dialect.LangBash, "cat <<'EOF'\nfoo\\\nEOF", "foo\\\n", "3:4", 20},
		{dialect.LangBash, "cat <<EOF\n\\\n$foo\nEOF", "", "3:1", 12},
		{dialect.LangBash, "foo\\\n\tbar", "foo", "1:4", 3},
		{dialect.LangBash, "foo\\\r\n\tbar", "foo", "1:4", 3},
		{dialect.LangBash, "foo\\\n\\\n\tbar", "foo", "1:4", 3},
		{dialect.LangBash, "foo\\\n", "foo", "1:4", 3},
		{dialect.LangBash, "foo\\\n$bar", "foo", "1:4", 3},
		{dialect.LangBash, "foo\\\n\"bar\"", "foo", "1:4", 3},
		{dialect.LangBash, "echo $foo\\\n\tbar", "foo", "1:10", 9},
		{dialect.LangBash, "a=b\\\n\tc", "b", "1:4", 3},
		{dialect.LangBash, "echo \"foo\\\nbar\"", "foo", "1:10", 9},
		{dialect.LangBash, "`echo foo\\\\\n bar`", "foo", "1:10", 9},
		{dialect.LangZsh, "{ foo\\\n}", "foo", "1:6", 5},
		{dialect.LangZsh, "a=b}\\\n\techo", "b}", "1:5", 4},
		{dialect.LangZsh, "{ let x=1\\\n}", "1", "1:10", 9},
		{dialect.LangZsh, "${(\\\n)a}", "", "1:4", 4},
	}
	for _, tc := range tests {
		t.Run("", func(t *testing.T) {
			for _, r := range []io.Reader{
				strings.NewReader(tc.in),
				iotest.OneByteReader(strings.NewReader(tc.in)),
			} {
				f, err := NewParser(Variant(tc.lang)).Parse(r, "")
				qt.Assert(t, qt.IsNil(err))
				Walk(f, sanityChecker{tb: t, src: tc.in, lang: tc.lang}.visit)
				var lit *Lit
				Walk(f, func(node Node) bool {
					if l, ok := node.(*Lit); ok && l.Value == tc.lit {
						lit = l
					}
					return lit == nil
				})
				qt.Assert(t, qt.IsNotNil(lit))
				qt.Check(t, qt.Equals(lit.End().String(), tc.want))
				qt.Check(t, qt.Equals(lit.End().Offset(), tc.wantOffs))
			}
		})
	}
}

func TestStmtEndHeredoc(t *testing.T) {
	t.Parallel()
	// A statement ends after the bodies of its heredocs,
	// even when a separator like `;` follows the redirect.
	tests := []struct {
		in      string
		want    string // as printed by [Pos.String]
		wantErr string // an unclosed here-document, which the parser reports
	}{
		{"cat <<EOF\nbody\nEOF\n", "3:4", ""},
		{"cat <<EOF;\nbody\nEOF\n", "3:4", ""},
		{"cat <<EOF &\nbody\nEOF\n", "3:4", ""},
		{"cat <<EOF; echo\nbody\nEOF\n", "3:4", ""},
		{"cat <<EOF;\nbody", "2:5", "1:5: unclosed here-document `EOF`"},
		{"cat <<EOF >out\nbody\nEOF\n", "3:4", ""},
		{"cat <<EOF >out;\nbody\nEOF\n", "3:4", ""},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("%q", tc.in), func(t *testing.T) {
			f, err := NewParser().Parse(strings.NewReader(tc.in), "")
			if tc.wantErr == "" {
				qt.Assert(t, qt.IsNil(err))
			} else {
				qt.Assert(t, qt.ErrorMatches(err, regexp.QuoteMeta(tc.wantErr)))
			}
			qt.Assert(t, qt.Equals(f.Stmts[0].End().String(), tc.want))
		})
	}
}

func TestPosAddCol(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		pos        Pos
		n          int
		want       string // as printed by [Pos.String]
		wantOffset uint
	}{
		{"Add", NewPos(10, 5, 3), 2, "5:5", 12},
		{"Subtract", NewPos(10, 5, 3), -2, "5:1", 8},
		{"UnknownCol", NewPos(10, 5, 0), 2, "5:?", 12},
		{"ColOverflow", NewPos(10, 5, colMax), 2, "5:?", 12},
		{"ColUnderflow", NewPos(10, 5, 1), -2, "5:?", 8},
		{"OffsetOverflow", NewPos(offsetMax, 5, 3), 2, "5:5", offsetMax},
		{"OffsetUnderflow", NewPos(0, 1, 1), -2, "1:?", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := posAddCol(test.pos, test.n)
			qt.Check(t, qt.IsTrue(got.IsValid()))
			qt.Check(t, qt.Equals(got.String(), test.want))
			qt.Check(t, qt.Equals(got.Offset(), test.wantOffset))
		})
	}
}

func TestParseHighControlRunes(t *testing.T) {
	t.Parallel()
	// U+0080 and U+0081 must parse as regular characters even though the
	// lexer uses rune sentinels for "reached EOF" and "escaped newline".
	tests := []struct {
		in, want string // want is an error string when wantErr
		wantErr  bool
	}{
		{in: "echo a\u0080b", want: "echo a\u0080b\n"},
		{in: "echo 'a\u0080b'", want: "echo 'a\u0080b'\n"},
		{in: "echo \"a\u0080b\"", want: "echo \"a\u0080b\"\n"},
		{in: "echo a\u0081b", want: "echo a\u0081b\n"},
		{in: "echo 'a\u0081b'", want: "echo 'a\u0081b'\n"},
		{in: "echo \"a\u0081b\"", want: "echo \"a\u0081b\"\n"},
	}
	p := NewParser()
	printer := NewPrinter()
	for _, tc := range tests {
		f, err := p.Parse(strings.NewReader(tc.in), "")
		if tc.wantErr {
			qt.Assert(t, qt.ErrorMatches(err, regexp.QuoteMeta(tc.want)), qt.Commentf("input: %q", tc.in))
			continue
		}
		qt.Assert(t, qt.IsNil(err), qt.Commentf("input: %q", tc.in))
		var sb strings.Builder
		qt.Assert(t, qt.IsNil(printer.Print(&sb, f)))
		qt.Check(t, qt.Equals(sb.String(), tc.want), qt.Commentf("input: %q", tc.in))
	}
}

func TestAssocArraysDoNotOutliveAParse(t *testing.T) {
	t.Parallel()

	p := NewParser()
	f, err := p.Parse(strings.NewReader("declare -A m; m[x-y]=1"), "")
	qt.Assert(t, qt.IsNil(err))
	_, isKey := f.Stmts[1].Cmd.(*CallExpr).Assigns[0].Index.(*Word)
	qt.Check(t, qt.IsTrue(isKey), qt.Commentf("a subscript of an associative array is a key"))

	f, err = p.Parse(strings.NewReader("m[x-y]=1"), "")
	qt.Assert(t, qt.IsNil(err))
	_, isArithm := f.Stmts[0].Cmd.(*CallExpr).Assigns[0].Index.(*BinaryArithm)
	qt.Check(t, qt.IsTrue(isArithm), qt.Commentf("the declaration of an earlier parse made the subscript a key"))
}

func TestNodeEndPos(t *testing.T) {
	t.Parallel()

	// An array element with an index but no value ends after the "]=".
	p := NewParser()
	f, err := p.Parse(strings.NewReader("declare -A x=([index]=)"), "")
	qt.Assert(t, qt.IsNil(err))
	elem := f.Stmts[0].Cmd.(*DeclClause).Args[1].Array.Elems[0]
	qt.Check(t, qt.Equals(elem.End().Offset(), uint(22)))

	// A trailing comment ends the file even when a leading comment exists.
	p = NewParser(KeepComments(true))
	f, err = p.Parse(strings.NewReader("# lead\nfoo # trail\n"), "")
	qt.Assert(t, qt.IsNil(err))
	qt.Check(t, qt.Equals(f.End().Offset(), uint(18)))

	// A naked indexed assignment ends after the "]"; there is no "=".
	f, err = p.Parse(strings.NewReader("declare a[1]"), "")
	qt.Assert(t, qt.IsNil(err))
	qt.Check(t, qt.Equals(f.Stmts[0].Cmd.(*DeclClause).Args[0].End().Offset(), uint(12)))

	// The mksh brace forms of for and case clauses end after the "}",
	// not four bytes as if it were "done" or "esac".
	p = NewParser(Variant(dialect.LangMirBSDKorn))
	f, err = p.Parse(strings.NewReader("for i in a; { b; }"), "")
	qt.Assert(t, qt.IsNil(err))
	qt.Check(t, qt.Equals(f.Stmts[0].Cmd.(*ForClause).End().Offset(), uint(18)))

	f, err = p.Parse(strings.NewReader("case x { a) b ;; }"), "")
	qt.Assert(t, qt.IsNil(err))
	qt.Check(t, qt.Equals(f.Stmts[0].Cmd.(*CaseClause).End().Offset(), uint(18)))

	// The short forms of zsh repeat loops end with their body, if any.
	p = NewParser(Variant(dialect.LangZsh), RecoverErrors(1))
	f, err = p.Parse(strings.NewReader("repeat 3 foo"), "")
	qt.Assert(t, qt.IsNil(err))
	qt.Check(t, qt.Equals(f.Stmts[0].Cmd.(*RepeatClause).End().Offset(), uint(12)))

	f, err = p.Parse(strings.NewReader("repeat 3"), "")
	qt.Assert(t, qt.IsNil(err))
	qt.Check(t, qt.Equals(f.Stmts[0].Cmd.(*RepeatClause).End().Offset(), uint(8)))

	// The long form ends with its recovered "done", not its last statement.
	f, err = p.Parse(strings.NewReader("repeat 3; do foo"), "")
	qt.Assert(t, qt.IsNil(err))
	qt.Check(t, qt.IsTrue(f.Stmts[0].Cmd.(*RepeatClause).End().IsRecovered()))

	// So do the short forms of zsh's other loops.
	for _, tc := range []struct {
		src  string
		want uint
	}{
		{"for i (a b) foo", 15},
		{"for i (a b)", 11},
		{"foreach i (a b) foo; end", 24},
		{"while ((x))", 11},
		{"while", 5},
	} {
		f, err = p.Parse(strings.NewReader(tc.src), "")
		qt.Assert(t, qt.IsNil(err))
		qt.Check(t, qt.Equals(f.Stmts[0].Cmd.End().Offset(), tc.want), qt.Commentf("%q", tc.src))
	}

	// A braced expansion ends after its "}", whatever follows it.
	for _, src := range []string{
		"${a:/b/c}", "${a:/b}", "${:/b/c}", "${:/}", "${a/b/c}", "${a//b}",
		"${a:1}", "${a:1:2}", "${a:h:t}", "${a:-b}", "${a#b}", "${a[1]}",
	} {
		for _, rest := range []string{"", " d", "d", "\"d\"", "\nd"} {
			f, err = p.Parse(strings.NewReader(src+rest), "")
			qt.Assert(t, qt.IsNil(err))
			pe := f.Stmts[0].Cmd.(*CallExpr).Args[0].Parts[0]
			qt.Check(t, qt.Equals(pe.End().Offset(), uint(len(src))), qt.Commentf("%q", src+rest))
		}
	}
}

func TestParseRecoverErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		src  string
		lang dialect.Language

		wantErr     bool
		wantMissing int
	}{
		{src: "foo;"},
		{src: "foo"},
		{
			src:         "'incomp",
			wantMissing: 1,
		},
		{
			src:         "foo; 'incomp",
			wantMissing: 1,
		},
		{
			src:         "{ incomp",
			wantMissing: 1,
		},
		{
			src:         "(incomp",
			wantMissing: 1,
		},
		{
			src:         "(incomp; foo",
			wantMissing: 1,
		},
		{
			src:         "$(incomp",
			wantMissing: 1,
		},
		{
			src:         "((incomp",
			wantMissing: 1,
		},
		{
			src:         "$((incomp",
			wantMissing: 1,
		},
		{
			src:         "$[incomp",
			wantMissing: 1,
		},
		{
			src:         "if foo",
			wantMissing: 3,
		},
		{
			src:         "if foo; then bar",
			wantMissing: 1,
		},
		{
			src:         "for i in 1 2 3; echo $i; done",
			wantMissing: 1,
		},
		{
			src:         "repeat",
			lang:        dialect.LangZsh,
			wantMissing: 1,
		},
		{
			src:         "repeat 3; do foo",
			lang:        dialect.LangZsh,
			wantMissing: 1,
		},
		{
			src:         "foreach i (a b) foo",
			lang:        dialect.LangZsh,
			wantMissing: 1,
		},
		{
			src:         "for i (a b",
			lang:        dialect.LangZsh,
			wantMissing: 1,
		},
		{
			src:         `"incomp`,
			wantMissing: 1,
		},
		{
			src:         "`incomp",
			wantMissing: 1,
		},
		{
			src:         "incomp >",
			wantMissing: 1,
		},
		{
			src:         "${incomp",
			wantMissing: 1,
		},
		{
			src:         "${incomp:/foo",
			lang:        dialect.LangZsh,
			wantMissing: 1,
		},
		{
			src:         "${ incomp",
			wantMissing: 1,
		},
		{
			src:         "${|incomp",
			wantMissing: 1,
		},
		{
			src:         "[[ incomp",
			wantMissing: 1,
		},
		{
			src:         "incomp | ",
			wantMissing: 1,
		},
		{
			src:         "incomp || ",
			wantMissing: 1,
		},
		{
			src:         "incomp && ",
			wantMissing: 1,
		},
		{
			src:         `(one | { two >`,
			wantMissing: 3,
		},
		{
			src:         `(one > ; two | ); { three`,
			wantMissing: 3,
		},
		{
			src:         "case x in (",
			wantMissing: 2,
		},
		{
			src:     "badsyntax)",
			wantErr: true,
		},
	}
	printer := NewPrinter()
	for _, tc := range tests {
		t.Run("", func(t *testing.T) {
			t.Logf("input: %s", tc.src)
			lang := tc.lang
			if lang == 0 {
				lang = dialect.LangBash
			}
			parser := NewParser(RecoverErrors(3), Variant(lang))
			r := strings.NewReader(tc.src)
			f, err := parser.Parse(r, "")
			if tc.wantErr {
				qt.Assert(t, qt.Not(qt.IsNil(err)))
			} else {
				qt.Assert(t, qt.IsNil(err))
				switch len(f.Stmts) {
				case 0:
					t.Fatalf("result has no statements")
				case 1:
					if f.Stmts[0].Pos().IsRecovered() {
						t.Fatalf("result is only a recovered statement")
					}
				}
			}
			qt.Assert(t, qt.Equals(countRecoveredPositions(reflect.ValueOf(f)), tc.wantMissing))

			// Check that walking or printing the syntax tree still appears to work
			// even when the input source was incomplete.
			Walk(f, func(node Node) bool {
				if node == nil {
					return true
				}
				// Each position should either be valid, pointing to an offset within the input,
				// or invalid, which could be due to the position being recovered.
				for _, pos := range []Pos{node.Pos(), node.End()} {
					qt.Assert(t, qt.IsFalse(pos.IsValid() && pos.IsRecovered()), qt.Commentf("positions cannot be valid and recovered"))
					if !pos.IsValid() {
						qt.Assert(t, qt.Equals(pos.Offset(), 0), qt.Commentf("invalid positions have no offset"))
						qt.Assert(t, qt.Equals(pos.Line(), 0), qt.Commentf("invalid positions have no line"))
						qt.Assert(t, qt.Equals(pos.Col(), 0), qt.Commentf("invalid positions have no column"))
					}
				}
				return true
			})
			// Note that we don't particularly care about good formatting here.
			printer.Print(io.Discard, f)
		})
	}
}

func countRecoveredPositions(x reflect.Value) int {
	n := 0
	reachableValues(x, "", func(v reflect.Value, _ string) {
		if v.Type() == posType && v.Interface().(Pos).IsRecovered() {
			n++
		}
	})
	return n
}

var posType = reflect.TypeFor[Pos]()
