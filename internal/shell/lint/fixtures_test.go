package lint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckoracle"
	"github.com/stubbedev/shell-lsp/internal/testkit/fixturelabel"
	"github.com/stubbedev/shell-lsp/internal/testkit/referencetest"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

const (
	allFixtures   = "*/*.fixture"
	oracleTimeout = 20 * time.Second
)

var (
	update  = flag.Bool("update", false, "label unlabeled fixture cases with shellcheck's findings and rewrite docs/checks.md and docs/divergences.md")
	fixture = flag.String("fixture", allFixtures, "glob, relative to testdata/fixtures, of the fixture files to load")
	master  = flag.Bool("master", false, "check the fixtures against ShellCheck master instead of the pinned ShellCheck: "+fixturelabel.MasterMisses+"and "+fixturelabel.MasterOnly+"marks apply, and "+fixturelabel.OursOnly+"and "+fixturelabel.TheirsOnly+"labels citing an unreleased upstream change count as master's behaviour")
)

func loadFixtures(t *testing.T) []fixturelabel.Case {
	t.Helper()
	return loadFixtureGlob(t, *fixture)
}

func loadFixtureGlob(t *testing.T, glob string) []fixturelabel.Case {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "fixtures", glob))
	if err != nil {
		t.Fatal(err)
	}
	var out []fixturelabel.Case
	for _, path := range paths {
		cases, err := fixturelabel.ShellCheck.ParseFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, cases...)
	}
	return out
}

func fixtureDialect(script string) (dialect.Dialect, DialectSource) {
	d := dialect.Detect(nil, dialect.Input{URI: "file:///fixture", Text: script})
	if _, fromShebang := dialect.FromShebang(script); fromShebang {
		return d, DialectDetected
	}
	if strings.Contains(script, "shell=") {
		return d, DialectGuessed
	}
	return d, DialectForced
}

func position(text string, offset int) string {
	line := strings.Count(text[:offset], "\n") + 1
	start := textline.Start(text, offset)
	return fmt.Sprintf("%d:%d", line, utf8.RuneCountInString(text[start:offset])+1)
}

func ours(script string) []string {
	d, source := fixtureDialect(script)
	tree := parser.Parse(script, d)
	var out []string
	for _, f := range Check(tree, nil, Options{DialectSource: source}) {
		out = append(out, f.Code.String()+" "+position(script, f.Span.Start))
	}
	slices.Sort(out)
	return out
}

func implemented(findings []string) []string {
	var out []string
	for _, f := range findings {
		code, _, _ := strings.Cut(f, " ")
		n, err := finding.ParseCode(code)
		if err != nil {
			continue
		}
		if _, ok := catalog[n]; ok {
			out = append(out, f)
		}
	}
	return out
}

func TestFixtures(t *testing.T) {
	t.Parallel()

	for _, c := range loadFixtures(t) {
		if !c.Labeled {
			t.Errorf("%s: unlabeled; run go test ./internal/shell/lint -run Shellcheck -update", c.ID())
			continue
		}
		got := implemented(ours(c.Script))
		want := implemented(c.Want(fixturelabel.Ours))
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n%s\ngot  %v\nwant %v", c.ID(), c.Script, got, want)
		}
	}
}

func TestFixturesAgreeWithShellcheck(t *testing.T) {
	if testing.Short() {
		t.Skip("runs shellcheck for every fixture")
	}
	oracle := fixturelabel.Pinned
	if *master {
		if *update {
			t.Fatal("-update labels cases with the pinned ShellCheck, so it cannot run with -master")
		}
		oracle = fixturelabel.Master
	}
	if _, err := shellcheckoracle.Require(t.Context()); err != nil {
		referencetest.Unavailable(t, "the fixtures are labeled with the pinned ShellCheck: "+err.Error())
	}
	cases := loadFixtures(t)
	results := make([][]string, len(cases))
	errs := make([]error, len(cases))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for i, c := range cases {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i], errs[i] = theirs(t.Context(), c.Script)
		})
	}
	wg.Wait()
	labels := map[string][]fixturelabel.Labels{}
	for i, c := range cases {
		if errs[i] != nil {
			t.Errorf("%s: %v", c.ID(), errs[i])
			continue
		}
		if !c.Labeled {
			labels[c.File] = append(labels[c.File], fixturelabel.Labels{Case: c, Lines: shellcheckLabels(results[i])})
			continue
		}
		if want := c.Want(oracle); !slices.Equal(results[i], want) {
			t.Errorf("%s:\n%s\nshellcheck %v\nfixture    %v", c.ID(), c.Script, results[i], want)
		}
	}
	if len(labels) == 0 {
		return
	}
	if !*update {
		t.Errorf("%d fixture files have unlabeled cases; rerun with -update", len(labels))
		return
	}
	for file, l := range labels {
		if err := fixturelabel.Label(file, l); err != nil {
			t.Fatal(err)
		}
	}
}

func theirs(ctx context.Context, script string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, oracleTimeout)
	defer cancel()
	args := []string{"--format=json1", "--norc"}
	if _, source := fixtureDialect(script); source == DialectForced {
		args = append(args, "--shell=bash")
	}
	cmd := exec.CommandContext(ctx, "shellcheck", append(args, "-")...)
	cmd.Stdin = strings.NewReader(script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != 1 {
			return nil, fmt.Errorf("running shellcheck: %w: %s", err, stderr.String())
		}
	}
	var parsed struct {
		Comments []struct {
			Code   int `json:"code"`
			Line   int `json:"line"`
			Column int `json:"column"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		return nil, fmt.Errorf("decoding shellcheck output %q: %w", stdout.String(), err)
	}
	out := make([]string, 0, len(parsed.Comments))
	for _, c := range parsed.Comments {
		out = append(out, "SC"+strconv.Itoa(c.Code)+" "+strconv.Itoa(c.Line)+":"+strconv.Itoa(c.Column))
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func shellcheckLabels(findings []string) []string {
	if len(findings) == 0 {
		return []string{fixturelabel.Both + fixturelabel.None}
	}
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, fixturelabel.Both+f)
	}
	return out
}
