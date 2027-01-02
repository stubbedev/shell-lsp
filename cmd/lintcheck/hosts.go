package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/files/atomicfile"
	"github.com/stubbedev/shell-lsp/internal/files/git/gitrepo"
	"github.com/stubbedev/shell-lsp/internal/files/regularfile"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile/hadolint"
	"github.com/stubbedev/shell-lsp/internal/host/testkit/oracle"
	"github.com/stubbedev/shell-lsp/internal/project/hostnav"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
	"github.com/stubbedev/shell-lsp/internal/testkit/subcommand"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

var makeReadCodes = []finding.Code{hostcheck.CodeMakeSyntax, hostcheck.CodeMakeConditional, hostcheck.CodeMakeDefine, hostcheck.CodeMakeRecipePrefix, hostcheck.CodeMakeRecipeOutsideRule}

const (
	hostsBaselineFile = "corpus/hosts.txt"
	slowHostFile      = 2 * time.Second
)

type hostReport struct {
	path    string
	lines   []string
	elapsed time.Duration
	judged  bool
}

func runHosts(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("hosts", flag.ContinueOnError)
	var c corpus.Source
	registerCorpus(fs, &c)
	baselineFile := fs.String("baseline", hostsBaselineFile, "baseline to compare with or rewrite")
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
	files, err := corpus.Hosts(repos, c.Cache)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("the corpus lists no justfiles, Makefiles or Dockerfiles; is a `hosts` repository in the manifest?")
	}
	reports, err := analyseHosts(ctx, files)
	if err != nil {
		return err
	}
	var slow []string
	var sb strings.Builder
	for _, r := range reports {
		for _, line := range r.lines {
			sb.WriteString(r.path + ":" + line + "\n")
		}
		if r.elapsed > slowHostFile {
			slow = append(slow, fmt.Sprintf("%s took %s", r.path, r.elapsed.Round(time.Millisecond)))
		}
	}
	if len(slow) > 0 {
		return fmt.Errorf("analysing the corpus is too slow:\n%s", strings.Join(slow, "\n"))
	}
	judged := 0
	for _, r := range reports {
		if r.judged {
			judged++
		}
	}
	return checkBaseline(textBaseline{
		file:    *baselineFile,
		got:     sb.String(),
		update:  *update,
		name:    "hosts",
		matches: fmt.Sprintf("%d justfiles, Makefiles and Dockerfiles, of which make or BuildKit judged %d, match", len(reports), judged),
		stale:   "the analysis of the corpus justfiles, Makefiles and Dockerfiles no longer matches",
		rewrite: "just corpus-baseline",
	})
}

type textBaseline struct {
	file, got, name, matches, stale, rewrite string
	update                                   bool
}

func checkBaseline(b textBaseline) error {
	if b.update {
		return atomicfile.Write(b.file, []byte(b.got))
	}
	raw, err := os.ReadFile(b.file)
	if err != nil {
		return fmt.Errorf("reading the %s baseline: %w", b.name, err)
	}
	if string(raw) == b.got {
		fmt.Printf("%s %s\n", b.matches, b.file)
		return nil
	}
	for _, line := range diffLines(string(raw), b.got) {
		fmt.Println(line)
	}
	return fmt.Errorf("%s %s; fix the change, or run `%s` and review the diff", b.stale, b.file, b.rewrite)
}

func diffLines(want, got string) []string {
	wanted := strings.Split(strings.TrimSuffix(want, "\n"), "\n")
	have := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	inWanted, inHave := lineSet(wanted), lineSet(have)
	var out []string
	for _, line := range wanted {
		if !inHave[line] {
			out = append(out, "- "+line)
		}
	}
	for _, line := range have {
		if !inWanted[line] {
			out = append(out, "+ "+line)
		}
	}
	return out
}

func lineSet(lines []string) map[string]bool {
	out := make(map[string]bool, len(lines))
	for _, line := range lines {
		out[line] = true
	}
	return out
}

func hadolintConfig(configs *hadolint.Resolver, f corpus.HostFile) (hadolint.Config, error) {
	if f.Language != host.Docker {
		return hadolint.Config{}, nil
	}
	cfg, _, err := configs.Nearest(filepath.Dir(f.File))
	if err != nil {
		return hadolint.Config{}, fmt.Errorf("reading the Hadolint configuration of %s: %w", f.Path, err)
	}
	return cfg, nil
}

func hadolintDisagreements(ctx context.Context, f corpus.HostFile, cfg hadolint.Config, df *dockerfile.File, findings []finding.Finding) []string {
	found, err := oracle.Hadolint(ctx, f.File, cfg.Path, isolatedEnv())
	if err != nil {
		return []string{"Hadolint fails: " + strings.ReplaceAll(err.Error(), f.File, f.Path)}
	}
	reported := make([]hadolint.Reported, len(found))
	for i, r := range found {
		reported[i] = hadolint.Reported{Code: r.Code, Line: r.Line}
	}
	var out []string
	for _, problem := range hadolint.Disagreements(df, reported, findings) {
		out = append(out, "Hadolint disagrees: "+problem)
	}
	return out
}

func analyseHosts(ctx context.Context, files []corpus.HostFile) ([]hostReport, error) {
	configs := hadolint.NewResolver(regularfile.ReadConfig, time.Now, time.Hour, nil, gitrepo.Environment{})
	hosts := newCorpusHosts(files)
	var out []hostReport
	for _, f := range files {
		file, err := hosts.load(f)
		if err != nil {
			return nil, err
		}
		start := time.Now()
		g, err := hosts.group(ctx, f, file)
		if err != nil {
			return nil, err
		}
		findings := g.Findings()
		dockerConfig, err := hadolintConfig(configs, f)
		if err != nil {
			return nil, err
		}
		docker, isDocker := hostnav.HadolintOf(file, dockerConfig)
		findings = docker.Host(slices.Concat(findings, docker.Findings()))
		r := hostReport{path: f.Path, elapsed: time.Since(start)}
		text := file.Doc.Source().Text()
		var errorLines, readLines []int
		for _, observation := range sortedFindings(findings) {
			line, column := lineColumn(text, observation.Span.Start)
			r.lines = append(r.lines, fmt.Sprintf("%d:%d %s", line, column, observation.Code))
			if observation.Severity == finding.SeverityError {
				errorLines = append(errorLines, line)
			}
			if slices.Contains(makeReadCodes, observation.Code) {
				readLines = append(readLines, line)
			}
		}
		lines, _ := lineColumn(text, len(text))
		switch {
		case f.Language == host.Just:
			if problem, disagrees := oracle.Disagreement(oracle.Just(ctx, f.File, filepath.Dir(f.File), isolatedEnv()), lines, errorLines); disagrees {
				r.lines = append(r.lines, "just disagrees: "+problem)
			}
		case f.Language == host.Docker:
			report, err := oracle.Dockerfile(ctx, f.File, isolatedEnv())
			if err != nil {
				return nil, err
			}
			r.judged = true
			if problem, disagrees := oracle.Disagreement(report.Verdict(), lines, errorLines); disagrees {
				r.lines = append(r.lines, "BuildKit disagrees: "+problem)
			}
			var reported []dockerfile.BuildKitCheck
			for _, c := range report.Checks() {
				reported = append(reported, dockerfile.BuildKitCheck{Rule: c.Rule, Line: c.Line})
			}
			for _, problem := range dockerfile.Parse(text).CheckDisagreements(reported, findings) {
				r.lines = append(r.lines, "BuildKit disagrees: "+problem)
			}
			if df, ok := file.Native.Dockerfile(); ok && isDocker {
				r.lines = append(r.lines, hadolintDisagreements(ctx, f, dockerConfig, df, findings)...)
			}
		case f.Language == host.Make && host.Make.EntryPoint(f.File):
			verdict := oracle.Make(ctx, f.File, f.Root, text, isolatedEnv())
			r.judged = !verdict.Inconclusive
			if problem, disagrees := oracle.Disagreement(verdict, lines, readLines); disagrees {
				r.lines = append(r.lines, "make disagrees: "+problem)
			}
		}
		out = append(out, r)
	}
	return out, nil
}

type corpusHosts struct {
	files  []corpus.HostFile
	byRoot map[string]*workspace.Workspace
	graphs map[string]*hostnav.Graph
}

func newCorpusHosts(files []corpus.HostFile) *corpusHosts {
	return &corpusHosts{files: files, byRoot: map[string]*workspace.Workspace{}, graphs: map[string]*hostnav.Graph{}}
}

func (c *corpusHosts) workspace(root string) *workspace.Workspace {
	ws, ok := c.byRoot[root]
	if !ok {
		ws = workspace.New(func(string) (*workspace.File, bool) { return nil, false }, workspace.Detect, gitrepo.Environment{})
		ws.SetRoots([]string{root})
		c.byRoot[root] = ws
	}
	return ws
}

func (c *corpusHosts) load(f corpus.HostFile) (*workspace.File, error) {
	file, err := c.workspace(f.Root).LoadAs(f.File, f.Language)
	if err != nil {
		return nil, fmt.Errorf("loading %s: %w", f.Path, err)
	}
	return file, nil
}

func (c *corpusHosts) group(ctx context.Context, f corpus.HostFile, file *workspace.File) (*hostnav.Group, error) {
	h, ok := hostnav.Of(file)
	if !ok {
		return nil, fmt.Errorf("%s has no native analysis", f.Path)
	}
	ws := c.workspace(f.Root)
	env := hostnav.Env{Loader: ws}
	key := f.Root + "\x00" + f.Language.String()
	env.Graph = func(ctx context.Context) (*hostnav.Graph, error) {
		if g, ok := c.graphs[key]; ok {
			return g, nil
		}
		g, err := hostnav.NewGraph(ctx, f.Language, sameLanguage(ws, c.files, f), env)
		c.graphs[key] = g
		return g, err
	}
	g, err := hostnav.Build(ctx, h, env)
	if err != nil {
		return nil, fmt.Errorf("analysing %s: %w", f.Path, err)
	}
	return g, nil
}

func sameLanguage(ws *workspace.Workspace, files []corpus.HostFile, self corpus.HostFile) func(context.Context) ([]*workspace.File, error) {
	return func(context.Context) ([]*workspace.File, error) {
		var out []*workspace.File
		for _, f := range files {
			if f.Root != self.Root || f.Language != self.Language {
				continue
			}
			file, err := ws.LoadAs(f.File, f.Language)
			if err != nil {
				return nil, fmt.Errorf("loading %s: %w", f.Path, err)
			}
			out = append(out, file)
		}
		return out, nil
	}
}

func sortedFindings(findings []finding.Finding) []finding.Finding {
	out := slices.Clone(findings)
	slices.SortStableFunc(out, func(a, b finding.Finding) int {
		return cmp.Or(cmp.Compare(a.Span.Start, b.Span.Start), cmp.Compare(a.Code, b.Code))
	})
	return out
}

func lineColumn(text string, offset int) (int, int) {
	return strings.Count(text[:offset], "\n") + 1, offset - (strings.LastIndexByte(text[:offset], char.Newline) + 1) + 1
}
