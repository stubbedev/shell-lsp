package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type category uint8

const (
	unclassified category = iota
	posixExtension
	otherDialect
	runtimeCheck
	parenAmbiguity
	stricterByDesign
	lenient
	parserGap
	olderRelease
)

var categoryNames = [...]string{
	unclassified:     "unclassified",
	posixExtension:   "posix-extension",
	otherDialect:     "other-dialect",
	runtimeCheck:     "runtime-check",
	parenAmbiguity:   "paren-ambiguity",
	stricterByDesign: "stricter-by-design",
	lenient:          "lenient",
	parserGap:        "parser-gap",
	olderRelease:     "older-release",
}

func (c category) String() string { return categoryNames[c] }

func named[T ~uint8](names []string, name string) (T, bool) {
	i := slices.Index(names, name)
	return T(i), i >= 0
}

type classified struct {
	difference
	category category
}

type baselineFormat struct {
	header  string
	counted string
}

var shellsFormat = baselineFormat{
	header: `# Known differences between the parser and the real shells' -n, written by
# ` + "`just corpus-baseline`" + ` and classified by hand as docs/corpus.md describes.
# Each line: category shell verdict script[#case]
`,
	counted: "parses compared",
}

func (f baselineFormat) countPrefix() string { return "# " + f.counted + ": " }

type shellsBaseline struct {
	count   int
	entries []classified
}

func (f baselineFormat) render(b shellsBaseline) string {
	var out strings.Builder
	out.WriteString(f.header)
	out.WriteString(f.countPrefix() + strconv.Itoa(b.count) + "\n")
	for _, e := range b.entries {
		fmt.Fprintf(&out, "%s %s\n", e.category, e.key())
	}
	return out.String()
}

func (f baselineFormat) parse(text string) (shellsBaseline, error) {
	var b shellsBaseline
	counted := false
	for n, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(line, f.countPrefix()); ok {
			count, err := strconv.Atoi(rest)
			if err != nil {
				return shellsBaseline{}, fmt.Errorf("line %d: %s: %w", n+1, f.counted, err)
			}
			b.count, counted = count, true
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		e, err := parseClassified(line)
		if err != nil {
			return shellsBaseline{}, fmt.Errorf("line %d: %w", n+1, err)
		}
		b.entries = append(b.entries, e)
	}
	if !counted {
		return shellsBaseline{}, fmt.Errorf("no %q line", strings.TrimSpace(f.countPrefix()))
	}
	return b, nil
}

func parseClassified(line string) (classified, error) {
	fields := strings.SplitN(line, " ", 4)
	if len(fields) != 4 {
		return classified{}, fmt.Errorf("want category, shell, verdict and script, got %q", line)
	}
	cat, ok := named[category](categoryNames[:], fields[0])
	if !ok {
		return classified{}, fmt.Errorf("unknown category %q in %q", fields[0], line)
	}
	name, releases, _ := strings.Cut(fields[1], releasesMark)
	shell, ok := named[realShell](realShellNames(), name)
	if !ok {
		return classified{}, fmt.Errorf("unknown shell %q in %q", fields[1], line)
	}
	v, ok := named[verdict](verdictNames[:], fields[2])
	if !ok {
		return classified{}, fmt.Errorf("unknown verdict %q in %q", fields[2], line)
	}
	return classified{id: fields[3], shell: shell, releases: releases, verdict: v, category: cat}, nil
}

func reclassify(want shellsBaseline, count int, got []difference) shellsBaseline {
	known := map[string]category{}
	for _, e := range want.entries {
		known[e.subject()] = e.category
	}
	out := shellsBaseline{count: count, entries: make([]classified, 0, len(got))}
	for _, d := range got {
		cat := known[d.subject()]
		switch {
		case d.outdated:
			cat = olderRelease
		case cat == olderRelease:
			cat = unclassified
		}
		out.entries = append(out.entries, classified{difference: d, category: cat})
	}
	return out
}

func (f baselineFormat) diff(want shellsBaseline, count int, got []difference) []string {
	var out []string
	if want.count != count {
		out = append(out, fmt.Sprintf("%s: %d in the baseline, now %d", f.counted, want.count, count))
	}
	expected := map[string]bool{}
	for _, e := range want.entries {
		expected[e.key()] = true
		if e.category == unclassified {
			out = append(out, "unclassified: "+e.key())
		}
	}
	found := map[string]bool{}
	for _, d := range got {
		found[d.key()] = true
		if !expected[d.key()] {
			out = append(out, fmt.Sprintf("NEW: %s: %s", d.key(), d.detail))
		}
	}
	for _, e := range want.entries {
		if !found[e.key()] {
			out = append(out, "gone, refresh the baseline: "+e.key())
		}
	}
	return out
}
