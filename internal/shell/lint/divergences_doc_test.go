package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/fixturelabel"
)

var reporterNames = []struct {
	reporters fixturelabel.Reporters
	name      string
}{
	{fixturelabel.Ours, "shell-lsp"},
	{fixturelabel.Pinned, "the pinned ShellCheck"},
	{fixturelabel.Master, "ShellCheck master"},
}

func phrase(r fixturelabel.Reporters) string {
	var by, notBy []string
	for _, n := range reporterNames {
		if r&n.reporters != 0 {
			by = append(by, n.name)
		} else {
			notBy = append(notBy, n.name)
		}
	}
	return "Reported by " + strings.Join(by, " and ") + ", not by " + strings.Join(notBy, " or ")
}

type divergenceCase struct {
	c         fixturelabel.Case
	positions []string
}

type divergenceGroup struct {
	reporters fixturelabel.Reporters
	reason    string
	cases     []*divergenceCase
}

func divergenceGroups(cases []fixturelabel.Case) map[string][]*divergenceGroup {
	out := map[string][]*divergenceGroup{}
	for _, c := range cases {
		for _, e := range c.Expected {
			if e.Reason == "" {
				continue
			}
			code, pos, _ := strings.Cut(e.Finding, " ")
			i := slices.IndexFunc(out[code], func(g *divergenceGroup) bool { return g.reporters == e.Reporters && g.reason == e.Reason })
			if i < 0 {
				i = len(out[code])
				out[code] = append(out[code], &divergenceGroup{reporters: e.Reporters, reason: e.Reason})
			}
			g := out[code][i]
			if n := len(g.cases); n > 0 && g.cases[n-1].c.ID() == c.ID() {
				g.cases[n-1].positions = append(g.cases[n-1].positions, pos)
				continue
			}
			g.cases = append(g.cases, &divergenceCase{c: c, positions: []string{pos}})
		}
	}
	return out
}

func renderDivergences(cases []fixturelabel.Case) string {
	var sb strings.Builder
	sb.WriteString(`# Differences from ShellCheck

shell-lsp aims at parity with ShellCheck. For every check code the two share,
shell-lsp reports what ShellCheck reports, at the same place, and the lint
fixtures under [internal/shell/lint/testdata/fixtures](../internal/shell/lint/testdata/fixtures)
hold it to that: each case records ShellCheck's findings, and the tests fail
when shell-lsp reports anything else.

shell-lsp departs from ShellCheck only where ShellCheck is demonstrably wrong
about what the shell does, as the shell itself or its manual shows. Every such
departure is a fixture case whose label carries the reason. The other entries
below follow from what each tool covers rather than from a disagreement:
shell-lsp's own ` + "`SL`" + ` checks, scripts in shells ShellCheck refuses, such
as zsh, and malformed scripts that shell-lsp reports as a syntax error from its
parser instead of under a ShellCheck code.

The fixtures are compared with two ShellChecks: the release that
nix/shellcheck.nix pins, which labels them, and
ShellCheck master, which the weekly ` + "`upstream`" + ` job of
[corpus.yml](../.github/workflows/corpus.yml) checks them against. Where master
holds an unreleased change that shell-lsp already follows, the entry is
reported by shell-lsp and ShellCheck master but not by the pinned ShellCheck.

This page is generated from the fixture labels by
` + "`go test ./internal/shell/lint -run TestDivergencesDoc -update`" + `, so it lists
every difference the tests know of and nothing else. Each entry gives the
reason, which side reports the finding, and the cases with the line:column of
the finding in the case's script. The differences of the command line are in
[cli.md](cli.md#differences-from-shellcheck).
`)
	groups := divergenceGroups(cases)
	codes := make([]string, 0, len(groups))
	for code := range groups {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	for _, code := range codes {
		fmt.Fprintf(&sb, "\n## %s\n\n", code)
		for _, g := range groups[code] {
			links := make([]string, 0, len(g.cases))
			for _, dc := range g.cases {
				links = append(links, fmt.Sprintf("[%s](%s#L%d) (%s)", markdownCell.Replace(dc.c.Name), fixtureLink(dc.c.File), dc.c.Line, strings.Join(dc.positions, ", ")))
			}
			fmt.Fprintf(&sb, "- %s. %s: %s\n", markdownCell.Replace(g.reason), phrase(g.reporters), strings.Join(links, ", "))
		}
	}
	return sb.String()
}

func fixtureLink(file string) string {
	return "../internal/shell/lint/" + filepath.ToSlash(file)
}

func TestDivergencesDoc(t *testing.T) {
	t.Parallel()

	path := filepath.Join("..", "..", "..", "docs", "divergences.md")
	want := renderDivergences(loadFixtureGlob(t, allFixtures))
	if *update {
		if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s (regenerate with -update): %v", path, err)
	}
	if string(got) != want {
		t.Errorf("%s is out of date; run go test ./internal/shell/lint -run TestDivergencesDoc -update", path)
	}
}
