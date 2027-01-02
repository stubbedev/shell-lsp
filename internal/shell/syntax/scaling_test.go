package syntax

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestParseTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name     string
		language dialect.Language
		base     int
		head     string
		unit     string
		middle   string
		closer   string
	}{
		{"nested arithmetic expansions", dialect.LangBash, 150, "echo ", "$((", "1", "))"},
		{"unclosed subscripts of an expansion", dialect.LangBash, 100, "echo ", "${a[", "", ""},
		{"nested subscripts of an expansion", dialect.LangBash, 100, "echo ", "${a[", "1", "]}"},
		{"unclosed operands in quotes", dialect.LangBash, 100, "echo ", `"${x:-`, "", ""},
		{"unclosed second subscripts", dialect.LangBash, 100, "echo ", `"${x[1][`, "", ""},
		{"expansions which are no arithmetic", dialect.LangMirBSDKorn, 200, "echo ", "a[$(1.5)", "", ""},
		{"braces at the start of a word", dialect.LangZsh, 500, "", "{", "a", "}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "parsing "+tc.name, tc.base, func(n int) func() {
				src := tc.head + strings.Repeat(tc.unit, n) + tc.middle + strings.Repeat(tc.closer, n)
				p := NewParser(Variant(tc.language))
				return func() { _, _ = p.Parse(strings.NewReader(src), "") }
			})
		})
	}
}

func TestReadingEveryPositionTakesTimeLinearInTheTree(t *testing.T) {
	cases := []struct {
		name     string
		language dialect.Language
		head     string
		unit     string
		tail     string
	}{
		{"nested short loops", dialect.LangZsh, "", "for x (a) ", "b"},
		{"nested functions", dialect.LangZsh, "", "f() ", "{ :; }"},
		{"a long sum", dialect.LangBash, "((", "1+", "1))"},
		{"a chain of powers", dialect.LangBash, "((", "1**", "1))"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "reading the positions of "+tc.name, 200, func(n int) func() {
				src := tc.head + strings.Repeat(tc.unit, n) + tc.tail
				f, err := NewParser(Variant(tc.language)).Parse(strings.NewReader(src), "")
				if err != nil {
					t.Fatal(err)
				}
				return func() {
					Walk(f, func(node Node) bool {
						if node != nil {
							node.Pos()
							node.End()
						}
						return true
					})
				}
			})
		})
	}
}
