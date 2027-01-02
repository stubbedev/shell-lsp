package hostnav

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
)

func TestVariablesOfTargetsReachAcrossIncludedMakefiles(t *testing.T) {
	t.Parallel()

	watched := []finding.Code{hostcheck.CodeMakeUndefinedVariable, hostcheck.CodeMakeRecursiveVariable}
	for _, tt := range []struct {
		name     string
		makefile string
		included string
		want     []string
	}{
		{"set for a target that has its recipe here", "include inc.mk\nt:\n\techo $(V)\n", "t: V = x\n", nil},
		{"inherited by a prerequisite of this file", "include inc.mk\nt: u\nu:\n\techo $(V)\n", "t: V = x\n", nil},
		{"inherited over a rule of the included file", "t: V = x\nu:\n\techo $(V)\ninclude inc.mk\n", "t: u\n", nil},
		{"set for a pattern", "include inc.mk\na.o:\n\techo $(V)\n", "%.o: V = x\n", nil},
		{"set for another target", "include inc.mk\nu:\n\techo $(V)\n", "t: V = x\n", []string{"3: unknown variable `V`"}},
		{"set before it is expanded at once", "include inc.mk\nt: X := $(V)\nt:\n\techo $(X)\n", "t: V = x\n", nil},
		{"set after it is expanded at once", "t: X := $(V)\nt:\n\techo $(X)\ninclude inc.mk\n", "t: V = x\n", []string{"1: unknown variable `V`"}},
		{"circular over both files", "V = $(W)\ninclude inc.mk\nt:\n\techo $(V)\n", "t: W = $(V)\n", []string{"1: unknown variable `W`", "1: variable `V` is circular: `V -> W -> V`"}},
		{"appended to for itself", "V = g\nt: V = a\ninclude inc.mk\nt:\n\techo $(V)\n", "t: V += $(W)\nW = b\n", nil},
		{"replaced by the included file", "V = $(V)\ninclude inc.mk\nt:\n\techo $(V)\n", "V = x\n", nil},
		{"replaced for the target by the included file", "t: V = $(V)\ninclude inc.mk\nt:\n\techo $(V)\n", "t: V = x\n", nil},
		{"replaced and then appended to", "V = $(V)\ninclude inc.mk\nV += y\nt:\n\techo $(V)\n", "V = x\n", nil},
		{"replaced on a condition", "V = $(V)\ninclude inc.mk\nt:\n\techo $(V)\n", "ifdef Q\nV = x\nendif\n", []string{"1: variable `V` depends on itself"}},
		{"included on a condition", "V = $(V)\nifdef Q\ninclude inc.mk\nendif\nt:\n\techo $(V)\n", "V = x\n", []string{"1: variable `V` depends on itself"}},
		{"set by default after it is set", "V = $(V)\ninclude inc.mk\nt:\n\techo $(V)\n", "V ?= x\n", []string{"1: variable `V` depends on itself"}},
		{"set by default here after it is set", "include inc.mk\nV ?= $(V)\nt:\n\techo $(V)\n", "V = x\n", nil},
		{"overriding what comes later", "override V = $(V)\ninclude inc.mk\nt:\n\techo $(V)\n", "V = x\n", []string{"1: variable `V` depends on itself"}},
		{"overridden later", "override V = $(V)\ninclude inc.mk\nt:\n\techo $(V)\n", "override V = x\n", nil},
		{"ignored after an overriding one", "include inc.mk\nV += $(V)\nt:\n\techo $(V)\n", "override V := x\n", nil},
		{"removed by the included file", "V = $(V)\ninclude inc.mk\nt:\n\techo $(V)\n", "undefine V\n", nil},
		{"appended to an immediate value", "include inc.mk\nV += $(V)\nt:\n\techo $(V)\n", "V := x\n", nil},
		{"appended to a deferred value", "include inc.mk\nV += $(V)\nt:\n\techo $(V)\n", "V = x\n", []string{"2: variable `V` depends on itself"}},
	} {
		dir := writeTree(t, map[string]string{"Makefile": tt.makefile, "inc.mk": tt.included})
		var got []string
		for _, f := range groupFor(t, newWorkspace(), filepath.Join(dir, "Makefile"), nil).Findings() {
			if slices.Contains(watched, f.Code) {
				got = append(got, fmt.Sprintf("%d: %s", strings.Count(tt.makefile[:f.Span.Start], "\n")+1, f.Message))
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

func TestNavigationFollowsTargetsAcrossIncludedMakefiles(t *testing.T) {
	t.Parallel()

	tr := newTree(t, map[string]string{
		"Makefile": "include inc.mk\nt: V += a\nt: u\nu:\n\techo $(V)\nw:\n\techo $(V)\n",
		"inc.mk":   "t: V = x\nw: V = y\n",
	})
	g, read := tr.at("Makefile", "V)", 0)
	var got []string
	for _, o := range g.Occurrences(read) {
		name, _ := filepath.Rel(tr.dir, o.File.Path)
		got = append(got, fmt.Sprintf("%s:%d", name, o.File.Doc.Source().SourceLine(o.Span.Start)))
	}
	if want := []string{"Makefile:2", "Makefile:5", "inc.mk:1"}; !slices.Equal(got, want) {
		t.Errorf("the variable of t occurs at %q, want %q", got, want)
	}
}
