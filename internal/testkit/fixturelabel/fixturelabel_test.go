package fixturelabel

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestMarksSayWhoReports(t *testing.T) {
	t.Parallel()

	cases, err := ShellCheck.Parse("marks.fixture", `### every mark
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
		by   Reporters
		want []string
	}{
		{Ours, []string{"SC1000 1:1", "SC1001 1:1", "SC1002 1:1", "SC1005 1:1"}},
		{Pinned, []string{"SC1000 1:1", "SC1003 1:1", "SC1004 1:1", "SC1005 1:1"}},
		{Master, []string{"SC1000 1:1", "SC1002 1:1", "SC1003 1:1", "SC1006 1:1"}},
	} {
		if got := cases[0].Want(tt.by); !slices.Equal(got, tt.want) {
			t.Errorf("Want(%d) = %v, want %v", tt.by, got, tt.want)
		}
	}
}

func TestUnreleasedCitationNamesTheOracle(t *testing.T) {
	t.Parallel()

	const fixture = "### cited\nFROM x\n>>+ DL3000 2 -- master too (%s#1, unreleased after 2.0.0)\n"
	for _, tt := range []struct {
		upstream string
		want     []string
	}{
		{"hadolint/hadolint", []string{"DL3000 2"}},
		{"koalaman/shellcheck", nil},
	} {
		cases, err := Hadolint.Parse("cited.fixture", strings.Replace(fixture, "%s", tt.upstream, 1))
		if err != nil {
			t.Fatal(err)
		}
		if got := cases[0].Want(Master); !slices.Equal(got, tt.want) {
			t.Errorf("citing %s: master reports %v, want %v", tt.upstream, got, tt.want)
		}
	}
}

func TestRejectsMalformedLabels(t *testing.T) {
	t.Parallel()

	for _, fixture := range []string{
		"### case\nx=1\n>>> SC1000 1:1 -- agreed\n",
		"### case\nx=1\n>>+ SC1000 1:1\n",
		"### case\nx=1\n>^- SC1000 1:1\n",
		"### case\nx=1\n>^+ none -- nothing\n",
		"### case\nx=1\n>>> none\ny=2\n",
		"x=1\n### case\nx=1\n>>> none\n",
		"### case\nx=1\n>>> none\n### case\ny=1\n>>> none\n",
		"### case\nx=1\n>>> none\n>>- SC1000 1:1 -- theirs alone\n",
		"### case\nx=1\n>>> SC1000 1:1\n>>> none\n",
		"### case\nx=1\n>>> none\n>>> none\n",
	} {
		if _, err := ShellCheck.Parse("bad.fixture", fixture); err == nil {
			t.Errorf("Parse accepted %q", fixture)
		}
	}
}

func TestLabelAppendsToUnlabeledCases(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "new.fixture")
	if err := os.WriteFile(file, []byte("### a\nx=1\n\n### b\ny=1\n>>> none\n\n### c\nz=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases, err := ShellCheck.ParseFile(file)
	if err != nil {
		t.Fatal(err)
	}
	labels := []Labels{{Case: cases[0], Lines: []string{Both + "SC1000 1:1"}}, {Case: cases[2], Lines: []string{Both + None}}}
	if err := Label(file, labels); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if want := "### a\nx=1\n>>> SC1000 1:1\n\n### b\ny=1\n>>> none\n\n### c\nz=1\n>>> none\n"; string(got) != want {
		t.Errorf("labeled file\n%s\nwant\n%s", got, want)
	}
	if err := Label(file, []Labels{{Case: cases[1], Lines: []string{Both + None}}}); err == nil {
		t.Error("Label relabeled a labeled case")
	}
}

func (o Oracle) mark(by Reporters, reason string) string {
	i := slices.IndexFunc(marks, func(m string) bool { return o.reporters(m, reason) == by })
	if i < 0 {
		panic("no mark for reporters " + reason)
	}
	return marks[i]
}

func (o Oracle) render(cases []Case) string {
	var sb strings.Builder
	for _, c := range cases {
		sb.WriteString(CaseHeader + c.Name + "\n" + c.Script)
		if c.Labeled && len(c.Expected) == 0 {
			sb.WriteString(Both + None + "\n")
		}
		for _, e := range c.Expected {
			sb.WriteString(o.mark(e.Reporters, e.Reason) + e.Finding)
			if e.Reason != "" {
				sb.WriteString(ReasonSep + e.Reason)
			}
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

func findingLines(text string) []string {
	return slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool {
		return strings.TrimSpace(line) == "" || line == Both+None
	})
}

func withoutPositions(cases []Case) []Case {
	out := slices.Clone(cases)
	for i := range out {
		out[i].Line, out[i].End = 0, 0
	}
	return out
}

func TestFixtureSuitesRoundTrip(t *testing.T) {
	t.Parallel()

	for _, suite := range []struct {
		glob      string
		oracle    Oracle
		canonical bool
	}{
		{filepath.Join("..", "..", "shell", "lint", "testdata", "fixtures", "*", "*.fixture"), ShellCheck, false},
		{filepath.Join("..", "..", "project", "hostnav", "testdata", "hadolint", "*.fixture"), Hadolint, true},
	} {
		paths, err := filepath.Glob(suite.glob)
		if err != nil || len(paths) == 0 {
			t.Fatalf("no fixture files match %s: %v", suite.glob, err)
		}
		for _, path := range paths {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			cases, err := suite.oracle.Parse(path, string(raw))
			if err != nil {
				t.Error(err)
				continue
			}
			rendered := suite.oracle.render(cases)
			if suite.canonical && rendered != string(raw) {
				t.Errorf("%s does not render back to itself:\n%s", path, rendered)
				continue
			}
			if !slices.Equal(findingLines(rendered), findingLines(string(raw))) {
				t.Errorf("%s loses or changes lines when rendered back:\n%s", path, rendered)
				continue
			}
			reparsed, err := suite.oracle.Parse(path, rendered)
			if err != nil {
				t.Errorf("%s renders to an unparsable fixture: %v", path, err)
				continue
			}
			if !reflect.DeepEqual(withoutPositions(reparsed), withoutPositions(cases)) {
				t.Errorf("%s parses differently once rendered back", path)
			}
		}
	}
}
