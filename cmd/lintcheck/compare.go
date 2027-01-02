package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
	"github.com/stubbedev/shell-lsp/internal/testkit/subcommand"
)

func runCompare(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	var corpusSource corpus.Source
	registerCorpus(fs, &corpusSource)
	examples := fs.Int("examples", 5, "mismatches to print per code and side")
	only := fs.String("code", "", "only report this code, e.g. SC2086")
	if err := subcommand.ParseFlags(fs, args); err != nil {
		return err
	}
	listing, err := compareUnits(corpusSource, fs.Args())
	if err != nil {
		return err
	}
	room := shellcheckRoom()
	listing, leftOut := withinMemory(listing, room)
	c, err := compareWithShellcheck(ctx, listing, room)
	if err != nil {
		return err
	}
	report(os.Stdout, c, *examples, *only)
	if len(leftOut) > 0 {
		return leftOutError(leftOut)
	}
	return nil
}

func compareUnits(s corpus.Source, paths []string) (unitListing, error) {
	if len(paths) > 0 {
		listing, err := corpus.ScriptsUnder(paths)
		return scriptUnits(listing), err
	}
	repos, err := s.Fetched()
	if err != nil {
		return unitListing{}, err
	}
	return corpusUnits(repos, s.Cache)
}

func report(w io.Writer, c comparison, examples int, only string) {
	implemented := implementedCodes()
	selected := func(code finding.Code) bool { return only == "" || code.String() == only }
	fmt.Fprintf(w, "%d files analyzed (%d up to a stray token shellcheck stops at), %d unparsed by shellcheck, %d skipped, %d crashed shellcheck\n\n", c.compared, c.stopped, c.unparsed, c.skipped, len(c.crashed))
	fmt.Fprintln(w, "| Code | Agree | Ours only | Shellcheck only | Ours in unparsed | Precision | Recall |")
	fmt.Fprintln(w, "| --- | --- | --- | --- | --- | --- | --- |")
	for _, code := range implemented {
		if !selected(code) {
			continue
		}
		t := c.tallies[code]
		fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %s | %s |\n", code, t.agree, t.oursOnly, t.theirsOnly, t.oursUnparsed, ratio(t.agree, t.agree+t.oursOnly), ratio(t.agree, t.agree+t.theirsOnly))
	}
	for _, code := range implemented {
		of := mismatchesOf(c.mismatches, code)
		if !selected(code) || len(of) == 0 || examples <= 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s\n", code)
		printMismatches(w, of, examples)
	}
}

func mismatchesOf(sorted []mismatch, code finding.Code) []mismatch {
	start, _ := slices.BinarySearchFunc(sorted, code, func(m mismatch, c finding.Code) int { return cmp.Compare(m.code, c) })
	end := start
	for end < len(sorted) && sorted[end].code == code {
		end++
	}
	return sorted[start:end]
}

func printMismatches(w io.Writer, of []mismatch, perSide int) {
	shown := map[side]int{}
	for _, m := range of {
		if shown[m.side] >= perSide {
			continue
		}
		shown[m.side]++
		fmt.Fprintln(w, m)
	}
}

func (m mismatch) String() string {
	return fmt.Sprintf("  %s %s:%d:%d  %s", m.side.sign(), m.path, m.line, m.col, m.source)
}

func ratio(n, d int) string {
	if d == 0 {
		return "-"
	}
	return strconv.FormatFloat(100*float64(n)/float64(d), 'f', 1, 64) + "%"
}
