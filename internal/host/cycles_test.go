package host

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host/model"
)

func TestMakeCyclesFollowTheFirstExpansion(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		src  string
		want []string
	}{
		{"a recipe reaches the definition over fewer others", "A = $(B)\nB = $(A)\nP := $(B)\nB = $(C)\nC = $(A)\nall:\n\techo $(A)\n", []string{
			"variable `A` is circular: `A -> B -> C -> A`",
			"variable `B` is circular: `B -> A -> B`",
			"variable `B` is circular: `B -> C -> A -> B`",
			"variable `C` is circular: `C -> A -> B -> C`",
		}},
		{"the earlier of two reads", "A = $(B)\nB = $(A)\nP := $(A)\nB = $(C)\nC = $(A)\nall:\n\techo $(A)\n", []string{
			"variable `A` is circular: `A -> B -> A`",
			"variable `B` is circular: `B -> A -> B`",
			"variable `B` is circular: `B -> C -> A -> B`",
			"variable `C` is circular: `C -> A -> B -> C`",
		}},
		{"redefined before it is read", "A = $(A)\nA = x\nP := $(A)\n", nil},
		{"never read", "A = $(A)\n", nil},
		{"each redefinition read", "A = $(A)\nP := $(A)\nA = $(A) b\nQ := $(A)\n", []string{
			"variable `A` depends on itself",
			"variable `A` depends on itself",
		}},
		{"only for one target", "V = a\nW = $(V)\nt: V = $(W)\nt:\n\techo $(V)\nu:\n\techo $(W)\n", []string{
			"variable `W` is circular: `W -> V -> W`",
			"variable `V` is circular: `V -> W -> V`",
		}},
	} {
		ix := definitions[Make].analyze("Makefile", tt.src).index
		m := &model.Module{Files: []*model.Index{ix}, Complete: true, Builtins: definitions[Make].builtins}
		var got []string
		for _, f := range m.Findings(0, definitions[Make].checks, m.Usage()) {
			if strings.Contains(f.Message, "circular") || strings.Contains(f.Message, "depends on itself") {
				got = append(got, f.Message)
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

func TestTheMiddleOfALongCircleIsNotPrinted(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		size int
		want string
	}{
		{3, "variable `V0` is circular: `V0 -> V1 -> V2 -> V0`"},
		{16, "variable `V0` is circular: `V0 -> V1 -> V2 -> V3 -> V4 -> V5 -> V6 -> V7 -> V8 -> V9 -> V10 -> V11 -> V12 -> V13 -> V14 -> V15 -> V0`"},
		{17, "variable `V0` is circular: `V0 -> V1 -> V2 -> V3 -> V4 -> V5 -> V6 -> V7 -> V8 -> … -> V10 -> V11 -> V12 -> V13 -> V14 -> V15 -> V16 -> V0`"},
		{1000, "variable `V0` is circular: `V0 -> V1 -> V2 -> V3 -> V4 -> V5 -> V6 -> V7 -> V8 -> … -> V993 -> V994 -> V995 -> V996 -> V997 -> V998 -> V999 -> V0`"},
	} {
		var src strings.Builder
		for i := range tt.size {
			fmt.Fprintf(&src, "V%d = $(V%d)\n", i, (i+1)%tt.size)
		}
		src.WriteString("all:\n\techo $(V0)\n")
		ix := definitions[Make].analyze("Makefile", src.String()).index
		m := &model.Module{Files: []*model.Index{ix}, Complete: true, Builtins: definitions[Make].builtins}
		found := m.Findings(0, definitions[Make].checks, m.Usage())
		if len(found) != tt.size || found[0].Message != tt.want {
			t.Errorf("a circle of %d has %d findings, the first %q, want %q", tt.size, len(found), found[0].Message, tt.want)
		}
	}
}
