package lint

import (
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func nested(open, inner, close string, depth int) string {
	return strings.Repeat(open, depth) + inner + strings.Repeat(close, depth)
}

func allocatedBytes(run func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	run()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestCheckAllocatesLinearlyInNestingDepth(t *testing.T) {
	cases := []struct {
		name     string
		dialect  dialect.Dialect
		optional []string
		script   func(depth int) string
	}{
		{"nested brace expansions", dialect.Posix, nil, func(depth int) string { return "echo " + nested("{a,", "b", "}", depth) + "\n" }},
		{"masked returns in process substitutions", dialect.Bash, []string{rule.OptionalMaskedReturns.String()}, func(depth int) string { return "cat " + nested("<(", "x", ")", depth) + "\n" }},
		{"nested subscripts", dialect.Bash, nil, func(depth int) string { return "echo " + nested("${a[", "1", "]}", depth) + "\n" }},
	}
	const shallow, deep = 100, 300
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lint := func(depth int) uint64 {
				tree := parser.Parse(tc.script(depth), tc.dialect)
				return allocatedBytes(func() { Check(tree, nil, Options{Optional: tc.optional}) })
			}
			small, large := lint(shallow), lint(deep)
			if large > 5*small {
				t.Errorf("linting depth %d allocated %d bytes, depth %d %d bytes: more than linear growth", shallow, small, deep, large)
			}
		})
	}
}

func casePatterns(n int, pattern func(i int) string) string {
	var sb strings.Builder
	sb.WriteString("case $x in\n")
	for i := range n {
		sb.WriteString(pattern(i) + ") ;;\n")
	}
	sb.WriteString("esac\n")
	return sb.String()
}

func numbered(n int, line func(i string) string) string {
	var sb strings.Builder
	for i := range n {
		sb.WriteString(line(strconv.Itoa(i)))
	}
	return sb.String()
}

func reversed(n int, line func(i int) string) string {
	var sb strings.Builder
	for i := n; i > 0; i-- {
		sb.WriteString(line(i))
	}
	return sb.String()
}

func TestCheckTimeGrowsLinearlyWithInputSize(t *testing.T) {
	maskedReturns := []string{rule.OptionalMaskedReturns.String()}
	globalReassignment := []string{rule.OptionalGlobalReassignment.String()}
	localVariables := []string{rule.OptionalLocalVariables.String()}
	cases := []struct {
		name     string
		dialect  dialect.Dialect
		base     int
		optional []string
		script   func(n int) string
	}{
		{"unclosed parameter expansions", dialect.Bash, 25_000, nil, func(n int) string { return "echo " + strings.Repeat("${", n) + "\n" }},
		{"one command with many arguments", dialect.Bash, 25_000, nil, func(n int) string { return "echo " + strings.Repeat("a ", n) + "\n" }},
		{"many literal case patterns", dialect.Bash, 12_500, nil, func(n int) string {
			return casePatterns(n, func(i int) string { return "p" + strconv.Itoa(i) })
		}},
		{"unclosed brackets in a case pattern", dialect.Bash, 2_500, nil, func(n int) string {
			return casePatterns(1, func(int) string { return strings.Repeat("[", n) })
		}},
		{"many glob case patterns", dialect.Bash, 2_500, nil, func(n int) string {
			return casePatterns(n, func(i int) string { return "p" + strconv.Itoa(i) + "*" })
		}},
		{"many names which are close to none assigned", dialect.Bash, 200, nil, func(n int) string {
			return numbered(n, func(i string) string { return "assigned" + i + "=1\n" }) + numbered(n, func(i string) string { return "echo \"$unknown" + i + "\"\n" })
		}},
		{"many temporary files", dialect.Bash, 100, nil, func(n int) string {
			return "#!/bin/bash\n" + numbered(n, func(i string) string { return "t" + i + "=$(mktemp)\ndate > \"$t" + i + "\"\n" })
		}},
		{"a test of many operands", dialect.Bash, 400, nil, func(n int) string {
			return "x=1\n[ -n $x" + strings.Repeat(" -o -n $x", n) + " ]\n"
		}},
		{"masked returns in many operands of nested blocks", dialect.Bash, 400, maskedReturns, func(n int) string {
			return nested("{\n", "local"+strings.Repeat(" a=$(x)", n)+"\n"+strings.Repeat("cat $(x) $(x)\n", n), "}\n", n/4)
		}},
		{"a global set in many case arms", dialect.Bash, 800, globalReassignment, func(n int) string {
			return "case $1 in\n" + numbered(n, func(i string) string { return "p" + i + ") x=1 ;;\n" }) + "esac\n"
		}},
		{"a global set in many elif arms", dialect.Bash, 100, globalReassignment, func(n int) string {
			return "if a; then x=1\n" + strings.Repeat("elif b; then x=1\n", n) + "fi\n"
		}},
		{"a global set many times", dialect.Bash, 2_000, globalReassignment, func(n int) string { return strings.Repeat("x=1\n", n) }},
		{"many functions which set a name", dialect.Bash, 400, localVariables, func(n int) string {
			return numbered(n, func(i string) string { return "f" + i + "() { x=1; echo $x; }\n" })
		}},
		{"one function which sets many names", dialect.Bash, 800, localVariables, func(n int) string {
			return "f() {\n" + numbered(n, func(i string) string { return "y" + i + "=1\n" }) + "}\n"
		}},
		{"commands with a disable directive each", dialect.Bash, 1_000, nil, func(n int) string {
			return strings.Repeat("# shellcheck disable=SC2086\necho $x\n", n)
		}},
		{"unused disable directives", dialect.Bash, 1_000, nil, func(n int) string {
			return "# shellcheck enable=unused-directives\n:\n" + strings.Repeat("# shellcheck disable=SC2086\necho x\n", n)
		}},
		{"one directive with many unused codes", dialect.Bash, 1_000, nil, func(n int) string {
			return "# shellcheck enable=unused-directives\n:\n# shellcheck disable=" + strings.Repeat("SC2086,", n) + "SC2116\necho x\n"
		}},
		{"consecutive directives", dialect.Bash, 1_000, nil, func(n int) string {
			return "if x; then\n:\n" + strings.Repeat("# shellcheck disable=SC2086\n", n) + "fi\n"
		}},
		{"directives of substitutions on continued lines", dialect.Bash, 1_000, nil, func(n int) string {
			return ":\necho " + strings.Repeat("`# shellcheck disable=SC2086 ` \\\n", n) + "\n"
		}},
		{"sourced files with a source directive each", dialect.Bash, 1_000, nil, func(n int) string {
			return strings.Repeat("# shellcheck source=\n. \"$x\"\n", n)
		}},
		{"many elif arms which set a variable each", dialect.Bash, 300, nil, func(n int) string {
			return "if a; then b=1\n" + numbered(n, func(i string) string { return "elif a; then x" + i + "=1\n" }) + "fi\n"
		}},
		{"many case arms which set a variable each", dialect.Bash, 300, nil, func(n int) string {
			return "case $1 in\n" + numbered(n, func(i string) string { return "p" + i + ") x" + i + "=1 ;;\n" }) + "esac\n"
		}},
		{"many masked assignments in one declaration", dialect.Bash, 800, nil, func(n int) string {
			return "f() {\nlocal" + strings.Repeat(" a=$(x)", n) + "\n}\n"
		}},
		{"a sed script of many pieces", dialect.Bash, 300, nil, func(n int) string {
			return "sed " + strings.Repeat("'s/$x/;$p\n'\"$y\"", n) + "\n"
		}},
		{"many functions which call each other", dialect.Bash, 500, nil, func(n int) string {
			return "#!/bin/bash\n" + numbered(n, func(i string) string { return "f" + i + "() { f" + i + "0; }\n" }) + numbered(n, func(i string) string { return "f" + i + "\n" })
		}},
		{"two long glob case patterns", dialect.Bash, 300, nil, func(n int) string {
			return casePatterns(2, func(i int) string { return strings.Repeat("*a", n) + strconv.Itoa(i) })
		}},
		{"a long text almost in a later case pattern", dialect.Bash, 500, nil, func(n int) string {
			return "case $x in\n*" + strings.Repeat("a", n) + "b*) ;;\n" + strings.Repeat("a", 2*n) + ") ;;\nesac\n"
		}},
		{"a long case word with expansions", dialect.Bash, 150, nil, func(n int) string {
			return "case " + strings.Repeat("a$x", n) + " in\n" + strings.Repeat("*a", n) + ") ;;\nesac\n"
		}},
		{"recursive globs without globstar", dialect.Bash, 150, nil, func(n int) string { return strings.Repeat("ls /etc/**/*\n", n) }},
		{"recursive globs on one line", dialect.Bash, 150, nil, func(n int) string { return strings.Repeat("ls /etc/**/*; ", n) + "\n" }},
		{"extended globs after as many shopts", dialect.Bash, 100, nil, func(n int) string { return strings.Repeat("shopt -s extglob\nls @(a|b)\n", n) }},
		{"extended globs after shopts in subshells", dialect.Bash, 100, nil, func(n int) string {
			return strings.Repeat("(shopt -s extglob)\n", n) + strings.Repeat("ls @(a|b)\n", n)
		}},
		{"extended globs in functions on one line", dialect.Zsh, 150, nil, func(n int) string { return strings.Repeat("f() { ls ^a; }; ", n) + "\n" }},
		{"unclosed braces in the words of one line", dialect.Bash, 1_500, nil, func(n int) string { return "echo " + strings.Repeat("a{b ", n) + "\n" }},
		{"nested literal braces", dialect.Bash, 400, nil, func(n int) string { return "echo " + nested("{", "a", "}", n) + "\n" }},
		{"nested braces around a range", dialect.Bash, 500, nil, func(n int) string { return "echo " + nested("{a", "..", "}", n) + "\n" }},
		{"nested braces in a test operand", dialect.Bash, 400, nil, func(n int) string { return "[ -n " + nested("{", "a", "}", n) + " ]\n" }},
		{"escaped apostrophes in one word", dialect.Bash, 500, nil, func(n int) string { return "echo " + strings.Repeat(`it'\''s`, n) + "\n" }},
		{"single-quoted expansions as arguments", dialect.Bash, 250, nil, func(n int) string { return "foo" + strings.Repeat(" 'a $x'", n) + "\n" }},
		{"script flags of one shell", dialect.Bash, 200, nil, func(n int) string { return "foo sh" + strings.Repeat(" -c '$x'", n) + "\n" }},
		{"single quotes in a glob qualifier", dialect.Zsh, 200, nil, func(n int) string { return "foo *(e:" + strings.Repeat("'$x'$y", n) + ":)\n" }},
		{"redirections to and from one file", dialect.Bash, 600, nil, func(n int) string { return "foo" + strings.Repeat(" <a >a", n) + "\n" }},
		{"a chain of commands", dialect.Bash, 500, nil, func(n int) string { return strings.Repeat("true && ", n) + "true\n" }},
		{"nested substitutions assigned to one name", dialect.Bash, 50, globalReassignment, func(n int) string { return nested("x=$(", "echo $x", ")", n) + "\n" }},
		{"nested unquoted substitutions", dialect.Bash, 50, nil, func(n int) string { return nested("echo $(", "x", ")", n) + "\n" }},
		{"nested functions which are not called", dialect.Bash, 50, nil, func(n int) string { return nested("f() {\n", "g\n", "}\n", n) }},
		{"nested groups which read one file", dialect.Bash, 50, nil, func(n int) string { return nested("{\n", "cat f\n", "} <f\n", n) }},
		{"nested groups which write one file", dialect.Bash, 50, nil, func(n int) string { return nested("(\ncat f\n", "x\n", ") >f\n", n) }},
		{"nested cases on one variable", dialect.Bash, 50, nil, func(n int) string {
			return nested("case $x in\na) eval \"$x\"\n", ":\n", ";;\nesac\n", n)
		}},
		{"nested groups of tests", dialect.Bash, 50, nil, func(n int) string { return nested("( [ a = b ] && ", "[ c ]", " )", n) + "\n" }},
		{"nested loops over the output of commands", dialect.Bash, 20, nil, func(n int) string {
			return nested("for i in 1 2; do\nls | while read -r e; do echo \"$e\"; done\n", "", "done\n", n)
		}},
		{"nested loops which set a variable each", dialect.Bash, 20, nil, func(n int) string {
			return numbered(n, func(i string) string { return "for i" + i + " in 1 2; do\n" }) + numbered(n, func(i string) string { return "x" + i + "=1\ndone\n" })
		}},
		{"loops nested in their conditions", dialect.Bash, 2, nil, func(n int) string { return nested("while ", "true", "; x=1; do y=$x; done", n) + "\n" }},
		{"a chain of commands with a directive each", dialect.Bash, 200, nil, func(n int) string {
			return "a &&\n" + strings.Repeat("# shellcheck disable=SC2086\necho $x &&\n", n) + "b\n"
		}},
		{"words between strings in one word", dialect.Bash, 1_000, nil, func(n int) string { return "echo " + strings.Repeat(`"a"$b"c"`, n) + "\n" }},
		{"commands which run others", dialect.Bash, 250, nil, func(n int) string { return strings.Repeat("exec ", n) + "ls\n" }},
		{"redirections of many descriptors", dialect.Bash, 300, nil, func(n int) string {
			return "foo" + numbered(n, func(i string) string { return " " + i + ">f" + i }) + "\n"
		}},
		{"functions which pass a name on, last first", dialect.Bash, 60, nil, func(n int) string {
			return reversed(n, func(i int) string {
				return "f" + strconv.Itoa(i) + "() { f" + strconv.Itoa(i-1) + " \"$1\"; }\n"
			}) + "f0() { echo \"${!1}\"; }\nv=1\n" + "f" + strconv.Itoa(n) + " v\n"
		}},
		{"untrusted values passed on, last first", dialect.Bash, 60, nil, func(n int) string {
			return reversed(n, func(i int) string { return "x" + strconv.Itoa(i) + "=$x" + strconv.Itoa(i-1) + "\n" }) + "x0=$1\neval \"$x" + strconv.Itoa(n) + "\"\n"
		}},
		{"functions whose names many prefixes may start", dialect.Bash, 100, nil, func(n int) string {
			return numbered(n, func(i string) string { return "a" + i + "() { :; }\n" }) + numbered(n, func(i string) string { return "\"b" + i + "_$x\"\n" })
		}},
		{"nested pipelines which call a function before it is defined", dialect.Bash, 50, nil, func(n int) string {
			return nested("{\ng\n", "g() { :; }\n", "} | cat\n", n) + "g\n"
		}},
		{"nested loops which call a function before it is defined", dialect.Bash, 20, nil, func(n int) string {
			return nested("for i in 1 2; do\ng\ntrue && g() { :; }\n", ":\n", "done\n", n)
		}},
		{"functions which declare a readonly variable each", dialect.Bash, 50, nil, func(n int) string {
			return numbered(n, func(i string) string { return "f" + i + "() {\nreadonly v" + i + "=1\n}\nf" + i + "\n" })
		}},
		{"narrow tabs between the arguments of echo", dialect.Bash, 1_000, nil, func(n int) string { return "echo" + strings.Repeat("\tseven77", n) + "\n" }},
		{"redirections between the arguments of echo", dialect.Bash, 2_000, nil, func(n int) string { return "echo" + strings.Repeat(" a     >b    ", n) + "\n" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "linting "+tc.name, tc.base, func(n int) func() {
				tree := parser.Parse(tc.script(n), tc.dialect)
				return func() { Check(tree, nil, Options{Optional: tc.optional}) }
			})
		})
	}
}
