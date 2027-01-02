// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func lit(s string) *Lit { return &Lit{Value: s} }
func lits(strs ...string) []*Lit {
	l := make([]*Lit, 0, len(strs))
	for _, s := range strs {
		l = append(l, lit(s))
	}
	return l
}
func word(ps ...WordPart) *Word       { return &Word{Parts: ps} }
func litWord(s string) *Word          { return word(lit(s)) }
func parts(ps ...WordPart) []WordPart { return ps }
func litWords(strs ...string) []*Word {
	l := make([]*Word, 0, len(strs))
	for _, s := range strs {
		l = append(l, litWord(s))
	}
	return l
}

func litAssigns(pairs ...string) []*Assign {
	l := make([]*Assign, len(pairs))
	for i, pair := range pairs {
		name, val, ok := strings.Cut(pair, "=")
		if !ok {
			l[i] = &Assign{Naked: true, Name: lit(name)}
		} else if val == "" {
			l[i] = &Assign{Name: lit(name)}
		} else {
			l[i] = &Assign{Name: lit(name), Value: litWord(val)}
		}
	}
	return l
}

func call(words ...*Word) *CallExpr    { return &CallExpr{Args: words} }
func litCall(strs ...string) *CallExpr { return call(litWords(strs...)...) }

func stmt(cmd Command) *Stmt { return &Stmt{Cmd: cmd} }
func stmts(cmds ...Command) []*Stmt {
	l := make([]*Stmt, len(cmds))
	for i, cmd := range cmds {
		l[i] = stmt(cmd)
	}
	return l
}

func litStmt(strs ...string) *Stmt { return stmt(litCall(strs...)) }
func litStmts(strs ...string) []*Stmt {
	l := make([]*Stmt, len(strs))
	for i, s := range strs {
		l[i] = litStmt(s)
	}
	return l
}

func sglQuoted(s string) *SglQuoted        { return &SglQuoted{Value: s} }
func sglDQuoted(s string) *SglQuoted       { return &SglQuoted{Dollar: true, Value: s} }
func dblQuoted(ps ...WordPart) *DblQuoted  { return &DblQuoted{Parts: ps} }
func dblDQuoted(ps ...WordPart) *DblQuoted { return &DblQuoted{Dollar: true, Parts: ps} }
func block(sts ...*Stmt) *Block            { return &Block{Stmts: sts} }
func subshell(sts ...*Stmt) *Subshell      { return &Subshell{Stmts: sts} }
func arithmExp(e ArithmExpr) *ArithmExp    { return &ArithmExp{X: e} }
func arithmExpBr(e ArithmExpr) *ArithmExp  { return &ArithmExp{Bracket: true, X: e} }
func arithmCmd(e ArithmExpr) *ArithmCmd    { return &ArithmCmd{X: e} }
func parenArit(e ArithmExpr) *ParenArithm  { return &ParenArithm{X: e} }
func parenTest(e TestExpr) *ParenTest      { return &ParenTest{X: e} }

func cmdSubst(sts ...*Stmt) *CmdSubst { return &CmdSubst{Stmts: sts} }
func litParamExp(s string) *ParamExp {
	return &ParamExp{Short: true, Param: lit(s)}
}

func letClause(exps ...ArithmExpr) *LetClause {
	return &LetClause{Exprs: exps}
}

func arrValues(words ...*Word) *ArrayExpr {
	ae := &ArrayExpr{}
	for _, w := range words {
		ae.Elems = append(ae.Elems, &ArrayElem{Value: w})
	}
	return ae
}

func fullProg(v any) *File {
	f := &File{}
	switch v := v.(type) {
	case *File:
		return v
	case []*Stmt:
		f.Stmts = v
		return f
	case *Stmt:
		f.Stmts = append(f.Stmts, v)
		return f
	case []Command:
		for _, cmd := range v {
			f.Stmts = append(f.Stmts, stmt(cmd))
		}
		return f
	case *Word:
		return fullProg(call(v))
	case WordPart:
		return fullProg(word(v))
	case Command:
		return fullProg(stmt(v))
	case nil:
	default:
		panic(reflect.TypeOf(v))
	}
	return nil
}

type fileTestCase struct {
	inputs []string // input sources; the first is the canonical formatting

	// printedAs is the canonical formatting when it differs from inputs[0],
	// such as a lone trailing backslash being escaped by the printer.
	printedAs string

	// Each language in [langVariants] has an entry:
	// - nil:    nothing to test
	// - *File:  parse as the given syntax tree
	// - string: parse error with the given string, substituting LANG
	byLangIndex [langVariantsCount]any

	// The real shells where testing the input succeeds or fails in the opposite way.
	flipConfirmSet dialect.Language

	// A real shell which cannot be confirmed with on this input, and why.
	shellBug shellBug

	// The languages with an explicit entry in byLangIndex.
	langsSet dialect.Language
}

func flipConfirm2(langSet dialect.Language) func(*fileTestCase) {
	return func(c *fileTestCase) { c.flipConfirmSet = langSet }
}

func shellBugConfirm2(langSet dialect.Language, reason string) func(*fileTestCase) {
	return func(c *fileTestCase) { c.shellBug = shellBug{langSet, reason} }
}

func (c *fileTestCase) setForLangs(val any, langSets ...dialect.Language) {
	// The parameter is a slice to allow omitting the argument.
	switch len(langSets) {
	case 0:
		// The ksh93 dialect is not yet conformant with ksh 93u+m, so its
		// expectations are spelled out per case rather than inherited.
		c.langsSet = dialect.LangAll &^ dialect.LangKsh93
		for i := range c.byLangIndex {
			c.byLangIndex[i] = val
		}
		return
	case 1:
		langs := withPOSIXReading(langSets[0])
		c.langsSet |= langs
		for lang := range langs.Members() {
			c.byLangIndex[langIndex(lang)] = val
		}
	default:
		panic("use a LangVariant bitset")
	}
}

func fileTest(in []string, opts ...func(*fileTestCase)) fileTestCase {
	c := fileTestCase{inputs: in}
	for _, o := range opts {
		o(&c)
	}
	return c
}

func printsAs(s string) func(*fileTestCase) {
	return func(c *fileTestCase) { c.printedAs = s }
}

func langSkip(langSets ...dialect.Language) func(*fileTestCase) {
	return func(c *fileTestCase) { c.setForLangs(nil, langSets...) }
}

func langFile(wantNode any, langSets ...dialect.Language) func(*fileTestCase) {
	return func(c *fileTestCase) {
		c.setForLangs(fullProg(wantNode), langSets...)
	}
}

func langErr2(wantErr string, langSets ...dialect.Language) func(*fileTestCase) {
	return func(c *fileTestCase) { c.setForLangs(wantErr, langSets...) }
}

var fileTests = []fileTestCase{
	fileTest(
		[]string{"", " ", "\t", "\n \n", "\r \r\n"},
		langFile(&File{}),
	),
	fileTest(
		[]string{"", "# foo", "# foo ( bar", "# foo'bar"},
		langFile(&File{}),
	),
	fileTest(
		[]string{"foo", "foo ", " foo", "foo # bar"},
		langFile(litWord("foo")),
	),
	fileTest(
		// A backslash does not continue a comment onto the next line.
		[]string{"foo #\\\nbar", "foo #\\\r\nbar"},
		langFile(litStmts("foo", "bar")),
	),
	fileTest(
		[]string{`\`},
		printsAs(`\\`),
		langFile(litWord(`\`)),
	),
	fileTest(
		[]string{`foo\`, "f\\\noo\\"},
		printsAs(`foo\\`),
		langFile(litWord(`foo\`)),
	),
	fileTest(
		[]string{`foo\\`},
		langFile(litWord(`foo\\`)),
	),
	fileTest(
		[]string{`foo\\\`},
		printsAs(`foo\\\\`),
		langFile(litWord(`foo\\\`)),
	),
	fileTest(
		[]string{`foo\a`, "f\\\noo\\a"},
		langFile(litWord(`foo\a`)),
	),
	fileTest(
		[]string{
			"foo\nbar",
			"foo; bar;",
			"foo;bar;",
			"\nfoo\nbar\n",
			"foo\r\nbar\r\n",
		},
		langFile(litStmts("foo", "bar")),
	),
	fileTest(
		[]string{"foo a b", " foo  a  b ", "foo \\\n a b", "foo \\\r\n a b", "foo\\\n a\\\n\\\n b", "foo\\\r\n a b"},
		langFile(litCall("foo", "a", "b")),
	),
	fileTest(
		[]string{"foobar", "foo\\\nbar", "foo\\\nba\\\nr"},
		langFile(litWord("foobar")),
	),
	fileTest(
		[]string{"foo", "foo \\\n", "foo \\\r\n", "foo\\\n", "foo\\\r\n"},
		langFile(litWord("foo")),
	),
	fileTest(
		[]string{"foo'bar'"},
		langFile(word(lit("foo"), sglQuoted("bar"))),
	),
	fileTest(
		[]string{"(foo)", "(foo;)", "(\nfoo\n)"},
		langFile(subshell(litStmt("foo"))),
	),
	fileTest(
		[]string{"(\n\tfoo\n\tbar\n)", "(foo; bar)"},
		langFile(subshell(litStmt("foo"), litStmt("bar"))),
	),
	fileTest(
		[]string{"{ foo; }", "{\nfoo\n}"},
		langFile(block(litStmt("foo"))),
	),
	fileTest(
		[]string{
			"{ if a; then b; fi; }",
			"{ if a; then b; fi }",
		},
		langFile(block(stmt(&IfClause{
			Cond: litStmts("a"),
			Then: litStmts("b"),
		}))),
	),
	fileTest(
		[]string{
			"if a; then b; fi",
			"if a\nthen\nb\nfi",
			"if a;\nthen\nb\nfi",
			"if a \nthen\nb\nfi",
			"if\x00 a; th\x00en b; \x00fi",
		},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: litStmts("b"),
		}),
	),
	fileTest(
		[]string{
			"if a; then b; else c; fi",
			"if a\nthen b\nelse\nc\nfi",
		},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: litStmts("b"),
			Else: &IfClause{
				Then: litStmts("c"),
			},
		}),
	),
	fileTest(
		[]string{"else"},
		langErr2("1:1: `else` can only be used in an `if`"),
	),
	fileTest(
		[]string{
			"if a; then a; elif b; then b; else c; fi",
		},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: litStmts("a"),
			Else: &IfClause{
				Cond: litStmts("b"),
				Then: litStmts("b"),
				Else: &IfClause{
					Then: litStmts("c"),
				},
			},
		}),
	),
	fileTest(
		[]string{
			"if a; then a; elif b; then b; elif c; then c; else d; fi",
			"if a\nthen a\nelif b\nthen b\nelif c\nthen c\nelse\nd\nfi",
		},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: litStmts("a"),
			Else: &IfClause{
				Cond: litStmts("b"),
				Then: litStmts("b"),
				Else: &IfClause{
					Cond: litStmts("c"),
					Then: litStmts("c"),
					Else: &IfClause{
						Then: litStmts("d"),
					},
				},
			},
		}),
	),
	fileTest(
		[]string{
			"if\n\ta1\n\ta2 foo\n\ta3 bar\nthen b; fi",
			"if a1; a2 foo; a3 bar; then b; fi",
		},
		langFile(&IfClause{
			Cond: []*Stmt{
				litStmt("a1"),
				litStmt("a2", "foo"),
				litStmt("a3", "bar"),
			},

			Then: litStmts("b"),
		}),
	),
	fileTest(
		[]string{`((a == 2))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Eql,
			X:  litWord("a"),
			Y:  litWord("2"),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(subshell(stmt(subshell(litStmt("a", "==", "2")))), dialect.LangPOSIX),
	),
	fileTest(
		[]string{"if (($# > 2)); then b; fi"},
		langFile(&IfClause{
			Cond: stmts(arithmCmd(&BinaryArithm{
				Op: Gtr,
				X:  word(litParamExp("#")),
				Y:  litWord("2"),
			})),
			Then: litStmts("b"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"(($(date -u) > DATE))",
			"((`date -u` > DATE))",
		},
		langFile(arithmCmd(&BinaryArithm{
			Op: Gtr,
			X:  word(cmdSubst(litStmt("date", "-u"))),
			Y:  litWord("DATE"),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{": $((0x$foo == 10))"},
		langFile(call(
			litWord(":"),
			word(arithmExp(&BinaryArithm{
				Op: Eql,
				X:  word(lit("0x"), litParamExp("foo")),
				Y:  litWord("10"),
			})),
		)),
	),
	fileTest(
		[]string{"((# 1 + 2))", "(( # 1 + 2 ))"},
		langFile(&ArithmCmd{
			X: &BinaryArithm{
				Op: Add,
				X:  litWord("1"),
				Y:  litWord("2"),
			},
			Unsigned: true,
		}, dialect.LangMirBSDKorn),
		langErr2("1:1: unsigned expressions are a mksh feature; tried parsing as LANG", dialect.LangBash),
		langErr2("1:1: unsigned expressions are a mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	fileTest(
		[]string{"$((# 1 + 2))", "$(( # 1 + 2 ))"},
		langFile(&ArithmExp{
			X: &BinaryArithm{
				Op: Add,
				X:  litWord("1"),
				Y:  litWord("2"),
			},
			Unsigned: true,
		}, dialect.LangMirBSDKorn),
		langErr2("1:1: unsigned expressions are a mksh feature; tried parsing as LANG", dialect.LangBash),
		langErr2("1:1: unsigned expressions are a mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	fileTest(
		[]string{"((3#20))"},
		langFile(arithmCmd(litWord("3#20")), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"$(([#16] a + 1))", "$(( [#16]a+1 ))"},
		langFile(arithmExp(&FlagsArithm{
			Brackets: true,
			Flags:    lit("#16"),
			X:        &BinaryArithm{Op: Add, X: litWord("a"), Y: litWord("1")},
		}), dialect.LangZsh),
		printsAs("$(([#16] a + 1))"),
	),
	fileTest(
		[]string{"${a[(#)16]}"},
		langFile(&ParamExp{
			Param: lit("a"),
			Index: litWord("(#)16"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${#a[(#)16]}"},
		langFile(&ParamExp{
			Length: true,
			Param:  lit("a"),
			Index:  litWord("(#)16"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"((1.2 > 0.3))"},
		langFile(arithmCmd(&BinaryArithm{
			Op: Gtr,
			X:  litWord("1.2"),
			Y:  litWord("0.3"),
		}), dialect.LangZsh|dialect.LangKsh93),
		langErr2("1:4: floating point arithmetic is a zsh/ksh93 feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"$((abs(-5)))"},
		langFile(arithmExp(&CallArithm{
			Name: lit("abs"),
			Args: []ArithmExpr{&UnaryArithm{Op: Minus, X: litWord("5")}},
		}), dialect.LangZsh),
		langErr2("1:7: math function calls are a zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"$((atan(1.0, x) * 4))", "$(( atan( 1.0 ,x )*4 ))", "$((atan(\n1.0,\nx\n)*4))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Mul,
			X: &CallArithm{
				Name: lit("atan"),
				Args: []ArithmExpr{litWord("1.0"), litWord("x")},
			},
			Y: litWord("4"),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{"((f()))", "(( f( ) ))"},
		langFile(arithmCmd(&CallArithm{Name: lit("f")}), dialect.LangZsh),
	),
	fileTest(
		[]string{"$((f(a = g(1), (b, c))))"},
		langFile(arithmExp(&CallArithm{
			Name: lit("f"),
			Args: []ArithmExpr{
				&BinaryArithm{
					Op: Assgn,
					X:  litWord("a"),
					Y: &CallArithm{
						Name: lit("g"),
						Args: []ArithmExpr{litWord("1")},
					},
				},
				parenArit(&BinaryArithm{
					Op: Comma,
					X:  litWord("b"),
					Y:  litWord("c"),
				}),
			},
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{"${a[abs(-2)]}"},
		langFile(&ParamExp{
			Param: lit("a"),
			Index: litWord("abs(-2)"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"while a; do b; done",
			"wh\\\nile a; do b; done",
			"wh\\\r\nile a; do b; done",
			"while a\ndo\nb\ndone",
			"while a;\ndo\nb\ndone",
		},
		langFile(&WhileClause{
			Cond: litStmts("a"),
			Do:   litStmts("b"),
		}),
	),
	fileTest(
		[]string{"while { a; }; do b; done", "while { a; } do b; done"},
		langFile(&WhileClause{
			Cond: stmts(block(litStmt("a"))),
			Do:   litStmts("b"),
		}),
	),
	fileTest(
		[]string{"while (a); do b; done", "while (a) do b; done"},
		langFile(&WhileClause{
			Cond: stmts(subshell(litStmt("a"))),
			Do:   litStmts("b"),
		}),
	),
	fileTest(
		[]string{"while ((1 > 2)); do b; done"},
		langFile(&WhileClause{
			Cond: stmts(arithmCmd(&BinaryArithm{
				Op: Gtr,
				X:  litWord("1"),
				Y:  litWord("2"),
			})),
			Do: litStmts("b"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"until a; do b; done", "until a\ndo\nb\ndone"},
		langFile(&WhileClause{
			Until: true,
			Cond:  litStmts("a"),
			Do:    litStmts("b"),
		}),
	),
	fileTest(
		[]string{
			"for i; do foo; done",
			"for i do foo; done",
			"for i\ndo foo\ndone",
			"for i;\ndo foo\ndone",
			"for i in; do foo; done",
		},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i")},
			Do:   litStmts("foo"),
		}),
	),
	fileTest(
		[]string{
			"for i in 1 2 3; do echo $i; done",
			"for i in 1 2 3\ndo echo $i\ndone",
			"for i in 1 2 3;\ndo echo $i\ndone",
			"for i in 1 2 3 #foo\ndo echo $i\ndone",
		},
		langFile(&ForClause{
			Loop: &WordIter{
				Name:  lit("i"),
				Items: litWords("1", "2", "3"),
			},
			Do: stmts(call(
				litWord("echo"),
				word(litParamExp("i")),
			)),
		}),
	),
	fileTest(
		[]string{
			"for i in \\\n\t1 2 3; do #foo\n\techo $i\ndone",
			"for i #foo\n\tin 1 2 3; do\n\techo $i\ndone",
		},
		langFile(&ForClause{
			Loop: &WordIter{
				Name:  lit("i"),
				Items: litWords("1", "2", "3"),
			},
			Do: stmts(call(
				litWord("echo"),
				word(litParamExp("i")),
			)),
		}),
	),
	fileTest(
		[]string{
			"for i; do foo; done",
			"for i; { foo; }",
		},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i")},
			Do:   litStmts("foo"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"for i in 1 2 3; do echo $i; done",
			"for i in 1 2 3; { echo $i; }",
		},
		langFile(&ForClause{
			Loop: &WordIter{
				Name:  lit("i"),
				Items: litWords("1", "2", "3"),
			},
			Do: stmts(call(
				litWord("echo"),
				word(litParamExp("i")),
			)),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"for a b c; do foo; done",
			"for a b c do foo; done",
			"for a b c\ndo foo\ndone",
			"for a b c in; do foo; done",
		},
		langFile(&ForClause{
			Loop: &WordIter{Names: lits("a", "b", "c")},
			Do:   litStmts("foo"),
		}, dialect.LangZsh),
		langErr2("1:1: multi-name for loops are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		// A zsh loop name need not be a valid variable name, as zsh
		// assigns the words to positional parameters.
		[]string{`for 1 2 in "${(@0)tmp}"; do print -r -- $1 $2; done`},
		langFile(&ForClause{
			Loop: &WordIter{
				Names: lits("1", "2"),
				Items: []*Word{word(dblQuoted(&ParamExp{
					Extras: &ParamExtras{Flags: lit("@0")},
					Param:  lit("tmp"),
				}))},
			},
			Do: stmts(call(
				litWord("print"),
				litWord("-r"),
				litWord("--"),
				word(litParamExp("1")),
				word(litParamExp("2")),
			)),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"for 1 2 3; do print $1; done"},
		langFile(&ForClause{
			Loop: &WordIter{Names: lits("1", "2", "3")},
			Do: stmts(call(
				litWord("print"),
				word(litParamExp("1")),
			)),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"for a b in 1 2 3; do echo $a $b; done",
			"for a b #foo\n\tin 1 2 3\ndo echo $a $b\ndone",
		},
		langFile(&ForClause{
			Loop: &WordIter{
				Names: lits("a", "b"),
				Items: litWords("1", "2", "3"),
			},
			Do: stmts(call(
				litWord("echo"),
				word(litParamExp("a")),
				word(litParamExp("b")),
			)),
		}, dialect.LangZsh),
		langErr2("1:1: multi-name for loops are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"for a b \\\n\tc in x; do foo; done"},
		langFile(&ForClause{
			Loop: &WordIter{
				Names: lits("a", "b", "c"),
				Items: litWords("x"),
			},
			Do: litStmts("foo"),
		}, dialect.LangZsh),
		langErr2("1:1: multi-name for loops are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{
			"for i (a b); do foo; done",
			"for i (a b) do foo; done",
			"for i (a\nb); do foo; done",
			"for i (a;b); do foo; done",
			"for i (a b) { foo }",
			"for i (a b) foo",
			"foreach i (a b) foo; end",
			"foreach i (a b); do foo; done",
		},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i"), Items: litWords("a", "b")},
			Do:   litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"for i in a b; do foo; done",
			"for i in a b; foo",
			"for i in a b\nfoo",
			"foreach i in a b; foo; end",
		},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i"), Items: litWords("a", "b")},
			Do:   litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"for i; do bar; done",
			"for i\nbar",
			"for i { bar }",
			"foreach i; bar; end",
		},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i")},
			Do:   litStmts("bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"for a b (1 2 3 4); do foo; done", "for a b (1 2 3 4) foo"},
		langFile(&ForClause{
			Loop: &WordIter{Names: lits("a", "b"), Items: litWords("1", "2", "3", "4")},
			Do:   litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"for i ( ); do foo; done", "for i ( ) foo"},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i")},
			Do:   litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		// Like zsh, `()` starts an anonymous function as the body.
		[]string{"for i; do () foo; done", "for i () foo"},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i")},
			Do:   stmts(&FuncDecl{Parens: true, Body: litStmt("foo")}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"for i (a); do foo | bar; done", "for i (a) foo | bar"},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i"), Items: litWords("a")},
			Do: stmts(&BinaryCmd{
				Op: Pipe,
				X:  litStmt("foo"),
				Y:  litStmt("bar"),
			}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"for i (a); do foo; done &\nbar", "for i (a) foo & bar"},
		langFile([]*Stmt{
			{
				Cmd: &ForClause{
					Loop: &WordIter{Name: lit("i"), Items: litWords("a")},
					Do:   litStmts("foo"),
				},
				Background: true,
			},
			litStmt("bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"for i (a); do; done", "for i (a)", "foreach i (a) end"},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i"), Items: litWords("a")},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"for i (a); do; done && foo", "for i (a) && foo"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: stmt(&ForClause{
				Loop: &WordIter{Name: lit("i"), Items: litWords("a")},
			}),
			Y: litStmt("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"{ for i (a); do; done; }", "{ for i (a) }"},
		langFile(block(stmt(&ForClause{
			Loop: &WordIter{Name: lit("i"), Items: litWords("a")},
		})), dialect.LangZsh),
	),
	fileTest(
		[]string{"for i (a); do for j (b); do foo; done; done", "for i (a) for j (b) foo"},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i"), Items: litWords("a")},
			Do: stmts(&ForClause{
				Loop: &WordIter{Name: lit("j"), Items: litWords("b")},
				Do:   litStmts("foo"),
			}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"for ((i = 0; ; )); do foo; done", "for ((i = 0;;)) foo", "for ((i = 0;;)) { foo }"},
		langFile(&ForClause{
			Loop: &CStyleLoop{
				Init: &BinaryArithm{
					Op: Assgn,
					X:  litWord("i"),
					Y:  litWord("0"),
				},
			},
			Do: litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"while ((x)); do foo; done", "while ((x)) do foo; done", "while ((x)) { foo }", "while ((x)) foo"},
		langFile(&WhileClause{
			Cond: stmts(arithmCmd(litWord("x"))),
			Do:   litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"until [[ x ]]; do foo; done", "until [[ x ]] { foo }", "until [[ x ]] foo"},
		langFile(&WhileClause{
			Until: true,
			Cond:  stmts(&TestClause{X: litWord("x")}),
			Do:    litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"while (a); do b; done", "while (a) { b }", "while (a) b"},
		langFile(&WhileClause{
			Cond: stmts(subshell(litStmt("a"))),
			Do:   litStmts("b"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"while { a; }; do b; done", "while { a } b"},
		langFile(&WhileClause{
			Cond: stmts(block(litStmt("a"))),
			Do:   litStmts("b"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"while a && (b); do c; done", "while a && (b) c"},
		langFile(&WhileClause{
			Cond: stmts(&BinaryCmd{
				Op: AndStmt,
				X:  litStmt("a"),
				Y:  stmt(subshell(litStmt("b"))),
			}),
			Do: litStmts("c"),
		}, dialect.LangZsh),
	),
	fileTest(
		// A separator continues the condition, so a block after it is part of it.
		[]string{"while (a); { b; }; do; done", "while (a); { b }"},
		langFile(&WhileClause{
			Cond: stmts(subshell(litStmt("a")), block(litStmt("b"))),
		}, dialect.LangZsh),
		printsAs("while\n\t(a)\n\t{ b; }\ndo; done"),
	),
	fileTest(
		[]string{"while (a); do; done", "while (a)"},
		langFile(&WhileClause{
			Cond: stmts(subshell(litStmt("a"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"if [[ a ]] { foo }\n", "if [[ a ]] {\n\tfoo\n}\n"},
		langFile(&IfClause{
			Cond: stmts(&TestClause{X: litWord("a")}),
			Then: litStmts("foo"),
		}, dialect.LangZsh),
		printsAs("if [[ a ]]; then foo; fi"),
	),
	fileTest(
		[]string{"if ((a)) foo && bar"},
		langFile(&IfClause{
			Cond: stmts(arithmCmd(litWord("a"))),
			Then: stmts(&BinaryCmd{
				Op: AndStmt,
				X:  litStmt("foo"),
				Y:  litStmt("bar"),
			}),
		}, dialect.LangZsh),
		printsAs("if ((a)); then foo && bar; fi"),
	),
	fileTest(
		[]string{"if [[ a ]] foo elif bar"},
		langFile(&IfClause{
			Cond: stmts(&TestClause{X: litWord("a")}),
			Then: stmts(litCall("foo", "elif", "bar")),
		}, dialect.LangZsh),
		printsAs("if [[ a ]]; then foo elif bar; fi"),
	),
	fileTest(
		[]string{
			"if [[ a ]] { foo } elif [[ b ]] { bar } else { baz }\n",
			"if [[ a ]] {\n\tfoo\n} elif [[ b ]] {\n\tbar\n} else {\n\tbaz\n}\n",
		},
		langFile(&IfClause{
			Cond: stmts(&TestClause{X: litWord("a")}),
			Then: litStmts("foo"),
			Else: &IfClause{
				Cond: stmts(&TestClause{X: litWord("b")}),
				Then: litStmts("bar"),
				Else: &IfClause{Then: litStmts("baz")},
			},
		}, dialect.LangZsh),
		printsAs("if [[ a ]]; then foo; elif [[ b ]]; then bar; else baz; fi"),
	),
	fileTest(
		[]string{"if [[ a ]] { foo } elif [[ b ]] bar"},
		langFile(&IfClause{
			Cond: stmts(&TestClause{X: litWord("a")}),
			Then: litStmts("foo"),
			Else: &IfClause{
				Cond: stmts(&TestClause{X: litWord("b")}),
				Then: litStmts("bar"),
			},
		}, dialect.LangZsh),
		printsAs("if [[ a ]]; then foo; elif [[ b ]]; then bar; fi"),
	),
	fileTest(
		[]string{"if [[ a ]] { foo } else bar; fi"},
		langFile(&IfClause{
			Cond: stmts(&TestClause{X: litWord("a")}),
			Then: litStmts("foo"),
			Else: &IfClause{Then: litStmts("bar")},
		}, dialect.LangZsh),
		printsAs("if [[ a ]]; then foo; else bar; fi"),
	),
	fileTest(
		[]string{"if a; then foo; elif [[ b ]] { bar }\n"},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: litStmts("foo"),
			Else: &IfClause{
				Cond: stmts(&TestClause{X: litWord("b")}),
				Then: litStmts("bar"),
			},
		}, dialect.LangZsh),
		printsAs("if a; then foo; elif [[ b ]]; then bar; fi"),
	),
	fileTest(
		[]string{
			"if ((a)){foo} elif ((b)){bar;} else {baz}",
			"if ((a)){foo;} elif ((b)){ bar } else { baz }",
			"if ((a)) {foo} elif ((b)) {bar} else\n{baz}",
			"if ((a)) {foo} elif ((b)) {bar} else; { baz; }",
		},
		langFile(&IfClause{
			Cond: stmts(arithmCmd(litWord("a"))),
			Then: litStmts("foo"),
			Else: &IfClause{
				Cond: stmts(arithmCmd(litWord("b"))),
				Then: litStmts("bar"),
				Else: &IfClause{Then: litStmts("baz")},
			},
		}, dialect.LangZsh),
		printsAs("if ((a)); then foo; elif ((b)); then bar; else baz; fi"),
	),
	fileTest(
		[]string{"{ if ((a)) {$b}; if ((c)) {} fi; }"},
		langFile(block(
			stmt(&IfClause{Cond: stmts(arithmCmd(litWord("a"))), Then: stmts(call(word(litParamExp("b"))))}),
			stmt(&IfClause{Cond: stmts(arithmCmd(litWord("c")))}),
		), dialect.LangZsh),
		printsAs("{\n\tif ((a)); then $b; fi\n\tif ((c)); then; fi\n}"),
	),
	fileTest(
		[]string{"if a; then foo; else { bar; } fi"},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: litStmts("foo"),
			Else: &IfClause{Then: stmts(block(litStmt("bar")))},
		}, dialect.LangZsh),
		printsAs("if a; then foo; else { bar; }; fi"),
	),
	fileTest(
		[]string{"select i (a b); do foo; done", "select i (a b) foo", "select i in a b; foo"},
		langFile(&ForClause{
			Select: true,
			Loop:   &WordIter{Name: lit("i"), Items: litWords("a", "b")},
			Do:     litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		// Only a reserved word with zsh.
		[]string{"foreach i x"},
		langFile(litCall("foreach", "i", "x")),
		langSkip(dialect.LangZsh),
	),
	fileTest(
		[]string{
			"repeat 3; do foo; done",
			"repeat 3 do foo; done",
			"repeat 3\ndo foo\ndone",
			"repeat 3;\ndo foo\ndone",
			"repeat 3 #c\ndo foo\ndone",
			"repeat 3 { foo; }",
			"repeat 3 { foo }",
			"repeat 3; { foo; }",
			"repeat 3\n{ foo; }",
			"repeat 3 ; ;\n;do foo; done",
			"repeat 3 foo",
			"repeat 3; foo",
			"repeat 3\nfoo",
		},
		langFile(&RepeatClause{
			Count: litWord("3"),
			Do:    litStmts("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3; do foo && bar | baz; done", "repeat 3 foo && bar | baz"},
		langFile(&RepeatClause{
			Count: litWord("3"),
			Do: stmts(&BinaryCmd{
				Op: AndStmt,
				X:  litStmt("foo"),
				Y: stmt(&BinaryCmd{
					Op: Pipe,
					X:  litStmt("bar"),
					Y:  litStmt("baz"),
				}),
			}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3; do foo; done &\nbar", "repeat 3 foo &\nbar", "repeat 3 foo & bar"},
		langFile([]*Stmt{
			{
				Cmd:        &RepeatClause{Count: litWord("3"), Do: litStmts("foo")},
				Background: true,
			},
			litStmt("bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3; do repeat 2; do foo; done; done", "repeat 3 repeat 2 foo"},
		langFile(&RepeatClause{
			Count: litWord("3"),
			Do: stmts(&RepeatClause{
				Count: litWord("2"),
				Do:    litStmts("foo"),
			}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"repeat $((n + 1)); do\n\tfoo\n\tbar\ndone",
			"repeat $((n+1)) {\nfoo\nbar\n}",
		},
		langFile(&RepeatClause{
			Count: word(arithmExp(&BinaryArithm{
				Op: Add,
				X:  litWord("n"),
				Y:  litWord("1"),
			})),
			Do: litStmts("foo", "bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat \"$(\n\tfoo\n)\"\ndo\n\tbar\ndone", "repeat \"$(foo)\"; do bar; done"},
		langFile(&RepeatClause{
			Count: word(dblQuoted(cmdSubst(litStmt("foo")))),
			Do:    litStmts("bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3; do; done", "repeat 3 { }", "repeat 3 do\ndone", "repeat 3", "repeat 3;"},
		langFile(&RepeatClause{Count: litWord("3")}, dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3; do; done && foo", "repeat 3 && foo"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X:  stmt(&RepeatClause{Count: litWord("3")}),
			Y:  litStmt("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3 & foo"},
		langErr2("1:10: `&` can only immediately follow a statement", dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3 &| foo"},
		langErr2("1:10: `&|` can only immediately follow a statement", dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3 &! foo"},
		langErr2("1:10: `&!` can only immediately follow a statement", dialect.LangZsh),
	),
	fileTest(
		[]string{"{ repeat 3; do; done; }", "{ repeat 3 }", "{ repeat 3; }"},
		langFile(block(stmt(&RepeatClause{Count: litWord("3")})), dialect.LangZsh),
	),
	fileTest(
		[]string{"while foo; do repeat 3; do; done; done", "while foo; do repeat 3; done"},
		langFile(&WhileClause{
			Cond: litStmts("foo"),
			Do:   stmts(&RepeatClause{Count: litWord("3")}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"repeat 3; do foo; done >a | bar"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X: &Stmt{
				Cmd: &RepeatClause{
					Count: litWord("3"),
					Do:    litStmts("foo"),
				},
				Redirs: []*Redirect{{Op: RdrOut, Word: litWord("a")}},
			},
			Y: litStmt("bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		// Only a reserved word with zsh.
		[]string{"repeat 3 foo"},
		langFile(litCall("repeat", "3", "foo")),
		langSkip(dialect.LangZsh),
	),
	fileTest(
		[]string{
			"for ((i = 0; i < 10; i++)); do echo $i; done",
			"for ((i=0;i<10;i++)) do echo $i; done",
			"for (( i = 0 ; i < 10 ; i++ ))\ndo echo $i\ndone",
			"for (( i = 0 ; i < 10 ; i++ ));\ndo echo $i\ndone",
		},
		langFile(&ForClause{
			Loop: &CStyleLoop{
				Init: &BinaryArithm{
					Op: Assgn,
					X:  litWord("i"),
					Y:  litWord("0"),
				},
				Cond: &BinaryArithm{
					Op: Lss,
					X:  litWord("i"),
					Y:  litWord("10"),
				},
				Post: &UnaryArithm{
					Op:   Inc,
					Post: true,
					X:    litWord("i"),
				},
			},
			Do: stmts(call(
				litWord("echo"),
				word(litParamExp("i")),
			)),
		}, dialect.LangBash|dialect.LangZsh|dialect.LangKsh93),
		langErr2("1:5: c-style fors are a bash/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{
			"for (( ; ; )); do foo; done",
			"for ((;;)); do foo; done",
		},
		langFile(&ForClause{
			Loop: &CStyleLoop{},
			Do:   litStmts("foo"),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{
			"for ((i = 0; ; )); do foo; done",
			"for ((i = 0;;)); do foo; done",
		},
		langFile(&ForClause{
			Loop: &CStyleLoop{
				Init: &BinaryArithm{
					Op: Assgn,
					X:  litWord("i"),
					Y:  litWord("0"),
				},
			},
			Do: litStmts("foo"),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{
			"select i; do foo; done",
			"select i in; do foo; done",
		},
		langFile(&ForClause{
			Select: true,
			Loop:   &WordIter{Name: lit("i")},
			Do:     litStmts("foo"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"select i in 1 2 3; do echo $i; done",
			"select i in 1 2 3\ndo echo $i\ndone",
			"select i in 1 2 3 #foo\ndo echo $i\ndone",
		},
		langFile(&ForClause{
			Select: true,
			Loop: &WordIter{
				Name:  lit("i"),
				Items: litWords("1", "2", "3"),
			},
			Do: stmts(call(
				litWord("echo"),
				word(litParamExp("i")),
			)),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"select i in 1 2 3; { echo $i; }"},
		langFile(&ForClause{
			Select: true,
			Loop: &WordIter{
				Name:  lit("i"),
				Items: litWords("1", "2", "3"),
			},
			Do: stmts(call(
				litWord("echo"),
				word(litParamExp("i")),
			)),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		printsAs("select i in 1 2 3; do echo $i; done"),
	),
	fileTest(
		[]string{"select foo bar"},
		langErr2("1:1: `select` loops are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
		flipConfirm2(dialect.LangPOSIX), // dash runs it as a command
	),
	fileTest(
		[]string{"select i in a; do b; done"},
		langErr2("1:1: `select` loops are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{"echo select"},
		langFile(litCall("echo", "select")),
	),
	fileTest(
		[]string{"select() { a; }"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("select"),
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangPOSIX),
	),
	fileTest(
		[]string{`' ' "foo bar"`},
		langFile(call(
			word(sglQuoted(" ")),
			word(dblQuoted(lit("foo bar"))),
		)),
	),
	fileTest(
		[]string{`"foo \" bar"`},
		langFile(word(dblQuoted(lit(`foo \" bar`)))),
	),
	fileTest(
		[]string{"\">foo\" \"\nbar\""},
		langFile(call(
			word(dblQuoted(lit(">foo"))),
			word(dblQuoted(lit("\nbar"))),
		)),
	),
	fileTest(
		[]string{`foo \" bar`},
		langFile(litCall(`foo`, `\"`, `bar`)),
	),
	fileTest(
		[]string{`'"'`},
		langFile(sglQuoted(`"`)),
	),
	fileTest(
		[]string{"'`'"},
		langFile(sglQuoted("`")),
	),
	fileTest(
		[]string{`"'"`},
		langFile(dblQuoted(lit("'"))),
	),
	fileTest(
		[]string{`""`},
		langFile(dblQuoted()),
	),
	fileTest(
		[]string{"=a s{s s=s"},
		langFile(litCall("=a", "s{s", "s=s")),
		langSkip(dialect.LangZsh),
	),
	fileTest(
		[]string{"foo && bar", "foo&&bar", "foo &&\nbar"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X:  litStmt("foo"),
			Y:  litStmt("bar"),
		}),
	),
	fileTest(
		[]string{"foo &&\n\tbar"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X:  litStmt("foo"),
			Y:  litStmt("bar"),
		}),
	),
	fileTest(
		[]string{"foo || bar", "foo||bar", "foo ||\nbar"},
		langFile(&BinaryCmd{
			Op: OrStmt,
			X:  litStmt("foo"),
			Y:  litStmt("bar"),
		}),
	),
	fileTest(
		[]string{"if a; then b; fi || while a; do b; done"},
		langFile(&BinaryCmd{
			Op: OrStmt,
			X: stmt(&IfClause{
				Cond: litStmts("a"),
				Then: litStmts("b"),
			}),
			Y: stmt(&WhileClause{
				Cond: litStmts("a"),
				Do:   litStmts("b"),
			}),
		}),
	),
	fileTest(
		[]string{"foo && bar1 || bar2"},
		langFile(&BinaryCmd{
			Op: OrStmt,
			X: stmt(&BinaryCmd{
				Op: AndStmt,
				X:  litStmt("foo"),
				Y:  litStmt("bar1"),
			}),
			Y: litStmt("bar2"),
		}),
	),
	fileTest(
		[]string{"a || b || c || d"},
		langFile(&BinaryCmd{
			Op: OrStmt,
			X: stmt(&BinaryCmd{
				Op: OrStmt,
				X: stmt(&BinaryCmd{
					Op: OrStmt,
					X:  litStmt("a"),
					Y:  litStmt("b"),
				}),
				Y: litStmt("c"),
			}),
			Y: litStmt("d"),
		}),
	),
	fileTest(
		[]string{"foo | bar", "foo|bar", "foo |\n#etc\nbar"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X:  litStmt("foo"),
			Y:  litStmt("bar"),
		}),
	),
	fileTest(
		[]string{"foo | bar | extra"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X: stmt(&BinaryCmd{
				Op: Pipe,
				X:  litStmt("foo"),
				Y:  litStmt("bar"),
			}),
			Y: litStmt("extra"),
		}),
	),
	fileTest(
		[]string{"foo | a=b bar"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X:  litStmt("foo"),
			Y: stmt(&CallExpr{
				Assigns: litAssigns("a=b"),
				Args:    litWords("bar"),
			}),
		}),
	),
	fileTest(
		[]string{"foo |&"},
		langFile(&Stmt{Cmd: litCall("foo"), Coprocess: true}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"foo \\\n\t|&"},
		langFile(&Stmt{Cmd: litCall("foo"), Coprocess: true}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"foo |& bar", "foo|&bar"},
		langFile(&BinaryCmd{
			Op: PipeAll,
			X:  litStmt("foo"),
			Y:  litStmt("bar"),
		}, dialect.LangBash|dialect.LangZsh),
		langFile([]*Stmt{
			{Cmd: litCall("foo"), Coprocess: true},
			litStmt("bar"),
		}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"foo &|", "foo &!"},
		langFile(&Stmt{Cmd: litCall("foo"), Disown: true}, dialect.LangZsh),
	),
	fileTest(
		[]string{"foo &|\nbar"},
		langFile([]*Stmt{
			{Cmd: litCall("foo"), Disown: true},
			litStmt("bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"foo() {\n\ta\n\tb\n}",
			"foo() { a; b; }",
			"foo ( ) {\na\nb\n}",
			"foo()\n{\na\nb\n}",
		},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("foo"),
			Body:   stmt(block(litStmt("a"), litStmt("b"))),
		}),
		langSkip(dialect.LangZsh), // fails on foo ( )
	),
	fileTest(
		[]string{"foo() { a; }\nbar", "foo() {\na\n}; bar"},
		langFile([]Command{
			&FuncDecl{
				Parens: true,
				Name:   lit("foo"),
				Body:   stmt(block(litStmt("a"))),
			},
			litCall("bar"),
		}),
	),
	fileTest(
		[]string{"foO_123() { a; }"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("foO_123"),
			Body:   stmt(block(litStmt("a"))),
		}),
	),
	fileTest(
		[]string{"-foo_.,+-bar() { a; }"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("-foo_.,+-bar"),
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"a[b]() { x; }"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("a[b]"),
			Body:   stmt(block(litStmt("x"))),
		}, dialect.LangBash|dialect.LangZsh),
		langErr2("1:1: invalid func name", dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"function a[b] { x; }"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Name:     lit("a[b]"),
			Body:     stmt(block(litStmt("x"))),
		}, dialect.LangBash|dialect.LangZsh),
		langErr2("1:10: invalid func name", dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"function a[b]c() { x; }"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Parens:   true,
			Name:     lit("a[b]c"),
			Body:     stmt(block(litStmt("x"))),
		}, dialect.LangBash|dialect.LangZsh),
		langErr2("1:10: invalid func name", dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{
			"function foo() {\n\ta\n\tb\n}",
			"function foo() { a; b; }",
		},
		langFile(&FuncDecl{
			RsrvWord: true,
			Parens:   true,
			Name:     lit("foo"),
			Body:     stmt(block(litStmt("a"), litStmt("b"))),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:1: `function` declarations are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{
			"function foo {\n\ta\n\tb\n}",
			"function foo { a; b; }",
		},
		langFile(&FuncDecl{
			RsrvWord: true,
			Name:     lit("foo"),
			Body:     stmt(block(litStmt("a"), litStmt("b"))),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"function foo\n{\n\ta\n}"},
		langErr2("1:1: `function` declarations are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
		flipConfirm2(dialect.LangPOSIX), // dash runs it as a command and a block
	),
	fileTest(
		[]string{"function() { a; }"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("function"),
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangPOSIX),
	),
	fileTest(
		[]string{"function foo() (a)"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Parens:   true,
			Name:     lit("foo"),
			Body:     stmt(subshell(litStmt("a"))),
		}, dialect.LangBash),
		langErr2("1:1: `function` declarations are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{"function f1 f2 f3() {\n\ta\n}"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Parens:   true,
			Names:    litWords("f1", "f2", "f3"),
			Body:     stmt(block(litStmt("a"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"function f1 f2 f3() {\n\ta\n}"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Parens:   true,
			Names:    litWords("f1", "f2", "f3"),
			Body:     stmt(block(litStmt("a"))),
		}, dialect.LangZsh),
		langErr2("1:1: multi-name functions are a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"function {\n\ta\n}"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Body:     stmt(block(litStmt("a"))),
		}, dialect.LangZsh),
		langErr2("1:1: anonymous functions are a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"f1 f2 f3() {\n\ta\n}", "f1 f2 f3 () {\n\ta\n}"},
		langFile(&FuncDecl{
			Parens: true,
			Names:  litWords("f1", "f2", "f3"),
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"$a() { b; }", "$a () { b }"},
		printsAs("$a() { b; }"),
		langFile(&FuncDecl{
			Parens: true,
			Names:  []*Word{word(litParamExp("a"))},
			Body:   stmt(block(litStmt("b"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"foo$a b() { c; }"},
		langFile(&FuncDecl{
			Parens: true,
			Names:  []*Word{word(lit("foo"), litParamExp("a")), litWord("b")},
			Body:   stmt(block(litStmt("c"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"f$(a)() { b; }"},
		langFile(&FuncDecl{
			Parens: true,
			Names:  []*Word{word(lit("f"), cmdSubst(litStmt("a")))},
			Body:   stmt(block(litStmt("b"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"a || _x_$b() { c; }"},
		langFile(&BinaryCmd{
			Op: OrStmt,
			X:  litStmt("a"),
			Y: stmt(&FuncDecl{
				Parens: true,
				Names:  []*Word{word(lit("_x_"), litParamExp("b"))},
				Body:   stmt(block(litStmt("c"))),
			}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"_x_$b()\n{ c; }"},
		printsAs("_x_$b() { c; }"),
		langFile(&FuncDecl{
			Parens:    true,
			Names:     []*Word{word(lit("_x_"), litParamExp("b"))},
			Separated: true,
			Body:      stmt(block(litStmt("c"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`function x"$a"() { b; }`},
		langFile(&FuncDecl{
			RsrvWord: true,
			Parens:   true,
			Names:    []*Word{word(lit("x"), dblQuoted(litParamExp("a")))},
			Body:     stmt(block(litStmt("b"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"function f $a g { b; }"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Names:    []*Word{litWord("f"), word(litParamExp("a")), litWord("g")},
			Body:     stmt(block(litStmt("b"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"function f (a)"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Name:     lit("f"),
			Body:     stmt(subshell(litStmt("a"))),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{`"f"() { a; }`},
		langFile(&FuncDecl{
			Parens: true,
			Names:  []*Word{word(dblQuoted(lit("f")))},
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"function f'x' { a; }"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Names:    []*Word{word(lit("f"), sglQuoted("x"))},
			Body:     stmt(block(litStmt("a"))),
		}, dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"local f() { a; }", "local f () { a }"},
		printsAs("local f() { a; }"),
		langFile(&FuncDecl{
			Parens: true,
			Names:  litWords("local", "f"),
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"typeset -f f $a g() { b; }"},
		langFile(&FuncDecl{
			Parens: true,
			Names:  []*Word{litWord("typeset"), litWord("-f"), litWord("f"), word(litParamExp("a")), litWord("g")},
			Body:   stmt(block(litStmt("b"))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"export() { a; }"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("export"),
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"let() { a; }"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("let"),
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"f()"},
		langFile(&FuncDecl{Parens: true, Name: lit("f"), Body: &Stmt{}}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"f() && a"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X:  stmt(&FuncDecl{Parens: true, Name: lit("f"), Body: &Stmt{}}),
			Y:  litStmt("a"),
		}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"f(); a", "f();\na"},
		printsAs("f();\na"),
		langFile([]Command{
			&FuncDecl{Parens: true, Name: lit("f"), Body: &Stmt{}},
			litCall("a"),
		}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"function f"},
		langFile(&FuncDecl{RsrvWord: true, Name: lit("f"), Body: &Stmt{}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"function f $a | b"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X:  stmt(&FuncDecl{RsrvWord: true, Names: []*Word{litWord("f"), word(litParamExp("a"))}, Body: &Stmt{}}),
			Y:  litStmt("b"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"{ function f }"},
		printsAs("{ function f; }"),
		langFile(block(stmt(&FuncDecl{RsrvWord: true, Name: lit("f"), Body: &Stmt{}})), dialect.LangZsh),
	),
	fileTest(
		[]string{"if a=b then c; fi", "if a=b; then c; fi"},
		printsAs("if a=b; then c; fi"),
		langFile(&IfClause{
			Cond: []*Stmt{stmt(&CallExpr{Assigns: litAssigns("a=b")})},
			Then: litStmts("c"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"a=(b c) d"},
		langFile(&CallExpr{
			Assigns: []*Assign{{Name: lit("a"), Array: arrValues(litWords("b", "c")...)}},
			Args:    litWords("d"),
		}, dialect.ArrayBesideWords.Languages()),
	),
	fileTest(
		[]string{"a[1]=b d"},
		langFile(&CallExpr{
			Assigns: []*Assign{{Name: lit("a"), Index: litWord("1"), Value: litWord("b")}},
			Args:    litWords("d"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"a= (b c)", "a=\t(b c)", "a=(b c)"},
		printsAs("a=(b c)"),
		langFile(&CallExpr{Assigns: []*Assign{{Name: lit("a"), Array: arrValues(litWords("b", "c")...)}}}, dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{"a[1]=(b c)"},
		langFile(&CallExpr{Assigns: []*Assign{{Name: lit("a"), Index: litWord("1"), Array: arrValues(litWords("b", "c")...)}}}, dialect.LangKsh93),
		langErr2("1:5: "+msgNestedArray, dialect.LangBash),
	),
	fileTest(
		[]string{"f1 f2() a b"},
		langFile(&FuncDecl{
			Parens: true,
			Names:  litWords("f1", "f2"),
			Body:   litStmt("a", "b"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"function f1 f2; a b", "function f1 f2\na b"},
		langFile(&FuncDecl{
			RsrvWord:  true,
			Separated: true,
			Names:     litWords("f1", "f2"),
			Body:      litStmt("a", "b"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"function f1 if a; then b; fi"},
		langFile(&FuncDecl{
			RsrvWord: true,
			Name:     lit("f1"),
			Body: stmt(&IfClause{
				Cond: litStmts("a"),
				Then: litStmts("b"),
			}),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"foo() { a; } && b"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: stmt(&FuncDecl{
				Parens: true,
				Name:   lit("foo"),
				Body:   stmt(block(litStmt("a"))),
			}),
			Y: litStmt("b"),
		}),
	),
	fileTest(
		[]string{"function f1; if a; then b; fi"},
		langFile(&FuncDecl{
			RsrvWord:  true,
			Separated: true,
			Name:      lit("f1"),
			Body:      stmt(&IfClause{Cond: litStmts("a"), Then: litStmts("b")}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"() { a $1; } b c", "() { a $1 } b c", "() {\n\ta $1\n} b c"},
		printsAs("() { a $1; } b c"),
		langFile(&FuncDecl{
			Parens: true,
			Body:   stmt(block(stmt(call(litWord("a"), word(litParamExp("1")))))),
			Args:   litWords("b", "c"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"function { a; } b >c"},
		langFile(&Stmt{
			Cmd: &FuncDecl{
				RsrvWord: true,
				Body:     stmt(block(litStmt("a"))),
				Args:     litWords("b"),
			},
			Redirs: []*Redirect{{Op: RdrOut, Word: litWord("c")}},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"() (a) b && c"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: stmt(&FuncDecl{
				Parens: true,
				Body:   stmt(subshell(litStmt("a"))),
				Args:   litWords("b"),
			}),
			Y: litStmt("c"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"a $(() { b; } c)", "a $(() { b } c)"},
		printsAs("a $(() { b; } c)"),
		langFile(call(litWord("a"), word(cmdSubst(stmt(&FuncDecl{
			Parens: true,
			Body:   stmt(block(litStmt("b"))),
			Args:   litWords("c"),
		})))), dialect.LangZsh),
	),
	fileTest(
		[]string{"() {\n\ta\n}"},
		langFile(&FuncDecl{
			Parens: true,
			Body:   stmt(block(litStmt("a"))),
		}, dialect.LangZsh),
		langErr2("1:1: anonymous functions are a zsh feature; tried parsing as LANG", dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"() { a; } b c", "() { a } b c", "() {\na\n} b c"},
		langFile(&FuncDecl{
			Parens: true,
			Body:   stmt(block(litStmt("a"))),
			Args:   litWords("b", "c"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`function { a; } "$@"`, `function { a } "$@"`},
		langFile(&FuncDecl{
			RsrvWord: true,
			Body:     stmt(block(litStmt("a"))),
			Args:     []*Word{word(dblQuoted(litParamExp("@")))},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"() (a) b"},
		langFile(&FuncDecl{
			Parens: true,
			Body:   stmt(subshell(litStmt("a"))),
			Args:   litWords("b"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"() { a; } b c >d", "() { a; } b >d c"},
		langFile(&Stmt{
			Cmd: &FuncDecl{
				Parens: true,
				Body:   stmt(block(litStmt("a"))),
				Args:   litWords("b", "c"),
			},
			Redirs: []*Redirect{{Op: RdrOut, Word: litWord("d")}},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"function { a; } b >c"},
		langFile(&Stmt{
			Cmd: &FuncDecl{
				RsrvWord: true,
				Body:     stmt(block(litStmt("a"))),
				Args:     litWords("b"),
			},
			Redirs: []*Redirect{{Op: RdrOut, Word: litWord("c")}},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"() { a; } b && c", "() { a } b&&c"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: stmt(&FuncDecl{
				Parens: true,
				Body:   stmt(block(litStmt("a"))),
				Args:   litWords("b"),
			}),
			Y: litStmt("c"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"{ () { a; } b; }", "{ () { a } b }"},
		langFile(block(stmt(&FuncDecl{
			Parens: true,
			Body:   stmt(block(litStmt("a"))),
			Args:   litWords("b"),
		})), dialect.LangZsh),
	),
	fileTest(
		[]string{"a=b foo=$bar foo=start$bar"},
		langFile(&CallExpr{
			Assigns: []*Assign{
				{Name: lit("a"), Value: litWord("b")},
				{Name: lit("foo"), Value: word(litParamExp("bar"))},
				{Name: lit("foo"), Value: word(
					lit("start"),
					litParamExp("bar"),
				)},
			},
		}),
	),
	fileTest(
		[]string{"a=\"\nbar\""},
		langFile(&CallExpr{
			Assigns: []*Assign{{
				Name:  lit("a"),
				Value: word(dblQuoted(lit("\nbar"))),
			}},
		}),
	),
	fileTest(
		[]string{"A_3a= foo"},
		langFile(&CallExpr{
			Assigns: litAssigns("A_3a="),
			Args:    litWords("foo"),
		}),
	),
	fileTest(
		[]string{"a=b=c"},
		langFile(&CallExpr{
			Assigns: litAssigns("a=b=c"),
		}),
	),
	fileTest(
		[]string{"à=b foo"},
		langFile(litStmt("à=b", "foo")),
	),
	fileTest(
		[]string{
			"foo >a >>b <c",
			"foo > a >> b < c",
			">a >>b <c foo",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("a")},
				{Op: AppOut, Word: litWord("b")},
				{Op: RdrIn, Word: litWord("c")},
			},
		}),
	),
	fileTest(
		[]string{
			"foo bar >a",
			"foo >a bar",
		},
		langFile(&Stmt{
			Cmd: litCall("foo", "bar"),
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("a")},
			},
		}),
	),
	fileTest(
		[]string{`>a >\b`},
		langFile(&Stmt{
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("a")},
				{Op: RdrOut, Word: litWord(`\b`)},
			},
		}),
	),
	fileTest(
		[]string{">a\n>b", ">a; >b"},
		langFile([]*Stmt{
			{Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("a")},
			}},
			{Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("b")},
			}},
		}),
	),
	fileTest(
		[]string{"foo1\nfoo2 >r2", "foo1; >r2 foo2"},
		langFile([]*Stmt{
			litStmt("foo1"),
			{
				Cmd: litCall("foo2"),
				Redirs: []*Redirect{
					{Op: RdrOut, Word: litWord("r2")},
				},
			},
		}),
	),
	fileTest(
		[]string{"foo >bar$(etc)", "foo >b\\\nar`etc`"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: RdrOut, Word: word(
					lit("bar"),
					cmdSubst(litStmt("etc")),
				)},
			},
		}),
	),
	fileTest(
		[]string{
			"a=b c=d foo >x <y",
			"a=b c=d >x <y foo",
			">x a=b c=d <y foo",
			">x <y a=b c=d foo",
			"a=b >x c=d foo <y",
		},
		langFile(&Stmt{
			Cmd: &CallExpr{
				Assigns: litAssigns("a=b", "c=d"),
				Args:    litWords("foo"),
			},
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("x")},
				{Op: RdrIn, Word: litWord("y")},
			},
		}),
	),
	fileTest(
		[]string{
			"foo <<EOF\nbar\nEOF",
			"foo <<EOF \nbar\nEOF",
			"foo <<EOF\t\nbar\nEOF",
			"foo <<EOF\r\nbar\r\nEOF\r\n",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<EOF\n\nbar\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("\nbar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<EOF\nbar\n\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<EOF\n1\n2\n3\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("1\n2\n3\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<ÉOF\nbar\nÉOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("ÉOF"),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<ÉOF\nÉOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("ÉOF"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<'ÉOF'\nbar\nÉOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("ÉOF")),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"a <<EOF\nfoo$bar\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("a"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(
					lit("foo"),
					litParamExp("bar"),
					lit("\n"),
				),
			}},
		}),
	),
	fileTest(
		[]string{"a <<EOF\n\"$bar\"\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("a"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(
					lit(`"`),
					litParamExp("bar"),
					lit("\"\n"),
				),
			}},
		}),
	),
	fileTest(
		[]string{"a <<EOF\n$''$bar\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("a"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(
					lit("$"),
					lit("''"),
					litParamExp("bar"),
					lit("\n"),
				),
			}},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{
			"a <<EOF\n$(b)\nc\nEOF",
			"a <<EOF\n`b`\nc\nEOF",
		},
		langFile(&Stmt{
			Cmd: litCall("a"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(
					cmdSubst(litStmt("b")),
					lit("\nc\n"),
				),
			}},
		}),
	),
	fileTest(
		[]string{
			"a <<EOF\nfoo$(bar)baz\nEOF",
			"a <<EOF\nfoo`bar`baz\nEOF",
		},
		langFile(&Stmt{
			Cmd: litCall("a"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(
					lit("foo"),
					cmdSubst(litStmt("bar")),
					lit("baz\n"),
				),
			}},
		}),
	),
	fileTest(
		[]string{"a <<EOF\n\\${\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("a"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("\\${\n"),
			}},
		}),
	),
	fileTest(
		[]string{
			"{\n\tfoo <<EOF\nbar\nEOF\n}",
			"{ foo <<EOF\nbar\nEOF\n}",
		},
		langFile(block(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		})),
	),
	fileTest(
		[]string{
			"$(\n\tfoo <<EOF\nbar\nEOF\n)",
			"$(foo <<EOF\nbar\nEOF\n)",
			"`\nfoo <<EOF\nbar\nEOF\n`",
			"`foo <<EOF\nbar\nEOF`",
		},
		langFile(cmdSubst(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		})),
	),
	fileTest(
		[]string{
			"foo <<EOF\nbar\nEOF$(oops)\nEOF",
			"foo <<EOF\nbar\nEOF`oops`\nEOF",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(
					lit("bar\nEOF"),
					cmdSubst(litStmt("oops")),
					lit("\n"),
				),
			}},
		}),
	),
	fileTest(
		[]string{
			"foo <<EOF\nbar\nNOTEOF$(oops)\nEOF",
			"foo <<EOF\nbar\nNOTEOF`oops`\nEOF",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(
					lit("bar\nNOTEOF"),
					cmdSubst(litStmt("oops")),
					lit("\n"),
				),
			}},
		}),
	),
	fileTest(
		[]string{
			"$(\n\tfoo <<'EOF'\nbar\nEOF\n)",
			"$(foo <<'EOF'\nbar\nEOF\n)",
			"`\nfoo <<'EOF'\nbar\nEOF\n`",
			"`foo <<'EOF'\nbar\nEOF`",
		},
		langFile(cmdSubst(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF")),
				Hdoc: litWord("bar\n"),
			}},
		})),
	),
	fileTest(
		[]string{"foo <<'EOF'\nbar\nEOF`oops`\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF")),
				Hdoc: litWord("bar\nEOF`oops`\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<'EOF'\nbar\nNOTEOF`oops`\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF")),
				Hdoc: litWord("bar\nNOTEOF`oops`\n"),
			}},
		}),
	),
	fileTest(
		[]string{"$(<foo)", "`<foo`"},
		langFile(cmdSubst(&Stmt{
			Redirs: []*Redirect{{
				Op:   RdrIn,
				Word: litWord("foo"),
			}},
		})),
		langSkip(dialect.LangZsh), // actually tries to read foo when confirming
	),
	fileTest(
		[]string{"foo <<EOF >f\nbar\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("bar\n"),
				},
				{Op: RdrOut, Word: litWord("f")},
			},
		}),
	),
	fileTest(
		[]string{"foo <<EOF && {\nbar\nEOF\n\tetc\n}"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: &Stmt{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("bar\n"),
				}},
			},
			Y: stmt(block(litStmt("etc"))),
		}),
	),
	fileTest(
		[]string{
			"$(\n\tfoo\n) <<EOF\nbar\nEOF",
			"<<EOF $(\n\tfoo\n)\nbar\nEOF",
		},
		// note that dash won't accept the second one
		langFile(&Stmt{
			Cmd: call(word(cmdSubst(litStmt("foo")))),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{
			"$(\n\tfoo\n) <<EOF\nbar\nEOF",
			"`\n\tfoo\n` <<EOF\nbar\nEOF",
			"<<EOF `\n\tfoo\n`\nbar\nEOF",
		},
		langFile(&Stmt{
			Cmd: call(word(cmdSubst(litStmt("foo")))),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{
			"$((foo)) <<EOF\nbar\nEOF",
			"<<EOF $((\n\tfoo\n))\nbar\nEOF",
		},
		langFile(&Stmt{
			Cmd: call(word(arithmExp(litWord("foo")))),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"if true; then\n\tfoo <<-EOF\n\t\tbar\n\tEOF\nfi"},
		langFile(&IfClause{
			Cond: litStmts("true"),
			Then: []*Stmt{{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{{
					Op:   DashHdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("\t\tbar\n\t"),
				}},
			}},
		}),
	),
	fileTest(
		[]string{"if true; then\n\tfoo <<-EOF\n\tEOF\nfi"},
		langFile(&IfClause{
			Cond: litStmts("true"),
			Then: []*Stmt{{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{{
					Op:   DashHdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("\t"),
				}},
			}},
		}),
	),
	fileTest(
		[]string{"foo <<EOF\nEOF_body\nEOF\nfoo2"},
		langFile([]*Stmt{
			{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("EOF_body\n"),
				}},
			},
			litStmt("foo2"),
		}),
	),
	fileTest(
		[]string{"foo <<FOOBAR\nbar\nFOOBAR"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("FOOBAR"),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<\"EOF\"\nbar\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(dblQuoted(lit("EOF"))),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<'EOF'\nEOF_body\nEOF\nfoo2"},
		langFile([]*Stmt{
			{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: word(sglQuoted("EOF")),
					Hdoc: litWord("EOF_body\n"),
				}},
			},
			litStmt("foo2"),
		}),
	),
	fileTest(
		[]string{"foo <<'EOF'\n${\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF")),
				Hdoc: litWord("${\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<'EOF'\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF")),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<\"EOF\"2\n$bar\nEOF2"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(dblQuoted(lit("EOF")), lit("2")),
				Hdoc: litWord("$bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<'EOF'2\n$bar\nEOF2"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF"), lit("2")),
				Hdoc: litWord("$bar\n"),
			}},
		}),
	),
	fileTest(
		// Within double quotes, a backslash only escapes $, `, ", or \.
		[]string{"foo <<\"EOF\\$\\`\\\"\\\\\\q\"\nbar\nEOF$`\"\\\\q\nEOF\\$\\`\\\"\\\\\\q"},
		langFile([]*Stmt{
			{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: word(dblQuoted(lit("EOF\\$\\`\\\"\\\\\\q"))),
					Hdoc: litWord("bar\n"),
				}},
			},
			litStmt("EOF\\$\\`\\\"\\\\\\q"),
		}),
	),
	fileTest(
		[]string{"foo <<\\EOF\nbar\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("\\EOF"),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<EOF\nbar\\\nbaz\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(lit("bar"), lit("baz\n")),
			}},
		}),
	),
	fileTest(
		[]string{
			"foo <<'EOF'\nbar\\\nEOF",
			"foo <<'EOF'\nbar\\\r\nEOF",
			"foo <<'EOF'\nbar\\\r\nEOF\r\n",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF")),
				Hdoc: litWord("bar\\\n"),
			}},
		}),
	),
	fileTest(
		[]string{
			"foo <<-EOF\n\tbar\nEOF",
			"foo <<-EOF\r\n\tbar\r\nEOF\r\n",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   DashHdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("\tbar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<EOF\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<-EOF\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   DashHdoc,
				Word: litWord("EOF"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<-EOF\n\tbar\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   DashHdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("\tbar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo <<-'EOF'\n\tbar\nEOF"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   DashHdoc,
				Word: word(sglQuoted("EOF")),
				Hdoc: litWord("\tbar\n"),
			}},
		}),
	),
	// The parser rejects heredocs ending at EOF or at a closing backquote for
	// every language, so that shell-lsp can name the near miss; the printer
	// adds their missing closing lines.
	fileTest(
		[]string{"foo <<EOF", "foo <<EOF\n", "foo <<EOF\n\\\n"},
		printsAs("foo <<EOF\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"foo <<EOF\nbar", "foo <<EOF\nbar\\\n"},
		printsAs("foo <<EOF\nbar\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar"),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"foo <<EOF\nbar\n"},
		printsAs("foo <<EOF\nbar\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"foo <<EOF\n$bar"},
		printsAs("foo <<EOF\n$bar\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: word(litParamExp("bar")),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"foo <<EOF\nbar\\"},
		printsAs("foo <<EOF\nbar\\\\\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord(`bar\`),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"foo <<'EOF'\nbar\\"},
		printsAs("foo <<'EOF'\nbar\\\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF")),
				Hdoc: litWord(`bar\`),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"foo <<-EOF\n\tbar"},
		printsAs("foo <<-EOF\n\tbar\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   DashHdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("\tbar"),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"foo <<-EOF\n\tbar\n\t"},
		printsAs("foo <<-EOF\n\tbar\n\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   DashHdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("\tbar\n\t"),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"foo <<-EOF\n$bar\t"},
		printsAs("foo <<-EOF\n\t$bar\t\nEOF"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   DashHdoc,
				Word: litWord("EOF"),
				Hdoc: word(litParamExp("bar"), lit("\t")),
			}},
		}),
		langErr2("1:5: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"cat <<EOF && (\nbar\nEOF\n\tfoo\n)"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: &Stmt{
				Cmd: litCall("cat"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("bar\n"),
				}},
			},
			Y: stmt(subshell(litStmt("foo"))),
		}),
	),
	fileTest(
		[]string{"foo <<EOF || bar <<EOF\nbaz\nEOF"},
		printsAs("foo <<EOF || bar <<EOF\nbaz\nEOF\nEOF"),
		langFile(&BinaryCmd{
			Op: OrStmt,
			X: &Stmt{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("baz\n"),
				}},
			},
			Y: &Stmt{
				Cmd: litCall("bar"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
				}},
			},
		}),
		langErr2("1:18: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"`foo <<EOF\nbar`"},
		printsAs("$(\n\tfoo <<EOF\nbar\nEOF\n)"),
		langFile(cmdSubst(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar"),
			}},
		})),
		langErr2("1:6: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"`foo <<'EOF'\nbar`"},
		printsAs("$(\n\tfoo <<'EOF'\nbar\nEOF\n)"),
		langFile(cmdSubst(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: word(sglQuoted("EOF")),
				Hdoc: litWord("bar"),
			}},
		})),
		langErr2("1:6: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"`foo <<EOF`"},
		printsAs("$(\n\tfoo <<EOF\nEOF\n)"),
		langFile(cmdSubst(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
			}},
		})),
		langErr2("1:6: unclosed here-document `EOF`"),
	),
	fileTest(
		[]string{"`foo <<EOF`\nbar\nEOF"},
		printsAs("$(foo <<EOF)\nbar\nEOF"),
		langFile([]*Stmt{
			stmt(call(word(cmdSubst(&Stmt{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("bar\n"),
				}},
			})))),
		}),
	),
	fileTest(
		[]string{
			"f1 <<EOF1\nh1\nEOF1\nf2 <<EOF2\nh2\nEOF2",
			"f1 <<EOF1; f2 <<EOF2\nh1\nEOF1\nh2\nEOF2",
		},
		langFile([]*Stmt{
			{
				Cmd: litCall("f1"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF1"),
					Hdoc: litWord("h1\n"),
				}},
			},
			{
				Cmd: litCall("f2"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF2"),
					Hdoc: litWord("h2\n"),
				}},
			},
		}),
	),
	fileTest(
		[]string{
			"a <<EOF\nfoo\nEOF\nb\nb\nb\nb\nb\nb\nb\nb\nb",
			"a <<EOF;b;b;b;b;b;b;b;b;b\nfoo\nEOF",
		},
		langFile([]*Stmt{
			{
				Cmd: litCall("a"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("foo\n"),
				}},
			},
			litStmt("b"), litStmt("b"), litStmt("b"),
			litStmt("b"), litStmt("b"), litStmt("b"),
			litStmt("b"), litStmt("b"), litStmt("b"),
		}),
	),
	fileTest(
		[]string{
			"foo \"\narg\" <<EOF\nbar\nEOF",
			"foo <<EOF \"\narg\"\nbar\nEOF",
		},
		langFile(&Stmt{
			Cmd: call(
				litWord("foo"),
				word(dblQuoted(lit("\narg"))),
			),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		}),
	),
	fileTest(
		[]string{"foo >&2 <&0 2>file 345>file <>f2"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: DplOut, Word: litWord("2")},
				{Op: DplIn, Word: litWord("0")},
				{Op: RdrOut, N: lit("2"), Word: litWord("file")},
				{Op: RdrOut, N: lit("345"), Word: litWord("file")},
				{Op: RdrInOut, Word: litWord("f2")},
			},
		}, dialect.LongDescriptors.Languages()),
	),
	fileTest(
		[]string{"foo 345 >file 2>f2", "foo 345>file 2>f2"},
		langFile(&Stmt{
			Cmd: litCall("foo", "345"),
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("file")},
				{Op: RdrOut, N: lit("2"), Word: litWord("f2")},
			},
		}, dialect.LangAll&^dialect.LongDescriptors.Languages()),
	),
	fileTest(
		[]string{
			"foo bar >file",
			"foo bar>file",
		},
		langFile(&Stmt{
			Cmd: litCall("foo", "bar"),
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("file")},
			},
		}),
	),
	fileTest(
		[]string{"true &>a"},
		langFile(&Stmt{
			Cmd: litCall("true"),
			Redirs: []*Redirect{
				{Op: RdrAll, Word: litWord("a")},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:6: `&>` redirects are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
		flipConfirm2(dialect.LangPOSIX), // POSIX shells tend to parse &> as & > hence it runs as two commands
	),
	fileTest(
		[]string{"true &>>b"},
		langFile(&Stmt{
			Cmd: litCall("true"),
			Redirs: []*Redirect{
				{Op: AppAll, Word: litWord("b")},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:6: `&>>` redirects are a bash/mksh/zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangKsh93),
		flipConfirm2(dialect.LangPOSIX), // POSIX shells tend to parse &> as & > hence it runs as two commands
	),
	fileTest(
		[]string{"foo 2>file bar", "2>file foo bar"},
		langFile(&Stmt{
			Cmd: litCall("foo", "bar"),
			Redirs: []*Redirect{
				{Op: RdrOut, N: lit("2"), Word: litWord("file")},
			},
		}),
	),
	fileTest(
		[]string{"a >f1\nb >f2", "a >f1; b >f2"},
		langFile([]*Stmt{
			{
				Cmd:    litCall("a"),
				Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f1")}},
			},
			{
				Cmd:    litCall("b"),
				Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f2")}},
			},
		}),
	),
	fileTest(
		[]string{"foo >|bar"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: RdrClob, Word: litWord("bar")},
			},
		}),
	),
	fileTest(
		[]string{"foo >>|a &>|b &>>|c"},
		langErr2("1:5: `>>|` redirects are a zsh feature; tried parsing as LANG"),
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: AppClob, Word: litWord("a")},
				{Op: RdrAllClob, Word: litWord("b")},
				{Op: AppAllClob, Word: litWord("c")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"foo >|a >>|b &>|c &>>|d",
			"foo >!a >>!b &>!c &>>!d",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: RdrClob, Word: litWord("a")},
				{Op: AppClob, Word: litWord("b")},
				{Op: RdrAllClob, Word: litWord("c")},
				{Op: AppAllClob, Word: litWord("d")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"foo &>|a &>>c &>>|d",
			"foo >&|a >>&c >>&|d",
			"foo &>!a >>&c >>&!d",
			"foo >&!a >>&c >>&!d",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: RdrAllClob, Word: litWord("a")},
				{Op: AppAll, Word: litWord("c")},
				{Op: AppAllClob, Word: litWord("d")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"foo <<<input",
			"foo <<< input",
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   WordHdoc,
				Word: litWord("input"),
			}},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:5: herestrings are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{
			`foo <<<"spaced input"`,
			`foo <<< "spaced input"`,
		},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   WordHdoc,
				Word: word(dblQuoted(lit("spaced input"))),
			}},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"foo >(foo)"},
		langFile(call(
			litWord("foo"),
			word(&ProcSubst{
				Op:    CmdOut,
				Stmts: litStmts("foo"),
			}),
		), dialect.LangBash),
	),
	fileTest(
		[]string{"foo < <(foo)"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op: RdrIn,
				Word: word(&ProcSubst{
					Op:    CmdIn,
					Stmts: litStmts("foo"),
				}),
			}},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"a<(b) c>(d)"},
		langFile(call(
			word(lit("a"), &ProcSubst{
				Op:    CmdIn,
				Stmts: litStmts("b"),
			}),
			word(lit("c"), &ProcSubst{
				Op:    CmdOut,
				Stmts: litStmts("d"),
			}),
		), dialect.LangBash|dialect.LangZsh),
	),
	fileTest(
		[]string{"a (b)=(c d)"},
		langFile(call(
			litWord("a"),
			word(lit("(b)"), lit("="), lit("(c d)")),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{"a <(b)>(c) $(d)<(e)"},
		langFile(call(
			litWord("a"),
			word(
				&ProcSubst{Op: CmdIn, Stmts: litStmts("b")},
				&ProcSubst{Op: CmdOut, Stmts: litStmts("c")},
			),
			word(
				cmdSubst(litStmt("d")),
				&ProcSubst{Op: CmdIn, Stmts: litStmts("e")},
			),
		), dialect.LangBash|dialect.LangZsh),
	),
	fileTest(
		[]string{"foo =(bar)"},
		langErr2("1:5: `=(` process substitutions are a zsh feature; tried parsing as LANG"),
		langFile(call(
			litWord("foo"), word(&ProcSubst{
				Op:    CmdInTemp,
				Stmts: litStmts("bar"),
			}),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{"foo {fd}<f"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: RdrIn, N: lit("{fd}"), Word: litWord("f")},
			},
		}, dialect.LangBash|dialect.LangZsh),
	),
	// Only bash allows an array element as the fd variable. See issue #719.
	fileTest(
		[]string{"foo {fds[3]}<f"},
		langFile(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{
				{Op: RdrIn, N: lit("{fds[3]}"), Word: litWord("f")},
			},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"! foo"},
		langFile(&Stmt{
			Negated: true,
			Cmd:     litCall("foo"),
		}),
		langSkip(dialect.LangZsh), // fails to confirm?
	),
	fileTest(
		[]string{"! ! foo"},
		langFile(&Stmt{CancelledBangs: 1, Cmd: litCall("foo")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{"! ! ! foo"},
		langFile(&Stmt{CancelledBangs: 1, Negated: true, Cmd: litCall("foo")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{"foo | ! bar"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X:  litStmt("foo"),
			Y:  &Stmt{Negated: true, Cmd: litCall("bar")},
		}, dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{"foo\nbar", "foo; ; bar", "; foo; bar"},
		langFile(litStmts("foo", "bar"), dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"a[$i]x b"},
		langFile(call(word(lit("a["), litParamExp("i"), lit("]x")), litWord("b"))),
	),
	fileTest(
		[]string{`a["x y"]z b`},
		langFile(call(word(lit("a["), dblQuoted(lit("x y")), lit("]z")), litWord("b"))),
	),
	fileTest(
		[]string{"a[$i].x=b"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("a"),
			Index: word(litParamExp("i")),
			Elems: []RefElem{{Member: lit("x")}},
			Value: litWord("b"),
		}}}, dialect.LangKsh93),
	),
	fileTest(
		[]string{"a=(x$y=z \"k\"=v)"},
		langFile(&CallExpr{Assigns: []*Assign{{Name: lit("a"), Array: arrValues(
			word(lit("x"), litParamExp("y"), lit("=z")),
			word(dblQuoted(lit("k")), lit("=v")),
		)}}}, dialect.LangBash|dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"foo &\nbar", "foo & bar", "foo&bar"},
		langFile([]*Stmt{
			{Cmd: litCall("foo"), Background: true},
			litStmt("bar"),
		}),
	),
	fileTest(
		[]string{
			"! if foo; then bar; fi >/dev/null &",
			"! if foo; then bar; fi>/dev/null&",
		},
		langFile(&Stmt{
			Negated: true,
			Cmd: &IfClause{
				Cond: litStmts("foo"),
				Then: litStmts("bar"),
			},
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("/dev/null")},
			},
			Background: true,
		}),
	),
	fileTest(
		[]string{
			// TODO: should we allow formatting a redirect at the start?
			"if foo; then bar; fi >/dev/null",
			">/dev/null if foo; then bar; fi",
		},
		langFile(&Stmt{
			Cmd: &IfClause{
				Cond: litStmts("foo"),
				Then: litStmts("bar"),
			},
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("/dev/null")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"! foo && bar"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: &Stmt{
				Cmd:     litCall("foo"),
				Negated: true,
			},
			Y: litStmt("bar"),
		}),
		langSkip(dialect.LangZsh), // fails to confirm?
	),
	fileTest(
		[]string{"! foo | bar"},
		langFile(&Stmt{
			Cmd: &BinaryCmd{
				Op: Pipe,
				X:  litStmt("foo"),
				Y:  litStmt("bar"),
			},
			Negated: true,
		}),
		langSkip(dialect.LangZsh), // fails to confirm?
	),
	fileTest(
		[]string{
			"a && b &\nc",
			"a && b & c",
		},
		langFile([]*Stmt{
			{
				Cmd: &BinaryCmd{
					Op: AndStmt,
					X:  litStmt("a"),
					Y:  litStmt("b"),
				},
				Background: true,
			},
			litStmt("c"),
		}),
	),
	fileTest(
		[]string{"a | b &"},
		langFile(&Stmt{
			Cmd: &BinaryCmd{
				Op: Pipe,
				X:  litStmt("a"),
				Y:  litStmt("b"),
			},
			Background: true,
		}),
	),
	fileTest(
		[]string{"foo#bar"},
		langFile(litWord("foo#bar")),
	),
	fileTest(
		[]string{"$foo#bar foo#$bar"},
		langFile(call(
			word(litParamExp("foo"), lit("#bar")),
			word(lit("foo#"), litParamExp("bar")),
		)),
	),
	fileTest(
		[]string{"$(foo)#bar", "`foo`#bar"},
		langFile(call(
			word(cmdSubst(litStmt("foo")), lit("#bar")),
		)),
	),
	fileTest(
		[]string{"$(foo $bar#baz)"},
		langFile(cmdSubst(stmt(call(
			litWord("foo"),
			word(litParamExp("bar"), lit("#baz")),
		)))),
	),
	fileTest(
		[]string{"${ foo $bar#baz;}"},
		langFile(&CmdSubst{
			Stmts: stmts(call(
				litWord("foo"),
				word(litParamExp("bar"), lit("#baz")),
			)),
			TempFile: true,
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"${ foo bar;}", "${ foo bar }", "${\nfoo bar }"},
		langFile(&CmdSubst{
			Stmts:    stmts(call(litWord("foo"), litWord("bar"))),
			TempFile: true,
		}, dialect.LangKshLike),
	),
	fileTest(
		[]string{"${ foo bar;}", "${ foo bar}"},
		langFile(&CmdSubst{
			Stmts:    stmts(call(litWord("foo"), litWord("bar"))),
			TempFile: true,
		}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"${ foo a}b;}", "${ foo a}b }"},
		langFile(&CmdSubst{
			Stmts:    stmts(call(litWord("foo"), litWord("a}b"))),
			TempFile: true,
		}, dialect.LangKsh93),
	),
	fileTest(
		[]string{"a=($foo#bar b)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: arrValues(
				word(litParamExp("foo"), lit("#bar")),
				litWord("b"),
			),
		}}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"{ foo } }; }"},
		langFile(block(litStmt("foo", "}", "}"))),
		// TODO: turn these nil files into error tests
		langSkip(dialect.LangZsh),
	),
	fileTest(
		[]string{"foo {"},
		langFile(litStmt("foo", "{")),
	),
	fileTest(
		[]string{"foo }"},
		langFile(litStmt("foo", "}"), dialect.LangBash),
	),
	fileTest(
		// TODO: should shfmt lean towards no semicolons in Zsh mode?
		[]string{"{ foo; }", "{ foo }"},
		langFile(block(litStmt("foo")), dialect.LangZsh),
	),
	fileTest(
		[]string{"{ }"},
		langErr2("1:1: `{` must be followed by a statement list"),
		langFile(block(), dialect.LangZsh|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"{ }", "{}"}, // Note that "{}" is a command in POSIX/Bash.
		langFile(block(), dialect.LangZsh),
	),
	// Zsh splits a leading `{` off a word in command position,
	// and an unmatched trailing `}` off any unquoted word.
	fileTest(
		[]string{"{foo; bar baz}"},
		langFile([]*Stmt{litStmt("{foo"), litStmt("bar", "baz}")}),
		langFile(block(litStmt("foo"), litStmt("bar", "baz")), dialect.LangZsh),
		printsAs("{foo\nbar baz}"),
	),
	fileTest(
		[]string{"{foo bar;}"},
		langErr2("1:10: `}` can only be used to close a block"),
		langFile(block(litStmt("foo", "bar")), dialect.LangZsh),
		printsAs("{ foo bar; }"),
	),
	fileTest(
		[]string{"{foo bar }"},
		langFile(litStmt("{foo", "bar", "}")),
		langFile(block(litStmt("foo", "bar")), dialect.LangZsh),
	),
	fileTest(
		[]string{"{ foo bar}"},
		langErr2("1:1: reached EOF without matching `{` with `}`"),
		langFile(block(litStmt("foo", "bar")), dialect.LangZsh),
		printsAs("{ foo bar; }"),
	),
	fileTest(
		[]string{"{ foo $bar \"baz\"}"},
		langErr2("1:1: reached EOF without matching `{` with `}`"),
		langFile(block(stmt(call(
			litWord("foo"),
			word(litParamExp("bar")),
			word(dblQuoted(lit("baz"))),
		))), dialect.LangZsh),
		printsAs("{ foo $bar \"baz\"; }"),
	),
	fileTest(
		[]string{"{ foo {a,b} {$c,d} x{$(e),f}}"},
		langErr2("1:1: reached EOF without matching `{` with `}`"),
		langFile(block(stmt(call(
			litWord("foo"),
			litWord("{a,b}"),
			word(lit("{"), litParamExp("c"), lit(",d}")),
			word(lit("x{"), cmdSubst(litStmt("e")), lit(",f}")),
		))), dialect.LangZsh),
		printsAs("{ foo {a,b} {$c,d} x{$(e),f}; }"),
	),
	fileTest(
		[]string{"{foo,bar}"},
		langFile(litWord("{foo,bar}")),
		langFile(block(litStmt("foo,bar")), dialect.LangZsh),
	),
	fileTest(
		// In zsh, this is a block followed by a word, not a brace expansion.
		[]string{"{true,x} y"},
		langFile(litStmt("{true,x}", "y")),
		langErr2("1:10: statements must be separated by &, ; or a newline", dialect.LangZsh),
	),
	fileTest(
		[]string{"echo a}"},
		langFile(litStmt("echo", "a}")),
		langErr2("1:7: `}` can only be used to close a block", dialect.LangZsh),
	),
	fileTest(
		[]string{"echo {a} a}b }a"},
		langFile(litStmt("echo", "{a}", "a}b", "}a")),
	),
	fileTest(
		[]string{"{foo bar}}"},
		langFile(litStmt("{foo", "bar}}")),
		langErr2("1:9: `}` ending a word before a closing `}` must be quoted or escaped", dialect.LangZsh),
		flipConfirm2(dialect.LangZsh), // valid zsh, but `bar}` cannot be formatted
	),
	fileTest(
		// zsh only splits one `}` off the word, closing the inner block.
		[]string{"{{true}}"},
		langFile(litWord("{{true}}")),
		langErr2("1:7: `}` ending a word before a closing `}` must be quoted or escaped", dialect.LangZsh),
	),
	fileTest(
		[]string{"{{true}} }"},
		langErr2("1:7: `}` ending a word before a closing `}` must be quoted or escaped", dialect.LangZsh),
		flipConfirm2(dialect.LangZsh), // valid zsh, but `true}` cannot be formatted
	),
	fileTest(
		[]string{"{{true} }"},
		langFile(block(stmt(block(litStmt("true")))), dialect.LangZsh),
		printsAs("{ { true; }; }"),
	),
	fileTest(
		// A lone `}` is not kept in a word.
		[]string{"{ { true; }}"},
		langFile(block(stmt(block(litStmt("true")))), dialect.LangZsh),
		printsAs("{ { true; }; }"),
	),
	fileTest(
		[]string{">f {true}"},
		langFile(&Stmt{
			Cmd:    block(litStmt("true")),
			Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}},
		}, dialect.LangZsh),
		printsAs("{ true; } >f"),
	),
	fileTest(
		// A numeric range glob continues the word.
		[]string{"echo a}<1-5>"},
		langFile(litStmt("echo", "a}<1-5>"), dialect.LangZsh),
	),
	fileTest(
		// Braces are counted separately within a command substitution.
		[]string{"{ a{$(b})}"},
		langErr2("1:8: `}` can only be used to close a block", dialect.LangZsh),
	),
	fileTest(
		[]string{"`{foo bar}`"},
		langFile(cmdSubst(litStmt("{foo", "bar}"))),
		langFile(cmdSubst(stmt(block(litStmt("foo", "bar")))), dialect.LangZsh),
		printsAs("$({foo bar})"),
	),
	fileTest(
		[]string{"{ foo {a>f}"},
		langErr2("1:1: reached EOF without matching `{` with `}`"),
		langFile(block(&Stmt{
			Cmd:    litCall("foo", "{a"),
			Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}},
		}), dialect.LangZsh),
		printsAs("{ foo {a >f; }"),
	),
	fileTest(
		[]string{"{ local a b=c }"},
		langErr2("1:1: reached EOF without matching `{` with `}`"),
		langFile(block(stmt(&DeclClause{
			Variant: lit("local"),
			Args:    litAssigns("a", "b=c"),
		})), dialect.LangZsh),
		printsAs("{ local a b=c; }"),
	),
	fileTest(
		[]string{"{ local a}"},
		langErr2("1:1: reached EOF without matching `{` with `}`"),
		langFile(block(stmt(&DeclClause{
			Variant: lit("local"),
			Args:    litAssigns("a"),
		})), dialect.LangZsh),
		printsAs("{ local a; }"),
	),
	// Zsh does not split a `}` off an assignment.
	fileTest(
		[]string{"x=a}"},
		langFile(&CallExpr{Assigns: litAssigns("x=a}")}),
	),
	fileTest(
		[]string{"{ x=a} }"},
		langFile(block(stmt(&CallExpr{Assigns: litAssigns("x=a}")})), dialect.LangZsh),
		printsAs("{ x=a}; }"),
	),
	fileTest(
		[]string{"{ local a=b}"},
		langErr2("1:1: reached EOF without matching `{` with `}`"),
	),
	fileTest(
		[]string{"for i in a}; do true; done"},
		langFile(&ForClause{
			Loop: &WordIter{Name: lit("i"), Items: litWords("a}")},
			Do:   litStmts("true"),
		}),
		langErr2("1:1: `for foo in words` must be followed by `;` or a newline", dialect.LangZsh),
	),
	fileTest(
		[]string{"case i in a}) true ;; esac"},
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: litWords("a}"),
				Stmts:    litStmts("true"),
			}},
		}),
		langErr2("1:12: case patterns must be separated with `|`", dialect.LangZsh),
	),
	fileTest(
		[]string{"case i in a) {foo};; esac"},
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: litWords("a"),
				Stmts:    litStmts("{foo}"),
			}},
		}),
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: litWords("a"),
				Stmts:    stmts(block(litStmt("foo"))),
			}},
		}, dialect.LangZsh),
		printsAs("case i in a) {foo} ;; esac"),
	),
	fileTest(
		// Only assignments keep a trailing `}`, not arguments.
		[]string{"{ foo a=b}"},
		langErr2("1:1: reached EOF without matching `{` with `}`"),
		langFile(block(litStmt("foo", "a=b")), dialect.LangZsh),
		printsAs("{ foo a=b; }"),
	),
	fileTest(
		[]string{"{ x[1]=a} }"},
		langFile(block(stmt(&CallExpr{Assigns: []*Assign{{
			Name:  lit("x"),
			Index: litWord("1"),
			Value: litWord("a}"),
		}}})), dialect.LangZsh),
		printsAs("{ x[1]=a}; }"),
	),
	fileTest(
		[]string{"{ x[1]=a}"},
		langErr2("1:1: reached EOF without matching `{` with `}`", dialect.LangZsh),
	),
	fileTest(
		[]string{"{ local a=b} }"},
		langFile(block(stmt(&DeclClause{
			Variant: lit("local"),
			Args:    litAssigns("a=b}"),
		})), dialect.LangZsh),
		printsAs("{ local a=b}; }"),
	),
	fileTest(
		[]string{"{ let x=1}"},
		langFile(block(stmt(letClause(&BinaryArithm{
			Op: Assgn,
			X:  litWord("x"),
			Y:  litWord("1"),
		}))), dialect.LangZsh),
		printsAs("{ let x=1; }"),
	),
	fileTest(
		[]string{"{ [[ a ]]}"},
		langFile(block(stmt(&TestClause{X: litWord("a")})), dialect.LangZsh),
		printsAs("{ [[ a ]]; }"),
	),
	fileTest(
		[]string{"{ foo <<EOF}\nbar\nEOF"},
		langFile(block(&Stmt{
			Cmd: litCall("foo"),
			Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("bar\n"),
			}},
		}), dialect.LangZsh),
		printsAs("{ foo <<EOF; }\nbar\nEOF"),
	),
	fileTest(
		[]string{"{ foo; } always { bar; }", "{ foo; } always\n{ bar; }", "{ foo; } always ; ;\n{ bar; }"},
		langFile(&TryClause{
			Try:    block(litStmt("foo")),
			Always: block(litStmt("bar")),
		}, dialect.LangZsh),
		langErr2("1:10: `always` blocks are a zsh feature; tried parsing as LANG", dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"{foo} always {bar}"},
		langFile(&TryClause{
			Try:    block(litStmt("foo")),
			Always: block(litStmt("bar")),
		}, dialect.LangZsh),
		printsAs("{ foo; } always { bar; }"),
	),
	fileTest(
		[]string{
			"{\n\tfoo\n} always {\n\tbar\n}",
			"{\nfoo\n} always {\nbar\n}",
		},
		langFile(&TryClause{
			Try:    block(litStmt("foo")),
			Always: block(litStmt("bar")),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"{ } always { }", "{} always {}", "{ } always\n{ }"},
		langFile(&TryClause{Try: block(), Always: block()}, dialect.LangZsh),
	),
	fileTest(
		[]string{"{ foo; } always { bar; } >a | baz"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X: &Stmt{
				Cmd: &TryClause{
					Try:    block(litStmt("foo")),
					Always: block(litStmt("bar")),
				},
				Redirs: []*Redirect{{Op: RdrOut, Word: litWord("a")}},
			},
			Y: litStmt("baz"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"( )"},
		langErr2("1:1: `(` must be followed by a statement list"),
		langFile(subshell(), dialect.LangZsh|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"if; then; fi"},
		langErr2("1:1: `if` must be followed by a statement list"),
		langFile(&IfClause{}, dialect.LangZsh|dialect.LangMirBSDKorn),
		langSkip(dialect.LangMirBSDKorn), // only allows empty lists with newlines?
		langSkip(dialect.LangKsh93),      // ksh93 allows empty loop bodies, not `if` ones
	),
	fileTest(
		[]string{"if foo; then; fi"},
		langErr2("1:9: `then` must be followed by a statement list"),
		langFile(&IfClause{Cond: litStmts("foo")}, dialect.LangZsh|dialect.LangMirBSDKorn),
		langSkip(dialect.LangMirBSDKorn), // only allows empty lists with newlines?
		langSkip(dialect.LangKsh93),
	),
	fileTest(
		[]string{"while; do exit; done", "while\ndo exit\ndone"},
		langErr2("1:1: `while` must be followed by a statement list"),
		langFile(&WhileClause{Do: litStmts("exit")}, dialect.LangZsh|dialect.LangMirBSDKorn),
		langSkip(dialect.LangMirBSDKorn), // only allows empty lists with newlines?
	),
	fileTest(
		[]string{"while false; do; done"},
		langErr2("1:14: `do` must be followed by a statement list"),
		langFile(&WhileClause{Cond: litStmts("false")}, dialect.LangZsh|dialect.LangMirBSDKorn|dialect.LangKsh93),
		langSkip(dialect.LangMirBSDKorn), // only allows empty lists with newlines?
	),
	fileTest(
		[]string{"$({ foo; })"},
		langFile(cmdSubst(stmt(
			block(litStmt("foo")),
		))),
	),
	fileTest(
		[]string{
			"$( (echo foo bar) )",
			"$( (echo foo bar))",
			"`(echo foo bar)`",
		},
		langFile(cmdSubst(stmt(
			subshell(litStmt("echo", "foo", "bar")),
		))),
	),
	fileTest(
		[]string{"$( (echo foo bar) )", "$((echo foo bar) )"},
		langFile(cmdSubst(stmt(
			subshell(litStmt("echo", "foo", "bar")),
		)), dialect.LangBashLike|dialect.LangKshLike|dialect.LangZsh),
	),
	fileTest(
		[]string{"$( (echo a) | (echo b) )", "$((echo a) | (echo b))", "$((echo a)|(echo b))"},
		langFile(cmdSubst(stmt(&BinaryCmd{
			Op: Pipe,
			X:  stmt(subshell(litStmt("echo", "a"))),
			Y:  stmt(subshell(litStmt("echo", "b"))),
		})), dialect.LangBashLike|dialect.LangKshLike|dialect.LangZsh),
	),
	fileTest(
		[]string{"( (echo a) || echo b)", "((echo a) || echo b)", "((echo a)||echo b)"},
		langFile(subshell(stmt(&BinaryCmd{
			Op: OrStmt,
			X:  stmt(subshell(litStmt("echo", "a"))),
			Y:  litStmt("echo", "b"),
		})), dialect.LangBashLike|dialect.LangKshLike|dialect.LangZsh),
	),
	fileTest(
		[]string{"echo $( (a b c) )", "echo $((a b c))"},
		langFile(call(
			litWord("echo"),
			word(cmdSubst(stmt(subshell(litStmt("a", "b", "c"))))),
		), dialect.LangBashLike|dialect.LangKshLike),
	),
	fileTest(
		[]string{"( (a $op b) )", "((a $op b))"},
		langFile(subshell(stmt(subshell(stmt(call(
			litWord("a"),
			word(litParamExp("op")),
			litWord("b"),
		))))), dialect.LangBashLike|dialect.LangKshLike),
	),
	fileTest(
		[]string{"( ([ -f a ] || [ -f b ]) )", "(([ -f a ] || [ -f b ]))"},
		langFile(subshell(stmt(subshell(stmt(&BinaryCmd{
			Op: OrStmt,
			X:  litStmt("[", "-f", "a", "]"),
			Y:  litStmt("[", "-f", "b", "]"),
		})))), dialect.LangBashLike|dialect.LangKshLike),
	),
	fileTest(
		[]string{"$()"},
		langFile(cmdSubst()),
	),
	fileTest(
		[]string{
			"$(\n\t(a)\n\tb\n)",
			"$( (a); b)",
			"`(a); b`",
		},
		langFile(cmdSubst(
			stmt(subshell(litStmt("a"))),
			litStmt("b"),
		)),
	),
	fileTest(
		[]string{
			`$(echo \')`,
			"`" + `echo \\'` + "`",
		},
		langFile(cmdSubst(litStmt("echo", `\'`))),
	),
	fileTest(
		[]string{
			`$(echo \\)`,
			"`" + `echo \\\\` + "`",
		},
		langFile(cmdSubst(litStmt("echo", `\\`))),
	),
	fileTest(
		[]string{
			`$(echo '\' 'a\b' "\\" "a\a")`,
			"`" + `echo '\' 'a\\b' "\\\\" "a\a"` + "`",
		},
		langFile(cmdSubst(stmt(call(
			litWord("echo"),
			word(sglQuoted(`\`)),
			word(sglQuoted(`a\b`)),
			word(dblQuoted(lit(`\\`))),
			word(dblQuoted(lit(`a\a`))),
		)))),
	),
	fileTest(
		[]string{
			"$(echo $(x))",
			"`echo \\`x\\``",
		},
		langFile(cmdSubst(stmt(call(
			litWord("echo"),
			word(cmdSubst(litStmt("x"))),
		)))),
	),
	fileTest(
		[]string{
			"$($(foo bar))",
			"`\\`foo bar\\``",
		},
		langFile(cmdSubst(stmt(call(
			word(cmdSubst(litStmt("foo", "bar"))),
		)))),
	),
	// In a backquote command substitution within double quotes,
	// backslashes escape double quotes as well. See issue #1083.
	fileTest(
		[]string{
			`"$(echo "foobar")"`,
			"\"`echo \\\"foobar\\\"`\"",
		},
		langFile(word(dblQuoted(cmdSubst(stmt(call(
			litWord("echo"),
			word(dblQuoted(lit("foobar"))),
		)))))),
	),
	fileTest(
		[]string{
			`"$(echo '"')"`,
			"\"`echo '\\\"'`\"",
		},
		langFile(word(dblQuoted(cmdSubst(stmt(call(
			litWord("echo"),
			word(sglQuoted(`"`)),
		)))))),
	),
	fileTest(
		[]string{"$( (a) | b)"},
		langFile(cmdSubst(
			stmt(&BinaryCmd{
				Op: Pipe,
				X:  stmt(subshell(litStmt("a"))),
				Y:  litStmt("b"),
			}),
		)),
	),
	fileTest(
		[]string{`"$( (foo) )"`},
		langFile(dblQuoted(cmdSubst(stmt(
			subshell(litStmt("foo")),
		)))),
	),
	fileTest(
		[]string{"\"foo\\\nbar\""},
		langFile(dblQuoted(lit("foo"), lit("bar"))),
	),
	fileTest(
		[]string{"'foo\\\nbar'", "'foo\\\r\nbar'"},
		langFile(sglQuoted("foo\\\nbar")),
	),
	fileTest(
		[]string{"$({ echo; })", "`{ echo; }`"},
		langFile(cmdSubst(stmt(
			block(litStmt("echo")),
		))),
	),
	fileTest(
		[]string{`{foo}`},
		langFile(litWord(`{foo}`)),
		langFile(block(litStmt("foo")), dialect.LangZsh),
	),
	fileTest(
		[]string{`{"foo"`},
		langFile(word(lit("{"), dblQuoted(lit("foo")))),
		langSkip(dialect.LangZsh),
	),
	fileTest(
		[]string{`foo"bar"`, "fo\\\no\"bar\"", "fo\\\r\no\"bar\""},
		langFile(word(lit("foo"), dblQuoted(lit("bar")))),
	),
	fileTest(
		[]string{`!foo`},
		langFile(litWord(`!foo`)),
	),
	fileTest(
		[]string{"$(foo bar)", "`foo bar`"},
		langFile(cmdSubst(litStmt("foo", "bar"))),
	),
	fileTest(
		[]string{"$(foo | bar)", "`foo | bar`"},
		langFile(cmdSubst(
			stmt(&BinaryCmd{
				Op: Pipe,
				X:  litStmt("foo"),
				Y:  litStmt("bar"),
			}),
		)),
	),
	fileTest(
		[]string{"$(foo | >f)", "`foo | >f`"},
		langFile(cmdSubst(
			stmt(&BinaryCmd{
				Op: Pipe,
				X:  litStmt("foo"),
				Y: &Stmt{Redirs: []*Redirect{{
					Op:   RdrOut,
					Word: litWord("f"),
				}}},
			}),
		)),
	),
	fileTest(
		[]string{"$(foo $(b1 b2))"},
		langFile(cmdSubst(stmt(call(
			litWord("foo"),
			word(cmdSubst(litStmt("b1", "b2"))),
		)))),
	),
	fileTest(
		[]string{`"$(foo "bar")"`},
		langFile(dblQuoted(cmdSubst(stmt(call(
			litWord("foo"),
			word(dblQuoted(lit("bar"))),
		))))),
	),
	fileTest(
		[]string{"$(foo)", "`fo\\\no`"},
		langFile(cmdSubst(litStmt("foo"))),
	),
	fileTest(
		[]string{"foo $(bar)", "foo `bar`"},
		langFile(call(
			litWord("foo"),
			word(cmdSubst(litStmt("bar"))),
		)),
	),
	fileTest(
		[]string{"$(foo 'bar')", "`foo 'bar'`"},
		langFile(cmdSubst(stmt(call(
			litWord("foo"),
			word(sglQuoted("bar")),
		)))),
	),
	fileTest(
		[]string{`$(foo "bar")`, "`foo \"bar\"`"},
		langFile(cmdSubst(stmt(call(
			litWord("foo"),
			word(dblQuoted(lit("bar"))),
		)))),
	),
	fileTest(
		[]string{`"$(foo "bar")"`, "\"`foo \"bar\"`\""},
		langFile(dblQuoted(cmdSubst(stmt(call(
			litWord("foo"),
			word(dblQuoted(lit("bar"))),
		))))),
	),
	fileTest(
		[]string{"${ foo;}", "${\nfoo; }", "${\n\tfoo; }", "${\tfoo;}"},
		langFile(&CmdSubst{
			Stmts:    litStmts("foo"),
			TempFile: true,
		}, dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:1: `${ stmts;}` is a bash/mksh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{"${\n\tfoo\n\tbar\n}", "${ foo; bar;}"},
		langFile(&CmdSubst{
			Stmts:    litStmts("foo", "bar"),
			TempFile: true,
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"${|foo;}", "${| foo; }"},
		langFile(&CmdSubst{
			Stmts:    litStmts("foo"),
			ReplyVar: true,
		}, dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:1: `${|stmts;}` is a bash/mksh feature; tried parsing as LANG", dialect.LangPOSIX),
		langErr2("1:1: `${|stmts;}` is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	fileTest(
		[]string{"${|\n\tfoo\n\tbar\n}", "${|foo; bar;}"},
		langFile(&CmdSubst{
			Stmts:    litStmts("foo", "bar"),
			ReplyVar: true,
		}, dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:1: `${|stmts;}` is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	fileTest(
		[]string{`"${ foo;}"`, `"${ foo; }"`},
		langFile(dblQuoted(&CmdSubst{
			Stmts:    litStmts("foo"),
			TempFile: true,
		}), dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:2: `${ stmts;}` is a bash/mksh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`"${|foo;}"`, `"${| foo; }"`},
		langFile(dblQuoted(&CmdSubst{
			Stmts:    litStmts("foo"),
			ReplyVar: true,
		}), dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:2: `${|stmts;}` is a bash/mksh feature; tried parsing as LANG", dialect.LangPOSIX),
		langErr2("1:2: `${|stmts;}` is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	fileTest(
		[]string{`${ foo;}bar`},
		langFile(word(&CmdSubst{
			Stmts:    litStmts("foo"),
			TempFile: true,
		}, lit("bar")), dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:1: `${ stmts;}` is a bash/mksh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`"$foo"`},
		langFile(dblQuoted(litParamExp("foo"))),
	),
	fileTest(
		[]string{`"#foo"`},
		langFile(dblQuoted(lit("#foo"))),
	),
	fileTest(
		[]string{`$2foo $3[bar] "ba$4z"`},
		langFile(call(
			word(litParamExp("2"), lit("foo")),
			word(litParamExp("3"), lit("[bar]")),
			word(dblQuoted(lit("ba"), litParamExp("4"), lit("z"))),
		)),
	),
	fileTest(
		[]string{`$@a $*a $#a $$a $?a $!a $-a $0a $30a $_a`},
		langFile(call(
			word(litParamExp("@"), lit("a")),
			word(litParamExp("*"), lit("a")),
			word(litParamExp("#"), lit("a")),
			word(litParamExp("$"), lit("a")),
			word(litParamExp("?"), lit("a")),
			word(litParamExp("!"), lit("a")),
			word(litParamExp("-"), lit("a")),
			word(litParamExp("0"), lit("a")),
			word(litParamExp("3"), lit("0a")),
			word(litParamExp("_a")),
		)),
		langSkip(dialect.LangZsh), // TODO: $#a parses as ParamExp, but $!a does not
	),
	fileTest(
		[]string{`"$!"`},
		langFile(dblQuoted(litParamExp("!"))),
	),
	fileTest(
		[]string{`"$#" $#"$foo" $#`},
		langFile(call(
			word(dblQuoted(litParamExp("#"))),
			word(litParamExp("#"), dblQuoted(litParamExp("foo"))),
			word(litParamExp("#")),
		)),
	),
	fileTest(
		[]string{`"$+" $+"$foo" $+`},
		langFile(call(
			word(dblQuoted(lit("$"), lit("+"))),
			word(lit("$"), lit("+"), dblQuoted(litParamExp("foo"))),
			word(lit("$"), lit("+")),
		)),
	),
	fileTest(
		[]string{`"$%" $%"$foo" $%foo`},
		langFile(call(
			word(dblQuoted(lit("$"), lit("%"))),
			word(lit("$"), lit("%"), dblQuoted(litParamExp("foo"))),
			word(lit("$"), lit("%foo")),
		)),
	),
	fileTest(
		[]string{`$="$foo" $~"$foo" $^"$foo"`},
		langFile(call(
			word(lit("$"), lit("="), dblQuoted(litParamExp("foo"))),
			word(lit("$"), lit("~"), dblQuoted(litParamExp("foo"))),
			word(lit("$"), lit("^"), dblQuoted(litParamExp("foo"))),
		)),
	),
	fileTest(
		[]string{`$`, `$ #`},
		langFile(litWord("$")),
	),
	fileTest(
		[]string{`${@} ${*} ${#} ${$} ${?} ${!} ${0} ${29} ${-}`},
		langFile(call(
			word(&ParamExp{Param: lit("@")}),
			word(&ParamExp{Param: lit("*")}),
			word(&ParamExp{Param: lit("#")}),
			word(&ParamExp{Param: lit("$")}),
			word(&ParamExp{Param: lit("?")}),
			word(&ParamExp{Param: lit("!")}),
			word(&ParamExp{Param: lit("0")}),
			word(&ParamExp{Param: lit("29")}),
			word(&ParamExp{Param: lit("-")}),
		)),
	),
	fileTest(
		[]string{`${#$} ${#@} ${#*} ${##}`},
		langFile(call(
			word(&ParamExp{Length: true, Param: lit("$")}),
			word(&ParamExp{Length: true, Param: lit("@")}),
			word(&ParamExp{Length: true, Param: lit("*")}),
			word(&ParamExp{Length: true, Param: lit("#")}),
		)),
	),
	fileTest(
		[]string{`${foo}`},
		langFile(&ParamExp{Param: lit("foo")}),
	),
	fileTest(
		[]string{`${}`},
		langErr2("1:3: invalid parameter name"),
		langFile(&ParamExp{}, dialect.LangZsh),
		langFile(litWord(`${}`), langLazyParamExp),
	),
	fileTest(
		[]string{`echo ${(%):-%x} "${.sh.file}"y ${@a@} ${$x}`},
		langFile(call(
			litWord("echo"),
			litWord(`${(%):-%x}`),
			word(dblQuoted(lit(`${.sh.file}`)), lit("y")),
			litWord(`${@a@}`),
			litWord(`${$x}`),
		), langLazyParamExp),
		langSkip(dialect.LangKsh93),
	),
	fileTest(
		[]string{`echo ${@ x} ${a b} ${foo;} ${foo]} ${1a} ${#<} ${foo*} ${%<}`},
		langFile(call(
			litWord("echo"),
			litWord(`${@ x}`),
			litWord(`${a b}`),
			litWord(`${foo;}`),
			litWord(`${foo]}`),
			litWord(`${1a}`),
			litWord(`${#<}`),
			litWord(`${foo*}`),
			litWord(`${%<}`),
		), langLazyParamExp),
	),
	fileTest(
		[]string{`echo "${a[@](a|b)}" ${a[1]x} ${#a[1]x} ${@[@]} ${2[@]} ${!<} ${!"x"}`},
		langFile(call(
			litWord("echo"),
			word(dblQuoted(lit(`${a[@](a|b)}`))),
			litWord(`${a[1]x}`),
			litWord(`${#a[1]x}`),
			litWord(`${@[@]}`),
			litWord(`${2[@]}`),
			litWord(`${!<}`),
			litWord(`${!"x"}`),
		), dialect.LangBashLike|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`echo ${x"y"} "${@"x"}" ${#"x"} ${x'y'}`},
		langFile(call(
			litWord("echo"),
			litWord(`${x"y"}`),
			word(dblQuoted(lit(`${@"x"}`))),
			litWord(`${#"x"}`),
			litWord(`${x'y'}`),
		), langLazyParamExp),
		flipConfirm2(dialect.LangPOSIX), // dash rejects a quote right after the parameter
	),
	fileTest(
		[]string{`echo ${!(a|b)}`},
		langFile(call(litWord("echo"), litWord(`${!(a|b)}`)), langLazyParamExp),
		shellBugConfirm2(dialect.LangBash, "an extglob makes the check run the input, which fails with bad substitution"),
	),
	fileTest(
		[]string{"if true; then x=${.sh.file}; fi\necho ok"},
		langFile([]*Stmt{
			stmt(&IfClause{
				Cond: litStmts("true"),
				Then: []*Stmt{stmt(&CallExpr{Assigns: []*Assign{{
					Name:  lit("x"),
					Value: litWord(`${.sh.file}`),
				}}})},
			}),
			litStmt("echo", "ok"),
		}, langLazyParamExp),
		langSkip(dialect.LangKsh93),
	),
	fileTest(
		[]string{`${foo}"bar"`},
		langFile(word(
			&ParamExp{Param: lit("foo")},
			dblQuoted(lit("bar")),
		)),
	),
	fileTest(
		[]string{`$a/b $a-b $a:b $a}b $a]b $a.b $a,b $a*b $a_b $a2b`},
		langFile(call(
			word(litParamExp("a"), lit("/b")),
			word(litParamExp("a"), lit("-b")),
			word(litParamExp("a"), lit(":b")),
			word(litParamExp("a"), lit("}b")),
			word(litParamExp("a"), lit("]b")),
			word(litParamExp("a"), lit(".b")),
			word(litParamExp("a"), lit(",b")),
			word(litParamExp("a"), lit("*b")),
			word(litParamExp("a_b")),
			word(litParamExp("a2b")),
		)),
	),
	fileTest(
		[]string{`$aàb $àb $,b`},
		langFile(call(
			word(litParamExp("a"), lit("àb")),
			word(lit("$"), lit("àb")),
			word(lit("$"), lit(",b")),
		)),
	),
	fileTest(
		[]string{"$à", "$\\\nà", "$\\\r\nà"},
		langFile(word(lit("$"), lit("à"))),
	),
	fileTest(
		[]string{"$foobar", "$foo\\\nbar"},
		langFile(call(
			word(litParamExp("foobar")),
		)),
	),
	fileTest(
		[]string{"$foo\\bar"},
		langFile(call(
			word(litParamExp("foo"), lit("\\bar")),
		)),
	),
	fileTest(
		[]string{`echo -e "$foo\nbar"`},
		langFile(call(
			litWord("echo"), litWord("-e"),
			word(dblQuoted(
				litParamExp("foo"), lit(`\nbar`),
			)),
		)),
	),
	fileTest(
		[]string{`${foo-bar}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Exp: &Expansion{
				Op:   DefaultUnset,
				Word: litWord("bar"),
			},
		}),
	),
	fileTest(
		[]string{`${foo+}"bar"`},
		langFile(word(
			&ParamExp{
				Param: lit("foo"),
				Exp:   &Expansion{Op: AlternateUnset},
			},
			dblQuoted(lit("bar")),
		)),
	),
	fileTest(
		[]string{`${foo:=<"bar"}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Exp: &Expansion{
				Op:   AssignUnsetOrNull,
				Word: word(lit("<"), dblQuoted(lit("bar"))),
			},
		}),
	),
	fileTest(
		[]string{
			"${foo:=b${c}$(d)}",
			"${foo:=b${c}`d`}",
		},
		langFile(&ParamExp{
			Param: lit("foo"),
			Exp: &Expansion{
				Op: AssignUnsetOrNull,
				Word: word(
					lit("b"),
					&ParamExp{Param: lit("c")},
					cmdSubst(litStmt("d")),
				),
			},
		}),
	),
	fileTest(
		[]string{`${foo?"${bar}"}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Exp: &Expansion{
				Op: ErrorUnset,
				Word: word(dblQuoted(
					&ParamExp{Param: lit("bar")},
				)),
			},
		}),
	),
	fileTest(
		[]string{`${foo:?bar1 bar2}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Exp: &Expansion{
				Op:   ErrorUnsetOrNull,
				Word: litWord("bar1 bar2"),
			},
		}),
	),
	fileTest(
		[]string{`${a:+b}${a:-b}${a=b}`},
		langFile(word(
			&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   AlternateUnsetOrNull,
					Word: litWord("b"),
				},
			},
			&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   DefaultUnsetOrNull,
					Word: litWord("b"),
				},
			},
			&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   AssignUnset,
					Word: litWord("b"),
				},
			},
		)),
	),
	fileTest(
		[]string{`${3:-'$x'}`},
		langFile(&ParamExp{
			Param: lit("3"),
			Exp: &Expansion{
				Op:   DefaultUnsetOrNull,
				Word: word(sglQuoted("$x")),
			},
		}),
	),
	fileTest(
		[]string{`${@:-$x}`},
		langFile(&ParamExp{
			Param: lit("@"),
			Exp: &Expansion{
				Op:   DefaultUnsetOrNull,
				Word: word(litParamExp("x")),
			},
		}),
	),
	fileTest(
		[]string{`${var#*'="'}`},
		langFile(&ParamExp{
			Param: lit("var"),
			Exp: &Expansion{
				Op:   RemSmallPrefix,
				Word: word(lit("*"), sglQuoted(`="`)),
			},
		}),
	),
	fileTest(
		[]string{`${var/'a'/b'c'd}`},
		langFile(&ParamExp{
			Param: lit("var"),
			Repl: &Replace{
				Orig: word(sglQuoted("a")),
				With: word(lit("b"), sglQuoted("c"), lit("d")),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo%bar}${foo%%bar*}`},
		langFile(word(
			&ParamExp{
				Param: lit("foo"),
				Exp: &Expansion{
					Op:   RemSmallSuffix,
					Word: litWord("bar"),
				},
			},
			&ParamExp{
				Param: lit("foo"),
				Exp: &Expansion{
					Op:   RemLargeSuffix,
					Word: litWord("bar*"),
				},
			},
		)),
	),
	fileTest(
		[]string{`${3#bar}${-##bar*}`},
		langFile(word(
			&ParamExp{
				Param: lit("3"),
				Exp: &Expansion{
					Op:   RemSmallPrefix,
					Word: litWord("bar"),
				},
			},
			&ParamExp{
				Param: lit("-"),
				Exp: &Expansion{
					Op:   RemLargePrefix,
					Word: litWord("bar*"),
				},
			},
		)),
	),
	fileTest(
		[]string{`${foo%?}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Exp: &Expansion{
				Op:   RemSmallSuffix,
				Word: litWord("?"),
			},
		}),
	),
	fileTest(
		[]string{"foo=force_expansion\necho ${foo:#bar}"},
		langErr2("2:11: ${name:#arg} is a zsh feature; tried parsing as LANG"),
		langFile(stmts(
			&CallExpr{Assigns: litAssigns("foo=force_expansion")},
			call(litWord("echo"), word(&ParamExp{
				Param: lit("foo"),
				Exp: &Expansion{
					Op:   MatchEmpty,
					Word: litWord("bar"),
				},
			})),
		), dialect.LangZsh),
		flipConfirm2(dialect.LangMirBSDKorn), // TODO: why is this a valid substitution in mksh?
	),
	fileTest(
		[]string{"foo=force_expansion\necho ${foo:|bar}"},
		langErr2("2:11: ${name:|arg} is a zsh feature; tried parsing as LANG"),
		langFile(stmts(
			&CallExpr{Assigns: litAssigns("foo=force_expansion")},
			call(litWord("echo"), word(&ParamExp{
				Param: lit("foo"),
				Exp: &Expansion{
					Op:   ArrayExclude,
					Word: litWord("bar"),
				},
			})),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{"foo=force_expansion\necho ${foo:*bar}"},
		langErr2("2:11: ${name:*arg} is a zsh feature; tried parsing as LANG"),
		langFile(stmts(
			&CallExpr{Assigns: litAssigns("foo=force_expansion")},
			call(litWord("echo"), word(&ParamExp{
				Param: lit("foo"),
				Exp: &Expansion{
					Op:   ArrayIntersect,
					Word: litWord("bar"),
				},
			})),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[1]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("1"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:6: arrays are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`${foo[ 1 ]}`},
		printsAs(`${foo[1]}`),
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("1"),
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`${foo[ 1 ]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord(" 1 "),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`$foo[1]`},
		langFile(&ParamExp{
			Short: true,
			Param: lit("foo"),
			Index: litWord("1"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`a$foo[1]b`},
		langFile(word(lit("a"), litParamExp("foo"), lit("[1]b"))),
		langFile(word(
			lit("a"),
			&ParamExp{
				Short: true,
				Param: lit("foo"),
				Index: litWord("1"),
			},
			lit("b"),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{`"a$foo[1]b"`},
		langFile(dblQuoted(
			lit("a"),
			&ParamExp{
				Short: true,
				Param: lit("foo"),
				Index: litWord("1"),
			},
			lit("b"),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[1,3]}`, `${foo[ 1 , 3 ]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: &BinaryArithm{
				Op: Comma,
				X:  litWord("1"),
				Y:  litWord("3"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:6: arrays are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`${foo[1,3]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("1,3"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[ 1 , 3 ]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord(" 1 , 3 "),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${var[1][2]}`},
		langFile(&ParamExp{
			Param:  lit("var"),
			Index:  litWord("1"),
			Extras: &ParamExtras{Subscripts: []ArithmExpr{litWord("2")}},
		}, dialect.LangZsh),
		langFile(&ParamExp{
			Param:  lit("var"),
			Index:  litWord("1"),
			Extras: &ParamExtras{Elems: []RefElem{{Index: litWord("2")}}},
		}, dialect.LangBashLike|dialect.LangKsh93),
		langErr2("1:9: multiple subscripts are a zsh feature; tried parsing as LANG", dialect.LangMirBSDKorn),
		langErr2("1:6: arrays are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`${var[(r)f*][1,2][-1]:-x}`},
		langFile(&ParamExp{
			Param: lit("var"),
			Index: &FlagsArithm{
				Flags: lit("r"),
				X:     litWord("f*"),
			},
			Extras: &ParamExtras{Subscripts: []ArithmExpr{litWord("1,2"), litWord("-1")}},
			Exp:    &Expansion{Op: DefaultUnsetOrNull, Word: litWord("x")},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${var[1][2]:u}`},
		langFile(&ParamExp{
			Param: lit("var"),
			Index: litWord("1"),
			Extras: &ParamExtras{
				Subscripts: []ArithmExpr{litWord("2")},
				Modifiers:  litWords("u"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${a:(1):(2)}`},
		langFile(&ParamExp{
			Param: lit("a"),
			Slice: &Slice{
				Offset: parenArit(litWord("1")),
				Length: parenArit(litWord("2")),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:4: slicing is a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`${args[cmd,#]}`},
		langFile(&ParamExp{
			Param: lit("args"),
			Index: &BinaryArithm{
				Op: Comma,
				X:  litWord("cmd"),
				Y:  litWord("#"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
		langFile(&ParamExp{
			Param: lit("args"),
			Index: litWord("cmd,#"),
		}, dialect.LangZsh),
		langErr2("1:7: arrays are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`${foo[1,-1]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: &BinaryArithm{
				Op: Comma,
				X:  litWord("1"),
				Y: &UnaryArithm{
					Op: Minus,
					X:  litWord("1"),
				},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("1,-1"),
		}, dialect.LangZsh),
		langErr2("1:6: arrays are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`${@[-1]}`},
		langFile(&ParamExp{
			Param: lit("@"),
			Index: litWord("-1"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${*[-1]}`},
		langFile(&ParamExp{
			Param: lit("*"),
			Index: litWord("-1"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`$foo[1,3]`},
		langFile(&ParamExp{
			Short: true,
			Param: lit("foo"),
			Index: litWord("1,3"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${signals[(i)QUIT]}`},
		langFile(&ParamExp{
			Param: lit("signals"),
			Index: &FlagsArithm{
				Flags: lit("i"),
				X:     litWord("QUIT"),
			},
		}, dialect.LangZsh),
		langFile(&ParamExp{
			Param: lit("signals"),
			Index: litWord("(i)QUIT"),
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"$((${base}#ff + $b#11))", "$(( ${base}#ff + $b#11 ))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Add,
			X:  word(&ParamExp{Param: lit("base")}, lit("#ff")),
			Y:  word(litParamExp("b"), lit("#11")),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{"((n = ${base}#ff))"},
		langFile(arithmCmd(&BinaryArithm{
			Op: Assgn,
			X:  litWord("n"),
			Y:  word(&ParamExp{Param: lit("base")}, lit("#ff")),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{"$((x$foo = 42))", "$(( x$foo = 42 ))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Assgn,
			X:  word(lit("x"), litParamExp("foo")),
			Y:  litWord("42"),
		}), dialect.LangAll),
	),
	fileTest(
		[]string{"((x$foo++))", "(( x$foo++ ))"},
		langFile(arithmCmd(&UnaryArithm{
			Op:   Inc,
			Post: true,
			X:    word(lit("x"), litParamExp("foo")),
		}), dialect.LangAll&^dialect.LangPOSIX),
	),
	fileTest(
		[]string{"$(($0 = 2))", "$(($0=2))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Assgn,
			X:  word(litParamExp("0")),
			Y:  litWord("2"),
		}), dialect.LangAll),
	),
	fileTest(
		[]string{"$(($(a) = 2))", "$(($(a)=2))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Assgn,
			X:  word(cmdSubst(litStmt("a"))),
			Y:  litWord("2"),
		}), dialect.LangAll),
	),
	fileTest(
		[]string{"let $0++"},
		langFile(letClause(&UnaryArithm{
			Op:   Inc,
			Post: true,
			X:    word(litParamExp("0")),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"$((1$x = 2))"},
		langErr2("1:8: `=` must follow a name", dialect.LangAll),
		flipConfirm2(dialect.LangAll), // shells only reject the name when running
	),
	fileTest(
		[]string{"$((a[1][2]))", "$(( a[1][2] ))"},
		langFile(arithmExp(word(&ParamExp{
			Short:  true,
			Param:  lit("a"),
			Index:  litWord("1"),
			Extras: &ParamExtras{Elems: []RefElem{{Index: litWord("2")}}},
		})), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{"((a[1][2] = 3))", "(( a[1][2] = 3 ))"},
		langFile(arithmCmd(&BinaryArithm{
			Op: Assgn,
			X: word(&ParamExp{
				Short:  true,
				Param:  lit("a"),
				Index:  litWord("1"),
				Extras: &ParamExtras{Elems: []RefElem{{Index: litWord("2")}}},
			}),
			Y: litWord("3"),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
		printsAs("((a[1][2] = 3))"),
	),
	fileTest(
		[]string{"$((1[2]))"},
		langFile(word(cmdSubst(stmt(subshell(litStmt("1[2]"))))), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
		printsAs("$( (1[2]) )"),
		langErr2("1:5: `[` must follow a name like a[i]", dialect.LangPOSIX|dialect.LangZsh),
		flipConfirm2(dialect.LangPOSIX|dialect.LangZsh), // shells only reject the subscript when running
	),
	fileTest(
		[]string{"$((.5))"},
		langFile(arithmExp(litWord(".5")), dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"$((1 + .5))"},
		langFile(arithmExp(&BinaryArithm{Op: Add, X: litWord("1"), Y: litWord(".5")}), dialect.LangZsh|dialect.LangKsh93),
		langErr2("1:8: floating point arithmetic is a zsh/ksh93 feature; tried parsing as LANG", dialect.LangBash|dialect.LangPOSIX|dialect.LangMirBSDKorn),
		flipConfirm2(dialect.LangBash|dialect.LangPOSIX|dialect.LangMirBSDKorn), // shells only reject the number when running
	),
	fileTest(
		[]string{"$((.5))"},
		langErr2("1:4: floating point arithmetic is a zsh/ksh93 feature; tried parsing as LANG", dialect.LangBash|dialect.LangPOSIX|dialect.LangMirBSDKorn),
		flipConfirm2(dialect.LangBash|dialect.LangPOSIX|dialect.LangMirBSDKorn), // shells only reject the number when running
	),
	fileTest(
		[]string{"echo ${foo[1 2]}"},
		langFile(call(litWord("echo"), word(&ParamExp{
			Param: lit("foo"),
			Index: litWord("1 2"),
		})), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"m=([:]=: [a b]=1 [a.b]=2 [\"x]\"]=3 [$(echo ])]=4 [i + 1]=5)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("m"),
			Array: &ArrayExpr{Elems: []*ArrayElem{
				{Index: litWord(":"), Value: litWord(":")},
				{Index: litWord("a b"), Value: litWord("1")},
				{Index: litWord("a.b"), Value: litWord("2")},
				{Index: word(dblQuoted(lit("x]"))), Value: litWord("3")},
				{Index: word(cmdSubst(litStmt("echo", "]"))), Value: litWord("4")},
				{Index: &BinaryArithm{Op: Add, X: litWord("i"), Y: litWord("1")}, Value: litWord("5")},
			}},
		}}}, dialect.LangBash|dialect.LangKsh93),
	),
	fileTest(
		[]string{"f() { m=([:]=1); }\ndeclare -A m\nm[:]=2\necho \"${n[:]}\""},
		langFile([]*Stmt{
			stmt(&FuncDecl{
				Parens: true,
				Name:   lit("f"),
				Body: stmt(block(stmt(&CallExpr{Assigns: []*Assign{{
					Name:  lit("m"),
					Array: &ArrayExpr{Elems: []*ArrayElem{{Index: litWord(":"), Value: litWord("1")}}},
				}}}))),
			}),
			stmt(&DeclClause{Variant: lit("declare"), Args: []*Assign{
				{Naked: true, Value: litWord("-A")},
				{Naked: true, Name: lit("m")},
			}}),
			stmt(&CallExpr{Assigns: []*Assign{{Name: lit("m"), Index: litWord(":"), Value: litWord("2")}}}),
			stmt(call(litWord("echo"), word(dblQuoted(&ParamExp{Param: lit("n"), Index: litWord(":")})))),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{`${ZSH_VERSION[(s:.:w)2]}`},
		langFile(&ParamExp{
			Param: lit("ZSH_VERSION"),
			Index: &FlagsArithm{
				Flags: lit("s:.:w"),
				X:     litWord("2"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`$foo[(r)pattern]`},
		langFile(&ParamExp{
			Short: true,
			Param: lit("foo"),
			Index: &FlagsArithm{
				Flags: lit("r"),
				X:     litWord("pattern"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${array[(i)]}`},
		langFile(&ParamExp{
			Param: lit("array"),
			Index: &FlagsArithm{
				Flags: lit("i"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${array[(i)--]}`},
		langFile(&ParamExp{
			Param: lit("array"),
			Index: &FlagsArithm{
				Flags: lit("i"),
				X:     litWord("--"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${array[(R)/*]}`},
		langFile(&ParamExp{
			Param: lit("array"),
			Index: &FlagsArithm{
				Flags: lit("R"),
				X:     litWord("/*"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${array[(i)&]}`},
		langFile(&ParamExp{
			Param: lit("array"),
			Index: &FlagsArithm{
				Flags: lit("i"),
				X:     litWord("&"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[(r)ab,(r)cd]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: &FlagsArithm{
				Flags: lit("r"),
				X:     litWord("ab,(r)cd"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[(n:2:)4]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: &FlagsArithm{
				Flags: lit("n:2:"),
				X:     litWord("4"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[(1+1)*2]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("(1+1)*2"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[(1+1)*$x]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: word(lit("(1+1)*"), litParamExp("x")),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${foo[a\\\nb]}"},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: word(lit("a"), lit("b")),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[(e)*]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: &FlagsArithm{
				Flags: lit("e"),
				X:     litWord("*"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[-1]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: &UnaryArithm{
				Op: Minus,
				X:  litWord("1"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("-1"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[i + 1]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("i + 1"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[foo-bar]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("foo-bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`$foo[foo-bar]`},
		langFile(&ParamExp{
			Short: true,
			Param: lit("foo"),
			Index: litWord("foo-bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[foo:bar]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("foo:bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[foo bar]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("foo bar"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[x?y!z]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("x?y!z"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[a\]b]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord(`a\]b`),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[a[b]c]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("a[b]c"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo["k"]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord(`"k"`),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[$k-1]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: word(litParamExp("k"), lit("-1")),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[${k}-1]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: word(&ParamExp{Param: lit("k")}, lit("-1")),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[$(cmd)-x]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: word(cmdSubst(litStmt("cmd")), lit("-x")),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[$bar[1]]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: word(&ParamExp{
				Short: true,
				Param: lit("bar"),
				Index: litWord("1"),
			}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`((foo[foo-bar]))`},
		langFile(arithmCmd(word(&ParamExp{
			Short: true,
			Param: lit("foo"),
			Index: litWord("foo-bar"),
		})), dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[@]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("@"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[*]-etc}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("*"),
			Exp: &Expansion{
				Op:   DefaultUnset,
				Word: litWord("etc"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[bar]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: litWord("bar"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[$bar]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: word(litParamExp("bar")),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo[${bar}]}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Index: word(&ParamExp{Param: lit("bar")}),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo:1}`, `${foo: 1 }`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{Offset: litWord("1")},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:6: slicing is a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`${foo:1:2}`, `${foo: 1 : 2 }`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{
				Offset: litWord("1"),
				Length: litWord("2"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo:a:b}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{
				Offset: litWord("a"),
				Length: litWord("b"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`${foo:1:-2}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{
				Offset: litWord("1"),
				Length: &UnaryArithm{Op: Minus, X: litWord("2")},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn), // TODO: zsh -n is buggy here
	),
	fileTest(
		[]string{`${foo::+3}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{
				Length: &UnaryArithm{Op: Plus, X: litWord("3")},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo: -1}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{
				Offset: &UnaryArithm{Op: Minus, X: litWord("1")},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo: +2+3}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{
				Offset: &BinaryArithm{
					Op: Add,
					X:  &UnaryArithm{Op: Plus, X: litWord("2")},
					Y:  litWord("3"),
				},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo:a?1:2:3}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{
				Offset: &BinaryArithm{
					Op: TernQuest,
					X:  litWord("a"),
					Y: &BinaryArithm{
						Op: TernColon,
						X:  litWord("1"),
						Y:  litWord("2"),
					},
				},
				Length: litWord("3"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`${foo/a/b}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{Orig: litWord("a"), With: litWord("b")},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:6: search and replace is a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{"${foo/ /\t}"},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{Orig: litWord(" "), With: litWord("\t")},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo/[/]-}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{Orig: litWord("["), With: litWord("]-")},
		}, dialect.LangBash|dialect.LangMirBSDKorn), // TODO: zsh parses as a pattern?
	),
	fileTest(
		[]string{`${foo/bar/b/a/r}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl: &Replace{
				Orig: litWord("bar"),
				With: litWord("b/a/r"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo/$a/$'\''}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl: &Replace{
				Orig: word(litParamExp("a")),
				With: word(sglDQuoted(`\'`)),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo//b1/b2}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl: &Replace{
				All:  true,
				Orig: litWord("b1"),
				With: litWord("b2"),
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo//}`, `${foo///}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{All: true},
		}, dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo//}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{All: true},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{`${foo////}`, `${foo///}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{All: true, Orig: litWord("/")},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{`${foo///b1/b2}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{All: true, Orig: litWord("/b1"), With: litWord("b2")},
		}, dialect.LangBash),
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{All: true, With: litWord("b1/b2")},
		}, dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo/-//}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{Orig: litWord("-"), With: litWord("/")},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo//#/}`, `${foo//#}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{All: true, Orig: litWord("#")},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo//[42]/}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Repl:  &Replace{All: true, Orig: litWord("[42]")},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`${a^b} ${a^^b} ${a,b} ${a,,b}`},
		langFile(call(
			word(&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   UpperFirst,
					Word: litWord("b"),
				},
			}),
			word(&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   UpperAll,
					Word: litWord("b"),
				},
			}),
			word(&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   LowerFirst,
					Word: litWord("b"),
				},
			}),
			word(&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   LowerAll,
					Word: litWord("b"),
				},
			}),
		), dialect.LangBash),
	),
	fileTest(
		[]string{`${a@E} ${b@a} ${@@Q} ${!ref@P}`},
		langFile(call(
			word(&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   OtherParamOps,
					Word: litWord("E"),
				},
			}),
			word(&ParamExp{
				Param: lit("b"),
				Exp: &Expansion{
					Op:   OtherParamOps,
					Word: litWord("a"),
				},
			}),
			word(&ParamExp{
				Param: lit("@"),
				Exp: &Expansion{
					Op:   OtherParamOps,
					Word: litWord("Q"),
				},
			}),
			word(&ParamExp{
				Excl:  true,
				Param: lit("ref"),
				Exp: &Expansion{
					Op:   OtherParamOps,
					Word: litWord("P"),
				},
			}),
		), dialect.LangBash),
	),
	fileTest(
		[]string{`${a@K} ${b@k}`},
		langFile(call(
			word(&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   OtherParamOps,
					Word: litWord("K"),
				},
			}),
			word(&ParamExp{
				Param: lit("b"),
				Exp: &Expansion{
					Op:   OtherParamOps,
					Word: litWord("k"),
				},
			}),
		), dialect.LangBash),
	),
	fileTest(
		[]string{`${a@Q} ${b@#}`},
		langFile(call(
			word(&ParamExp{
				Param: lit("a"),
				Exp: &Expansion{
					Op:   OtherParamOps,
					Word: litWord("Q"),
				},
			}),
			word(&ParamExp{
				Param: lit("b"),
				Exp: &Expansion{
					Op:   OtherParamOps,
					Word: litWord("#"),
				},
			}),
		), dialect.LangMirBSDKorn),
		langErr2("1:4: this expansion operator is a bash/mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	fileTest(
		[]string{`${#foo}`},
		langFile(&ParamExp{
			Length: true,
			Param:  lit("foo"),
		}),
	),
	fileTest(
		[]string{`${%foo}`},
		langFile(&ParamExp{
			Width: true,
			Param: lit("foo"),
		}, dialect.LangMirBSDKorn),
		langErr2("1:1: `${%foo}` is a mksh feature; tried parsing as LANG", dialect.LangKsh93),
	),
	fileTest(
		[]string{`${!foo} ${!bar[@]}`},
		langFile(call(
			word(&ParamExp{
				Excl:  true,
				Param: lit("foo"),
			}),
			word(&ParamExp{
				Excl:  true,
				Param: lit("bar"),
				Index: litWord("@"),
			}),
		), dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:1: `${!foo}` is a bash/mksh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{`${!foo*} ${!bar@}`},
		langFile(call(
			word(&ParamExp{
				Excl:  true,
				Param: lit("foo"),
				Names: NamesPrefix,
			}),
			word(&ParamExp{
				Excl:  true,
				Param: lit("bar"),
				Names: NamesPrefixWords,
			}),
		), dialect.LangBash|dialect.LangKsh93),
		langErr2("1:1: `${!foo}` is a bash/mksh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
		langErr2("1:1: `${!foo*}` is a bash/ksh93 feature; tried parsing as LANG", dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`${#?}`},
		langFile(call(
			word(&ParamExp{Length: true, Param: lit("?")}),
		)),
	),
	fileTest(
		[]string{`${#-foo} ${#?bar}`},
		langFile(call(
			word(&ParamExp{
				Param: lit("#"),
				Exp: &Expansion{
					Op:   DefaultUnset,
					Word: litWord("foo"),
				},
			}),
			word(&ParamExp{
				Param: lit("#"),
				Exp: &Expansion{
					Op:   ErrorUnset,
					Word: litWord("bar"),
				},
			}),
		)),
		langSkip(dialect.LangZsh),
	),
	fileTest(
		[]string{`${##2} ${###}`},
		langFile(call(
			word(&ParamExp{
				Param: lit("#"),
				Exp: &Expansion{
					Op:   RemSmallPrefix,
					Word: litWord("2"),
				},
			}),
			word(&ParamExp{
				Param: lit("#"),
				Exp:   &Expansion{Op: RemLargePrefix},
			}),
		)),
	),
	fileTest(
		[]string{`"${foo}"`},
		langFile(dblQuoted(&ParamExp{Param: lit("foo")})),
	),
	fileTest(
		[]string{`"(foo)"`},
		langFile(dblQuoted(lit("(foo)"))),
	),
	fileTest(
		[]string{`"${foo}>"`},
		langFile(dblQuoted(
			&ParamExp{Param: lit("foo")},
			lit(">"),
		)),
	),
	fileTest(
		[]string{`"$(foo)"`, "\"`foo`\""},
		langFile(dblQuoted(cmdSubst(litStmt("foo")))),
	),
	fileTest(
		[]string{
			`"$(foo bar)"`,
			`"$(foo  bar)"`,
			"\"`foo bar`\"",
			"\"`foo  bar`\"",
		},
		langFile(dblQuoted(cmdSubst(litStmt("foo", "bar")))),
	),
	fileTest(
		[]string{`'${foo}'`},
		langFile(sglQuoted("${foo}")),
	),
	fileTest(
		[]string{"$((1))"},
		langFile(arithmExp(litWord("1"))),
	),
	fileTest(
		[]string{"$((1 + 3))", "$((1+3))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Add,
			X:  litWord("1"),
			Y:  litWord("3"),
		})),
	),
	fileTest(
		[]string{`"$((foo))"`},
		langFile(dblQuoted(arithmExp(
			litWord("foo"),
		))),
	),
	fileTest(
		[]string{`$((a)) b`},
		langFile(call(
			word(arithmExp(litWord("a"))),
			litWord("b"),
		)),
	),
	fileTest(
		[]string{`$((arr[0]++))`},
		langFile(arithmExp(&UnaryArithm{
			Op: Inc, Post: true,
			X: word(&ParamExp{
				Short: true,
				Param: lit("arr"),
				Index: litWord("0"),
			}),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`$((++arr[0]))`},
		langFile(arithmExp(&UnaryArithm{
			Op: Inc,
			X: word(&ParamExp{
				Short: true,
				Param: lit("arr"),
				Index: litWord("0"),
			}),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`$((${a:-1}))`},
		langFile(arithmExp(word(&ParamExp{
			Param: lit("a"),
			Exp: &Expansion{
				Op:   DefaultUnsetOrNull,
				Word: litWord("1"),
			},
		})), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"$((5 * 2 - 1))", "$((5*2-1))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Sub,
			X: &BinaryArithm{
				Op: Mul,
				X:  litWord("5"),
				Y:  litWord("2"),
			},
			Y: litWord("1"),
		})),
	),
	fileTest(
		[]string{"$((i | 13))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Or,
			X:  litWord("i"),
			Y:  litWord("13"),
		})),
	),
	fileTest(
		[]string{
			"$(((a) + ((b))))",
			"$((\n(a) + \n(\n(b)\n)\n))",
		},
		langFile(arithmExp(&BinaryArithm{
			Op: Add,
			X:  parenArit(litWord("a")),
			Y:  parenArit(parenArit(litWord("b"))),
		})),
	),
	fileTest(
		[]string{
			"$((3 % 7))",
			"$((3\n% 7))",
			"$((3\\\n % 7))",
			"$((3\\\r\n % 7))",
		},
		langFile(arithmExp(&BinaryArithm{
			Op: Rem,
			X:  litWord("3"),
			Y:  litWord("7"),
		})),
	),
	fileTest(
		[]string{`"$((1 / 3))"`},
		langFile(dblQuoted(arithmExp(&BinaryArithm{
			Op: Quo,
			X:  litWord("1"),
			Y:  litWord("3"),
		}))),
	),
	fileTest(
		[]string{"$((2 ** 10))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Pow,
			X:  litWord("2"),
			Y:  litWord("10"),
		})),
	),
	fileTest(
		[]string{`$(((1) ^ 3))`},
		langFile(arithmExp(&BinaryArithm{
			Op: Xor,
			X:  parenArit(litWord("1")),
			Y:  litWord("3"),
		})),
	),
	fileTest(
		[]string{`$((1 >> (3 << 2)))`},
		langFile(arithmExp(&BinaryArithm{
			Op: Shr,
			X:  litWord("1"),
			Y: parenArit(&BinaryArithm{
				Op: Shl,
				X:  litWord("3"),
				Y:  litWord("2"),
			}),
		})),
	),
	fileTest(
		[]string{`$((-(1)))`},
		langFile(arithmExp(&UnaryArithm{
			Op: Minus,
			X:  parenArit(litWord("1")),
		})),
	),
	fileTest(
		[]string{`$((i++))`},
		langFile(arithmExp(&UnaryArithm{
			Op:   Inc,
			Post: true,
			X:    litWord("i"),
		})),
	),
	fileTest(
		[]string{`$((--i))`},
		langFile(arithmExp(&UnaryArithm{Op: Dec, X: litWord("i")})),
	),
	fileTest(
		[]string{`$((! i))`, `$((!i))`},
		langFile(arithmExp(&UnaryArithm{Op: Not, X: litWord("i")})),
	),
	fileTest(
		[]string{`$((~i))`},
		langFile(arithmExp(&UnaryArithm{Op: BitNegation, X: litWord("i")})),
	),
	fileTest(
		[]string{`((? ? 1 : ?))`, `((??1:?))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: TernQuest,
			X:  litWord("?"),
			Y:  &BinaryArithm{Op: TernColon, X: litWord("1"), Y: litWord("?")},
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`((x = ?))`, `((x=?))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Assgn, X: litWord("x"), Y: litWord("?"),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`((# > 2))`, `((#>2))`, `(( # > 2 ))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Gtr, X: litWord("#"), Y: litWord("2"),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`((! #))`, `((!#))`, `(( ! # ))`},
		langFile(arithmCmd(&UnaryArithm{Op: Not, X: litWord("#")}), dialect.LangZsh),
	),
	fileTest(
		[]string{`((#x == #_x))`, `((#x==#_x))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Eql,
			X:  &UnaryArithm{Op: CharCode, X: litWord("x")},
			Y:  &UnaryArithm{Op: CharCode, X: litWord("_x")},
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`((##$c + #$c))`, `((##$c+#$c))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Add,
			X:  &UnaryArithm{Op: LitCharCode, X: word(litParamExp("c"))},
			Y:  &UnaryArithm{Op: CharCode, X: word(litParamExp("c"))},
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`((##x + #\C-a))`, `((##x+#\C-a))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Add, X: litWord("##x"), Y: litWord(`#\C-a`),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`((++_X_$n))`},
		langFile(arithmCmd(&UnaryArithm{
			Op: Inc, X: word(lit("_X_"), litParamExp("n")),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`let --$a`},
		langFile(letClause(&UnaryArithm{
			Op: Dec, X: word(litParamExp("a")),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`((++"y"))`},
		langFile(arithmCmd(&UnaryArithm{
			Op: Inc, X: word(dblQuoted(lit("y"))),
		}), dialect.LangBash|dialect.LangKsh93|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`let "y"=3`},
		langFile(letClause(&BinaryArithm{
			Op: Assgn, X: word(dblQuoted(lit("y"))), Y: litWord("3"),
		}), dialect.LangBash|dialect.LangKsh93|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`((++(y)))`},
		langFile(arithmCmd(&UnaryArithm{
			Op: Inc, X: parenArit(litWord("y")),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`(((y) = 3))`, `(((y)=3))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Assgn, X: parenArit(litWord("y")), Y: litWord("3"),
		}), dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`((# y))`, `((##y))`, `(( # #y ))`},
		langFile(&ArithmCmd{Unsigned: true, X: litWord("y")}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`${x: #y:#z+1}`, `${x: # y:##z+1}`},
		langFile(&ParamExp{
			Param: lit("x"),
			Slice: &Slice{
				Offset: &UnaryArithm{Op: Unsigned, X: litWord("y")},
				Length: &UnaryArithm{Op: Unsigned, X: &BinaryArithm{
					Op: Add, X: litWord("z"), Y: litWord("1"),
				}},
			},
		}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`${x: #:1} ${x: ?:1}`, `${x: # :1} ${x: ? :1}`},
		langFile(call(
			word(&ParamExp{Param: lit("x"), Slice: &Slice{Offset: litWord("#"), Length: litWord("1")}}),
			word(&ParamExp{Param: lit("x"), Slice: &Slice{Offset: litWord("?"), Length: litWord("1")}}),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{`((.shadow.depth++))`},
		langFile(arithmCmd(&UnaryArithm{
			Op: Inc, Post: true, X: litWord(".shadow.depth"),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`${$((#p + 1))}`, `${$((#p+1))}`},
		langFile(&ParamExp{Extras: &ParamExtras{NestedParam: arithmExp(&BinaryArithm{
			Op: Add,
			X:  &UnaryArithm{Op: CharCode, X: litWord("p")},
			Y:  litWord("1"),
		})}}, dialect.LangZsh),
	),
	fileTest(
		[]string{`$((-! +i))`, `$((-!+i))`},
		langFile(arithmExp(&UnaryArithm{
			Op: Minus,
			X: &UnaryArithm{
				Op: Not,
				X:  &UnaryArithm{Op: Plus, X: litWord("i")},
			},
		})),
	),
	fileTest(
		[]string{`$((! ! i))`, `$((!!i))`},
		langFile(arithmExp(&UnaryArithm{
			Op: Not,
			X:  &UnaryArithm{Op: Not, X: litWord("i")},
		})),
	),
	fileTest(
		[]string{`$((~~i))`},
		langFile(arithmExp(&UnaryArithm{
			Op: BitNegation,
			X:  &UnaryArithm{Op: BitNegation, X: litWord("i")},
		})),
	),
	fileTest(
		[]string{`$((1 < 3))`},
		langFile(arithmExp(&BinaryArithm{
			Op: Lss,
			X:  litWord("1"),
			Y:  litWord("3"),
		})),
	),
	fileTest(
		[]string{`$((i = 2))`, `$((i=2))`},
		langFile(arithmExp(&BinaryArithm{
			Op: Assgn,
			X:  litWord("i"),
			Y:  litWord("2"),
		})),
	),
	fileTest(
		[]string{`((a[i] = 4))`, `((a[i]=4))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Assgn,
			X: word(&ParamExp{
				Short: true,
				Param: lit("a"),
				Index: litWord("i"),
			}),
			Y: litWord("4"),
		}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"$((a += 2, b -= 3))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Comma,
			X: &BinaryArithm{
				Op: AddAssgn,
				X:  litWord("a"),
				Y:  litWord("2"),
			},
			Y: &BinaryArithm{
				Op: SubAssgn,
				X:  litWord("b"),
				Y:  litWord("3"),
			},
		})),
	),
	fileTest(
		[]string{"$((a >>= 2, b <<= 3))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Comma,
			X: &BinaryArithm{
				Op: ShrAssgn,
				X:  litWord("a"),
				Y:  litWord("2"),
			},
			Y: &BinaryArithm{
				Op: ShlAssgn,
				X:  litWord("b"),
				Y:  litWord("3"),
			},
		})),
	),
	fileTest(
		[]string{"$((a ^^ 2))"},
		langFile(arithmExp(&BinaryArithm{
			Op: XorBool,
			X:  litWord("a"),
			Y:  litWord("2"),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{"$((a ^^= 2, b **= 3))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Comma,
			X: &BinaryArithm{
				Op: XorBoolAssgn,
				X:  litWord("a"),
				Y:  litWord("2"),
			},
			Y: &BinaryArithm{
				Op: PowAssgn,
				X:  litWord("b"),
				Y:  litWord("3"),
			},
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{"$((a &&= 2, b ||= 3))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Comma,
			X: &BinaryArithm{
				Op: AndBoolAssgn,
				X:  litWord("a"),
				Y:  litWord("2"),
			},
			Y: &BinaryArithm{
				Op: OrBoolAssgn,
				X:  litWord("b"),
				Y:  litWord("3"),
			},
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{"$((a == b && c > d))"},
		langFile(arithmExp(&BinaryArithm{
			Op: AndArit,
			X: &BinaryArithm{
				Op: Eql,
				X:  litWord("a"),
				Y:  litWord("b"),
			},
			Y: &BinaryArithm{
				Op: Gtr,
				X:  litWord("c"),
				Y:  litWord("d"),
			},
		})),
	),
	fileTest(
		[]string{"$((a != b))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Neq,
			X:  litWord("a"),
			Y:  litWord("b"),
		})),
	),
	fileTest(
		[]string{"$((a &= b))"},
		langFile(arithmExp(&BinaryArithm{
			Op: AndAssgn,
			X:  litWord("a"),
			Y:  litWord("b"),
		})),
	),
	fileTest(
		[]string{"$((a |= b))"},
		langFile(arithmExp(&BinaryArithm{
			Op: OrAssgn,
			X:  litWord("a"),
			Y:  litWord("b"),
		})),
	),
	fileTest(
		[]string{"$((a %= b))"},
		langFile(arithmExp(&BinaryArithm{
			Op: RemAssgn,
			X:  litWord("a"),
			Y:  litWord("b"),
		})),
	),
	fileTest(
		[]string{"$((a /= b))", "$((a/=b))"},
		langFile(arithmExp(&BinaryArithm{
			Op: QuoAssgn,
			X:  litWord("a"),
			Y:  litWord("b"),
		})),
	),
	fileTest(
		[]string{"$((a ^= b))"},
		langFile(arithmExp(&BinaryArithm{
			Op: XorAssgn,
			X:  litWord("a"),
			Y:  litWord("b"),
		})),
	),
	fileTest(
		[]string{"$((i *= 3))"},
		langFile(arithmExp(&BinaryArithm{
			Op: MulAssgn,
			X:  litWord("i"),
			Y:  litWord("3"),
		})),
	),
	fileTest(
		[]string{"$((2 >= 10))"},
		langFile(arithmExp(&BinaryArithm{
			Op: Geq,
			X:  litWord("2"),
			Y:  litWord("10"),
		})),
	),
	fileTest(
		[]string{"$((foo ? b1 : b2))"},
		langFile(arithmExp(&BinaryArithm{
			Op: TernQuest,
			X:  litWord("foo"),
			Y: &BinaryArithm{
				Op: TernColon,
				X:  litWord("b1"),
				Y:  litWord("b2"),
			},
		})),
	),
	fileTest(
		[]string{"$((1 ? a = 1 : 42))"},
		langFile(arithmExp(&BinaryArithm{
			Op: TernQuest,
			X:  litWord("1"),
			Y: &BinaryArithm{
				Op: TernColon,
				X: &BinaryArithm{
					Op: Assgn,
					X:  litWord("a"),
					Y:  litWord("1"),
				},
				Y: litWord("42"),
			},
		}), dialect.LangBash|dialect.LangPOSIX|dialect.LangMirBSDKorn|dialect.LangKsh93),
		langErr2("1:6: ternary operator missing `:` after `?`", dialect.LangZsh),
	),
	fileTest(
		[]string{"$((1 ? (a = 1) : 42))"},
		langFile(arithmExp(&BinaryArithm{
			Op: TernQuest,
			X:  litWord("1"),
			Y: &BinaryArithm{
				Op: TernColon,
				X: parenArit(&BinaryArithm{
					Op: Assgn,
					X:  litWord("a"),
					Y:  litWord("1"),
				}),
				Y: litWord("42"),
			},
		})),
	),
	fileTest(
		[]string{`$((a <= (1 || 2)))`},
		langFile(arithmExp(&BinaryArithm{
			Op: Leq,
			X:  litWord("a"),
			Y: parenArit(&BinaryArithm{
				Op: OrArit,
				X:  litWord("1"),
				Y:  litWord("2"),
			}),
		})),
	),
	fileTest(
		[]string{"foo$", "foo$\n"},
		langFile(word(lit("foo"), lit("$"))),
	),
	fileTest(
		[]string{"foo$", "foo$\\\n", "foo$\\\r\n"},
		langFile(word(lit("foo"), lit("$"))),
	),
	fileTest(
		[]string{`$''`},
		langFile(sglDQuoted(""), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(word(lit("$"), sglQuoted("")), dialect.LangPOSIX),
	),
	fileTest(
		[]string{`$""`},
		langFile(dblDQuoted(), dialect.LangBash|dialect.LangMirBSDKorn),
		langFile(word(lit("$"), dblQuoted()), dialect.LangPOSIX|dialect.LangZsh),
	),
	fileTest(
		[]string{`$'foo'`},
		langFile(sglDQuoted("foo"), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(word(lit("$"), sglQuoted("foo")), dialect.LangPOSIX),
	),
	fileTest(
		[]string{`$'f+oo${'`},
		langFile(sglDQuoted("f+oo${"), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"$'foo bar`'"},
		langFile(sglDQuoted("foo bar`"), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"$'a ${b} c'"},
		langFile(sglDQuoted("a ${b} c"), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`$"a ${b} c"`},
		langFile(dblDQuoted(
			lit("a "),
			&ParamExp{Param: lit("b")},
			lit(" c"),
		), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`"a $b c"`},
		langFile(dblQuoted(lit("a "), litParamExp("b"), lit(" c"))),
	),
	fileTest(
		[]string{`$"a $b c"`},
		langFile(dblDQuoted(
			lit("a "),
			litParamExp("b"),
			lit(" c"),
		), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"$'f\\'oo\n'"},
		langFile(sglDQuoted("f\\'oo\n"), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`$"foo"`},
		langFile(dblDQuoted(lit("foo")), dialect.LangBash|dialect.LangMirBSDKorn),
		langFile(word(lit("$"), dblQuoted(lit("foo"))), dialect.LangPOSIX),
	),
	fileTest(
		[]string{`$"foo$"`},
		langFile(dblDQuoted(lit("foo"), lit("$")), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`$"foo bar"`},
		langFile(dblDQuoted(lit("foo bar")), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`$'f\'oo'`},
		langFile(sglDQuoted(`f\'oo`), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`$"f\"oo"`},
		langFile(dblDQuoted(lit(`f\"oo`)), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`"foo$"`},
		langFile(dblQuoted(lit("foo"), lit("$"))),
	),
	fileTest(
		[]string{`"foo$$"`},
		langFile(dblQuoted(lit("foo"), litParamExp("$"))),
	),
	fileTest(
		[]string{`"a $\"b\" c"`},
		langFile(dblQuoted(lit(`a `), lit(`$`), lit(`\"b\" c`))),
	),
	fileTest(
		[]string{"$(foo$)", "`foo$`"},
		langFile(cmdSubst(
			stmt(call(word(lit("foo"), lit("$")))),
		)),
	),
	fileTest(
		[]string{"foo$bar"},
		langFile(word(lit("foo"), litParamExp("bar"))),
	),
	fileTest(
		[]string{"foo$(bar)"},
		langFile(word(lit("foo"), cmdSubst(litStmt("bar")))),
	),
	fileTest(
		[]string{"foo${bar}"},
		langFile(word(lit("foo"), &ParamExp{Param: lit("bar")})),
	),
	fileTest(
		[]string{"'foo${bar'"},
		langFile(sglQuoted("foo${bar")),
	),
	fileTest(
		[]string{"(foo)\nbar", "(foo); bar"},
		langFile([]Command{
			subshell(litStmt("foo")),
			litCall("bar"),
		}),
	),
	fileTest(
		[]string{"foo\n(bar)", "foo; (bar)"},
		langFile([]Command{
			litCall("foo"),
			subshell(litStmt("bar")),
		}),
	),
	fileTest(
		[]string{"foo\n(bar)", "foo; (bar)"},
		langFile([]Command{
			litCall("foo"),
			subshell(litStmt("bar")),
		}),
	),
	fileTest(
		[]string{
			"case $i in 1) foo ;; 2 | 3*) bar ;; esac",
			"case $i in 1) foo;; 2 | 3*) bar; esac",
			"case $i in (1) foo;; 2 | 3*) bar;; esac",
			"case $i\nin\n#etc\n1)\nfoo\n;;\n2 | 3*)\nbar\n;;\nesac",
		},
		langFile(&CaseClause{
			Word: word(litParamExp("i")),
			Items: []*CaseItem{
				{
					Op:       Break,
					Patterns: litWords("1"),
					Stmts:    litStmts("foo"),
				},
				{
					Op:       Break,
					Patterns: litWords("2", "3*"),
					Stmts:    litStmts("bar"),
				},
			},
		}),
	),
	fileTest(
		[]string{"case i in 1) a ;& 2) ;; esac"},
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{
				{
					Op:       Fallthrough,
					Patterns: litWords("1"),
					Stmts:    litStmts("a"),
				},
				{Op: Break, Patterns: litWords("2")},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"case i in 1) a ;; esac",
			"case i { 1) a ;; }",
			"case i {\n1) a ;;\n}",
		},
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: litWords("1"),
				Stmts:    litStmts("a"),
			}},
		}, dialect.LangKshLike|dialect.LangZsh),
	),
	fileTest(
		[]string{"case i in 1) a ;;& 2) b ;; esac"},
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{
				{
					Op:       Resume,
					Patterns: litWords("1"),
					Stmts:    litStmts("a"),
				},
				{
					Op:       Break,
					Patterns: litWords("2"),
					Stmts:    litStmts("b"),
				},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"case i in 1) a ;| 2) b ;; esac"},
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{
				{
					Op:       ResumeKorn,
					Patterns: litWords("1"),
					Stmts:    litStmts("a"),
				},
				{
					Op:       Break,
					Patterns: litWords("2"),
					Stmts:    litStmts("b"),
				},
			},
		}, dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:17: `|` can only immediately follow a statement", dialect.LangKsh93),
	),
	fileTest(
		[]string{"case $i in 1) cat <<EOF ;;\nfoo\nEOF\nesac"},
		langFile(&CaseClause{
			Word: word(litParamExp("i")),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: litWords("1"),
				Stmts: []*Stmt{{
					Cmd: litCall("cat"),
					Redirs: []*Redirect{{
						Op:   Hdoc,
						Word: litWord("EOF"),
						Hdoc: litWord("foo\n"),
					}},
				}},
			}},
		}),
	),
	fileTest(
		[]string{"case $a in (#i)n(o|)) foo ;; (#i)(y(es|)|)) bar ;; esac"},
		langFile(&CaseClause{
			Word: word(litParamExp("a")),
			Items: []*CaseItem{
				{
					Op:       Break,
					Patterns: []*Word{word(lit("("), lit("#i"), lit(")"), lit("n"), lit("(o|)"))},
					Stmts:    litStmts("foo"),
				},
				{
					Op:       Break,
					Patterns: []*Word{word(lit("("), lit("#i"), lit(")"), lit("(y(es|)|)"))},
					Stmts:    litStmts("bar"),
				},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"case i in (a|b)c) foo ;; (d)#) bar ;; (e)) baz ;; esac"},
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{
				{Op: Break, Patterns: []*Word{word(lit("("), lit("a"), lit("|"), lit("b"), lit(")"), lit("c"))}, Stmts: litStmts("foo")},
				{Op: Break, Patterns: []*Word{word(lit("("), lit("d"), lit(")"), lit("#"))}, Stmts: litStmts("bar")},
				{Op: Break, Patterns: []*Word{word(lit("("), lit("e"), lit(")"))}, Stmts: litStmts("baz")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		// `(a)` reads as a group in the first
		// pattern and `b` as the second one.
		[]string{"case i in (a)|b) foo ;; esac"},
		printsAs("case i in ((a) | b) foo ;; esac"),
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: []*Word{word(lit("("), lit("a"), lit(")")), litWord("b")},
				Stmts:    litStmts("foo"),
			}},
		}, dialect.LangZsh),
	),
	fileTest(
		// A group may hold empty alternatives, as in zsh's own completion
		// functions: (|l)server, (un|)esc(|ape) and (|scalar*).
		[]string{"case i in (|l)server) a ;; (un|)esc(|ape)) b ;; (|scalar*)) c ;; esac"},
		langFile(&CaseClause{
			Word: litWord("i"),
			Items: []*CaseItem{
				{Op: Break, Patterns: []*Word{word(lit("("), lit("|"), lit("l"), lit(")"), lit("server"))}, Stmts: litStmts("a")},
				{Op: Break, Patterns: []*Word{word(lit("("), lit("un"), lit("|"), lit(")"), lit("esc"), lit("(|ape)"))}, Stmts: litStmts("b")},
				{Op: Break, Patterns: []*Word{word(lit("("), lit("|"), lit("scalar*"), lit(")"))}, Stmts: litStmts("c")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		// zsh applies ${#name} to the result of any further operator,
		// as in ${#PREFIX%$hash*} and ${(M)#words:#--*}.
		[]string{"${#foo%x} ${#a:#p} ${#b/x/y}"},
		langFile(call(
			word(&ParamExp{
				Length: true,
				Param:  lit("foo"),
				Exp:    &Expansion{Op: RemSmallSuffix, Word: litWord("x")},
			}),
			word(&ParamExp{
				Length: true,
				Param:  lit("a"),
				Exp:    &Expansion{Op: MatchEmpty, Word: litWord("p")},
			}),
			word(&ParamExp{
				Length: true,
				Param:  lit("b"),
				Repl:   &Replace{Orig: litWord("x"), With: litWord("y")},
			}),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{"${(M)#words[1,CURRENT-1]:#*=*} ${#precommands:|builtin_precommands} ${#words[2,CURRENT-1]:#(-*|*=*)} ${#BUFFER:$highlight_start_index}"},
		langFile(call(
			word(&ParamExp{
				Extras: &ParamExtras{Flags: lit("M")},
				Length: true,
				Param:  lit("words"),
				Index:  litWord("1,CURRENT-1"),
				Exp:    &Expansion{Op: MatchEmpty, Word: litWord("*=*")},
			}),
			word(&ParamExp{
				Length: true,
				Param:  lit("precommands"),
				Exp:    &Expansion{Op: ArrayExclude, Word: litWord("builtin_precommands")},
			}),
			word(&ParamExp{
				Length: true,
				Param:  lit("words"),
				Index:  litWord("2,CURRENT-1"),
				Exp:    &Expansion{Op: MatchEmpty, Word: word(lit("(-*|*=*)"))},
			}),
			word(&ParamExp{
				Length: true,
				Param:  lit("BUFFER"),
				Slice:  &Slice{Offset: word(litParamExp("highlight_start_index"))},
			}),
		), dialect.LangZsh),
	),
	fileTest(
		// A qualifier or a group may start a pattern, as in
		// ((#b)([[:alpha:]]##):*) and ((scp|http(|s)|(|s)ftp):*).
		[]string{"case $cmd in ((#b)([[:alpha:]]##):*) a ;; ((scp|http(|s)|(|s)ftp):*) b ;; ((#i)include) c ;; ((input|owner|user)_pw) d ;; esac"},
		langFile(&CaseClause{
			Word: word(litParamExp("cmd")),
			Items: []*CaseItem{
				{Op: Break, Patterns: []*Word{word(lit("(#b)"), lit("([[:alpha:]]##)"), lit(":*"))}, Stmts: litStmts("a")},
				{Op: Break, Patterns: []*Word{word(lit("(scp|http(|s)|(|s)ftp)"), lit(":*"))}, Stmts: litStmts("b")},
				{Op: Break, Patterns: []*Word{word(lit("(#i)"), lit("include"))}, Stmts: litStmts("c")},
				{Op: Break, Patterns: []*Word{word(lit("(input|owner|user)"), lit("_pw"))}, Stmts: litStmts("d")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		// Blanks are part of a pattern within the parentheses, but not
		// those next to them or to a bar.
		[]string{"case a in (b  c| d) e ;; (*# X*) f ;; ((g h)|i\\ ) j ;; esac"},
		printsAs("case a in (b  c | d) e ;; (*# X*) f ;; ((g h) | i\\ ) j ;; esac"),
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{
				{Op: Break, Patterns: litWords("b  c", "d"), Stmts: litStmts("e")},
				{Op: Break, Patterns: litWords("*# X*"), Stmts: litStmts("f")},
				{Op: Break, Patterns: litWords("(g h)", "i\\ "), Stmts: litStmts("j")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		// The parentheses stay where the pattern needs them.
		[]string{"case a in b) c ;; (# d) e ;; (f) g ;; ( ) h ;; esac"},
		printsAs("case a in b) c ;; (# d) e ;; f) g ;; ( ) h ;; esac"),
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{
				{Op: Break, Patterns: litWords("b"), Stmts: litStmts("c")},
				{Op: Break, Patterns: litWords("# d"), Stmts: litStmts("e")},
				{Op: Break, Patterns: litWords("f"), Stmts: litStmts("g")},
				{Op: Break, Patterns: litWords(""), Stmts: litStmts("h")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"case a in (\n(#b)b ##(*)) c ;; esac"},
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: []*Word{word(lit("\n"), lit("(#b)"), lit("b ##"), lit("(*)"))},
				Stmts:    litStmts("c"),
			}},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"case a in (|b(|c)|d) e ;; (f|) g ;; (h||i) j ;; esac"},
		printsAs("case a in (| b(|c) | d) e ;; (f |) g ;; (h | | i) j ;; esac"),
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{
				{Op: Break, Patterns: []*Word{litWord(""), word(lit("b"), lit("(|c)")), litWord("d")}, Stmts: litStmts("e")},
				{Op: Break, Patterns: litWords("f", ""), Stmts: litStmts("g")},
				{Op: Break, Patterns: litWords("h", "", "i"), Stmts: litStmts("j")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"case a in |b) c ;; d||e) f ;; g|) h ;; esac"},
		printsAs("case a in | b) c ;; d | | e) f ;; g |) h ;; esac"),
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{
				{Op: Break, Patterns: litWords("", "b"), Stmts: litStmts("c")},
				{Op: Break, Patterns: litWords("d", "", "e"), Stmts: litStmts("f")},
				{Op: Break, Patterns: litWords("g", ""), Stmts: litStmts("h")},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"case a in (b c)d) e ;; (f g) | h) i ;; (j)<->) k ;; (l) >m ;; esac"},
		printsAs("case a in (b c)d) e ;; ((f g) | h) i ;; (j)<->) k ;; l) >m ;; esac"),
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{
				{Op: Break, Patterns: []*Word{word(lit("("), lit("b c"), lit(")"), lit("d"))}, Stmts: litStmts("e")},
				{Op: Break, Patterns: []*Word{word(lit("("), lit("f g"), lit(")")), litWord("h")}, Stmts: litStmts("i")},
				{Op: Break, Patterns: []*Word{word(lit("("), lit("j"), lit(")"), lit("<->"))}, Stmts: litStmts("k")},
				{Op: Break, Patterns: litWords("l"), Stmts: []*Stmt{{Redirs: []*Redirect{{Op: RdrOut, Word: litWord("m")}}}}},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"case a in b) ((c) || d) ;; esac"},
		printsAs("case a in b) ( (c) || d) ;; esac"),
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: litWords("b"),
				Stmts:    stmts(subshell(stmt(&BinaryCmd{Op: OrStmt, X: stmt(subshell(litStmt("c"))), Y: litStmt("d")}))),
			}},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"foo | while read a; do b; done"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X:  litStmt("foo"),
			Y: stmt(&WhileClause{
				Cond: []*Stmt{litStmt("read", "a")},

				Do: litStmts("b"),
			}),
		}),
	),
	fileTest(
		[]string{"while read l; do foo || bar; done"},
		langFile(&WhileClause{
			Cond: []*Stmt{litStmt("read", "l")},
			Do: stmts(&BinaryCmd{
				Op: OrStmt,
				X:  litStmt("foo"),
				Y:  litStmt("bar"),
			}),
		}),
	),
	fileTest(
		[]string{"echo if while"},
		langFile(litCall("echo", "if", "while")),
	),
	fileTest(
		[]string{"${foo}if"},
		langFile(word(&ParamExp{Param: lit("foo")}, lit("if"))),
	),
	fileTest(
		[]string{"$if'|'"},
		langFile(word(litParamExp("if"), sglQuoted("|"))),
	),
	fileTest(
		[]string{"if a; then b=; fi", "if a; then b=\nfi"},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: stmts(&CallExpr{Assigns: litAssigns("b=")}),
		}),
	),
	fileTest(
		[]string{"if a; then >f; fi", "if a; then >f\nfi"},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: []*Stmt{{
				Redirs: []*Redirect{
					{Op: RdrOut, Word: litWord("f")},
				},
			}},
		}),
	),
	fileTest(
		[]string{"if a; then (a); fi", "if a; then (a) fi"},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: stmts(subshell(litStmt("a"))),
		}),
	),
	fileTest(
		[]string{"a=b\nc=d", "a=b; c=d"},
		langFile([]Command{
			&CallExpr{Assigns: litAssigns("a=b")},
			&CallExpr{Assigns: litAssigns("c=d")},
		}),
	),
	fileTest(
		[]string{"foo && write | read"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X:  litStmt("foo"),
			Y: stmt(&BinaryCmd{
				Op: Pipe,
				X:  litStmt("write"),
				Y:  litStmt("read"),
			}),
		}),
	),
	fileTest(
		[]string{"write | read && bar"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: stmt(&BinaryCmd{
				Op: Pipe,
				X:  litStmt("write"),
				Y:  litStmt("read"),
			}),
			Y: litStmt("bar"),
		}),
	),
	fileTest(
		[]string{"foo >f | bar"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X: &Stmt{
				Cmd: litCall("foo"),
				Redirs: []*Redirect{
					{Op: RdrOut, Word: litWord("f")},
				},
			},
			Y: litStmt("bar"),
		}),
	),
	fileTest(
		[]string{"(foo) >f | bar"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X: &Stmt{
				Cmd: subshell(litStmt("foo")),
				Redirs: []*Redirect{
					{Op: RdrOut, Word: litWord("f")},
				},
			},
			Y: litStmt("bar"),
		}),
	),
	fileTest(
		[]string{"foo | >f"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X:  litStmt("foo"),
			Y: &Stmt{Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("f")},
			}},
		}),
	),
	fileTest(
		[]string{"[[ a ]]"},
		langFile(&TestClause{X: litWord("a")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:1: `[[ ]]` tests are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
		flipConfirm2(dialect.LangPOSIX), // dash runs it as a command
	),
	fileTest(
		[]string{"foo | [[ a ]]"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X:  litStmt("foo"),
			Y:  stmt(&TestClause{X: litWord("a")}),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langErr2("1:7: `[[ ]]` tests are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
		flipConfirm2(dialect.LangPOSIX), // dash runs it as a command
	),
	fileTest(
		[]string{"echo [[ a ]]"},
		langFile(litCall("echo", "[[", "a", "]]")),
	),
	fileTest(
		[]string{"]] a"},
		langErr2("1:1: `[[ ]]` tests are a bash/mksh/zsh/ksh93 feature; tried parsing as LANG", dialect.LangPOSIX),
		flipConfirm2(dialect.LangPOSIX), // dash runs it as a command
	),
	// Words after a prefix are never reserved.
	fileTest(
		[]string{"x=1 [[ a ]]"},
		langFile(&CallExpr{
			Assigns: litAssigns("x=1"),
			Args:    litWords("[[", "a", "]]"),
		}, dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{">f [[ a ]]\n>f ]] a\n>f select x\n>f function foo"},
		langFile([]*Stmt{
			{Cmd: litCall("[[", "a", "]]"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("]]", "a"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("select", "x"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("function", "foo"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
		}, dialect.LangPOSIX),
	),
	// Unlike zsh, other shells only reserve words which end or continue
	// a compound command when they start a command, so not after a redirect.
	fileTest(
		[]string{">f }\n>f then\n>f elif\n>f else\n>f fi\n>f do\n>f done\n>f esac\n>f !"},
		langFile([]*Stmt{
			{Cmd: litCall("}"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("then"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("elif"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("else"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("fi"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("do"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("done"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("esac"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
			{Cmd: litCall("!"), Redirs: []*Redirect{{Op: RdrOut, Word: litWord("f")}}},
		}, dialect.LangPOSIX|dialect.LangBash|dialect.LangMirBSDKorn),
		langErr2("1:4: `}` can only be used to close a block", dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a ]]\nb"},
		langFile(stmts(
			&TestClause{X: litWord("a")},
			litCall("b"),
		), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a > b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsAfter,
			X:  litWord("a"),
			Y:  litWord("b"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -prefix -c ]]"},
		langFile(&TestClause{X: &ModuleTest{
			Name: lit("-prefix"),
			Args: litWords("-c"),
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -between 1 a b || $s -pcre-match p && -suffix x ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: OrTest,
			X: &ModuleTest{
				Name: lit("-between"),
				Args: litWords("1", "a", "b"),
			},
			Y: &BinaryTest{
				Op: AndTest,
				X: &ModuleTest{
					Left: word(litParamExp("s")),
					Name: lit("-pcre-match"),
					Args: litWords("p"),
				},
				Y: &ModuleTest{
					Name: lit("-suffix"),
					Args: litWords("x"),
				},
			},
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -prefix ]]"},
		langFile(&TestClause{X: litWord("-prefix")}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -prefix == x ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsMatch,
			X:  litWord("-prefix"),
			Y:  litWord("x"),
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ 1 -nt 2 ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsNewer,
			X:  litWord("1"),
			Y:  litWord("2"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ 1 -eq 2 ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsEql,
			X:  litWord("1"),
			Y:  litWord("2"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -1 -eq -1 ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsEql,
			// TODO: parse as unary expressions
			X: litWord("-1"),
			Y: litWord("-1"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ +3 -eq 1+2 ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsEql,
			// TODO: parse as unary and binary expressions
			X: litWord("+3"),
			Y: litWord("1+2"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"[[ -R a ]]",
			"[[\n-R a\n]]",
		},
		langFile(&TestClause{X: &UnaryTest{
			Op: TsRefVar,
			X:  litWord("a"),
		}}, dialect.LangBash),
	),
	fileTest(
		// '#' in the middle of a word inside [[ ]] continues the word.
		[]string{"[[ -n $foo#bar ]]"},
		langFile(&TestClause{X: &UnaryTest{
			Op: TsNempStr,
			X:  word(litParamExp("foo"), lit("#bar")),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`[[ "a"#b == $(c)#d ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsMatch,
			X:  word(dblQuoted(lit("a")), lit("#b")),
			Y:  word(cmdSubst(litStmt("c")), lit("#d")),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -n ./(../)#(.jj)(#qN/) ]]"},
		langFile(&TestClause{X: &UnaryTest{
			Op: TsNempStr,
			X:  word(lit("./"), lit("(../)"), lit("#"), lit("(.jj)"), lit("(#qN/)")),
		}}, dialect.LangZsh),
	),
	// '#' after a newline or an operator inside [[ ]] starts a comment.
	fileTest(
		[]string{"[[ a ||\n# c\nb ]]"},
		printsAs("[[ a ||\n\t# c\n\tb ]]"),
		langFile(&TestClause{X: &BinaryTest{
			Op: OrTest,
			X:  litWord("a"),
			Y:  litWord("b"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a &&#c\nb ]]"},
		printsAs("[[ a && #c\n\tb ]]"),
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  litWord("a"),
			Y:  litWord("b"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[\n#c\na ]]"},
		printsAs("[[\n\t#c\n\ta ]]"),
		langFile(&TestClause{X: litWord("a")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ (#c\na)#c\n]]"},
		printsAs("[[ ( #c\n\ta) #c\n]]"),
		langFile(&TestClause{X: parenTest(litWord("a"))}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a ||\n#c\nb ]] | x"},
		printsAs("[[ a ||\n\t#c\n\tb ]] | x"),
		langFile(&BinaryCmd{
			Op: Pipe,
			X: stmt(&TestClause{X: &BinaryTest{
				Op: OrTest,
				X:  litWord("a"),
				Y:  litWord("b"),
			}}),
			Y: litStmt("x"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a <#c\nb ]]"},
		printsAs("[[ a < b ]] #c"),
		langErr2("1:7: a line break before an operand in `[[ ]]` is a zsh feature; tried parsing as LANG", dialect.LangBash),
		langErr2("1:7: a line break before an operand in `[[ ]]` is a zsh feature; tried parsing as mksh", dialect.LangMirBSDKorn),
		langFile(&TestClause{X: &BinaryTest{Op: TsBefore, X: litWord("a"), Y: litWord("b")}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -n\na\n&& b\n== c ]]"},
		printsAs("[[ -n a &&\n\tb == c ]]"),
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsNempStr, X: litWord("a")},
			Y:  &BinaryTest{Op: TsMatch, X: litWord("b"), Y: litWord("c")},
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -f || (-n) ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: OrTest,
			X:  litWord("-f"),
			Y:  &ParenTest{X: litWord("-n")},
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ !(-n a) ]]"},
		langFile(&TestClause{X: word(lit("!"), lit("(-n a)"))}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ 3 < b ]]", "[[ 3<b ]]"},
		langFile(&TestClause{X: &BinaryTest{Op: TsBefore, X: litWord("3"), Y: litWord("b")}}, dialect.LangKsh93),
	),
	fileTest(
		[]string{"[[ 12 < b ]]", "[[ 12<b ]]"},
		langFile(&TestClause{X: &BinaryTest{Op: TsBefore, X: litWord("12"), Y: litWord("b")}},
			dialect.LangMirBSDKorn|dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"[[ a == ]] ]]"},
		langFile(&TestClause{X: &BinaryTest{Op: TsMatch, X: litWord("a"), Y: litWord("]]")}}, dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"[[ a =~ \"b\"\n|| c ]]"},
		printsAs("[[ a =~ \"b\" ||\n\tc ]]"),
		langFile(&TestClause{X: &BinaryTest{
			Op: OrTest,
			X:  &BinaryTest{Op: TsReMatch, X: litWord("a"), Y: word(dblQuoted(lit("b")))},
			Y:  litWord("c"),
		}}, dialect.LangBash|dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"[[ a =~ ($b\nc) ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  word(lit("("), litParamExp("b"), lit("\nc)")),
		}}, dialect.LangBash|dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"[[ a =~ x<1-9>(b |$c)\"d)\" ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  word(lit("x<1-9>"), lit("(b |"), litParamExp("c"), lit(")"), dblQuoted(lit("d)"))),
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a =~ b;c|d)&[a ()b]'e'>f ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  word(lit("b;c|d)&[a ()b]"), sglQuoted("e"), lit(">f")),
		}}, dialect.LangKsh93),
	),
	fileTest(
		[]string{"[[ a =~ b ]]", "[[ a =~ b ]];"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  litWord("b"),
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{`[[ a =~ " foo "$bar ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y: word(
				dblQuoted(lit(" foo ")),
				litParamExp("bar"),
			),
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{`[[ a =~ foo"bar" ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y: word(
				lit("foo"),
				dblQuoted(lit("bar")),
			),
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{`[[ a =~ [ab](c |d) ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  litWord("[ab](c |d)"),
		}}, dialect.LangBash),
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  word(lit("[ab]"), lit("(c |d)")),
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{`[[ a =~ ( ]]<>;&) ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  litWord("( ]]<>;&)"),
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{`[[ a =~ ($foo) ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  word(lit("("), litParamExp("foo"), lit(")")),
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{`[[ a =~ (^${foo} |$foo x) ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y: word(
				lit("(^"),
				&ParamExp{Param: lit("foo")},
				lit(" |"),
				litParamExp("foo"),
				lit(" x)"),
			),
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{`[[ a =~ b\ c|d ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  litWord(`b\ c|d`),
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{`[[ a == -n ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsMatch,
			X:  litWord("a"),
			Y:  litWord("-n"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`[[ a == (b|c)* ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsMatch,
			X:  litWord("a"),
			Y:  word(lit("(b|c)"), lit("*")),
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{`[[ a == (#i)bar ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsMatch,
			X:  litWord("a"),
			Y:  word(lit("(#i)"), lit("bar")),
		}}, dialect.LangZsh),
	),
	fileTest(
		[]string{`echo (foo|bar).baz`},
		langFile(call(litWord("echo"), word(lit("(foo|bar)"), lit(".baz"))), dialect.LangZsh),
	),
	fileTest(
		[]string{`echo a(e:'b;c)':$d:) ((b)|"c")d`},
		langFile(call(
			litWord("echo"),
			word(lit("a"), lit("(e:"), sglQuoted("b;c)"), lit(":"), litParamExp("d"), lit(":)")),
			word(lit("((b)|"), dblQuoted(lit("c")), lit(")"), lit("d")),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo a(b|$(c (d e)f)g h)i"},
		langFile(call(
			litWord("echo"),
			word(
				lit("a"), lit("(b|"),
				cmdSubst(stmt(call(litWord("c"), word(lit("(d e)"), lit("f"))))),
				lit("g h)"), lit("i"),
			),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{"!(a b) && then(c)"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X:  stmt(call(word(lit("!"), lit("(a b)")))),
			Y:  stmt(call(word(lit("then"), lit("(c)")))),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`ls (#i)*.mod`},
		langFile(call(litWord("ls"), word(lit("(#i)"), lit("*.mod"))), dialect.LangZsh),
	),
	fileTest(
		[]string{`echo (y(es|)|\()`},
		langFile(call(litWord("echo"), litWord(`(y(es|)|\()`)), dialect.LangZsh),
	),
	fileTest(
		[]string{`[[ a =~ -n ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsReMatch,
			X:  litWord("a"),
			Y:  litWord("-n"),
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{"[[ a =~ b$ || c =~ d$ ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: OrTest,
			X: &BinaryTest{
				Op: TsReMatch,
				X:  litWord("a"),
				Y:  word(lit("b"), lit("$")),
			},
			Y: &BinaryTest{
				Op: TsReMatch,
				X:  litWord("c"),
				Y:  word(lit("d"), lit("$")),
			},
		}}, dialect.LangBash),
	),
	fileTest(
		[]string{"[[ -n $a ]]"},
		langFile(&TestClause{
			X: &UnaryTest{Op: TsNempStr, X: word(litParamExp("a"))},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ ! $a < 'b' ]]"},
		langFile(&TestClause{X: &UnaryTest{
			Op: TsNot,
			X: &BinaryTest{
				Op: TsBefore,
				X:  word(litParamExp("a")),
				Y:  word(sglQuoted("b")),
			},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"[[ ! -e $a ]]",
			"[[ ! -a $a ]]",
			"[[\n!\n-a $a\n]]",
		},
		langFile(&TestClause{X: &UnaryTest{
			Op: TsNot,
			X:  &UnaryTest{Op: TsExists, X: word(litParamExp("a"))},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"[[ a && b ]]",
			"[[\na &&\nb ]]",
			"[[\n\na &&\n\nb ]]",
		},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  litWord("a"),
			Y:  litWord("b"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ (a && b) ]]"},
		langFile(&TestClause{X: parenTest(&BinaryTest{
			Op: AndTest,
			X:  litWord("a"),
			Y:  litWord("b"),
		})}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"[[ a && (b) ]]",
			"[[ a &&\n(\nb) ]]",
		},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  litWord("a"),
			Y:  parenTest(litWord("b")),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ (a && b) || -f c ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: OrTest,
			X: parenTest(&BinaryTest{
				Op: AndTest,
				X:  litWord("a"),
				Y:  litWord("b"),
			}),
			Y: &UnaryTest{Op: TsRegFile, X: litWord("c")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"[[ -S a && -L b ]]",
			"[[ -S a && -h b ]]",
		},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsSocket, X: litWord("a")},
			Y:  &UnaryTest{Op: TsSmbLink, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -k a && -N b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsSticky, X: litWord("a")},
			Y:  &UnaryTest{Op: TsModif, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"[[ -G a && -O b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsGrpOwn, X: litWord("a")},
			Y:  &UnaryTest{Op: TsUsrOwn, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -d a && -c b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsDirect, X: litWord("a")},
			Y:  &UnaryTest{Op: TsCharSp, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -b a && -p b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsBlckSp, X: litWord("a")},
			Y:  &UnaryTest{Op: TsNmPipe, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -g a && -u b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsGIDSet, X: litWord("a")},
			Y:  &UnaryTest{Op: TsUIDSet, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -r a && -w b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsRead, X: litWord("a")},
			Y:  &UnaryTest{Op: TsWrite, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -x a && -s b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsExec, X: litWord("a")},
			Y:  &UnaryTest{Op: TsNoEmpty, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -t a && -z b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsFdTerm, X: litWord("a")},
			Y:  &UnaryTest{Op: TsEmpStr, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a ]] 2>b"},
		langFile(&Stmt{
			Cmd:    &TestClause{X: litWord("a")},
			Redirs: []*Redirect{{Op: RdrOut, N: lit("2"), Word: litWord("b")}},
		}, dialect.LangBashLike|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ -o a && -v b ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X:  &UnaryTest{Op: TsOptSet, X: litWord("a")},
			Y:  &UnaryTest{Op: TsVarSet, X: litWord("b")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a -ot b && c -ef d ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X: &BinaryTest{
				Op: TsOlder,
				X:  litWord("a"),
				Y:  litWord("b"),
			},
			Y: &BinaryTest{
				Op: TsDevIno,
				X:  litWord("c"),
				Y:  litWord("d"),
			},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a = b && c != d ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X: &BinaryTest{
				Op: TsMatchShort,
				X:  litWord("a"),
				Y:  litWord("b"),
			},
			Y: &BinaryTest{
				Op: TsNoMatch,
				X:  litWord("c"),
				Y:  litWord("d"),
			},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a -ne b && c -le d ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X: &BinaryTest{
				Op: TsNeq,
				X:  litWord("a"),
				Y:  litWord("b"),
			},
			Y: &BinaryTest{
				Op: TsLeq,
				X:  litWord("c"),
				Y:  litWord("d"),
			},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ c -ge d ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsGeq,
			X:  litWord("c"),
			Y:  litWord("d"),
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ a -lt b && c -gt d ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: AndTest,
			X: &BinaryTest{
				Op: TsLss,
				X:  litWord("a"),
				Y:  litWord("b"),
			},
			Y: &BinaryTest{
				Op: TsGtr,
				X:  litWord("c"),
				Y:  litWord("d"),
			},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"[[ 1.2 -gt 0.3 ]]"},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsGtr,
			X:  litWord("1.2"),
			Y:  litWord("0.3"),
		}}, dialect.LangZsh),
		// TODO: reject floating point here, just like with arithmetic expressions
		// langErr2(``, LangBash|LangMirBSDKorn),
	),
	fileTest(
		[]string{"declare -f func"},
		langFile(litStmt("declare", "-f", "func")),
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{
				{Naked: true, Value: litWord("-f")},
				{Naked: true, Name: lit("func")},
			},
		}, dialect.LangBashLike|dialect.LangZsh),
	),
	fileTest(
		[]string{"(local bar)"},
		langFile(subshell(stmt(&DeclClause{
			Variant: lit("local"),
			Args:    litAssigns("bar"),
		})), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(subshell(litStmt("local", "bar")), dialect.LangPOSIX|dialect.LangKsh93),
	),
	fileTest(
		[]string{"local {a,b}_c=1"},
		langFile(&DeclClause{
			Variant: lit("local"),
			Args:    []*Assign{{Naked: true, Value: litWord("{a,b}_c=1")}},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(litStmt("local", "{a,b}_c=1"), dialect.LangPOSIX|dialect.LangKsh93),
	),
	fileTest(
		[]string{"typeset"},
		langFile(&DeclClause{Variant: lit("typeset")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(litStmt("typeset"), dialect.LangPOSIX),
	),
	fileTest(
		[]string{"export bar"},
		langFile(&DeclClause{
			Variant: lit("export"),
			Args:    litAssigns("bar"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(litStmt("export", "bar"), dialect.LangPOSIX),
	),
	fileTest(
		[]string{"readonly -n"},
		langFile(&DeclClause{
			Variant: lit("readonly"),
			Args:    []*Assign{{Naked: true, Value: litWord("-n")}},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(litStmt("readonly", "-n"), dialect.LangPOSIX),
	),
	fileTest(
		[]string{"coproc nameref { a; }"},
		langFile(&CoprocClause{Name: litWord("nameref"), Stmt: stmt(block(litStmt("a")))}, dialect.LangBash),
	),
	fileTest(
		[]string{`((++"a[1]"))`},
		langFile(arithmCmd(&UnaryArithm{Op: Inc, X: word(dblQuoted(lit("a[1]")))}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{`(("a[$i]"++))`},
		langFile(arithmCmd(&UnaryArithm{Op: Inc, Post: true, X: word(dblQuoted(lit("a["), litParamExp("i"), lit("]")))}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{`(("a[1]" = 2))`},
		langFile(arithmCmd(&BinaryArithm{Op: Assgn, X: word(dblQuoted(lit("a[1]"))), Y: litWord("2")}), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"nameref bar="},
		langFile(&DeclClause{
			Variant: lit("nameref"),
			Args: []*Assign{{
				Name: lit("bar"),
			}},
		}, dialect.LangKshLike),
		langFile(litStmt("nameref", "bar="), dialect.LangAll&^dialect.LangKshLike),
	),
	fileTest(
		[]string{"declare -a +n -b$o foo=bar"},
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{
				{Naked: true, Value: litWord("-a")},
				{Naked: true, Value: litWord("+n")},
				{Naked: true, Value: word(lit("-b"), litParamExp("o"))},
				{Name: lit("foo"), Value: litWord("bar")},
			},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{
			"declare -a foo=(b1 $(b2))",
			"declare -a foo=(b1 `b2`)",
		},
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{
				{Naked: true, Value: litWord("-a")},
				{
					Name: lit("foo"),
					Array: arrValues(
						litWord("b1"),
						word(cmdSubst(litStmt("b2"))),
					),
				},
			},
		}, dialect.LangBash),
		langErr2("1:16: the `declare` builtin is a bash feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{"local -a foo=(b1)"},
		langFile(&DeclClause{
			Variant: lit("local"),
			Args: []*Assign{
				{Naked: true, Value: litWord("-a")},
				{
					Name:  lit("foo"),
					Array: arrValues(litWord("b1")),
				},
			},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"a=b local c"},
		langFile(&DeclClause{
			Variant: lit("local"),
			Args:    litAssigns("c"),
			Assigns: litAssigns("a=b"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(&CallExpr{
			Assigns: litAssigns("a=b"),
			Args:    litWords("local", "c"),
		}, dialect.LangPOSIX),
	),
	fileTest(
		[]string{"IFS=: local x=($(echo a:b))"},
		langFile(&DeclClause{
			Variant: lit("local"),
			Args: []*Assign{{
				Name:  lit("x"),
				Array: arrValues(word(cmdSubst(litStmt("echo", "a:b")))),
			}},
			Assigns: litAssigns("IFS=:"),
		}, dialect.LangBash|dialect.LangZsh),
		langErr2("1:15: the `local` builtin is a bash feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{"declare -A foo=([a]=b)"},
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{
				{Naked: true, Value: litWord("-A")},
				{
					Name: lit("foo"),
					Array: &ArrayExpr{Elems: []*ArrayElem{{
						Index: litWord("a"),
						Value: litWord("b"),
					}}},
				},
			},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"declare -A keys=([a.b]=1 [:]=: [8.4]='8')"},
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{
				{Naked: true, Value: litWord("-A")},
				{
					Name: lit("keys"),
					Array: &ArrayExpr{Elems: []*ArrayElem{
						{Index: litWord("a.b"), Value: litWord("1")},
						{Index: litWord(":"), Value: litWord(":")},
						{Index: litWord("8.4"), Value: word(sglQuoted("8"))},
					}},
				},
			},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"declare foo[a]="},
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{{
				Name:  lit("foo"),
				Index: litWord("a"),
			}},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"declare foo[*]"},
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{{
				Name:  lit("foo"),
				Index: litWord("*"),
				Naked: true,
			}},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{`declare foo["x y"]`},
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{{
				Name:  lit("foo"),
				Index: word(dblQuoted(lit("x y"))),
				Naked: true,
			}},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{`declare foo['x y']`},
		langFile(&DeclClause{
			Variant: lit("declare"),
			Args: []*Assign{{
				Name:  lit("foo"),
				Index: word(sglQuoted("x y")),
				Naked: true,
			}},
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"foo=([)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("foo"),
			Array: arrValues(litWord("[")),
		}}}, dialect.LangMirBSDKorn),
		langErr2("1:6: `[` must be followed by an expression", dialect.LangKsh93),
	),
	fileTest(
		[]string{
			"a && b=(c)\nd",
			"a && b=(c); d",
		},
		langFile(stmts(
			&BinaryCmd{
				Op: AndStmt,
				X:  litStmt("a"),
				Y: stmt(&CallExpr{Assigns: []*Assign{{
					Name:  lit("b"),
					Array: arrValues(litWord("c")),
				}}}),
			},
			litCall("d"),
		), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"declare -f $func >/dev/null"},
		langFile(&Stmt{
			Cmd: &DeclClause{
				Variant: lit("declare"),
				Args: []*Assign{
					{Naked: true, Value: litWord("-f")},
					{
						Naked: true,
						Value: word(litParamExp("func")),
					},
				},
			},
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("/dev/null")},
			},
		}, dialect.LangBash|dialect.LangZsh),
	),
	fileTest(
		[]string{"declare a\n{ x; }"},
		langFile(stmts(
			&DeclClause{
				Variant: lit("declare"),
				Args:    litAssigns("a"),
			},
			block(litStmt("x")),
		), dialect.LangBash),
	),
	fileTest(
		[]string{"eval a=b foo"},
		langFile(litStmt("eval", "a=b", "foo")),
	),
	fileTest(
		[]string{"time", "time\n"},
		langFile(litStmt("time"), dialect.LangPOSIX),
		langFile(&TimeClause{}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"time -p"},
		langFile(litStmt("time", "-p"), dialect.LangPOSIX),
		langFile(&TimeClause{PosixFormat: true}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"time -a"},
		langFile(litStmt("time", "-a"), dialect.LangPOSIX),
		langFile(&TimeClause{Stmt: litStmt("-a")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"time --"},
		langFile(litStmt("time", "--"), dialect.LangPOSIX),
		langFile(&TimeClause{Stmt: litStmt("--")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"time foo"},
		langFile(&TimeClause{Stmt: litStmt("foo")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"time { foo; }"},
		langFile(&TimeClause{Stmt: stmt(block(litStmt("foo")))}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"time\nfoo"},
		langFile([]*Stmt{
			stmt(&TimeClause{}),
			litStmt("foo"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"coproc foo bar"},
		langFile(litStmt("coproc", "foo", "bar")),
		langFile(&CoprocClause{Stmt: litStmt("foo", "bar")}, dialect.LangBashLike|dialect.LangZsh),
	),
	fileTest(
		[]string{"coproc name { foo; }"},
		langFile(&CoprocClause{
			Name: litWord("name"),
			Stmt: stmt(block(litStmt("foo"))),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"coproc $namevar { foo; }"},
		langFile(&CoprocClause{
			Name: word(litParamExp("namevar")),
			Stmt: stmt(block(litStmt("foo"))),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"coproc foo", "coproc foo;"},
		langFile(&CoprocClause{Stmt: litStmt("foo")}, dialect.LangBash),
	),
	fileTest(
		[]string{"coproc { foo; }"},
		langFile(&CoprocClause{
			Stmt: stmt(block(litStmt("foo"))),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"coproc (foo)"},
		langFile(&CoprocClause{
			Stmt: stmt(subshell(litStmt("foo"))),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"coproc name foo | bar"},
		langFile(&CoprocClause{
			Name: litWord("name"),
			Stmt: stmt(&BinaryCmd{
				Op: Pipe,
				X:  litStmt("foo"),
				Y:  litStmt("bar"),
			}),
		}, dialect.LangBash),
	),
	fileTest(
		[]string{"coproc $()", "coproc ``"},
		langFile(&CoprocClause{Stmt: stmt(call(
			word(cmdSubst()),
		))}, dialect.LangBash),
	),
	fileTest(
		[]string{`let i++`},
		langFile(letClause(
			&UnaryArithm{Op: Inc, Post: true, X: litWord("i")},
		), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(litStmt("let", "i++"), dialect.LangPOSIX),
	),
	fileTest(
		[]string{`let a++ b++ c +d`},
		langFile(letClause(
			&UnaryArithm{Op: Inc, Post: true, X: litWord("a")},
			&UnaryArithm{Op: Inc, Post: true, X: litWord("b")},
			litWord("c"),
			&UnaryArithm{Op: Plus, X: litWord("d")},
		), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`let ++i >/dev/null`},
		langFile(&Stmt{
			Cmd:    letClause(&UnaryArithm{Op: Inc, X: litWord("i")}),
			Redirs: []*Redirect{{Op: RdrOut, Word: litWord("/dev/null")}},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	// A blank and a '#' start a comment after let arguments, as after any words.
	fileTest(
		[]string{"let a\nc", "let a # b\nc", "let a  #b\nc", "let a #b # c\nc"},
		langFile([]*Stmt{stmt(letClause(litWord("a"))), litStmt("c")}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"let a#b"},
		langFile(letClause(litWord("a#b")), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	// let arguments are regular words, so unquoted shell metacharacters end them.
	fileTest(
		[]string{"let a|b"},
		printsAs("let a | b"),
		langFile(&BinaryCmd{
			Op: Pipe,
			X:  stmt(letClause(litWord("a"))),
			Y:  litStmt("b"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"let a&&b||c"},
		printsAs("let a && b || c"),
		langFile(&BinaryCmd{
			Op: OrStmt,
			X: stmt(&BinaryCmd{
				Op: AndStmt,
				X:  stmt(letClause(litWord("a"))),
				Y:  litStmt("b"),
			}),
			Y: litStmt("c"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"let a&b"},
		printsAs("let a &\nb"),
		langFile([]*Stmt{
			{
				Cmd:        letClause(litWord("a")),
				Background: true,
			},
			litStmt("b"),
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"let a>b<c"},
		printsAs("let a >b <c"),
		langFile(&Stmt{
			Cmd: letClause(litWord("a")),
			Redirs: []*Redirect{
				{Op: RdrOut, Word: litWord("b")},
				{Op: RdrIn, Word: litWord("c")},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			`let a=(1 + 2) b=3+4`,
			`let a=(1+2) b=3+4`,
		},
		langFile(letClause(
			&BinaryArithm{
				Op: Assgn,
				X:  litWord("a"),
				Y: parenArit(&BinaryArithm{
					Op: Add,
					X:  litWord("1"),
					Y:  litWord("2"),
				}),
			},
			&BinaryArithm{
				Op: Assgn,
				X:  litWord("b"),
				Y: &BinaryArithm{
					Op: Add,
					X:  litWord("3"),
					Y:  litWord("4"),
				},
			},
		), dialect.LangBash),
		langErr2("1:7: the `let` builtin is a bash feature; tried parsing as LANG", dialect.LangPOSIX),
	),
	fileTest(
		[]string{
			`let a=$(echo 3)`,
			"let a=`echo 3`",
		},
		langFile(letClause(
			&BinaryArithm{
				Op: Assgn,
				X:  litWord("a"),
				Y:  word(cmdSubst(litStmt("echo", "3"))),
			},
		), dialect.LangBash),
	),
	fileTest(
		[]string{"(foo-bar)"},
		langFile(subshell(litStmt("foo-bar"))),
	),
	fileTest(
		[]string{
			"let i++\nbar",
			"let i++ \nbar",
			"let i++; bar",
		},
		langFile(stmts(
			letClause(&UnaryArithm{
				Op:   Inc,
				Post: true,
				X:    litWord("i"),
			}),
			litCall("bar"),
		), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"let i++\nfoo=(bar)",
			"let i++; foo=(bar)",
			"let i++; foo=(bar)\n",
		},
		langFile(stmts(
			letClause(&UnaryArithm{
				Op:   Inc,
				Post: true,
				X:    litWord("i"),
			}),
			&CallExpr{Assigns: []*Assign{{
				Name:  lit("foo"),
				Array: arrValues(litWord("bar")),
			}}},
		), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{
			"case a in b) let i++ ;; esac",
			"case a in b) let i++;; esac",
		},
		langFile(&CaseClause{
			Word: word(lit("a")),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: litWords("b"),
				Stmts: stmts(letClause(&UnaryArithm{
					Op:   Inc,
					Post: true,
					X:    litWord("i"),
				})),
			}},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"a+=1"},
		langFile(&CallExpr{
			Assigns: []*Assign{{
				Append: true,
				Name:   lit("a"),
				Value:  litWord("1"),
			}},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
		langFile(litStmt("a+=1"), dialect.LangPOSIX),
	),
	fileTest(
		[]string{"b+=(2 3)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Append: true,
			Name:   lit("b"),
			Array:  arrValues(litWords("2", "3")...),
		}}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"a[1]=(b c)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("a"),
			Index: litWord("1"),
			Array: arrValues(litWords("b", "c")...),
		}}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"a[2]=b c[3]= d[x]+=e"},
		langFile(litStmt("a[2]=b", "c[3]=", "d[x]+=e"), dialect.LangPOSIX),
		langFile(&CallExpr{Assigns: []*Assign{
			{
				Name:  lit("a"),
				Index: litWord("2"),
				Value: litWord("b"),
			},
			{
				Name:  lit("c"),
				Index: litWord("3"),
			},
			{
				Name:   lit("d"),
				Index:  litWord("x"),
				Append: true,
				Value:  litWord("e"),
			},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"a[foo-bar]=b"},
		langFile(litStmt("a[foo-bar]=b"), dialect.LangPOSIX),
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("a"),
			Index: litWord("foo-bar"),
			Value: litWord("b"),
		}}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"typeset -A a=([foo-bar]=b)"},
		langFile(&DeclClause{
			Variant: lit("typeset"),
			Args: []*Assign{
				{Naked: true, Value: litWord("-A")},
				{
					Name: lit("a"),
					Array: &ArrayExpr{Elems: []*ArrayElem{{
						Index: litWord("foo-bar"),
						Value: litWord("b"),
					}}},
				},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"*[i]=x"},
		langFile(lit("*[i]=x")),
	),
	fileTest(
		[]string{"a[b] c"},
		langFile(litCall("a[b]", "c")),
	),
	fileTest(
		[]string{"x=y a[b]"},
		langFile(&CallExpr{
			Assigns: litAssigns("x=y"),
			Args:    litWords("a[b]"),
		}),
	),
	fileTest(
		[]string{"local a=$(b[c]) d[e]"},
		langFile(&DeclClause{
			Variant: lit("local"),
			Args: []*Assign{
				{Name: lit("a"), Value: word(cmdSubst(litStmt("b[c]")))},
				{Naked: true, Name: lit("d"), Index: litWord("e")},
			},
		}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"a[]"},
		langFile(lit("a[]")),
	),
	fileTest(
		[]string{"a[i]+"},
		langFile(lit("a[i]+")),
	),
	fileTest(
		[]string{"a[b]=c d[e]+=f", "a[b]\\\n=c d[e]\\\n+=f"},
		langFile(&CallExpr{Assigns: []*Assign{
			{Name: lit("a"), Index: litWord("b"), Value: litWord("c")},
			{Name: lit("d"), Index: litWord("e"), Append: true, Value: litWord("f")},
		}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		// The lookahead for '=' after the index reaches the end of the read buffer.
		[]string{"a[" + strings.Repeat("1", bufSize-1) + "]+=x"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:   lit("a"),
			Index:  litWord(strings.Repeat("1", bufSize-1)),
			Append: true,
			Value:  litWord("x"),
		}}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"a[b] +=c"},
		langFile(litCall("a[b]", "+=c")),
	),
	fileTest(
		[]string{"arr[0,1]=x"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("arr"),
			Index: litWord("0,1"),
			Value: litWord("x"),
		}}}, dialect.LangZsh),
		langFile(lit("arr[0,1]=x"), dialect.LangPOSIX),
	),
	fileTest(
		[]string{"b[i]+=2"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Append: true,
			Name:   lit("b"),
			Index:  litWord("i"),
			Value:  litWord("2"),
		}}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"b[ i ]+=2"},
		printsAs("b[i]+=2"),
		langFile(&CallExpr{Assigns: []*Assign{{
			Append: true,
			Name:   lit("b"),
			Index:  litWord("i"),
			Value:  litWord("2"),
		}}}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`$((a + "b + $c"))`},
		langFile(arithmExp(&BinaryArithm{
			Op: Add,
			X:  litWord("a"),
			Y: word(dblQuoted(
				lit("b + "),
				litParamExp("c"),
			)),
		})),
	),
	fileTest(
		[]string{`let 'i++'`},
		langFile(letClause(word(sglQuoted("i++"))), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`echo ${a["x y"]}`},
		langFile(call(litWord("echo"), word(&ParamExp{
			Param: lit("a"),
			Index: word(dblQuoted(lit("x y"))),
		})), dialect.LangBash),
	),
	fileTest(
		[]string{
			`a[$"x y"]=b`,
			`a[ $"x y" ]=b`,
		},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Index: word(&DblQuoted{Dollar: true, Parts: []WordPart{
				lit("x y"),
			}}),
			Value: litWord("b"),
		}}}, dialect.LangBash),
	),
	fileTest(
		[]string{`((a["x y"] = b))`, `((a["x y"]=b))`},
		langFile(arithmCmd(&BinaryArithm{
			Op: Assgn,
			X: word(&ParamExp{
				Short: true,
				Param: lit("a"),
				Index: word(dblQuoted(lit("x y"))),
			}),
			Y: litWord("b"),
		}), dialect.LangBash|dialect.LangMirBSDKorn),
		langFile(arithmCmd(&BinaryArithm{
			Op: Assgn,
			X: word(&ParamExp{
				Short: true,
				Param: lit("a"),
				Index: litWord(`"x y"`),
			}),
			Y: litWord("b"),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{
			`a=(["x y"]=b)`,
			`a=( [ "x y" ]=b)`,
		},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{{
				Index: word(dblQuoted(lit("x y"))),
				Value: litWord("b"),
			}}},
		}}}, dialect.LangBash),
	),
	fileTest(
		[]string{
			"a=([x]= [y]=)",
			"a=(\n[x]=\n[y]=\n)",
		},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{
				{Index: litWord("x")},
				{Index: litWord("y")},
			}},
		}}}, dialect.LangBash),
	),
	fileTest(
		[]string{`a=(foo[0-9])`},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{
				{Value: litWord("foo[0-9]")},
			}},
		}}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{`a=("foo"[0-9])`},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{
				{Value: word(dblQuoted(lit("foo")), lit("[0-9]"))},
			}},
		}}}, dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"a[1][2]=x"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("a"),
			Index: litWord("1"),
			Elems: []RefElem{{Index: litWord("2")}},
			Value: litWord("x"),
		}}}, dialect.LangBashLike|dialect.LangKsh93),
	),
	fileTest(
		[]string{"typeset a[i][j]+=x"},
		langFile(&DeclClause{Variant: lit("typeset"), Args: []*Assign{{
			Append: true,
			Name:   lit("a"),
			Index:  litWord("i"),
			Elems:  []RefElem{{Index: litWord("j")}},
			Value:  litWord("x"),
		}}}, dialect.LangBashLike),
	),
	fileTest(
		[]string{`echo "${a[1][$j]}" ${#a[1][2]}`},
		langFile(call(
			litWord("echo"),
			word(dblQuoted(&ParamExp{
				Param:  lit("a"),
				Index:  litWord("1"),
				Extras: &ParamExtras{Elems: []RefElem{{Index: word(&ParamExp{Short: true, Param: lit("j")})}}},
			})),
			word(&ParamExp{
				Length: true,
				Param:  lit("a"),
				Index:  litWord("1"),
				Extras: &ParamExtras{Elems: []RefElem{{Index: litWord("2")}}},
			}),
		), dialect.LangBashLike|dialect.LangKsh93),
	),
	fileTest(
		[]string{"a=(b; c d)", "a=(;b\n;c;\nd;)", "a=(b; ;c;d)"},
		printsAs("a=(b c d)"),
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("a"),
			Array: arrValues(litWords("b", "c", "d")...),
		}}}, dialect.LangZsh),
	),
	fileTest(
		[]string{"a=(b c;)", "a=(b c\n;\n)"},
		printsAs("a=(b c)"),
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("a"),
			Array: arrValues(litWords("b", "c")...),
		}}}, dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"a=([1]=b;[2]=c)", "a=([1]=b; [2]=c;)"},
		printsAs("a=([1]=b [2]=c)"),
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{
				{Index: litWord("1"), Value: litWord("b")},
				{Index: litWord("2"), Value: litWord("c")},
			}},
		}}}, dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"a=([1]+=b)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name:  lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{{Index: litWord("1"), Append: true, Value: litWord("b")}}},
		}}}, dialect.LangBashLike|dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"a=([1][2]=x [3]=y)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{
				{Index: litWord("1"), Elems: []RefElem{{Index: litWord("2")}}, Value: litWord("x")},
				{Index: litWord("3"), Value: litWord("y")},
			}},
		}}}, dialect.LangBashLike|dialect.LangKsh93),
	),
	fileTest(
		[]string{"a=([1]+=x [1][2]+=y [3]=z)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{
				{Index: litWord("1"), Append: true, Value: litWord("x")},
				{Index: litWord("1"), Elems: []RefElem{{Index: litWord("2")}}, Append: true, Value: litWord("y")},
				{Index: litWord("3"), Value: litWord("z")},
			}},
		}}}, dialect.LangBashLike|dialect.LangKsh93),
	),
	fileTest(
		[]string{"a=(x+=y \"b\"+=c)"},
		langFile(&CallExpr{Assigns: []*Assign{{
			Name: lit("a"),
			Array: &ArrayExpr{Elems: []*ArrayElem{
				{Value: litWord("x+=y")},
				{Value: word(dblQuoted(lit("b")), lit("+=c"))},
			}},
		}}}, dialect.LangBashLike),
	),
	fileTest(
		[]string{"echo $'\\c'' $'\\c\\x'"},
		langFile(call(litWord("echo"), word(sglDQuoted(`\c'`)), word(sglDQuoted(`\c\x`))), dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"echo $'\\c\\' x'"},
		langFile(call(litWord("echo"), word(sglDQuoted(`\c\' x`))), dialect.LangBash|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"echo $([[ x ]])", "echo `[[ x ]]`"},
		langFile(call(litWord("echo"), word(cmdSubst(stmt(&TestClause{X: litWord("x")})))), dialect.LangBashLike|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"echo \"$([[ x ]])\"", "echo \"`[[ x ]]`\""},
		langFile(call(litWord("echo"), word(dblQuoted(cmdSubst(stmt(&TestClause{X: litWord("x")}))))), dialect.LangBashLike|dialect.LangMirBSDKorn|dialect.LangKsh93|dialect.LangZsh),
	),
	fileTest(
		[]string{"a]b"},
		langFile(litStmt("a]b")),
	),
	fileTest(
		[]string{"echo a[b c[de]f"},
		langFile(litStmt("echo", "a[b", "c[de]f"), dialect.LangPOSIX),
		langFile(call(litWord("echo"),
			word(lit("a"), lit("[b")),
			litWord("c[de]f"),
		), dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"<<EOF | b\nfoo\nEOF"},
		langFile(&BinaryCmd{
			Op: Pipe,
			X: &Stmt{Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("foo\n"),
			}}},
			Y: litStmt("b"),
		}),
	),
	fileTest(
		[]string{"<<EOF1 <<EOF2 | c && d\nEOF1\nEOF2"},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: stmt(&BinaryCmd{
				Op: Pipe,
				X: &Stmt{Redirs: []*Redirect{
					{Op: Hdoc, Word: litWord("EOF1")},
					{Op: Hdoc, Word: litWord("EOF2")},
				}},
				Y: litStmt("c"),
			}),
			Y: litStmt("d"),
		}),
	),
	fileTest(
		[]string{
			"<<EOF && { bar; }\nhdoc\nEOF",
			"<<EOF &&\nhdoc\nEOF\n{ bar; }",
		},
		langFile(&BinaryCmd{
			Op: AndStmt,
			X: &Stmt{Redirs: []*Redirect{{
				Op:   Hdoc,
				Word: litWord("EOF"),
				Hdoc: litWord("hdoc\n"),
			}}},
			Y: stmt(block(litStmt("bar"))),
		}),
	),
	fileTest(
		[]string{"foo() {\n\t<<EOF && { bar; }\nhdoc\nEOF\n}"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("foo"),
			Body: stmt(block(stmt(&BinaryCmd{
				Op: AndStmt,
				X: &Stmt{Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("hdoc\n"),
				}}},
				Y: stmt(block(litStmt("bar"))),
			}))),
		}),
	),
	fileTest(
		[]string{`"a$("")"`, "\"a`\"\"`\""},
		langFile(dblQuoted(
			lit("a"),
			cmdSubst(stmt(call(
				word(dblQuoted()),
			))),
		)),
	),
	fileTest(
		[]string{"echo ?(b)*(c)+(d)@(e)!(f)"},
		langFile(call(litWord("echo"), word(
			&ExtGlob{Op: GlobZeroOrOne, Parts: parts(lit("b"))},
			&ExtGlob{Op: GlobZeroOrMore, Parts: parts(lit("c"))},
			&ExtGlob{Op: GlobOneOrMore, Parts: parts(lit("d"))},
			&ExtGlob{Op: GlobOne, Parts: parts(lit("e"))},
			&ExtGlob{Op: GlobExcept, Parts: parts(lit("f"))},
		)), dialect.LangBash|dialect.LangMirBSDKorn),
		langFile(call(litWord("echo"), word(
			lit("?"), lit("(b)"),
			lit("*"), lit("(c)"),
			lit("+"), lit("(d)"),
			lit("@"), lit("(e)"),
			lit("!"), lit("(f)"),
		)), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo foo@(b*(c|d))bar"},
		langFile(call(litWord("echo"), word(
			lit("foo"),
			&ExtGlob{Op: GlobOne, Parts: parts(lit("b*(c|d)"))},
			lit("bar"),
		)), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"echo $a@(b)$c?(d)$e*(f)$g+(h)$i!(j)$k"},
		langFile(call(litWord("echo"), word(
			litParamExp("a"),
			&ExtGlob{Op: GlobOne, Parts: parts(lit("b"))},
			litParamExp("c"),
			&ExtGlob{Op: GlobZeroOrOne, Parts: parts(lit("d"))},
			litParamExp("e"),
			&ExtGlob{Op: GlobZeroOrMore, Parts: parts(lit("f"))},
			litParamExp("g"),
			&ExtGlob{Op: GlobOneOrMore, Parts: parts(lit("h"))},
			litParamExp("i"),
			&ExtGlob{Op: GlobExcept, Parts: parts(lit("j"))},
			litParamExp("k"),
		)), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`echo @(${a}|$b|"c"|'d'|$(e)|f(g)$h)`},
		langFile(call(litWord("echo"), word(
			&ExtGlob{Op: GlobOne, Parts: parts(
				&ParamExp{Param: lit("a")},
				lit("|"),
				litParamExp("b"),
				lit("|"),
				dblQuoted(lit("c")),
				lit("|"),
				sglQuoted("d"),
				lit("|"),
				cmdSubst(litStmt("e")),
				lit("|f(g)"),
				litParamExp("h"),
			)},
		)), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`[[ $a == @(${b}) ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsMatch,
			X:  word(litParamExp("a")),
			Y: word(&ExtGlob{Op: GlobOne, Parts: parts(
				&ParamExp{Param: lit("b")},
			)}),
		}}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`case a in !(x|$b)) ;; esac`},
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{{
				Op: Break,
				Patterns: []*Word{word(&ExtGlob{Op: GlobExcept, Parts: parts(
					lit("x|"),
					litParamExp("b"),
				)})},
			}},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`case a in @()) ;; esac`},
		langFile(&CaseClause{
			Word: litWord("a"),
			Items: []*CaseItem{{
				Op:       Break,
				Patterns: []*Word{word(&ExtGlob{Op: GlobOne})},
			}},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"echo @() ?() *() +() !()"},
		langFile(call(
			litWord("echo"),
			word(&ExtGlob{Op: GlobOne}),
			word(&ExtGlob{Op: GlobZeroOrOne}),
			word(&ExtGlob{Op: GlobZeroOrMore}),
			word(&ExtGlob{Op: GlobOneOrMore}),
			word(&ExtGlob{Op: GlobExcept}),
		), dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{`[[ $a == @() ]]`},
		langFile(&TestClause{X: &BinaryTest{
			Op: TsMatch,
			X:  word(litParamExp("a")),
			Y:  word(&ExtGlob{Op: GlobOne}),
		}}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"@() a"},
		langFile(call(word(&ExtGlob{Op: GlobOne}), litWord("a")), dialect.LangBash|dialect.LangMirBSDKorn),
		shellBugConfirm2(dialect.LangBash, "bash cannot check extended globs with -n, so it runs the input, and no command is named @()"),
	),
	fileTest(
		[]string{"@()b"},
		langFile(call(word(&ExtGlob{Op: GlobOne}, lit("b"))), dialect.LangBash|dialect.LangMirBSDKorn),
		shellBugConfirm2(dialect.LangBash, "bash cannot check extended globs with -n, so it runs the input, and no command is named @()"),
	),
	fileTest(
		[]string{"@() { a; }", "@(){ a; }"},
		langErr2("1:1: invalid func name", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{"*() (a)"},
		langErr2("1:1: invalid func name", dialect.LangBash|dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{`"^$1[[:space:]]"`},
		langFile(dblQuoted(
			lit("^"),
			litParamExp("1"),
			lit("[[:space:]]"),
		)),
	),
	// Zsh glob qualifiers are parsed as part of the word.
	fileTest(
		[]string{"echo *(.)"},
		langFile(call(litWord("echo"), word(lit("*"), lit("(.)"))), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo **(/)"},
		langFile(call(litWord("echo"), word(lit("**"), lit("(/)"))), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo *.txt(@)"},
		langFile(call(litWord("echo"), word(lit("*.txt"), lit("(@)"))), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo *(om[1,5])"},
		langFile(call(litWord("echo"), word(lit("*"), lit("(om[1,5])"))), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo /bin/sh(:t)"},
		langFile(call(litWord("echo"), word(lit("/bin/sh"), lit("(:t)"))), dialect.LangZsh),
	),
	// Zsh glob qualifiers on words without glob metacharacters or slashes.
	fileTest(
		[]string{"echo .(:a)"},
		langFile(call(litWord("echo"), word(lit("."), lit("(:a)"))), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo ~(:t)"},
		langFile(call(litWord("echo"), word(lit("~"), lit("(:t)"))), dialect.LangZsh),
	),
	fileTest(
		[]string{`echo {go.mod,shfmt}(N*)`},
		langFile(call(litWord("echo"), word(lit("{go.mod,shfmt}"), lit("(N*)"))), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo $var(Nms-3)"},
		langFile(call(litWord("echo"), word(litParamExp("var"), lit("(Nms-3)"))), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo a(A) b(B)"},
		langFile(call(litWord("echo"), word(lit("a"), lit("(A)")), word(lit("b"), lit("(B)"))), dialect.LangZsh),
	),
	// Zsh numeric range globs.
	fileTest(
		[]string{"echo <->"},
		langFile(litCall("echo", "<->"), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo <5-10>"},
		langFile(litCall("echo", "<5-10>"), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo foo<->.txt"},
		langFile(litCall("echo", "foo<->.txt"), dialect.LangZsh),
	),
	fileTest(
		[]string{"echo <5->.*"},
		langFile(litCall("echo", "<5->.*"), dialect.LangZsh),
	),
	fileTest(
		// <2-3 is a redirect, not a numeric range glob (no closing >).
		[]string{"echo <2-3"},
		langFile(&Stmt{
			Cmd:    litCall("echo"),
			Redirs: []*Redirect{{Op: RdrIn, Word: litWord("2-3")}},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"@test \"desc\" { body; }"},
		langFile(&TestDecl{
			Description: []*Word{word(dblQuoted(lit("desc")))},
			Body:        stmt(block(litStmt("body"))),
		}, langBatsTests),
		flipConfirm2(langBatsTests), // shells run @test as a command, then fail on }
	),
	fileTest(
		[]string{"@test 'desc' {\n\tmultiple\n\tstatements\n}"},
		langFile(&TestDecl{
			Description: []*Word{word(sglQuoted("desc"))},
			Body:        stmt(block(litStmts("multiple", "statements")...)),
		}, langBatsTests),
		flipConfirm2(langBatsTests), // shells run @test as a command, then fail on }
	),
	fileTest(
		[]string{"if a; then @test 'desc' { body; } >out; fi"},
		langFile(&IfClause{
			Cond: litStmts("a"),
			Then: []*Stmt{stmt(&TestDecl{
				Description: []*Word{word(sglQuoted("desc"))},
				Body: &Stmt{
					Cmd:    block(litStmt("body")),
					Redirs: []*Redirect{{Op: RdrOut, Word: litWord("out")}},
				},
			})},
		}, langBatsTests),
		flipConfirm2(langBatsTests), // shells run @test as a command, then fail on }
	),
	fileTest(
		[]string{"@test a b c {\n\tbody\n}"},
		langFile(&TestDecl{
			Description: litWords("a", "b", "c"),
			Body:        stmt(block(litStmt("body"))),
		}, langBatsTests),
		flipConfirm2(langBatsTests), // shells run @test as a command, then fail on }
	),
	fileTest(
		[]string{"@test a { b { c {\n\tbody\n}", "@test a { b {\tc {\n\tbody\n}"},
		langFile(&TestDecl{
			Description: litWords("a", "{", "b", "{", "c"),
			Body:        stmt(block(litStmt("body"))),
		}, langBatsTests),
		flipConfirm2(langBatsTests), // shells run @test as a command, then fail on }
	),
	fileTest(
		[]string{"@test a{ {\n\tbody\n}"},
		langFile(&TestDecl{
			Description: litWords("a{"),
			Body:        stmt(block(litStmt("body"))),
		}, langBatsTests),
		flipConfirm2(langBatsTests), // shells run @test as a command, then fail on }
	),
	fileTest(
		[]string{"@test x$y 'z' { body; }"},
		langFile(&TestDecl{
			Description: []*Word{word(lit("x"), litParamExp("y")), word(sglQuoted("z"))},
			Body:        stmt(block(litStmt("body"))),
		}, langBatsTests),
		flipConfirm2(langBatsTests), // shells run @test as a command, then fail on }
	),
	fileTest(
		[]string{"@test\tdesc"},
		langFile(litCall("@test", "desc"), langBatsTests),
	),
	fileTest(
		[]string{"@test"},
		langFile(litCall("@test"), langBatsTests),
	),
	fileTest(
		[]string{"@test\t>out"},
		langFile(&Stmt{
			Cmd:    litCall("@test"),
			Redirs: []*Redirect{{Op: RdrOut, Word: litWord("out")}},
		}, langBatsTests),
	),
	fileTest(
		[]string{"@test() { body; }"},
		langFile(&FuncDecl{
			Parens: true,
			Name:   lit("@test"),
			Body:   stmt(block(litStmt("body"))),
		}, langBatsTests&^dialect.LangPOSIX),
	),
	fileTest(
		[]string{"${+foo}"},
		langFile(&ParamExp{
			IsSet: true,
			Param: lit("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"$+foo $#bar"},
		langFile(call(
			word(&ParamExp{
				Short: true,
				IsSet: true,
				Param: lit("foo"),
			}),
			word(&ParamExp{
				Short:  true,
				Length: true,
				Param:  lit("bar"),
			}),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{"${${foo#head}%tail}"},
		langFile(&ParamExp{
			Extras: &ParamExtras{NestedParam: &ParamExp{
				Param: lit("foo"),
				Exp: &Expansion{
					Op:   RemSmallPrefix,
					Word: litWord("head"),
				},
			}},
			Exp: &Expansion{
				Op:   RemSmallSuffix,
				Word: litWord("tail"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${#"${foo}"}`},
		langFile(&ParamExp{
			Length: true,
			Extras: &ParamExtras{NestedParam: dblQuoted(&ParamExp{Param: lit("foo")})},
		}, dialect.LangZsh),
		flipConfirm2(dialect.LangZsh), // TODO: why is this a bad substitution in zsh?
	),
	fileTest(
		[]string{"${$(echo footail)%tail}"},
		langFile(&ParamExp{
			Extras: &ParamExtras{NestedParam: cmdSubst(litStmt("echo", "footail"))},
			Exp: &Expansion{
				Op:   RemSmallSuffix,
				Word: litWord("tail"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${foo:u}"},
		langFile(&ParamExp{
			Param:  lit("foo"),
			Extras: &ParamExtras{Modifiers: litWords("u")},
		}, dialect.LangZsh),
		langFile(&ParamExp{
			Param: lit("foo"),
			Slice: &Slice{Offset: litWord("u")},
		}, dialect.LangBash|dialect.LangMirBSDKorn),
	),
	fileTest(
		[]string{"${foo:t5:h2:l}"},
		langFile(&ParamExp{
			Param:  lit("foo"),
			Extras: &ParamExtras{Modifiers: litWords("t5", "h2", "l")},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${foo:gs:a:b::u}"},
		langFile(&ParamExp{
			Param:  lit("foo"),
			Extras: &ParamExtras{Modifiers: litWords("gs:a:b:", "u")},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`"${foo:gs:@::}"`},
		langFile(dblQuoted(&ParamExp{
			Param:  lit("foo"),
			Extras: &ParamExtras{Modifiers: litWords("gs:@::")},
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{"${foo:F(3)s/a/b:c/:W:,:s,a,b}"},
		langFile(&ParamExp{
			Param:  lit("foo"),
			Extras: &ParamExtras{Modifiers: litWords("F(3)s/a/b:c/", "W:,:s,a,b")},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${t:gs/\\{/\{/:gs/\\}/\}/}`},
		langFile(&ParamExp{
			Param:  lit("t"),
			Extras: &ParamExtras{Modifiers: litWords(`gs/\\{/\{/`, `gs/\\}/\}/`)},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${foo:s/a/${b}'}'/}`},
		langFile(&ParamExp{
			Param: lit("foo"),
			Extras: &ParamExtras{Modifiers: []*Word{
				word(lit("s/a/"), &ParamExp{Param: lit("b")}, sglQuoted("}"), lit("/")),
			}},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${foo:1:2:u}"},
		langFile(&ParamExp{
			Param:  lit("foo"),
			Slice:  &Slice{Offset: litWord("1"), Length: litWord("2")},
			Extras: &ParamExtras{Modifiers: litWords("u")},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${foo:%a*}"},
		langErr2("1:6: ${name:%arg} is a zsh feature; tried parsing as LANG"),
		langFile(&ParamExp{
			Param: lit("foo"),
			Exp:   &Expansion{Op: MatchEmptyPercent, Word: litWord("a*")},
		}, dialect.LangZsh),
		flipConfirm2(dialect.LangBash|dialect.LangPOSIX|dialect.LangMirBSDKorn|dialect.LangKsh93), // rejected when it runs
	),
	fileTest(
		[]string{`${foo\:#a}`},
		langFile(&ParamExp{
			Param:     lit("foo"),
			EscapedOp: true,
			Exp:       &Expansion{Op: MatchEmpty, Word: litWord("a")},
		}, dialect.LangZsh),
		flipConfirm2(dialect.LangZsh), // a bad substitution when it runs
	),
	fileTest(
		[]string{"${.ns.foo} ${#.ns.foo[1]}"},
		langFile(call(
			word(&ParamExp{Param: lit(".ns.foo")}),
			word(&ParamExp{Length: true, Param: lit(".ns.foo"), Index: litWord("1")}),
		), dialect.LangZsh|dialect.LangKsh93),
		flipConfirm2(dialect.LangZsh), // a bad substitution without the zsh/ksh93 module
	),
	fileTest(
		[]string{"${(l.((3-${#X}-5))..-.)}"},
		langFile(&ParamExp{
			Extras: &ParamExtras{Flags: lit("l.((3-${#X}-5))..-.")},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`"${(j(|)s:):)x}"`},
		langFile(dblQuoted(&ParamExp{
			Extras: &ParamExtras{Flags: lit("j(|)s:):")},
			Param:  lit("x"),
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{"${x/{f g}/{h}}"},
		langFile(&ParamExp{
			Param: lit("x"),
			Repl:  &Replace{Orig: litWord("{f g}"), With: litWord("{h}")},
		}, dialect.LangZsh|dialect.LangKsh93),
	),
	fileTest(
		[]string{"${x:-{$y}}"},
		langFile(word(
			&ParamExp{
				Param: lit("x"),
				Exp: &Expansion{
					Op:   DefaultUnsetOrNull,
					Word: word(lit("{"), litParamExp("y")),
				},
			},
			lit("}"),
		), dialect.LangBash|dialect.LangPOSIX|dialect.LangMirBSDKorn|dialect.LangKsh93),
		langFile(&ParamExp{
			Param: lit("x"),
			Exp: &Expansion{
				Op:   DefaultUnsetOrNull,
				Word: word(lit("{"), litParamExp("y"), lit("}")),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`"${x#{a}}"`},
		langFile(dblQuoted(
			&ParamExp{
				Param: lit("x"),
				Exp:   &Expansion{Op: RemSmallPrefix, Word: litWord("{a")},
			},
			lit("}"),
		)),
		langFile(dblQuoted(&ParamExp{
			Param: lit("x"),
			Exp:   &Expansion{Op: RemSmallPrefix, Word: litWord("{a}")},
		}), dialect.LangKsh93),
	),
	fileTest(
		[]string{`echo "${x#@(a})}"`},
		langFile(call(litWord("echo"), word(dblQuoted(
			&ParamExp{
				Param: lit("x"),
				Exp:   &Expansion{Op: RemSmallPrefix, Word: litWord("@(a")},
			},
			lit(")}"),
		)))),
		langFile(call(litWord("echo"), word(dblQuoted(&ParamExp{
			Param: lit("x"),
			Exp:   &Expansion{Op: RemSmallPrefix, Word: litWord("@(a})")},
		}))), dialect.LangMirBSDKorn),
		langErr2("1:12: reached `}` without matching `(` with `)`", dialect.LangKsh93),
		flipConfirm2(dialect.LangZsh), // a bad pattern when it runs
	),
	fileTest(
		[]string{"${x/@(a/b)/c}"},
		langFile(&ParamExp{
			Param: lit("x"),
			Repl:  &Replace{Orig: litWord("@(a/b)"), With: litWord("c")},
		}, dialect.LangMirBSDKorn|dialect.LangKsh93),
	),
	fileTest(
		[]string{`"${x:-it's}"`},
		langFile(dblQuoted(&ParamExp{
			Param: lit("x"),
			Exp:   &Expansion{Op: DefaultUnsetOrNull, Word: litWord("it's")},
		}), dialect.LangPOSIX|dialect.LangAsPOSIX|dialect.LangMirBSDKorn|dialect.LangZsh),
	),
	fileTest(
		[]string{"$((${x:-it's}))"},
		langErr2("1:11: reached EOF without closing quote `'`", dialect.LangBash|dialect.LangMirBSDKorn),
		langFile(arithmExp(word(&ParamExp{
			Param: lit("x"),
			Exp:   &Expansion{Op: DefaultUnsetOrNull, Word: litWord("it's")},
		})), dialect.LangPOSIX|dialect.LangAsPOSIX|dialect.LangZsh),
	),
	fileTest(
		[]string{"f() a b"},
		langFile(&FuncDecl{Parens: true, Name: lit("f"), Body: stmt(litCall("a", "b"))}, dialect.LangPOSIX|dialect.LangAsPOSIX),
	),
	fileTest(
		[]string{`"${x#'a'}"`},
		langFile(dblQuoted(&ParamExp{
			Param: lit("x"),
			Exp:   &Expansion{Op: RemSmallPrefix, Word: word(sglQuoted("a"))},
		})),
		langFile(dblQuoted(&ParamExp{
			Param: lit("x"),
			Exp:   &Expansion{Op: RemSmallPrefix, Word: litWord("'a'")},
		}), dialect.LangZsh),
	),
	fileTest(
		[]string{`"$a[b$c[1]"`},
		langFile(dblQuoted(
			litParamExp("a"),
			lit("[b"),
			&ParamExp{Short: true, Param: lit("c"), Index: litWord("1")},
		), dialect.LangZsh),
		flipConfirm2(dialect.LangZsh), // an invalid subscript when it runs
	),
	fileTest(
		[]string{"echo {1..$#d[@]}"},
		langFile(call(litWord("echo"), word(
			lit("{1.."),
			&ParamExp{Short: true, Length: true, Param: lit("d"), Index: litWord("@")},
			lit("}"),
		)), dialect.LangZsh),
	),
	fileTest(
		[]string{"$${foo}"},
		langFile(word(
			litParamExp("$"),
			lit("{foo}"),
		)),
	),
	fileTest(
		[]string{"${=foo}"},
		langFile(&ParamExp{
			Split: OptOn,
			Param: lit("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${~foo}"},
		langFile(&ParamExp{
			GlobSubst: OptOn,
			Param:     lit("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${^foo}"},
		langFile(&ParamExp{
			RcExpand: OptOn,
			Param:    lit("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${==foo}"},
		langFile(&ParamExp{
			Split: OptOff,
			Param: lit("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${~~foo}"},
		langFile(&ParamExp{
			GlobSubst: OptOff,
			Param:     lit("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${^^foo}"},
		langFile(&ParamExp{
			RcExpand: OptOff,
			Param:    lit("foo"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"$=foo $^bar $~baz"},
		langFile(call(
			word(&ParamExp{
				Short: true,
				Split: OptOn,
				Param: lit("foo"),
			}),
			word(&ParamExp{
				Short:    true,
				RcExpand: OptOn,
				Param:    lit("bar"),
			}),
			word(&ParamExp{
				Short:     true,
				GlobSubst: OptOn,
				Param:     lit("baz"),
			}),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{"${(o)=items}"},
		langFile(&ParamExp{
			Extras: &ParamExtras{Flags: lit("o")},
			Split:  OptOn,
			Param:  lit("items"),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"${(aO)foo} ${(s/x/)foo}"},
		langFile(call(
			word(&ParamExp{
				Extras: &ParamExtras{Flags: lit("aO")},
				Param:  lit("foo"),
			}),
			word(&ParamExp{
				Extras: &ParamExtras{Flags: lit("s/x/")},
				Param:  lit("foo"),
			}),
		), dialect.LangZsh),
	),
	fileTest(
		[]string{`${:-word}`},
		langErr2("1:3: invalid parameter name"),
		langFile(litWord(`${:-word}`), langLazyParamExp),
		langFile(&ParamExp{
			Exp: &Expansion{
				Op:   DefaultUnsetOrNull,
				Word: litWord("word"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${:+word}`},
		langErr2("1:3: invalid parameter name"),
		langFile(litWord(`${:+word}`), langLazyParamExp),
		langFile(&ParamExp{
			Exp: &Expansion{
				Op:   AlternateUnsetOrNull,
				Word: litWord("word"),
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{`${(%):-%N}`},
		langFile(&ParamExp{
			Extras: &ParamExtras{Flags: lit("%")},
			Exp: &Expansion{
				Op:   DefaultUnsetOrNull,
				Word: word(lit("%N")),
			},
		}, dialect.LangZsh),
	),
}

// these don't have a canonical format with the same syntax tree
var fileTestsNoPrint = []fileTestCase{
	fileTest(
		[]string{"$(<<EOF\nfoo\nEOF)", "$(<<EOF\nfoo\nEOF\n)"},
		langFile(cmdSubst(&Stmt{Redirs: []*Redirect{{
			Op:   Hdoc,
			Word: litWord("EOF"),
			Hdoc: litWord("foo\n"),
		}}}), dialect.LangKshLike),
	),
	fileTest(
		[]string{"$(<<'EOF'\nfoo\nEOF)"},
		langFile(cmdSubst(&Stmt{Redirs: []*Redirect{{
			Op:   Hdoc,
			Word: word(sglQuoted("EOF")),
			Hdoc: litWord("foo\n"),
		}}}), dialect.LangKshLike),
	),
	fileTest(
		[]string{"(<<EOF\nfoo\nEOF)"},
		langFile(subshell(&Stmt{Redirs: []*Redirect{{
			Op:   Hdoc,
			Word: litWord("EOF"),
			Hdoc: litWord("foo\n"),
		}}}), dialect.LangKshLike),
	),
	fileTest(
		[]string{"$(<<EOF\nfoo\n EOF)\nEOF\n)"},
		langFile(cmdSubst(&Stmt{Redirs: []*Redirect{{
			Op:   Hdoc,
			Word: litWord("EOF"),
			Hdoc: litWord("foo\n EOF)\n"),
		}}}), dialect.LangBashLike|dialect.LangKshLike),
	),
	fileTest(
		[]string{`$[foo]`},
		langFile(word(lit("$"), lit("[foo]")), dialect.LangPOSIX),
	),
	fileTest(
		[]string{`"$[foo]"`},
		langFile(dblQuoted(lit("$"), lit("[foo]")), dialect.LangPOSIX),
	),
	fileTest(
		[]string{`"$[1 + 3]"`},
		langFile(dblQuoted(arithmExpBr(&BinaryArithm{
			Op: Add,
			X:  litWord("1"),
			Y:  litWord("3"),
		})), dialect.LangBash),
	),
}

// these parse with comments
var fileTestsKeepComments = []fileTestCase{
	fileTest(
		[]string{"# foo\ncmd\n# bar"},
		langFile(&File{
			Stmts: []*Stmt{{
				Comments: []Comment{{Text: " foo"}},
				Cmd:      litCall("cmd"),
			}},
			Last: []Comment{{Text: " bar"}},
		}),
	),
	fileTest(
		[]string{
			"foo # bar",
			"foo \\\n# bar",
			"foo \\\n\t# bar\n",
			"foo \\\n\\\n# bar",
		},
		langFile(&File{
			Stmts: []*Stmt{{
				Comments: []Comment{{Text: " bar"}},
				Cmd:      litCall("foo"),
			}},
		}),
	),
	fileTest(
		[]string{"foo #\\\nbar"},
		langFile(&File{
			Stmts: []*Stmt{
				{
					Comments: []Comment{{Text: `\`}},
					Cmd:      litCall("foo"),
				},
				{
					Comments: []Comment{},
					Cmd:      litCall("bar"),
				},
			},
		}),
	),
	fileTest(
		[]string{
			"foo bar <<EOF # c\nbody\nEOF",
			"foo <<EOF bar # c\nbody\nEOF",
			"foo <<EOF \\\n\tbar \\\n\t# c\nbody\nEOF",
		},
		langFile(&File{
			Stmts: []*Stmt{{
				Comments: []Comment{{Text: " c"}},
				Cmd:      litCall("foo", "bar"),
				Redirs: []*Redirect{{
					Op:   Hdoc,
					Word: litWord("EOF"),
					Hdoc: litWord("body\n"),
				}},
			}},
		}),
	),
	fileTest(
		[]string{"foo &&\n\t# bar\n\tbaz", "foo &&\n# bar\nbaz"},
		langFile(&File{
			Stmts: []*Stmt{{
				Cmd: &BinaryCmd{
					Op: AndStmt,
					X:  litStmt("foo"),
					Y: &Stmt{
						Comments: []Comment{{Text: " bar"}},
						Cmd:      litCall("baz"),
					},
				},
			}},
		}),
	),
	fileTest(
		[]string{"foo # bar # baz"},
		langFile(&File{
			Stmts: []*Stmt{{
				Comments: []Comment{{Text: " bar # baz"}},
				Cmd:      litCall("foo"),
			}},
		}),
	),
	fileTest(
		[]string{"{ foo; } always { # c\n}", "{ foo; } always # c\n{}", "{ foo; } always # c\n{ }"},
		langFile(&TryClause{
			Try:    block(litStmt("foo")),
			Always: &Block{Last: []Comment{{Text: " c"}}},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"{ foo; } always { # c\n\tbar\n}", "{ foo; } always # c\n{ bar; }"},
		langFile(&TryClause{
			Try: block(litStmt("foo")),
			Always: block(&Stmt{
				Comments: []Comment{{Text: " c"}},
				Cmd:      litCall("bar"),
			}),
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{
			"$(\n\t# foo\n)",
			"`\n\t# foo\n`",
			"`# foo\n`",
		},
		langFile(&CmdSubst{
			Last: []Comment{{Text: " foo"}},
		}),
	),
	fileTest(
		[]string{
			"`# foo`",
			"` # foo`",
		},
		langFile(&CmdSubst{
			Last: []Comment{{Text: " foo"}},
		}),
	),
	fileTest(
		[]string{"if foo; then\n\t# bar\nfi"},
		langFile(&IfClause{
			Cond:     litStmts("foo"),
			ThenLast: []Comment{{Text: " bar"}},
			Last:     []Comment{},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"if foo; then\n\tbar\nelif baz; then\n\t# c\nelse\n\t# d\nfi"},
		langFile(&IfClause{
			Cond: litStmts("foo"),
			Then: litStmts("bar"),
			Else: &IfClause{
				Cond:     litStmts("baz"),
				ThenLast: []Comment{{Text: " c"}},
				Else: &IfClause{
					ThenLast: []Comment{{Text: " d"}},
					Last:     []Comment{},
				},
				Last: []Comment{},
			},
		}, dialect.LangZsh),
	),
	fileTest(
		[]string{"while foo; do\n\t# bar\ndone"},
		langFile(&WhileClause{
			Cond:   litStmts("foo"),
			DoLast: []Comment{{Text: " bar"}},
		}, dialect.LangZsh|dialect.LangMirBSDKorn),
		langErr2("1:12: `do` must be followed by a statement list", dialect.LangKsh93),
	),
	fileTest(
		[]string{"for i; do\n\t# bar\ndone"},
		langFile(&ForClause{
			Loop:   &WordIter{Name: lit("i")},
			DoLast: []Comment{{Text: " bar"}},
		}, dialect.LangZsh|dialect.LangMirBSDKorn),
		langErr2("1:8: `do` must be followed by a statement list", dialect.LangKsh93),
	),
	fileTest(
		[]string{"{\n\t# foo\n}"},
		langFile(&Block{
			Last: []Comment{{Text: " foo"}},
		}, dialect.LangZsh|dialect.LangMirBSDKorn),
		langErr2("1:1: `{` must be followed by a statement list", dialect.LangKsh93),
	),
	fileTest(
		[]string{"(\n\t# foo\n)"},
		langFile(&Subshell{
			Last: []Comment{{Text: " foo"}},
		}, dialect.LangZsh|dialect.LangMirBSDKorn),
		langErr2("1:1: `(` must be followed by a statement list", dialect.LangKsh93),
	),
}

type sanityChecker struct {
	tb   testing.TB
	src  string
	file *File // nil if not checking a whole file
	lang dialect.Language
}

// checkLoopBody checks the positions of a loop body according to its form.
func (c sanityChecker) checkLoopBody(node Node, braces, foreach, short bool, doPos, donePos Pos) {
	switch {
	case short:
		if braces || foreach || doPos.IsValid() || donePos.IsValid() {
			c.tb.Errorf("short %T has a closing word or valid DoPos or DonePos", node)
		}
	case braces:
		c.checkPos(node, doPos, "{")
		c.checkPos(node, donePos, "}")
	case foreach:
		if doPos.IsValid() {
			c.tb.Errorf("foreach %T has a valid DoPos", node)
		}
		c.checkPos(node, donePos, "end")
	default:
		c.checkPos(node, doPos, "do")
		c.checkPos(node, donePos, "done")
	}
}

func (c sanityChecker) checkPos(node Node, pos Pos, strs ...string) {
	if !pos.IsValid() {
		c.tb.Fatalf("invalid Pos in %T", node)
	}
	offs := pos.Offset()
	if offs > uint(len(c.src)) {
		c.tb.Errorf("Pos offset %d in %T is out of bounds in %q",
			offs, node, c.src)
		return
	}
	if len(strs) == 0 {
		return
	}
	if strings.Contains(c.src, "<<-") {
		// since the tab indentation in <<- heredoc bodies
		// aren't part of the final literals
		return
	}
	var gotErr string
	for i, want := range strs {
		got := c.src[offs:]
		if i == 0 {
			gotErr = got
		}
		got = strings.ReplaceAll(got, "\x00", "")
		got = strings.ReplaceAll(got, "\r\n", "\n")
		if strings.HasPrefix(got, want) {
			return
		}
		// Hack to let "foobar" match the input "foo\\\nbar".
		got = strings.ReplaceAll(got, "\\\n", "")
		if strings.HasPrefix(got, want) {
			return
		}
	}
	c.tb.Errorf("Expected one of %q at %s in %q, found %q",
		strs, pos, c.src, gotErr)
}

func (c sanityChecker) visit(node Node) bool {
	if node == nil {
		return true
	}
	if f := c.file; f != nil {
		if !node.Pos().IsValid() && len(f.Stmts) > 0 {
			c.tb.Fatalf("Invalid Pos")
		}
	}
	if node.Pos().After(node.End()) {
		c.tb.Errorf("Found End() before Pos() in %T", node)
	}
	switch node := node.(type) {
	case *Comment:
		if f := c.file; f != nil {
			if f.Pos().After(node.Pos()) {
				c.tb.Fatalf("A Comment is before its File")
			}
			if node.End().After(f.End()) {
				c.tb.Fatalf("A Comment is after its File")
			}
		}
		c.checkPos(node, node.Hash, "#"+node.Text)
	case *Stmt:
		endOff := int(node.End().Offset())
		if endOff < len(c.src) {
			end := c.src[endOff]
			switch {
			case end == ' ', end == '\n', end == '\t', end == '\r':
				// ended by whitespace
			case regOps(rune(end)):
				// ended by end character
			case endOff > 0 && c.src[endOff-1] == ';':
				// ended by semicolon
			case endOff > 0 && c.src[endOff-1] == '&':
				// ended by & or |&
			case end == '\\' && c.src[endOff+1] == '`':
				// ended by an escaped backquote
			case strings.HasPrefix(c.src[endOff:], "\\\n"), strings.HasPrefix(c.src[endOff:], "\\\r\n"):
				// ended by an escaped newline
			case end == '}' && c.lang.In(dialect.LangZsh):
				// ended by a zsh closing brace, as in `{ foo}`
			case end == '{' && c.lang.In(dialect.LangZsh) && c.src[endOff-1] == ')':
				// ended by the brace of a zsh body, as in `if ((a)){foo}`
			case end == '}' && c.lang.In(dialect.LangMirBSDKorn):
				// ended by an mksh closing brace, as in `${ foo}`
			default:
				c.tb.Errorf("Unexpected Stmt.End() %d %q in %q",
					endOff, end, c.src)
			}
		}
		if node.Cmd == nil && len(node.Redirs) == 0 && !node.Negated {
			break // stands for the missing body of a function, right after its header
		}
		if c.src[node.Position.Offset()] == '#' {
			c.tb.Errorf("Stmt.Pos() should not be a comment")
		}
		c.checkPos(node, node.Position)
		if node.Semicolon.IsValid() {
			c.checkPos(node, node.Semicolon, ";", "&", "|&")
		}
		for _, r := range node.Redirs {
			strs := []string{r.Op.String()}
			// Zsh supports alternate forms of redirect operators:
			// ! instead of |, and >& or >>& prefixes instead of &> and &>>.
			switch r.Op {
			case RdrClob:
				strs = append(strs, ">!")
			case AppClob:
				strs = append(strs, ">>!")
			case RdrAllClob:
				strs = append(strs, "&>!", ">&|", ">&!")
			case AppAll:
				strs = append(strs, ">>&")
			case AppAllClob:
				strs = append(strs, "&>>!", ">>&|", ">>&!")
			}
			c.checkPos(node, r.OpPos, strs...)
			if r.ClosePos.IsValid() {
				stop, _ := unquotedWordBytes(r.Word)
				c.checkPos(node, r.ClosePos, string(stop))
			}
		}
	case *Lit:
		pos, end := int(node.Pos().Offset()), int(node.End().Offset())
		want := pos + len(node.Value)
		val := node.Value
		posLine := node.Pos().Line()
		endLine := node.End().Line()
		// Trailing escaped newlines are not part of a literal,
		// unless its value keeps them, as in quoted heredocs.
		if pos <= end && end <= len(c.src) && !strings.HasSuffix(val, "\\\n") {
			if span := c.src[pos:end]; strings.HasSuffix(span, "\\\n") || strings.HasSuffix(span, "\\\r\n") {
				c.tb.Errorf("Lit %q ends with an escaped newline in %q", val, c.src)
			}
		}
		switch {
		case strings.Contains(c.src, "\\\n"), strings.Contains(c.src, "\\\r\n"):
		case !strings.Contains(node.Value, "\n") && posLine != endLine:
			c.tb.Errorf("Lit without newlines has Pos/End lines %d and %d",
				posLine, endLine)
		case strings.Contains(c.src, "`") && strings.Contains(c.src, "\\"):
			// removed backslashes inside backquote cmd substs
			val = ""
		case end < len(c.src) && (c.src[end] == '\n' || c.src[end] == '`'):
			// heredoc literals that end with the
			// stop word and a newline or closing backquote
		case end < len(c.src) && c.src[end] == ')' && c.lang.In(dialect.LangKshLike):
			// heredoc literals that end with the stop word and
			// the closing parenthesis, like in mksh and ksh93
		case end == len(c.src):
			// same as above, but with word and EOF
		case end != want:
			c.tb.Errorf("Unexpected Lit %q End() %d (wanted %d for pos %d) in %q",
				val, end, want, pos, c.src)
		}
		c.checkPos(node, node.ValuePos, val)
		c.checkPos(node, node.ValueEnd)
	case *Subshell:
		c.checkPos(node, node.Lparen, "(")
		c.checkPos(node, node.Rparen, ")")
	case *Block:
		c.checkPos(node, node.Lbrace, "{")
		c.checkPos(node, node.Rbrace, "}")
	case *TryClause:
		c.checkPos(node, node.AlwaysPos, "always")
	case *IfClause:
		switch {
		case node.Short:
			c.checkPos(node, node.Position, "if", "elif")
		case node.ThenPos.IsValid() && node.Braces:
			c.checkPos(node, node.Position, "if", "elif")
			c.checkPos(node, node.ThenPos, "{")
		case node.ThenPos.IsValid():
			c.checkPos(node, node.Position, "if", "elif")
			c.checkPos(node, node.ThenPos, "then")
		default:
			c.checkPos(node, node.Position, "else")
		}
		if node.Braces {
			c.checkPos(node, node.Rbrace, "}")
		}
		last := node
		for last.Else != nil {
			last = last.Else
		}
		if node.FiPos.IsValid() || !last.Braces && !last.Short {
			c.checkPos(node, node.FiPos, "fi")
		}
		// Zero out Braces and Short, to not duplicate all the test cases.
		node.Braces, node.Short = false, false
	case *WhileClause:
		rsrv := "while"
		if node.Until {
			rsrv = "until"
		}
		c.checkPos(node, node.WhilePos, rsrv)
		c.checkLoopBody(node, node.Braces, false, node.Short, node.DoPos, node.DonePos)
		// Zero out Braces and Short, to not duplicate all the test cases.
		node.Braces, node.Short = false, false
	case *NamespaceClause:
		c.checkPos(node, node.Namespace, "namespace")
	case *ForClause:
		switch {
		case node.Select:
			c.checkPos(node, node.ForPos, "select")
		case node.Foreach:
			c.checkPos(node, node.ForPos, "foreach")
		default:
			c.checkPos(node, node.ForPos, "for")
		}
		c.checkLoopBody(node, node.Braces, node.Foreach, node.Short, node.DoPos, node.DonePos)
		// Zero out Braces, Foreach, and Short, to not duplicate all the test cases.
		node.Braces, node.Foreach, node.Short = false, false, false
	case *RepeatClause:
		c.checkPos(node, node.RepeatPos, "repeat")
		c.checkLoopBody(node, node.Braces, false, node.Short, node.DoPos, node.DonePos)
		// Zero out Braces and Short, to not duplicate all the test cases.
		node.Braces, node.Short = false, false
	case *WordIter:
		if node.InPos.IsValid() {
			c.checkPos(node, node.InPos, "in")
		}
		if node.Lparen.IsValid() {
			c.checkPos(node, node.Lparen, "(")
			c.checkPos(node, node.Rparen, ")")
		}
	case *CStyleLoop:
		c.checkPos(node, node.Lparen, "((")
		c.checkPos(node, node.Rparen, "))")
	case *SglQuoted:
		c.checkPos(node, posAddCol(node.End(), -1), "'")
		valuePos := posAddCol(node.Left, 1)
		if node.Dollar {
			valuePos = posAddCol(valuePos, 1)
		}
		val := node.Value
		if strings.Contains(c.src, "`") && strings.Contains(c.src, "\\") {
			// removed backslashes inside backquote cmd substs
			val = ""
		}
		c.checkPos(node, valuePos, val)
		if node.Dollar {
			c.checkPos(node, node.Left, "$'")
		} else {
			c.checkPos(node, node.Left, "'")
		}
		c.checkPos(node, node.Right, "'")
	case *DblQuoted:
		c.checkPos(node, posAddCol(node.End(), -1), `"`)
		if node.Dollar {
			c.checkPos(node, node.Left, `$"`)
		} else {
			c.checkPos(node, node.Left, `"`)
		}
		c.checkPos(node, node.Right, `"`)
	case *UnaryArithm:
		c.checkPos(node, node.OpPos, node.Op.String())
	case *UnaryTest:
		strs := []string{node.Op.String()}
		switch node.Op {
		case TsExists:
			strs = append(strs, "-a")
		case TsSmbLink:
			strs = append(strs, "-h")
		}
		c.checkPos(node, node.OpPos, strs...)
	case *BinaryCmd:
		c.checkPos(node, node.OpPos, node.Op.String())
	case *BinaryArithm:
		c.checkPos(node, node.OpPos, node.Op.String())
	case *BinaryTest:
		strs := []string{node.Op.String()}
		switch node.Op {
		case TsMatch:
			strs = append(strs, "=")
		}
		c.checkPos(node, node.OpPos, strs...)
	case *ParenArithm:
		c.checkPos(node, node.Lparen, "(")
		c.checkPos(node, node.Rparen, ")")
	case *FlagsArithm:
	case *CallArithm:
		c.checkPos(node, node.Lparen, "(")
		c.checkPos(node, node.Rparen, ")")
	case *ParenTest:
		c.checkPos(node, node.Lparen, "(")
		c.checkPos(node, node.Rparen, ")")
	case *FuncDecl:
		if node.RsrvWord {
			c.checkPos(node, node.Position, "function")
		} else {
			c.checkPos(node, node.Position)
		}
	case *ParamExp:
		if node.nakedIndex() {
			// Dollar is unset; Pos falls back to Param.
		} else {
			c.checkPos(node, node.Dollar, "$")
		}
		if !node.Short {
			c.checkPos(node, node.Rbrace, "}")
		} else if node.nakedIndex() {
			c.checkPos(node, posAddCol(node.End(), -1), "]")
		}
	case *ArithmExp:
		if node.Bracket {
			// deprecated $(( form
			c.checkPos(node, node.Left, "$[")
			c.checkPos(node, node.Right, "]")
		} else {
			left := "$(("
			if node.Bare {
				left = "(("
			}
			c.checkPos(node, node.Left, left)
			c.checkPos(node, node.Right, "))")
		}
	case *ArithmCmd:
		c.checkPos(node, node.Left, "((")
		c.checkPos(node, node.Right, "))")
	case *CmdSubst:
		switch {
		case node.TempFile:
			c.checkPos(node, node.Left, "${ ", "${\t", "${\n")
			c.checkPos(node, node.Right, "}")
		case node.ReplyVar:
			c.checkPos(node, node.Left, "${|")
			c.checkPos(node, node.Right, "}")
		case node.Backquotes:
			c.checkPos(node, node.Left, "`", "\\`")
			c.checkPos(node, node.Right, "`", "\\`")
			// Zero out Backquotes, to not duplicate all the test
			// cases. The printer ignores the field anyway.
			node.Backquotes = false
		default:
			c.checkPos(node, node.Left, "$(")
			c.checkPos(node, node.Right, ")")
		}
	case *CaseClause:
		c.checkPos(node, node.Case, "case")
		if node.Braces {
			c.checkPos(node, node.In, "{")
			c.checkPos(node, node.Esac, "}")
			// Zero out Braces, to not duplicate all the test cases.
			// The printer ignores the field anyway.
			node.Braces = false
		} else {
			c.checkPos(node, node.In, "in")
			c.checkPos(node, node.Esac, "esac")
		}
	case *CaseItem:
		if node.Lparen.IsValid() {
			c.checkPos(node, node.Lparen, "(")
		}
		if node.OpPos.IsValid() {
			c.checkPos(node, node.OpPos, node.Op.String(), "esac")
		}
	case *TestClause:
		c.checkPos(node, node.Left, "[[")
		c.checkPos(node, node.Right, "]]")
	case *TimeClause:
		c.checkPos(node, node.Time, "time")
	case *CoprocClause:
		c.checkPos(node, node.Coproc, "coproc")
	case *LetClause:
		c.checkPos(node, node.Let, "let")
	case *TestDecl:
		c.checkPos(node, node.Position, "@test")
	case *ArrayExpr:
		c.checkPos(node, node.Lparen, "(")
		c.checkPos(node, node.Rparen, ")")
	case *ExtGlob:
		c.checkPos(node, node.OpPos, node.Op.String())
		c.checkPos(node, posAddCol(node.End(), -1), ")")
	case *ProcSubst:
		c.checkPos(node, node.OpPos, node.Op.String())
		c.checkPos(node, node.Rparen, ")")
	}
	return true
}

func init() {
	fileTests = append(fileTests,
		fileTest(
			[]string{`${a:/b/c}`},
			langFile(&ParamExp{Param: lit("a"), Repl: &Replace{Whole: true, Orig: litWord("b"), With: litWord("c")}}, dialect.LangZsh),
		),
	)
}
