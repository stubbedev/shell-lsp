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

func TestCheckTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name   string
		base   int
		script func(n int) string
	}{
		{"unclosed parameter expansions", 25_000, func(n int) string { return "echo " + strings.Repeat("${", n) + "\n" }},
		{"one command with many arguments", 25_000, func(n int) string { return "echo " + strings.Repeat("a ", n) + "\n" }},
		{"many literal case patterns", 12_500, func(n int) string {
			return casePatterns(n, func(i int) string { return "p" + strconv.Itoa(i) })
		}},
		{"unclosed brackets in a case pattern", 2_500, func(n int) string {
			return casePatterns(1, func(int) string { return strings.Repeat("[", n) })
		}},
		{"many glob case patterns", 2_500, func(n int) string {
			return casePatterns(n, func(i int) string { return "p" + strconv.Itoa(i) + "*" })
		}},
		{"commands with a disable directive each", 1_000, func(n int) string {
			return strings.Repeat("# shellcheck disable=SC2086\necho $x\n", n)
		}},
		{"unused disable directives", 1_000, func(n int) string {
			return "# shellcheck enable=unused-directives\n:\n" + strings.Repeat("# shellcheck disable=SC2086\necho x\n", n)
		}},
		{"one directive with many unused codes", 1_000, func(n int) string {
			return "# shellcheck enable=unused-directives\n:\n# shellcheck disable=" + strings.Repeat("SC2086,", n) + "SC2116\necho x\n"
		}},
		{"consecutive directives", 1_000, func(n int) string {
			return "if x; then\n:\n" + strings.Repeat("# shellcheck disable=SC2086\n", n) + "fi\n"
		}},
		{"directives of substitutions on continued lines", 1_000, func(n int) string {
			return ":\necho " + strings.Repeat("`# shellcheck disable=SC2086 ` \\\n", n) + "\n"
		}},
		{"sourced files with a source directive each", 1_000, func(n int) string {
			return strings.Repeat("# shellcheck source=\n. \"$x\"\n", n)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "linting "+tc.name, tc.base, func(n int) func() {
				tree := parser.Parse(tc.script(n), dialect.Bash)
				return func() { Check(tree, nil, Options{}) }
			})
		})
	}
}
