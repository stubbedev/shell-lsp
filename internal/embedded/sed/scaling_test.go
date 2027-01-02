package sed

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestParseTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name string
		unit func(i int) string
	}{
		{"labels and jumps", func(i int) string { return fmt.Sprintf(":l%d\nb l%d\n", i, i) }},
		{"failed commands after last lines", func(int) string { return "$d\nk\n" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "parsing "+tc.name, 1000, func(n int) func() {
				var sb strings.Builder
				for i := range n {
					sb.WriteString(tc.unit(i))
				}
				src := sb.String()
				return func() { Parse(src, Basic) }
			})
		})
	}
}
