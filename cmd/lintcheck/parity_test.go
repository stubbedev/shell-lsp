package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/lint"
)

const (
	oracleLine   = oracleOpen + "1.2.3" + oracleClose + "\n"
	summaryLine  = "7 scripts compared, 1 skipped as not UTF-8 or with CRLF line endings.\n"
	unparsedLine = "4" + unparsedClose + "\n"
)

func sampleParity() parity {
	tallies := map[lint.Code]tally{}
	for i, code := range implementedCodes() {
		tallies[code] = tally{agree: i, oursOnly: i % 3, theirsOnly: i % 5, oursUnparsed: i % 7}
	}
	return parity{oracle: "1.2.3", compared: 42, unparsed: 3, skipped: 2, crashed: []string{"a/b.sh", "c/d.sh"}, tallies: tallies}
}

func TestParityBaselineRoundTrips(t *testing.T) {
	t.Parallel()

	want := sampleParity()
	text := renderParity(want)
	got, err := parseParity(text)
	if err != nil {
		t.Fatal(err)
	}
	if problems := diffParity(want, got); len(problems) != 0 {
		t.Errorf("a rendered baseline reads back differently: %v", problems)
	}
	if renderParity(got) != text {
		t.Error("rendering the baseline again changes it")
	}
}

func TestDiffParityTellsRegressionsFromImprovements(t *testing.T) {
	t.Parallel()

	codes := implementedCodes()
	worse, better := codes[0], codes[1]
	want := sampleParity()
	got := sampleParity()
	got.tallies = maps.Clone(want.tallies)
	w := got.tallies[worse]
	w.theirsOnly++
	got.tallies[worse] = w
	b := got.tallies[better]
	b.agree++
	got.tallies[better] = b
	problems := diffParity(want, got)
	if len(problems) != 2 {
		t.Fatalf("problems = %+v, want one per changed code", problems)
	}
	if problems[0].code != worse || !problems[0].regressed || problems[1].code != better || problems[1].regressed {
		t.Errorf("problems = %+v, want %s regressed and %s improved", problems, worse, better)
	}
	got = sampleParity()
	got.crashed = got.crashed[:1]
	if problems := diffParity(want, got); len(problems) != 1 || problems[0].regressed {
		t.Errorf("a change in the scripts ShellCheck crashes on gave %+v", problems)
	}
	got = sampleParity()
	got.unparsed++
	if problems := diffParity(want, got); len(problems) != 1 || problems[0].regressed {
		t.Errorf("a change in the scripts ShellCheck cannot parse gave %+v", problems)
	}
	got = sampleParity()
	got.tallies = maps.Clone(want.tallies)
	u := got.tallies[worse]
	u.oursUnparsed++
	got.tallies[worse] = u
	if problems := diffParity(want, got); len(problems) != 1 || problems[0].regressed || !strings.Contains(problems[0].message, "cannot parse") {
		t.Errorf("more findings in scripts ShellCheck cannot parse gave %+v", problems)
	}
}

func TestParseParityNeedsTheSummary(t *testing.T) {
	t.Parallel()

	if _, err := parseParity(oracleLine + unparsedLine + "| SC2086 | 1 | 2 | 3 | 4 |\n"); err == nil {
		t.Error("a baseline without its summary line parsed")
	}
	if _, err := parseParity(oracleLine + summaryLine + "| SC2086 | 1 | 2 | 3 | 4 |\n"); err == nil {
		t.Error("a baseline without the count of scripts ShellCheck cannot parse parsed")
	}
}

func TestParseParityNeedsTheOracle(t *testing.T) {
	t.Parallel()

	if _, err := parseParity(summaryLine + unparsedLine + "| SC2086 | 1 | 2 | 3 | 4 |\n"); err == nil {
		t.Error("a baseline without the ShellCheck version it was compared with parsed")
	}
	for _, line := range []string{
		oracleOpen + oracleClose,
		oracleOpen + "1.2.3" + oracleClose + " ",
		oracleOpen + "1.2 3" + oracleClose,
	} {
		if version, ok := parseOracle(line); ok {
			t.Errorf("parseOracle(%q) = %q, want it rejected", line, version)
		}
	}
}

func TestDiffParityFlagsANewOracle(t *testing.T) {
	t.Parallel()

	got := sampleParity()
	got.oracle = "1.2.4"
	if problems := diffParity(sampleParity(), got); len(problems) != 1 || problems[0].regressed || !strings.Contains(problems[0].message, "1.2.4") {
		t.Errorf("a baseline compared with another ShellCheck gave %+v", problems)
	}
}

func TestParseParityReadsOnlyItsOwnLines(t *testing.T) {
	t.Parallel()

	const summary = oracleLine + summaryLine + unparsedLine
	p, err := parseParity("# title\n" + summary + "prose with | a bar and 3 scripts compared\n- `a b.sh`\n" + parityHeader + "\n" + parityDelimiter + "\n| SC2086 | 1 | 02 | 3 | 4 |\n")
	if err != nil {
		t.Fatal(err)
	}
	code, err := lint.ParseCode("SC2086")
	if err != nil {
		t.Fatal(err)
	}
	if p.oracle != "1.2.3" || p.compared != 7 || p.unparsed != 4 || p.skipped != 1 || len(p.crashed) != 1 || p.crashed[0] != "a b.sh" || len(p.tallies) != 1 || p.tallies[code] != (tally{agree: 1, oursOnly: 2, theirsOnly: 3, oursUnparsed: 4}) {
		t.Fatalf("parity = %+v", p)
	}
	for _, line := range []string{
		"7 scripts compared, 1 skipped as not UTF-8 or with CRLF line endings",
		"7 scripts compared, 1 skipped as not UTF-8 or with CRLF line endings. ",
		"x7 scripts compared, 1 skipped as not UTF-8 or with CRLF line endings.",
		"7 scripts compared, -1 skipped as not UTF-8 or with CRLF line endings.",
		"99999999999999999999 scripts compared, 1 skipped as not UTF-8 or with CRLF line endings.",
	} {
		if _, _, ok := parseSummary(line); ok {
			t.Errorf("parseSummary(%q) took it for the summary", line)
		}
	}
	for _, listing := range []string{
		"- `a.sh",
		"- ``",
		"- `a`b`",
		"| SC2086 | 1 | 2 | 3 |",
		"| SC2086 | 1 | 2 | 3 | 4 | 5 |",
		"| SC2086 | 1 | 2 | x | 4 |",
		"| SC2086 | 1 | 2 | -3 | 4 |",
		"| sc2086 | 1 | 2 | 3 | 4 |",
		"| SC02086 | 1 | 2 | 3 | 4 |",
		"| SC2086 | 1 | 2 | 3 | 4 |  ",
		"|SC2086 | 1 | 2 | 3 | 4 |",
		"| SC2086 | 1 | 2 | 3 | 99999999999999999999 |",
		"| SC2086 | 1 | 2 | 3 | 4 |\n| SC2086 | 1 | 2 | 3 | 4 |",
	} {
		if _, err := parseParity(summary + listing + "\n"); err == nil {
			t.Errorf("parseParity accepted %q", listing)
		} else if !strings.HasPrefix(err.Error(), "line ") {
			t.Errorf("parseParity(%q) = %v, want the line named", listing, err)
		}
	}
}

func TestShellcheckParseStopsAreTheCodesShellcheckStopsParsingWith(t *testing.T) {
	t.Parallel()

	if want := []lint.Code{1070, 1072, 1088, 1089}; !slices.Equal(shellcheckParseStops, want) {
		t.Errorf("shellcheckParseStops = %v, want %v", shellcheckParseStops, want)
	}
}

func TestParseStopsMarkTheScriptUnparsed(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		theirs []finding
		want   outcome
	}{
		{"enum bool=(false true)", []finding{{code: 2154, line: 3, col: 6}, {code: 2086, line: 3, col: 6}, {code: 1036, line: 4, col: 11}, {code: 1088, line: 4, col: 11}}, unparsed},
		{"a stray fi", []finding{{code: 2154, line: 3, col: 6}, {code: 2086, line: 3, col: 6}, {code: 1089, line: 4, col: 1}}, unparsed},
		{"a stray ;", []finding{{code: 2154, line: 3, col: 6}, {code: 2086, line: 3, col: 6}, {code: 1070, line: 4, col: 1}}, unparsed},
		{"an unterminated quote", []finding{{code: 1009, line: 4, col: 1}, {code: 1073, line: 4, col: 6}, {code: 1072, line: 6, col: 1}}, unparsed},
		{"echo | | echo", []finding{{code: 1072, line: 4, col: 8}}, unparsed},
		{"echo {a,b", []finding{{code: 2154, line: 3, col: 6}, {code: 2086, line: 3, col: 6}, {code: 1083, line: 4, col: 6}, {code: 2086, line: 5, col: 6}}, checked},
		{"coproc { echo", []finding{{code: 1083, line: 4, col: 8}, {code: 2288, line: 4, col: 8}, {code: 2086, line: 5, col: 6}, {code: 1056, line: 6, col: 1}}, checked},
	} {
		if got := parseOutcome(tc.theirs); got != tc.want {
			t.Errorf("%s: outcome %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestUnparsedScriptsCountOnlyInTheirOwnColumn(t *testing.T) {
	t.Parallel()

	code := implementedCodes()[0]
	c := comparison{tallies: map[lint.Code]tally{}}
	c.addUnparsed(map[finding]bool{{code: code, line: 1, col: 1}: true, {code: code, line: 2, col: 1}: true})
	if got := c.tallies[code]; got != (tally{oursUnparsed: 2}) {
		t.Errorf("tally = %+v, want only the two findings in the unparsed column", got)
	}
	if len(c.mismatches) != 0 {
		t.Errorf("an unparsed script recorded mismatches %+v", c.mismatches)
	}
}

func TestMismatchesOfListsOneCodeWithAPerSideLimit(t *testing.T) {
	t.Parallel()

	codes := implementedCodes()
	a, b := codes[0], codes[1]
	ms := []mismatch{
		{side: oursOnly, path: "x.sh", code: b, line: 1, col: 1},
		{side: oursOnly, path: "x.sh", code: a, line: 2, col: 1},
		{side: oursOnly, path: "x.sh", code: b, line: 3, col: 1},
		{side: theirsOnly, path: "y.sh", code: b, line: 4, col: 1},
	}
	slices.SortFunc(ms, cmpMismatch)
	of := mismatchesOf(ms, b)
	if len(of) != 3 || slices.ContainsFunc(of, func(m mismatch) bool { return m.code != b }) {
		t.Fatalf("mismatchesOf = %+v, want the three of %s", of, b)
	}
	if got := mismatchesOf(ms, codes[2]); len(got) != 0 {
		t.Errorf("a code without mismatches gave %+v", got)
	}
	var out strings.Builder
	printMismatches(&out, of, 1)
	if got := out.String(); got != "  + x.sh:1:1  \n  - y.sh:4:1  \n" {
		t.Errorf("printMismatches printed %q", got)
	}
}

func TestExplainedCodeNeedsAnImplementedCode(t *testing.T) {
	t.Parallel()

	if code, err := explainedCode(""); err != nil || code != nil {
		t.Errorf("no -explain gave %v, %v", code, err)
	}
	want := implementedCodes()[0]
	if code, err := explainedCode(want.String()); err != nil || code == nil || *code != want {
		t.Errorf("-explain %s gave %v, %v", want, code, err)
	}
	for _, flag := range []string{"SC9999", "2086x", "SC1073"} {
		if _, err := explainedCode(flag); err == nil {
			t.Errorf("-explain %s was accepted", flag)
		}
	}
}
