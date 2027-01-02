package main

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
)

func TestSpecUnitsSplitEachCaseByListedShell(t *testing.T) {
	t.Parallel()

	cases := corpus.ParseOilsSpec("oils/spec/a.test.sh", "## compare_shells: bash mksh zsh yash ash\n\n#### one\necho 1\n## STDOUT:\n1\n## END\n\n#### two\necho 2\n")
	units := specUnits(cases)
	var names []string
	for _, u := range units {
		names = append(names, u.name())
	}
	want := []string{
		"oils/spec/a.test.sh#1@bash", "oils/spec/a.test.sh#1@mksh", "oils/spec/a.test.sh#1@zsh", "oils/spec/a.test.sh#1@busybox",
		"oils/spec/a.test.sh#2@bash", "oils/spec/a.test.sh#2@mksh", "oils/spec/a.test.sh#2@zsh", "oils/spec/a.test.sh#2@busybox",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("units = %q, want %q", names, want)
	}
	if units[0].text != "echo 1\n\n" || units[0].id != "oils/spec/a.test.sh#1" || !units[0].forced() {
		t.Errorf("first unit = %+v", units[0])
	}
	if units[1].detection.Shell != dialect.FlavorMksh.Shell() {
		t.Errorf("the mksh unit parses as %+v", units[1].detection.Shell)
	}
}

func TestScriptUnitsKeepTheDetectedShell(t *testing.T) {
	t.Parallel()

	listing := corpus.Listing{Skipped: 2, Scripts: []corpus.Script{{Path: "r/x.sh", Text: "echo\n", Shell: dialect.Posix.Shell()}}}
	got := scriptUnits(listing)
	if got.skipped != 2 || len(got.units) != 1 || got.units[0].name() != "r/x.sh" || got.units[0].forced() || got.units[0].detection.Shell != dialect.Posix.Shell() {
		t.Errorf("scriptUnits = %+v", got)
	}
}

func TestEveryRealShellParsesAsItself(t *testing.T) {
	t.Parallel()

	for i := range realShells {
		shell := realShell(i)
		if got, ok := realShellFor(realShells[shell].ours); !ok || got != shell {
			t.Errorf("%s parses as %+v, which is checked with %s", shell, realShells[shell].ours, got)
		}
	}
}
