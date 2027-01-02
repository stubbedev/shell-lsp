package syntax

import (
	"strings"
	"testing"

	"github.com/go-quicktest/qt"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestPrintVariant(t *testing.T) {
	t.Parallel()
	const (
		bash = dialect.LangBash
		mksh = dialect.LangMirBSDKorn
		ksh  = dialect.LangKsh93
		zsh  = dialect.LangZsh
	)
	minify := []PrinterOption{Minify(true)}
	for _, group := range []struct {
		name    string
		langs   []dialect.Language
		options []PrinterOption
		cases   []printCase
	}{
		{"zsh modifiers and subscripts", []dialect.Language{zsh}, minify, []printCase{
			samePrint(`${v}:h "${v}:t" ${v}:s/a/b/ ${v}:gs/a/b/ ${v}:z ${v}[1]`),
			samePrint("a <<<${v}:h"),
			samePrint("a <<E\n${v}:h\nE"),
			samePrint("((a?$v :h))"),
			samePrint("let a=1?${v}:h a=${#}-1 a=${#}*2"),
			samePrint("$v:1 $v: $v:/ $v::h"),
			samePrint("${1}0 $1a"),
		}},
		{"zsh bracket arithmetic", []dialect.Language{zsh}, minify, []printCase{{"a $[ #b ] $[ 1 + 2 ]", "a $[#b] $[1+2]"}}},
		{"no modifiers outside zsh", []dialect.Language{bash, mksh, ksh}, minify, []printCase{
			{`${v}:h "${v}:t" ${v}:s/a/b/`, `$v:h "$v:t" $v:s/a/b/`},
			{"${1}0", "$10"},
		}},
		{"letters of any script", []dialect.Language{zsh, ksh}, minify, []printCase{samePrint("${v}é ${v}ß")}},
		{"ASCII names", []dialect.Language{bash, mksh}, minify, []printCase{{"${v}é", "$vé"}}},
		{"braces expanded first", []dialect.Language{bash}, minify, []printCase{samePrint("${v}{a,b}")}},
		{"braces expanded last", []dialect.Language{zsh}, minify, []printCase{{"${v}{a,b}", "$v{a,b}"}}},
		{"unsplit arguments", []dialect.Language{bash}, minify, []printCase{samePrint("${*}$ $*a")}},
		{"argument count as a prefix", []dialect.Language{zsh}, minify, []printCase{
			{"(($# - 1))", "(($# -1))"},
			{"(($# ? 1 : 2))", "(($# ?1:2))"},
			{"(($# + 1))", "(($#+1))"},
		}},
		{"argument count", []dialect.Language{bash, mksh, ksh}, minify, []printCase{
			{"(($# - 1))", "(($#-1))"},
			{"(($# ? 1 : 2))", "(($#?1:2))"},
		}},
		{"zsh slices", []dialect.Language{zsh}, nil, []printCase{
			{"${v: x} ${v: x:y} ${v:1: x} ${v: 1}", "${v: x} ${v: x:y} ${v:1: x} ${v:1}"},
		}},
		{"slices", []dialect.Language{bash, mksh, ksh}, nil, []printCase{{"${v: x} ${v:1: x}", "${v:x} ${v:1:x}"}}},
		{"signs", []dialect.Language{bash, mksh, ksh, zsh}, minify, []printCase{
			{"((- -a + + +b))", "((- -a+ + +b))"},
			{"((a - -b, a + ++b, a - +b))", "((a- -b,a+ ++b,a-+b))"},
			{"((- --a, -(-a), - ~a))", "((- --a,-(-a),-~a))"},
		}},
		{"slices by a changed variable", []dialect.Language{bash, mksh, ksh, zsh}, nil, []printCase{
			samePrint("${v: ++b} ${v: --b} ${v: -b}"),
		}},
		{"ksh93 empty commands", []dialect.Language{ksh}, nil, []printCase{
			{"{ ; }", "{; }"},
			{"( ; )", "(;)"},
			{"f() { ; }", "f() {; }"},
			{"while a; do ; done", "while a; do; done"},
			{"if a; then ; else ; fi", "if a; then; else; fi"},
			{"{ # a\n; }", "{ # a\n\t;\n}"},
			{"{ a; ; }", "{ a; }"},
		}},
		{"minified ksh93 empty commands", []dialect.Language{ksh}, minify, []printCase{
			{"{ ; }", "{;}"},
			{"( ; )", "(;)"},
			{"while a; do ; done", "while a;do;done"},
		}},
		{"zsh empty commands", []dialect.Language{zsh}, nil, []printCase{
			{"{ ; }", "{ }"},
			{"while a; do ; done", "while a; do; done"},
		}},
		{"mksh empty bodies", []dialect.Language{mksh}, nil, []printCase{
			samePrint("while a; do done"),
			samePrint("for i in; do done"),
		}},
		{"empty funsubs", []dialect.Language{bash, mksh}, minify, []printCase{samePrint("a=${ }")}},
	} {
		for _, lang := range group.langs {
			t.Run(group.name+"/"+lang.String(), func(t *testing.T) {
				parser := NewParser(Variant(lang), KeepComments)
				printer := NewPrinter(append([]PrinterOption{PrinterVariant(lang)}, group.options...)...)
				for _, tc := range group.cases {
					printTest(t, parser, printer, tc.in, tc.want)
				}
			})
		}
	}
}

func TestKshTakesOneLoneSemicolon(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{"{ ; }", true},
		{"{ ;\n; }", true},
		{"{ a; ; }", true},
		{"{ ; ; }", false},
		{"if ; then a; fi", false},
		{"a=$( ; )", false},
		{"a=$( { ; } )", true},
		{"a=${ ; }", false},
	} {
		_, err := NewParser(Variant(dialect.LangKsh93)).Parse(strings.NewReader(tc.in))
		qt.Check(t, qt.Equals(err == nil, tc.ok), qt.Commentf("%q: %v", tc.in, err))
	}
}

func TestEmptyCommandPosition(t *testing.T) {
	t.Parallel()
	file, err := NewParser(Variant(dialect.LangKsh93)).Parse(strings.NewReader("{ ; }"))
	qt.Assert(t, qt.IsNil(err))
	stmts := file.Stmts[0].Cmd.(*Block).Stmts
	qt.Assert(t, qt.HasLen(stmts, 1))
	qt.Check(t, qt.IsTrue(stmts[0].Empty()))
	qt.Check(t, qt.Equals(stmts[0].Pos().Offset(), 2))
	qt.Check(t, qt.Equals(stmts[0].End().Offset(), 3))
}

func TestZshReadsNumericRangesAtTheEndOfTheReadBuffer(t *testing.T) {
	t.Parallel()
	parser := NewParser(Variant(dialect.LangZsh))
	printer := NewPrinter()
	for pad := bufSize - 8; pad <= bufSize; pad++ {
		printTest(t, parser, printer, "a"+strings.Repeat(" ", pad)+"<10-20>", "a <10-20>")
	}
}

func TestMinifyKeepsTheSplitOfZshCasePatterns(t *testing.T) {
	t.Parallel()
	parser := NewParser(Variant(dialect.LangZsh))
	minifier := NewPrinter(PrinterVariant(dialect.LangZsh), Minify(true))
	for _, in := range []string{
		"case a in (#i)*.zip) b ;; esac",
		"case a in ((#i)*.zip) b ;; esac",
		"case a in (a|b)c | d) b ;; esac",
		"case a in d | (a|b)c$e(f)) b ;; esac",
	} {
		before, err := parser.Parse(strings.NewReader(in))
		qt.Assert(t, qt.IsNil(err))
		minified, err := strPrint(minifier, before)
		qt.Assert(t, qt.IsNil(err))
		after, err := parser.Parse(strings.NewReader(minified))
		qt.Assert(t, qt.IsNil(err))
		patterns := func(f *File) (values []string) {
			for _, word := range f.Stmts[0].Cmd.(*CaseClause).Items[0].Patterns {
				for _, part := range word.Parts {
					value, err := strPrint(minifier, part)
					qt.Assert(t, qt.IsNil(err))
					values = append(values, value)
				}
			}
			return values
		}
		qt.Check(t, qt.DeepEquals(patterns(after), patterns(before)), qt.Commentf("%q", minified))
	}
}
