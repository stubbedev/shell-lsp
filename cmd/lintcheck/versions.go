package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/process/parallel"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/testkit/fixturelabel"
	"github.com/stubbedev/shell-lsp/internal/testkit/subcommand"
)

const (
	versionsBaselineFile = "corpus/shell-versions.txt"
	probesFile           = "corpus/probes.txt"
	lintFixtures         = "internal/shell/lint/testdata/fixtures/*/*.fixture"
	probeNewline         = "␤"
	probeComment         = "# "
	containersAtOnce     = 6
)

var versionsFormat = baselineFormat{
	header: `# Known differences between the parser and every release of every shell, written
# by ` + "`just shell-versions-baseline`" + ` and classified by hand as docs/corpus.md describes.
# Each line: category shell[@releases] verdict probe
`,
	counted: "releases asked",
}

func runVersions(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("versions", flag.ContinueOnError)
	baselineFile := fs.String("baseline", versionsBaselineFile, "baseline to compare with or rewrite")
	update := fs.Bool("update", false, "rewrite the baseline instead of comparing with it")
	explain := fs.Bool("explain", false, "print each difference with the shell's message or the parser's first error")
	only := fs.String("shell", "", "ask only this shell and print its differences")
	if err := subcommand.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *only != "" && *update {
		return subcommand.ErrUsage
	}
	asked := slices.Collect(realShellValues())
	if *only != "" {
		shell, ok := named[realShell](realShellNames(), *only)
		if !ok {
			return fmt.Errorf("unknown shell %q: %w", *only, subcommand.ErrUsage)
		}
		asked = []realShell{shell}
	}
	items, err := versionItems()
	if err != nil {
		return err
	}
	got, count, err := askReleases(ctx, asked, items)
	if err != nil {
		return err
	}
	if *only != "" {
		for _, d := range got {
			fmt.Printf("%s: %s\n", d.key(), d.detail)
		}
		return nil
	}
	return versionsFormat.check(baselineRun{file: *baselineFile, update: *update, explain: *explain, count: count, refresh: "just shell-versions-baseline"}, got)
}

func realShellValues() func(yield func(realShell) bool) {
	return func(yield func(realShell) bool) {
		for i := range realShells {
			if !yield(realShell(i)) {
				return
			}
		}
	}
}

// versionItems returns every probe for every shell and every lint fixture for
// the shell it is written in.
func versionItems() ([]parseItem, error) {
	raw, err := os.ReadFile(probesFile)
	if err != nil {
		return nil, fmt.Errorf("reading the probes: %w", err)
	}
	var items []parseItem
	for _, probe := range parseProbes(string(raw)) {
		text := strings.ReplaceAll(probe, probeNewline, "\n") + "\n"
		for shell := range realShellValues() {
			items = append(items, parseItem{id: probe, text: text, shell: shell, ours: realShells[shell].ours})
		}
	}
	paths, err := filepath.Glob(lintFixtures)
	if err != nil {
		return nil, fmt.Errorf("listing the lint fixtures: %w", err)
	}
	if len(paths) == 0 {
		return nil, errors.New("no lint fixtures at " + lintFixtures + "; run from the root of the repository")
	}
	for _, path := range paths {
		cases, err := fixturelabel.ShellCheck.ParseFile(path)
		if err != nil {
			return nil, err
		}
		for _, c := range cases {
			ours := dialect.Resolve(nil, dialect.Input{URI: "file:///fixture", Text: c.Script}).Shell
			if shell, ok := realShellFor(ours); ok {
				items = append(items, parseItem{id: filepath.Base(path) + "#" + c.Name, text: c.Script, shell: shell, ours: ours})
			}
		}
	}
	return items, nil
}

func parseProbes(text string) []string {
	var out []string
	for line := range strings.Lines(text) {
		line = strings.TrimSuffix(line, "\n")
		if line != "" && !strings.HasPrefix(line, probeComment) {
			out = append(out, line)
		}
	}
	return out
}

func askReleases(ctx context.Context, shells []realShell, items []parseItem) ([]difference, int, error) {
	dir, err := os.MkdirTemp("", "shell-lsp-probes-")
	if err != nil {
		return nil, 0, fmt.Errorf("creating the probe directory: %w", err)
	}
	defer os.RemoveAll(dir) //nolint:errcheck // a leftover temporary directory does no harm
	byShell := make([][]parseItem, len(realShells))
	for _, it := range items {
		byShell[it.shell] = append(byShell[it.shell], it)
	}
	type job struct {
		shell   realShell
		release int
	}
	var jobs []job
	answers := make([][][]answer, len(realShells))
	for _, shell := range shells {
		if err := writeProbes(filepath.Join(dir, shell.String()), byShell[shell]); err != nil {
			return nil, 0, err
		}
		answers[shell] = make([][]answer, len(releases[shell]))
		for i := range releases[shell] {
			jobs = append(jobs, job{shell, i})
		}
	}
	errs := make([]error, len(jobs))
	parallel.For(containersAtOnce, len(jobs), func(i int) {
		j := jobs[i]
		answers[j.shell][j.release], errs[i] = askRelease(ctx, j.shell, releases[j.shell][j.release], filepath.Join(dir, j.shell.String()), len(byShell[j.shell]))
	})
	if err := errors.Join(errs...); err != nil {
		return nil, 0, err
	}
	var out []difference
	for _, shell := range shells {
		for i, it := range byShell[shell] {
			if d, ok := compareReleases(it, answers[shell], i); ok {
				out = append(out, d)
			}
		}
	}
	slices.SortFunc(out, cmpDifference)
	return out, len(jobs), nil
}

func writeProbes(dir string, items []parseItem) error {
	// The users of the containers have to read what this one writes.
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec
		return fmt.Errorf("creating the probe directory: %w", err)
	}
	for i, it := range items {
		if err := os.WriteFile(filepath.Join(dir, probeName(i)), []byte(it.text), 0o644); err != nil { //nolint:gosec
			return fmt.Errorf("writing probe %q: %w", it.id, err)
		}
	}
	return nil
}

func compareReleases(it parseItem, answers [][]answer, probe int) (difference, bool) {
	errs := parser.ParseEdit(nil, it.text, it.ours).Errors
	d := difference{id: it.id, shell: it.shell, verdict: shellRejects}
	if len(errs) > 0 {
		d.verdict, d.detail = parserRejects, describeError(it.text, errs[0])
	}
	differs := make([]bool, len(answers))
	for i, of := range answers {
		differs[i] = of[probe].accepted == (d.verdict == parserRejects)
		if differs[i] && d.verdict == shellRejects {
			d.detail = of[probe].message
		}
	}
	if !slices.Contains(differs, true) {
		return difference{}, false
	}
	d.releases = releaseRanges(releases[it.shell], differs)
	d.outdated = !differs[len(differs)-1]
	return d, true
}

// releaseRanges names the chosen releases, like "3.0.22..4.1.17,5.0.18", or
// is empty when that is all of them.
func releaseRanges(of []release, chosen []bool) string {
	if !slices.Contains(chosen, false) {
		return ""
	}
	var ranges []string
	for i := 0; i < len(chosen); i++ {
		if !chosen[i] {
			continue
		}
		first := i
		for i+1 < len(chosen) && chosen[i+1] {
			i++
		}
		name := of[first].version
		if i > first {
			name += ".." + of[i].version
		}
		ranges = append(ranges, name)
	}
	return strings.Join(ranges, ",")
}
