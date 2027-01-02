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

func TestCheckTimeGrowsLinearlyWithInputSize(t *testing.T) {
	maskedReturns := []string{rule.OptionalMaskedReturns.String()}
	globalReassignment := []string{rule.OptionalGlobalReassignment.String()}
	localVariables := []string{rule.OptionalLocalVariables.String()}
	cases := []struct {
		name     string
		base     int
		optional []string
		script   func(n int) string
	}{
		{"unclosed parameter expansions", 25_000, nil, func(n int) string { return "echo " + strings.Repeat("${", n) + "\n" }},
		{"one command with many arguments", 25_000, nil, func(n int) string { return "echo " + strings.Repeat("a ", n) + "\n" }},
		{"many literal case patterns", 12_500, nil, func(n int) string {
			return casePatterns(n, func(i int) string { return "p" + strconv.Itoa(i) })
		}},
		{"unclosed brackets in a case pattern", 2_500, nil, func(n int) string {
			return casePatterns(1, func(int) string { return strings.Repeat("[", n) })
		}},
		{"many glob case patterns", 2_500, nil, func(n int) string {
			return casePatterns(n, func(i int) string { return "p" + strconv.Itoa(i) + "*" })
		}},
		{"many names which are close to none assigned", 200, nil, func(n int) string {
			return numbered(n, func(i string) string { return "assigned" + i + "=1\n" }) + numbered(n, func(i string) string { return "echo \"$unknown" + i + "\"\n" })
		}},
		{"many temporary files", 100, nil, func(n int) string {
			return "#!/bin/bash\n" + numbered(n, func(i string) string { return "t" + i + "=$(mktemp)\ndate > \"$t" + i + "\"\n" })
		}},
		{"a test of many operands", 400, nil, func(n int) string {
			return "x=1\n[ -n $x" + strings.Repeat(" -o -n $x", n) + " ]\n"
		}},
		{"masked returns in many operands of nested blocks", 400, maskedReturns, func(n int) string {
			return nested("{\n", "local"+strings.Repeat(" a=$(x)", n)+"\n"+strings.Repeat("cat $(x) $(x)\n", n), "}\n", n/4)
		}},
		{"a global set in many case arms", 800, globalReassignment, func(n int) string {
			return "case $1 in\n" + numbered(n, func(i string) string { return "p" + i + ") x=1 ;;\n" }) + "esac\n"
		}},
		{"a global set in many elif arms", 100, globalReassignment, func(n int) string {
			return "if a; then x=1\n" + strings.Repeat("elif b; then x=1\n", n) + "fi\n"
		}},
		{"a global set many times", 2_000, globalReassignment, func(n int) string { return strings.Repeat("x=1\n", n) }},
		{"many functions which set a name", 400, localVariables, func(n int) string {
			return numbered(n, func(i string) string { return "f" + i + "() { x=1; echo $x; }\n" })
		}},
		{"one function which sets many names", 800, localVariables, func(n int) string {
			return "f() {\n" + numbered(n, func(i string) string { return "y" + i + "=1\n" }) + "}\n"
		}},
		{"commands with a disable directive each", 1_000, nil, func(n int) string {
			return strings.Repeat("# shellcheck disable=SC2086\necho $x\n", n)
		}},
		{"unused disable directives", 1_000, nil, func(n int) string {
			return "# shellcheck enable=unused-directives\n:\n" + strings.Repeat("# shellcheck disable=SC2086\necho x\n", n)
		}},
		{"one directive with many unused codes", 1_000, nil, func(n int) string {
			return "# shellcheck enable=unused-directives\n:\n# shellcheck disable=" + strings.Repeat("SC2086,", n) + "SC2116\necho x\n"
		}},
		{"consecutive directives", 1_000, nil, func(n int) string {
			return "if x; then\n:\n" + strings.Repeat("# shellcheck disable=SC2086\n", n) + "fi\n"
		}},
		{"directives of substitutions on continued lines", 1_000, nil, func(n int) string {
			return ":\necho " + strings.Repeat("`# shellcheck disable=SC2086 ` \\\n", n) + "\n"
		}},
		{"sourced files with a source directive each", 1_000, nil, func(n int) string {
			return strings.Repeat("# shellcheck source=\n. \"$x\"\n", n)
		}},
		{"many functions which call each other", 500, nil, func(n int) string {
			return "#!/bin/bash\n" + numbered(n, func(i string) string { return "f" + i + "() { f" + i + "0; }\n" }) + numbered(n, func(i string) string { return "f" + i + "\n" })
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "linting "+tc.name, tc.base, func(n int) func() {
				tree := parser.Parse(tc.script(n), dialect.Bash)
				return func() { Check(tree, nil, Options{Optional: tc.optional}) }
			})
		})
	}
}
