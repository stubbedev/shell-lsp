package nix

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func numbered(n int, piece string) string {
	var sb strings.Builder
	for i := range n {
		sb.WriteString(strings.ReplaceAll(piece, "#", strconv.Itoa(i)))
	}
	return sb.String()
}

func TestExpectTimeGrowsLinearlyWithNestedWiths(t *testing.T) {
	scalingtest.Linear(t, "reading a name in nested withs", 10, func(n int) func() {
		src := strings.Repeat("with a; ", n) + "b"
		a := Analyze(src)
		return func() { a.Expect(len(src)) }
	})
}

func TestAnalysisAndLinkingGrowLinearly(t *testing.T) {
	for _, tt := range []struct {
		name string
		base int
		src  func(n int) string
	}{
		{"nested withs", 64, func(n int) string { return strings.Repeat("with a; ", n) + "b" }},
		{"nested withs of bound names", 64, func(n int) string { return "{ " + numbered(n, "a#, ") + "z }: " + numbered(n, "with a#; ") + "b" }},
		{"names read below many withs", 64, func(n int) string {
			return "{ a }: " + strings.Repeat("with a; [ b (", n) + "c" + strings.Repeat(") ]", n)
		}},
		{"unread formals with defaults", 128, func(n int) string { return "{ z, " + numbered(n, "a# ? z, ") + "y }: y" }},
		{"defaults that each read the formal before", 128, func(n int) string {
			formals := make([]string, n)
			for i := range formals {
				formals[i] = fmt.Sprintf("a%d ? a%d", i+1, i)
			}
			return fmt.Sprintf("{ a0 ? 0, %s, unread ? 0 }: a%d", strings.Join(formals, ", "), n)
		}},
		{"scripts of services in one set", 64, func(n int) string {
			return "{\n" + numbered(n, "systemd.services.s#.script = ''\n  echo #\n'';\n") + "}"
		}},
		{"repeated phases of one derivation", 64, func(n int) string {
			return "stdenv.mkDerivation {\n" + strings.Repeat("buildPhase = ''\n  make\n'';\n", n) + "}"
		}},
		{"a phase joined of many strings", 64, func(n int) string {
			return "stdenv.mkDerivation { buildPhase = \"x\"" + strings.Repeat(" + \"make\\n\"", n) + "; }"
		}},
		{"undefined names", 64, func(n int) string { return "{ a }: [ " + strings.Repeat("undefined ", n) + "]" }},
		{"dead bindings on one line", 256, func(n int) string { return "{ z }: let " + numbered(n, "a# = z; ") + "in z" }},
	} {
		scalingtest.Linear(t, tt.name, tt.base, func(n int) func() {
			src := tt.src(n)
			return func() { Unlinked(Analyze(src).Index, "", "") }
		})
	}
}
