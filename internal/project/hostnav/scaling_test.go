package hostnav

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func TestNavigationTimeGrowsLinearlyWithInputSize(t *testing.T) {
	repeated := func(head, unit string) func(n int) map[string]string {
		return func(n int) map[string]string {
			var sb strings.Builder
			sb.WriteString(head)
			for i := range n {
				sb.WriteString(strings.ReplaceAll(unit, "#", strconv.Itoa(i)))
			}
			return map[string]string{"Makefile": sb.String()}
		}
	}
	scripts := repeated("V = x\nhub:\n\ttrue\n", "t#: hub\n\t@$(MAKE) hub\n")
	reads := repeated("V = x\nz: V = y\n", "V += #\nt#:\n\t@echo $(V)\n")
	files := func(n int) map[string]string {
		out := map[string]string{}
		var sb strings.Builder
		sb.WriteString("V = x\n")
		for i := range n {
			fmt.Fprintf(&sb, "include m%d.mk\n", i)
			out[fmt.Sprintf("m%d.mk", i)] = fmt.Sprintf("V += %d\nt%d:\n\t@echo $(V)\n", i, i)
		}
		out["Makefile"] = sb.String()
		return out
	}
	references := func(g *Group, sym Symbol) { g.Occurrences(sym) }
	for _, tc := range []struct {
		name  string
		base  int
		files func(n int) map[string]string
		at    string
		ask   func(g *Group, sym Symbol)
	}{
		{"incoming calls of scripts", 50, scripts, "hub", func(g *Group, sym Symbol) { g.Incoming(sym) }},
		{"outgoing calls among scripts", 50, scripts, "hub", func(g *Group, sym Symbol) { g.Outgoing(sym) }},
		{"references among scopes", 50, reads, "V", references},
		{"references among files", 20, files, "V", references},
		{"a rename among files", 20, files, "V", func(g *Group, sym Symbol) {
			if _, err := g.Rename(sym, "W"); err != nil {
				t.Error(err)
			}
		}},
		{"findings of many files", 20, files, "V", func(g *Group, _ Symbol) { g.Findings() }},
		{"hints of reads", 50, reads, "V", func(g *Group, _ Symbol) { g.InlayHints(textspan.Span{End: len(g.Self.Doc.Source().Text())}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, tc.name, tc.base, func(n int) func() {
				dir := writeTree(t, tc.files(n))
				g := groupFor(t, newWorkspace(), filepath.Join(dir, "Makefile"), nil)
				sym, ok := g.At(strings.Index(g.Self.Doc.Source().Text(), tc.at))
				if !ok {
					t.Fatalf("nothing is at the first %q", tc.at)
				}
				return func() { tc.ask(g, sym) }
			})
		})
	}
}
