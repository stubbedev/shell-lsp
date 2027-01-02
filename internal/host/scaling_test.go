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
		{"links of one circle", "Makefile", 50, "all:\n\techo $(V0)\nV0 = $(V1)\n", func(i int) string { return fmt.Sprintf("V%d = $(V%d)\n", i+1, i+2) }, "V1 = $(V0) $(V2)\n"},
		{"two circles over every link", "Makefile", 50, "all:\n\techo $(V0)\n", func(i int) string {
			return fmt.Sprintf("V%d = $(V%d)\nW%d = $(V%d)\nV%d = $(W%d) $(V0)\n", i, i+1, i, i, i+1, i)
		}, ""},
		{"a variable appended to itself", "Makefile", 50, "V = a\n", func(i int) string { return fmt.Sprintf("V += $(V)\nX%d := $(V)\n", i) }, ""},
		{"a variable appended to itself through others", "Makefile", 50, "V = a\n", func(i int) string { return fmt.Sprintf("W%d = $(V)\nV += $(W%d)\n", i, i) }, "all:\n\techo $(V)\n"},
		{"a circle closed and opened", "Makefile", 50, "A = $(B)\nB = $(C)\nC = $(A)\n", func(i int) string { return fmt.Sprintf("B = x\nX%d := $(A)\nB = $(C)\nY%d := $(A)\n", i, i) }, ""},
		{"links of a circle in two arms", "Makefile", 50, "V = $(V0)\n", func(i int) string {
			return fmt.Sprintf("ifdef Q%d\nV%d = $(V%d)\nelse\nV%d = x $(V%d) $(V)\nendif\n", i, i, i+1, i, i+1)
		}, "all:\n\techo $(V)\n"},
		{"targets of two that inherit one variable", "Makefile", 25, "a0 b0: V = x\n", func(i int) string { return fmt.Sprintf("a%d b%d: a%d b%d\n\techo $(V)\n", i, i, i+1, i+1) }, ""},
		{"targets of two that inherit many variables", "Makefile", 25, "", func(i int) string {
			return fmt.Sprintf("a%d: V%d = x\na%d b%d: a%d b%d\n\techo $(V%d)\n", i, i, i, i, i+1, i+1, i)
		}, ""},
		{"targets that append and inherit", "Makefile", 25, "V = a\n", func(i int) string {
			return fmt.Sprintf("a%d: V += x\nb%d: V += $(W)\na%d b%d: a%d b%d\n\techo $(V)\n", i, i, i, i, i+1, i+1)
		}, ""},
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
