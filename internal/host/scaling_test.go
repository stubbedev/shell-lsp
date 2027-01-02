package host

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestCheckingTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name string
		file string
		base int
		head string
		unit func(i int) string
		tail string
	}{
		{"variables made of the one before", "justfile", 100, "v0 := 'a'\n", func(i int) string { return fmt.Sprintf("v%d := v%d\n", i+1, i) }, ""},
		{"recipes which read one variable", "justfile", 50, "v := 'a'\n", func(i int) string { return fmt.Sprintf("r%d:\n  echo {{v}}\n", i) }, ""},
		{"recipes that need an absent module", "justfile", 50, "mod? m\n", func(i int) string { return fmt.Sprintf("r%d: r%d\n", i, i+1) }, "last: m::a\n"},
		{"variables doubled from the one before", "Dockerfile", 100, "FROM a\n", func(i int) string { return fmt.Sprintf("ENV A%d=$A%d$A%d\n", i+1, i, i) }, ""},
		{"one variable set again from itself", "Dockerfile", 100, "FROM a\n", func(i int) string { return fmt.Sprintf("ENV A=$A:%d\n", i) }, ""},
		{"stages which read what the first one set", "Dockerfile", 50, "FROM a AS s0\nENV A=1\n", func(i int) string { return fmt.Sprintf("FROM s%d AS s%d\nWORKDIR $A\n", i, i+1) }, ""},
		{"variables which read one variable", "docker-bake.hcl", 50, "variable \"V\" { default = 1 }\n", func(i int) string { return fmt.Sprintf("variable \"A%d\" { default = V }\n", i) }, ""},
		{"appends which are each read", "Makefile", 50, "", func(i int) string { return fmt.Sprintf("V += a\nX%d := $(V)\n", i) }, ""},
		{"variables which hold themselves", "Makefile", 50, "", func(i int) string { return fmt.Sprintf("V%d = $(V%d)\nX%d := $(V%d)\n", i, i, i, i) }, ""},
		{"one variable set again to itself", "Makefile", 50, "", func(i int) string { return fmt.Sprintf("V = $(V)\nX%d := $(V)\n", i) }, ""},
		{"variables which read one variable in make", "Makefile", 50, "V = a\n", func(i int) string { return fmt.Sprintf("X%d = $(V)\n", i) }, "all:\n\techo $(V)\n"},
		{"a chain read after each link", "Makefile", 50, "V0 = a\n", func(i int) string { return fmt.Sprintf("V%d = $(V%d)\nX%d := $(V%d)\n", i+1, i, i, i+1) }, ""},
		{"branches which are each read", "Makefile", 50, "W = a\n", func(i int) string {
			return fmt.Sprintf("ifdef C%d\nV += $(W)\nelse\nV = b\nendif\nX%d := $(V)\n", i, i)
		}, ""},
		{"targets which append for themselves", "Makefile", 50, "V = a\n", func(i int) string { return fmt.Sprintf("t%d: V += x\nt%d:\n\techo $(V)\n", i, i) }, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "checking "+tc.name, tc.base, func(n int) func() {
				var sb strings.Builder
				sb.WriteString(tc.head)
				for i := range n {
					sb.WriteString(tc.unit(i))
				}
				sb.WriteString(tc.tail)
				l, ok := FromName(tc.file)
				if !ok {
					t.Fatalf("no language for %s", tc.file)
				}
				ix := definitions[l].analyze(tc.file, sb.String()).index
				m := &model.Module{Files: []*model.Index{ix}, Complete: true, Builtins: definitions[l].builtins, Submodules: map[string]*model.Module{"m": nil}}
				return func() { m.Findings(0, definitions[l].checks, m.Usage()) }
			})
		})
	}
}
