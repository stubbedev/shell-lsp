package main

import (
	"strings"
	"testing"
)

func TestReleaseRangesNameRuns(t *testing.T) {
	t.Parallel()

	of := tagged("image:", "1", "2", "3", "4", "5")
	for _, tc := range []struct {
		chosen string
		want   string
	}{
		{"xxxxx", ""},
		{"xx...", "1..2"},
		{"x....", "1"},
		{".xx.x", "2..3,5"},
		{"...xx", "4..5"},
	} {
		chosen := make([]bool, len(of))
		for i := range chosen {
			chosen[i] = tc.chosen[i] == 'x'
		}
		if got := releaseRanges(of, chosen); got != tc.want {
			t.Errorf("releaseRanges(%s) = %q, want %q", tc.chosen, got, tc.want)
		}
	}
}

func TestParseAnswersChecksWhatTheContainerSays(t *testing.T) {
	t.Parallel()

	r := release{version: "5.9.3", image: "zsh"}
	got, err := parseAnswers(zshShell, r, "5.9.3\n00000 0 \n00001 1 zsh: parse error near `)'\n00002 1 zsh: no such option\n", 3)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false, true} {
		if got[i].accepted != want {
			t.Errorf("probe %d: accepted = %t, want %t", i, got[i].accepted, want)
		}
	}
	for _, tc := range []struct{ output, want string }{
		{"5.9.2\n00000 0 \n", `holds version "5.9.2"`},
		{"5.9.3\n00000 0 \n", "answered 1 of 2 probes"},
		{"5.9.3\n00001 0 \n00000 0 \n", "want the answer to probe 0"},
		{"5.9.3\n00000 0 \n00001 139 crashed\n", "probe 1 ended with status 139"},
	} {
		if _, err := parseAnswers(zshShell, r, tc.output, 2); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("parseAnswers(%q) = %v, want %q", tc.output, err, tc.want)
		}
	}
}

func TestOnlyOlderReleasesAreClassifiedByThemselves(t *testing.T) {
	t.Parallel()

	probe := []parseItem{{id: "! ! a", text: "! ! a\n", shell: kshShell, ours: realShells[kshShell].ours}}
	no, yes := []answer{{message: "syntax error"}}, []answer{{accepted: true}}
	for _, tc := range []struct {
		answers  [][]answer
		category category
		key      string
	}{
		{[][]answer{no, yes, yes}, olderRelease, "ksh@93u+ shell-rejects ! ! a"},
		{[][]answer{yes, yes, no}, unclassified, "ksh@93u+m/1.0.10 shell-rejects ! ! a"},
		{[][]answer{no, no, no}, unclassified, "ksh shell-rejects ! ! a"},
	} {
		d, ok := compareReleases(probe[0], tc.answers, 0)
		if !ok {
			t.Fatalf("%s: no difference", tc.key)
		}
		b := reclassify(shellsBaseline{}, 3, []difference{d})
		if b.entries[0].category != tc.category || b.entries[0].key() != tc.key {
			t.Errorf("got %s %s, want %s %s", b.entries[0].category, b.entries[0].key(), tc.category, tc.key)
		}
		parsed, err := versionsFormat.parse(versionsFormat.render(b))
		if err != nil {
			t.Fatal(err)
		}
		if len(parsed.entries) != 1 || parsed.entries[0].key() != tc.key {
			t.Errorf("%s came back as %+v", tc.key, parsed.entries)
		}
	}
	if _, ok := compareReleases(probe[0], [][]answer{yes, yes, yes}, 0); ok {
		t.Error("shells which agree with the parser make a difference")
	}
}

func TestParseProbesSkipsComments(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}
	for _, p := range parseProbes("# a comment\n\n#no comment\na␤b\n") {
		seen[p] = true
	}
	if len(seen) != 2 || !seen["a␤b"] || !seen["#no comment"] {
		t.Errorf("parsed %v", seen)
	}
}
