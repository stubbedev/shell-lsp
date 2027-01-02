package hostnav

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host/dockerfile/hadolint"
	"github.com/stubbedev/shell-lsp/internal/host/testkit/hosttest"
	"github.com/stubbedev/shell-lsp/internal/host/testkit/oracle"
	"github.com/stubbedev/shell-lsp/internal/testkit/fixturelabel"
)

const hadolintConfigs = ".hadolint.yaml"

func parseHadolintFixtures(t *testing.T, path string) []fixturelabel.Case {
	t.Helper()
	cases, err := fixturelabel.Hadolint.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

func hadolintFixtureFiles(t testing.TB) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "hadolint", "*.fixture"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no Hadolint fixtures: %v", err)
	}
	return paths
}

func fixtureConfig(t *testing.T, fixture string) (hadolint.Config, string) {
	t.Helper()
	path := strings.TrimSuffix(fixture, ".fixture") + hadolintConfigs
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return hadolint.Config{}, ""
	}
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := hadolint.ParseConfig(abs, string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return cfg, abs
}

func ourHadolintFindings(t *testing.T, text string, cfg hadolint.Config) []string {
	t.Helper()
	dir := writeTree(t, map[string]string{"Dockerfile": text})
	g := groupFor(t, newWorkspace(), filepath.Join(dir, "Dockerfile"), nil)
	docker, ok := HadolintOf(g.Self, cfg)
	if !ok {
		t.Fatal("the fixture is not read as a Dockerfile")
	}
	df, _ := g.Self.Native.Dockerfile()
	return hadolint.Keys(df, docker.Host(slices.Concat(g.Findings(), docker.Findings())))
}

func theirHadolintFindings(t *testing.T, text, config string) []string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CONFIG_HOME=" + filepath.Join(dir, "config")}
	found, err := oracle.Hadolint(t.Context(), path, config, env)
	if err != nil {
		t.Fatal(err)
	}
	reported := make([]hadolint.Reported, len(found))
	for i, f := range found {
		reported[i] = hadolint.Reported{Code: f.Code, Line: f.Line}
	}
	return hadolint.ReportedKeys(reported)
}

func TestHadolintFixtures(t *testing.T) {
	t.Parallel()

	if *update {
		hosttest.RequireTool(t, "hadolint", hosttest.HadolintVersion)
		for _, path := range hadolintFixtureFiles(t) {
			labelHadolintFixtures(t, path)
		}
	}
	for _, path := range hadolintFixtureFiles(t) {
		cfg, _ := fixtureConfig(t, path)
		for _, c := range parseHadolintFixtures(t, path) {
			t.Run(filepath.Base(path)+"/"+c.Name, func(t *testing.T) {
				t.Parallel()
				if !c.Labeled {
					t.Fatalf("the case has no expectations; label it with go test ./internal/project/hostnav -run TestHadolintFixtures -update")
				}
				if got, want := ourHadolintFindings(t, c.Script, cfg), c.Want(fixturelabel.Ours); !slices.Equal(got, want) {
					t.Errorf("findings\n got %q\nwant %q\nin:\n%s", got, want, c.Script)
				}
			})
		}
	}
}

func TestHadolintFixturesAgreeWithHadolint(t *testing.T) {
	t.Parallel()

	hosttest.LiveTool(t, "hadolint", hosttest.HadolintVersion)
	for _, path := range hadolintFixtureFiles(t) {
		_, config := fixtureConfig(t, path)
		for _, c := range parseHadolintFixtures(t, path) {
			t.Run(filepath.Base(path)+"/"+c.Name, func(t *testing.T) {
				t.Parallel()
				if got, want := theirHadolintFindings(t, c.Script, config), c.Want(fixturelabel.Pinned); !slices.Equal(got, want) {
					t.Errorf("Hadolint reports\n %q\nbut the fixture records\n %q\nin:\n%s", got, want, c.Script)
				}
			})
		}
	}
}

func labelHadolintFixtures(t *testing.T, path string) {
	t.Helper()
	cfg, config := fixtureConfig(t, path)
	var labels []fixturelabel.Labels
	for _, c := range parseHadolintFixtures(t, path) {
		if c.Labeled {
			continue
		}
		theirs, ours := theirHadolintFindings(t, c.Script, config), ourHadolintFindings(t, c.Script, cfg)
		labels = append(labels, fixturelabel.Labels{Case: c, Lines: hadolintLabels(ours, theirs)})
	}
	if err := fixturelabel.Label(path, labels); err != nil {
		t.Fatal(err)
	}
}

func hadolintLabels(ours, theirs []string) []string {
	findings := slices.Compact(slices.Sorted(slices.Values(slices.Concat(theirs, ours))))
	if len(findings) == 0 {
		return []string{fixturelabel.Both + fixturelabel.None}
	}
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		mark := fixturelabel.Both
		switch {
		case !slices.Contains(ours, f):
			mark = fixturelabel.TheirsOnly
		case !slices.Contains(theirs, f):
			mark = fixturelabel.OursOnly
		}
		out = append(out, mark+f)
	}
	return out
}

const fuzzConfig = "label-schema:\n  a: url\n  b: semver\nstrict-labels: true\ntrustedRegistries: [docker.io]\noverride:\n  info: [DL1001, DL3057]\n"

func hadolintFindingsWithin(t *testing.T, text string) {
	t.Helper()
	dir := writeTree(t, map[string]string{"Dockerfile": text})
	g := groupFor(t, newWorkspace(), filepath.Join(dir, "Dockerfile"), nil)
	cfg, err := hadolint.ParseConfig(filepath.Join(dir, hadolintConfigs), fuzzConfig)
	if err != nil {
		t.Fatal(err)
	}
	docker, ok := HadolintOf(g.Self, cfg)
	if !ok {
		t.Fatalf("%q is not read as a Dockerfile", text)
	}
	for _, f := range docker.Host(slices.Concat(g.Findings(), docker.Findings())) {
		if f.Span.Start < 0 || f.Span.Start > f.Span.End || f.Span.End > len(text) {
			t.Fatalf("%s at %v lies outside the %d bytes of %q", f.Code, f.Span, len(text), text)
		}
	}
}

func FuzzHadolintRulesOnRealisticDockerfiles(f *testing.F) {
	for _, seed := range []string{"", "\x01\x02\x03", "\x02\x01\x04\x05\x06\x07", "\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c\x0d"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, choices []byte) {
		hadolintFindingsWithin(t, hosttest.GenerateDockerfile(choices))
	})
}

func FuzzHadolintRules(f *testing.F) {
	for _, path := range hadolintFixtureFiles(f) {
		cases, err := fixturelabel.Hadolint.ParseFile(path)
		if err != nil {
			f.Fatal(err)
		}
		for _, c := range cases {
			f.Add(c.Script)
		}
	}
	f.Fuzz(func(t *testing.T, text string) {
		hadolintFindingsWithin(t, text)
	})
}
