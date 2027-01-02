package hadolint

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host/dockerfile"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestCheckTimeGrowsLinearlyWithInputSize(t *testing.T) {
	cases := []struct {
		name string
		base int
		unit string
	}{
		{"relative copies", 200, "COPY a b\n"},
		{"copied archives", 100, "COPY a.tar /a\nRUN [\"tar\", \"xf\", \"b.tar\"]\n"},
		{"ignored findings", 200, "# hadolint ignore=DL3020\nADD a /b\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "checking "+tc.name, tc.base, func(n int) func() {
				f := dockerfile.Parse("FROM a:1\n" + strings.Repeat(tc.unit, n))
				return func() {
					found := Check(Input{File: f, Runs: Runs(f, nil, nil)})
					NewSuppression(f, Config{}, nil).Apply(found, func(at int) int { return at })
				}
			})
		})
	}
}
