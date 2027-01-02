package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/project/filelint"
	"github.com/stubbedev/shell-lsp/internal/project/navigation"
	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
	"github.com/stubbedev/shell-lsp/internal/testkit/subcommand"
)

const recipesBaselineFile = "corpus/recipes.md"

type recipeFinding struct {
	path      string
	line, col int
	code      finding.Code
}

func (f recipeFinding) String() string {
	return fmt.Sprintf("%s:%d:%d %s", f.path, f.line, f.col, f.code)
}

func runRecipes(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("recipes", flag.ContinueOnError)
	var c corpus.Source
	registerCorpus(fs, &c)
	baselineFile := fs.String("baseline", recipesBaselineFile, "baseline to compare with or rewrite")
	update := fs.Bool("update", false, "rewrite the baseline instead of comparing with it")
	if err := subcommand.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return subcommand.ErrUsage
	}
	repos, err := c.Fetched()
	if err != nil {
		return err
	}
	all, err := corpus.Hosts(repos, c.Cache)
	if err != nil {
		return err
	}
	files := slices.DeleteFunc(all, func(f corpus.HostFile) bool { return f.Language != host.Just && f.Language != host.Make })
	if len(files) == 0 {
		return errors.New("the corpus lists no justfiles or Makefiles; is a `hosts` repository in the manifest?")
	}
	findings, err := recipeFindings(ctx, files)
	if err != nil {
		return err
	}
	return checkBaseline(textBaseline{
		file:    *baselineFile,
		got:     renderRecipes(len(files), findings),
		update:  *update,
		name:    "recipes",
		matches: fmt.Sprintf("%d justfiles and Makefiles match", len(files)),
		stale:   "the shell findings in the corpus justfiles and Makefiles no longer match",
		rewrite: "just corpus-baseline",
	})
}

func recipeFindings(ctx context.Context, files []corpus.HostFile) ([]recipeFinding, error) {
	hosts := newCorpusHosts(files)
	var out []recipeFinding
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, err := hosts.load(f)
		if err != nil {
			return nil, err
		}
		g, err := hosts.group(ctx, f, file)
		if err != nil {
			return nil, err
		}
		text := file.Doc.Source().Text()
		report := filelint.Check(file, navigation.Env{Loader: hosts.workspace(f.Root), Roots: []string{f.Root}}, filelint.Settings{Environment: g.Environment()})
		placed := make([]finding.Finding, len(report.Findings))
		for i, observation := range report.Findings {
			observation.Span.Start = file.Doc.SourceOffset(observation.Span.Start)
			placed[i] = observation
		}
		for _, observation := range sortedFindings(placed) {
			line, col := lineColumn(text, observation.Span.Start)
			out = append(out, recipeFinding{path: f.Path, line: line, col: col, code: observation.Code})
		}
	}
	return out, nil
}

func renderRecipes(files int, findings []recipeFinding) string {
	var sb strings.Builder
	sb.WriteString("# Shell findings in just and Make recipes\n\n")
	sb.WriteString("Written by `just corpus-baseline` from the justfiles and Makefiles of the repositories in\n")
	sb.WriteString("[repos.txt](repos.txt); see [docs/corpus.md](../docs/corpus.md). Positions and codes only, one\n")
	sb.WriteString("finding a line. CI fails when anything here changes.\n\n")
	fmt.Fprintf(&sb, "%d files checked, %d findings.\n\n", files, len(findings))
	sb.WriteString(tableRow("Code", "Findings") + "\n" + tableRow("---", "---:") + "\n")
	counts := map[finding.Code]int{}
	for _, f := range findings {
		counts[f.code]++
	}
	for _, code := range slices.Sorted(maps.Keys(counts)) {
		sb.WriteString(tableRow(code.String(), strconv.Itoa(counts[code])) + "\n")
	}
	sb.WriteString("\n## Findings\n\n")
	for _, f := range findings {
		sb.WriteString(f.String() + "\n")
	}
	return sb.String()
}
