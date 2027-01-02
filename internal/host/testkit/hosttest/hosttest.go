package hosttest

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/testkit/oracle"
	"github.com/stubbedev/shell-lsp/internal/testkit/referencetest"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Case struct {
	Name string
	Text string
}

const (
	sectionOpen  = "-- "
	sectionClose = " --"
)

func Sections(t testing.TB, path string) []Case {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the path is a fixture file the test names
	if err != nil {
		t.Fatal(err)
	}
	var out []Case
	for line := range strings.SplitAfterSeq(string(raw), "\n") {
		trimmed := strings.TrimSuffix(line, "\n")
		if name, ok := strings.CutPrefix(trimmed, sectionOpen); ok && strings.HasSuffix(name, sectionClose) {
			out = append(out, Case{Name: strings.TrimSuffix(name, sectionClose)})
			continue
		}
		if len(out) == 0 {
			if strings.TrimSpace(line) != "" {
				t.Fatalf("%s: text before the first %q section", path, sectionOpen)
			}
			continue
		}
		out[len(out)-1].Text += line
	}
	seen := map[string]bool{}
	for _, c := range out {
		if seen[c.Name] {
			t.Fatalf("%s: section %q appears twice", path, c.Name)
		}
		seen[c.Name] = true
	}
	return out
}

func position(text string, offset int) (int, int) {
	line := strings.Count(text[:offset], "\n") + 1
	return line, offset - (strings.LastIndexByte(text[:offset], char.Newline) + 1) + 1
}

func Describe(text string, findings []finding.Finding) []string {
	sorted := slices.Clone(findings)
	slices.SortStableFunc(sorted, func(a, b finding.Finding) int {
		return cmp.Or(cmp.Compare(a.Span.Start, b.Span.Start), cmp.Compare(a.Code, b.Code))
	})
	out := make([]string, len(sorted))
	for i, f := range sorted {
		line, column := position(text, f.Span.Start)
		out[i] = fmt.Sprintf("%d:%d %s %s %s", line, column, f.Code, f.Severity, f.Message)
	}
	return out
}

type Oracle func(t *testing.T, text string) oracle.Verdict

type Analyze func(text string) []finding.Finding

type golden struct {
	verdict  oracle.Verdict
	findings []string
}

type Reports func(text string, v oracle.Verdict, findings []finding.Finding) []finding.Finding

func AsFound(_ string, _ oracle.Verdict, findings []finding.Finding) []finding.Finding {
	return findings
}

func Check(t *testing.T, path string, analyze Analyze, tool Oracle, reports Reports, update bool) {
	t.Helper()
	cases := Sections(t, path)
	goldenPath := strings.TrimSuffix(path, ".txt") + ".golden"
	recorded := map[string]golden{}
	if update {
		var sb strings.Builder
		for _, c := range cases {
			v := tool(t, c.Text)
			fmt.Fprintf(&sb, "%s%s%s\n%s\n", sectionOpen, c.Name, sectionClose, v)
			for _, line := range Describe(c.Text, analyze(c.Text)) {
				sb.WriteString(line + "\n")
			}
		}
		if err := os.WriteFile(goldenPath, []byte(sb.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range Sections(t, goldenPath) {
		lines := strings.Split(strings.TrimSuffix(g.Text, "\n"), "\n")
		v, ok := oracle.Parse(lines[0])
		if !ok {
			t.Fatalf("%s: section %q starts with %q, not a verdict", goldenPath, g.Name, lines[0])
		}
		var findings []string
		if len(lines) > 1 {
			findings = lines[1:]
		}
		recorded[g.Name] = golden{verdict: v, findings: findings}
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			want, ok := recorded[c.Name]
			if !ok {
				t.Fatalf("%s has no section %q; record it with -update", goldenPath, c.Name)
			}
			findings := analyze(c.Text)
			got := Describe(c.Text, findings)
			if !slices.Equal(got, want.findings) {
				t.Errorf("findings\n got %q\nwant %q", got, want.findings)
			}
			Agree(t, c.Text, want.verdict, reports(c.Text, want.verdict, findings))
		})
	}
}

func Agree(t *testing.T, text string, v oracle.Verdict, findings []finding.Finding) {
	t.Helper()
	var errorLines []int
	for _, f := range findings {
		if f.Severity == finding.SeverityError {
			line, _ := position(text, f.Span.Start)
			errorLines = append(errorLines, line)
		}
	}
	last, _ := position(text, len(text))
	if problem, ok := oracle.Disagreement(v, last, errorLines); ok {
		t.Errorf("%s: %q: %q", problem, text, Describe(text, findings))
	}
}

const (
	MakeVersion     = "GNU Make 4.4.1"
	HadolintVersion = "Haskell Dockerfile Linter 2.14.0"
)

const dockerfileOracle = "dockerfile-oracle"

var buildkitRequirement = regexp.MustCompile(`(?m)^\s*github\.com/moby/buildkit v(\S+)`)

func dockerfileVersion(tb testing.TB) string {
	tb.Helper()
	module := filepath.Join("tools", dockerfileOracle, "go.mod")
	dir, err := os.Getwd()
	if err != nil {
		tb.Fatal(err)
	}
	for {
		raw, err := os.ReadFile(filepath.Join(dir, module)) //nolint:gosec // G304: the path is a file of this repository
		if err == nil {
			required := buildkitRequirement.FindSubmatch(raw)
			if required == nil {
				tb.Fatalf("%s in %s requires no BuildKit", module, dir)
			}
			return dockerfileOracle + " " + string(required[1])
		}
		parent := filepath.Dir(dir)
		if !errors.Is(err, fs.ErrNotExist) || parent == dir {
			tb.Fatalf("finding the BuildKit version the oracle is built with: %v", err)
		}
		dir = parent
	}
}

func RequireDockerfileOracle(t *testing.T) {
	t.Helper()
	RequireTool(t, dockerfileOracle, dockerfileVersion(t))
}

func LiveDockerfileOracle(tb testing.TB) {
	tb.Helper()
	LiveTool(tb, dockerfileOracle, dockerfileVersion(tb))
}

func RequireTool(t *testing.T, name, want string) {
	t.Helper()
	got, err := toolVersion(t, name)
	if err != nil {
		t.Fatalf("-update needs %s on PATH as the reference oracle: %v", name, err)
	}
	if got != want {
		t.Fatalf("the golden files are recorded with %s, but %s is installed; run -update from the nix dev shell", want, got)
	}
}

func LiveTool(tb testing.TB, name, want string) {
	tb.Helper()
	got, err := toolVersion(tb, name)
	if err != nil {
		referencetest.Unavailable(tb, fmt.Sprintf("comparing with the live reference needs %s on PATH: %v", name, err))
	}
	if got != want {
		referencetest.Unavailable(tb, fmt.Sprintf("comparing with the live reference needs %s, but %s is installed", want, got))
	}
}

func toolVersion(tb testing.TB, name string) (string, error) {
	tb.Helper()
	out, err := exec.CommandContext(tb.Context(), name, "--version").Output()
	if err != nil {
		return "", err
	}
	version, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return version, nil
}

func Findings(ix *model.Index, checks model.Checks, builtins model.Builtins) []finding.Finding {
	m := &model.Module{Files: []*model.Index{ix}, Complete: len(ix.Includes) == 0, Builtins: builtins}
	return append(slices.Clone(ix.Findings), m.Findings(0, checks, m.Usage())...)
}

func Bounded(t *testing.T, text string, ix *model.Index) {
	t.Helper()
	within := func(what string, s textspan.Span) {
		if s.Start < 0 || s.Start > s.End || s.End > len(text) {
			t.Fatalf("%s span %v lies outside the %d bytes of %q", what, s, len(text), text)
		}
	}
	for _, s := range ix.Symbols {
		within("symbol "+s.Name, s.Span)
		within("symbol selection "+s.Name, s.Selection)
		if s.Selection.Start < s.Span.Start || s.Selection.End > s.Span.End {
			t.Fatalf("symbol %s selects %v outside its span %v in %q", s.Name, s.Selection, s.Span, text)
		}
		if s.Parent != model.NoParent && (s.Parent < 0 || s.Parent >= len(ix.Symbols)) {
			t.Fatalf("symbol %s has parent %d of %d symbols in %q", s.Name, s.Parent, len(ix.Symbols), text)
		}
	}
	for _, r := range ix.Refs {
		within("reference "+r.Name, r.Span)
	}
	for _, inc := range ix.Includes {
		within("include "+inc.Path, inc.Span)
	}
	for i, sh := range ix.Shells {
		within("shell", sh.Span)
		if i > 0 && ix.Shells[i-1].Span.End > sh.Span.Start {
			t.Fatalf("shell regions %v and %v overlap or are out of order in %q", ix.Shells[i-1].Span, sh.Span, text)
		}
	}
	for _, f := range ix.Folds {
		within("fold", f.Span)
	}
	for _, tok := range ix.Tokens {
		within("token", tok.Span)
	}
	for _, r := range ix.Runnables {
		within("runnable "+r.Name, r.Span)
	}
	for _, f := range ix.Findings {
		within("finding "+f.Code.String(), f.Span)
	}
}

func JustVerdict(t *testing.T, text string) oracle.Verdict {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "justfile")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return oracle.Just(t.Context(), path, dir, os.Environ())
}

const unrunnablePath = "/nonexistent/shell-lsp-fuzz"

var stoppedBeforeRecipes = []string{"*** No rule to make target", unrunnablePath + ": No such file or directory"}

var (
	databaseTarget = regexp.MustCompile(`^([^#\s][^:=]*?):(?:[^=]|$)`)
	specialTarget  = regexp.MustCompile(`^\.[A-Z_]+$`)
)

func makeTargets(t *testing.T, dir string, vars []string) []string {
	t.Helper()
	cmd := oracle.BoundedMake(t.Context(), append([]string{"-pqr", "--no-print-directory", "-f", "Makefile"}, vars...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	out, _ := cmd.Output()
	var targets []string
	files, notTarget := false, false
	for line := range strings.SplitSeq(string(out), "\n") {
		switch {
		case line == "# Files":
			files = true
		case strings.HasPrefix(line, "# ") && strings.HasSuffix(line, "database") || line == "# VPATH Search Paths":
			files = false
		case line == "# Not a target:":
			notTarget = true
			continue
		case files && !notTarget:
			if m := databaseTarget.FindStringSubmatch(line); m != nil && m[1] != "Makefile" && !specialTarget.MatchString(m[1]) && !strings.Contains(m[1], "=") {
				targets = append(targets, m[1])
			}
		}
		notTarget = false
	}
	slices.Sort(targets)
	return slices.Compact(targets)
}

func MakeVerdict(t *testing.T, text string) oracle.Verdict {
	t.Helper()
	return makeVerdict(t, text)
}

const unrunnableShell = "SHELL=" + unrunnablePath

var shellReach = []string{"shell", "SHELL", "!=", "eval", "call", "override", "file", "load", "guile", "include", "MAKE"}

func MakeIsolated(text string) bool {
	return !slices.ContainsFunc(shellReach, func(word string) bool { return strings.Contains(text, word) })
}

func IsolatedMakeVerdict(t *testing.T, text string) oracle.Verdict {
	t.Helper()
	if !MakeIsolated(text) {
		t.Fatalf("make could run a command from %q", text)
	}
	return makeVerdict(t, text, unrunnableShell)
}

var (
	databaseLine     = regexp.MustCompile(`, line \d+\)`)
	databaseLocation = regexp.MustCompile(`Makefile:\d+:`)
)

func MakeDatabase(t *testing.T, dir, text string) string {
	t.Helper()
	if !MakeIsolated(text) {
		t.Fatalf("make could run a command from %q", text)
	}
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := oracle.BoundedMake(t.Context(), "-pqrR", "--no-print-directory", "-f", "Makefile", unrunnableShell)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	out, _ := cmd.CombinedOutput()
	var sb strings.Builder
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(line, "# strcache") {
			break
		}
		if strings.HasPrefix(line, "# Make data base") || strings.HasPrefix(line, "# Load=") || strings.HasSuffix(line, "hash-table stats:") || strings.Contains(line, "Last modified") {
			continue
		}
		line = databaseLocation.ReplaceAllString(databaseLine.ReplaceAllString(line, ")"), "Makefile:")
		sb.WriteString(line + "\n")
	}
	return sb.String()
}

func makeVerdict(t *testing.T, text string, vars ...string) oracle.Verdict {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	targets := makeTargets(t, dir, vars)
	if len(targets) == 0 {
		return makeGoalVerdict(t, dir, slices.Concat(vars, []string{"--"}))
	}
	for _, target := range targets {
		if v := makeGoalVerdict(t, dir, slices.Concat(vars, []string{"--", target})); !v.Accepted {
			return v
		}
	}
	return oracle.Verdict{Accepted: true}
}

func makeGoalVerdict(t *testing.T, dir string, goals []string) oracle.Verdict {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), oracle.MakeTimeout)
	defer cancel()
	cmd := oracle.BoundedMake(ctx, append([]string{"--dry-run", "--no-builtin-rules", "--no-print-directory", "-f", "Makefile"}, goals...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return oracle.Verdict{Accepted: true}
	}
	out := stderr.String()
	if oracle.Exhausted(ctx, out, err) {
		return oracle.Verdict{Inconclusive: true, Message: fmt.Sprintf("make ran out of its %d MiB or %s: %v", oracle.MakeMemoryKiB>>10, oracle.MakeTimeout, err)}
	}
	if v, ok := oracle.MakeFailure(out, "Makefile"); ok {
		return v
	}
	if strings.Contains(out, "*** No targets.") {
		return oracle.Verdict{Accepted: true}
	}
	for _, o := range stoppedBeforeRecipes {
		if strings.Contains(out, o) {
			return oracle.Verdict{Inconclusive: true, Message: "make stopped before it expanded every recipe: " + o}
		}
	}
	message, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	return oracle.Verdict{Message: message}
}
