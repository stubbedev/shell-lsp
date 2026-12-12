package lint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/dialect"
	"github.com/stubbedev/shell-lsp/internal/parser"
	"github.com/stubbedev/shell-lsp/internal/referencetest"
	"github.com/stubbedev/shell-lsp/internal/shellcheckoracle"
	"github.com/stubbedev/shell-lsp/internal/textline"
)

const (
	allFixtures      = "*/*.fixture"
	caseHeader       = "### "
	markBoth         = ">>> "
	markOursOnly     = ">>+ "
	markTheirsOnly   = ">>- "
	markMasterMisses = ">^+ "
	markMasterOnly   = ">^- "
	noFindings       = "none"
	reasonSep        = " -- "
	oracleTimeout    = 20 * time.Second
)

var (
	update  = flag.Bool("update", false, "label unlabeled fixture cases with shellcheck's findings and rewrite docs/checks.md and docs/divergences.md")
	fixture = flag.String("fixture", allFixtures, "glob, relative to testdata/fixtures, of the fixture files to load")
	master  = flag.Bool("master", false, "check the fixtures against ShellCheck master instead of the pinned ShellCheck: "+markMasterMisses+"and "+markMasterOnly+"marks apply, and "+markOursOnly+"and "+markTheirsOnly+"labels citing an unreleased upstream change count as master's behaviour")

	fixtureMarks       = []string{markBoth, markOursOnly, markTheirsOnly, markMasterMisses, markMasterOnly}
	unreleasedUpstream = regexp.MustCompile(`koalaman/shellcheck#[0-9]+, unreleased after `)
)

type side uint8

const (
	sideOurs side = 1 << iota
	sidePinned
	sideMaster
)

func markReporters(mark, reason string) side {
	cited := unreleasedUpstream.MatchString(reason)
	switch mark {
	case markBoth:
		return sideOurs | sidePinned | sideMaster
	case markOursOnly:
		if cited {
			return sideOurs | sideMaster
		}
		return sideOurs
	case markTheirsOnly:
		if cited {
			return sidePinned
		}
		return sidePinned | sideMaster
	case markMasterMisses:
		return sideOurs | sidePinned
	case markMasterOnly:
		return sideMaster
	}
	panic("unknown fixture mark " + strconv.Quote(mark))
}

type expectation struct {
	finding   string
	reporters side
	reason    string
}

type fixtureCase struct {
	file     string
	line     int
	name     string
	script   string
	expected []expectation
	labeled  bool
	end      int
}

func (c fixtureCase) id() string {
	return fmt.Sprintf("%s:%d %s", filepath.Base(c.file), c.line, c.name)
}

func (c fixtureCase) want(by side) []string {
	var out []string
	for _, e := range c.expected {
		if e.reporters&by != 0 {
			out = append(out, e.finding)
		}
	}
	slices.Sort(out)
	return out
}

func loadFixtures(t *testing.T) []fixtureCase {
	t.Helper()
	return loadFixtureGlob(t, *fixture)
}

func loadFixtureGlob(t *testing.T, glob string) []fixtureCase {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "fixtures", glob))
	if err != nil {
		t.Fatal(err)
	}
	var out []fixtureCase
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		cases, err := parseFixtures(path, string(raw))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, cases...)
	}
	return out
}

func parseFixtures(path, raw string) ([]fixtureCase, error) {
	var out []fixtureCase
	var current *fixtureCase
	var script []string
	flush := func() {
		if current == nil {
			return
		}
		for len(script) > 0 && strings.TrimSpace(script[len(script)-1]) == "" {
			script = script[:len(script)-1]
		}
		current.script = strings.Join(script, "\n") + "\n"
		current.end = current.line + len(script)
		out = append(out, *current)
		current, script = nil, nil
	}
	for i, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, caseHeader):
			flush()
			current = &fixtureCase{file: path, line: i + 1, name: strings.TrimPrefix(line, caseHeader)}
		case current == nil:
			if strings.TrimSpace(line) != "" {
				return nil, fmt.Errorf("%s:%d: text before the first %q header", path, i+1, caseHeader)
			}
		case slices.ContainsFunc(fixtureMarks, func(mark string) bool { return strings.HasPrefix(line, mark) }):
			for len(script) > 0 && strings.TrimSpace(script[len(script)-1]) == "" {
				script = script[:len(script)-1]
			}
			mark, body := line[:len(markBoth)], line[len(markBoth):]
			current.labeled = true
			finding, reason, _ := strings.Cut(body, reasonSep)
			finding = strings.TrimSpace(finding)
			switch {
			case mark == markBoth && reason != "":
				return nil, fmt.Errorf("%s:%d: an agreement takes no reason after %q", path, i+1, reasonSep)
			case mark == markBoth && finding == noFindings:
				continue
			case mark != markBoth && reason == "":
				return nil, fmt.Errorf("%s:%d: a divergence needs a reason after %q", path, i+1, reasonSep)
			case finding == noFindings:
				return nil, fmt.Errorf("%s:%d: %q needs a finding, not %q", path, i+1, mark, noFindings)
			}
			current.expected = append(current.expected, expectation{finding: finding, reporters: markReporters(mark, reason), reason: reason})
		default:
			if current.labeled {
				if strings.TrimSpace(line) == "" {
					continue
				}
				return nil, fmt.Errorf("%s:%d: script text after expectations in case %q", path, i+1, current.name)
			}
			script = append(script, line)
		}
	}
	flush()
	return out, nil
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
		n, err := ParseCode(code)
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
		if !c.labeled {
			t.Errorf("%s: unlabeled; run go test ./internal/lint -run Shellcheck -update", c.id())
			continue
		}
		got := implemented(ours(c.script))
		want := implemented(c.want(sideOurs))
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n%s\ngot  %v\nwant %v", c.id(), c.script, got, want)
		}
	}
}

func TestFixturesAgreeWithShellcheck(t *testing.T) {
	if testing.Short() {
		t.Skip("runs shellcheck for every fixture")
	}
	oracle := sidePinned
	if *master {
		if *update {
			t.Fatal("-update labels cases with the pinned ShellCheck, so it cannot run with -master")
		}
		oracle = sideMaster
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
			results[i], errs[i] = theirs(t.Context(), c.script)
		})
	}
	wg.Wait()
	labels := map[string][]int{}
	for i, c := range cases {
		if errs[i] != nil {
			t.Errorf("%s: %v", c.id(), errs[i])
			continue
		}
		if !c.labeled {
			labels[c.file] = append(labels[c.file], i)
			continue
		}
		if want := c.want(oracle); !slices.Equal(results[i], want) {
			t.Errorf("%s:\n%s\nshellcheck %v\nfixture    %v", c.id(), c.script, results[i], want)
		}
	}
	if len(labels) == 0 {
		return
	}
	if !*update {
		t.Errorf("%d fixture files have unlabeled cases; rerun with -update", len(labels))
		return
	}
	for file, indexes := range labels {
		if err := label(file, cases, results, indexes); err != nil {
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

func label(file string, cases []fixtureCase, results [][]string, indexes []int) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	insertAfter := map[int][]string{}
	for _, i := range indexes {
		c := cases[i]
		labels := []string{markBoth + noFindings}
		if len(results[i]) > 0 {
			labels = labels[:0]
			for _, f := range results[i] {
				labels = append(labels, markBoth+f)
			}
		}
		insertAfter[c.end] = labels
	}
	var out strings.Builder
	for i, line := range lines {
		out.WriteString(line)
		out.WriteByte('\n')
		for _, l := range insertAfter[i+1] {
			out.WriteString(l)
			out.WriteByte('\n')
		}
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(out.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

func TestFixtureMarksSayWhoReports(t *testing.T) {
	t.Parallel()

	cases, err := parseFixtures("marks.fixture", `### every mark
x=1
>>> SC1000 1:1
>>+ SC1001 1:1 -- ours alone
>>+ SC1002 1:1 -- master too (koalaman/shellcheck#1, unreleased after 0.1.0)
>>- SC1003 1:1 -- both releases
>>- SC1004 1:1 -- the release alone (koalaman/shellcheck#1, unreleased after 0.1.0)
>^+ SC1005 1:1 -- not master
>^- SC1006 1:1 -- master alone
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		by   side
		want []string
	}{
		{sideOurs, []string{"SC1000 1:1", "SC1001 1:1", "SC1002 1:1", "SC1005 1:1"}},
		{sidePinned, []string{"SC1000 1:1", "SC1003 1:1", "SC1004 1:1", "SC1005 1:1"}},
		{sideMaster, []string{"SC1000 1:1", "SC1002 1:1", "SC1003 1:1", "SC1006 1:1"}},
	} {
		if got := cases[0].want(tt.by); !slices.Equal(got, tt.want) {
			t.Errorf("want(%d) = %v, want %v", tt.by, got, tt.want)
		}
	}
}

func TestFixtureLabelsRejectMisplacedReasons(t *testing.T) {
	t.Parallel()

	for _, label := range []string{">>> SC1000 1:1 -- agreed", ">>+ SC1000 1:1", ">^- SC1000 1:1", ">^+ none -- nothing"} {
		if _, err := parseFixtures("bad.fixture", "### case\nx=1\n"+label+"\n"); err == nil {
			t.Errorf("parseFixtures accepted %q", label)
		}
	}
}
