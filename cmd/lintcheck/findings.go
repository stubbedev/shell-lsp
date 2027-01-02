package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/process/parallel"
	"github.com/stubbedev/shell-lsp/internal/project/filelint"
	"github.com/stubbedev/shell-lsp/internal/project/navigation"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
)

const shellcheckTimeout = 5 * time.Minute

var errShellcheckCrashed = errors.New("shellcheck crashed")

type observation struct {
	code      finding.Code
	line, col int
}

type position struct {
	line, col int
}

var endOfScript = position{line: math.MaxInt}

func (f observation) reachedBy(stop position) bool {
	return f.line < stop.line || f.line == stop.line && f.col <= stop.col
}

type side uint8

const (
	oursOnly side = iota
	theirsOnly
)

func (s side) sign() string {
	if s == oursOnly {
		return "+"
	}
	return "-"
}

type mismatch struct {
	side side
	path string
	observation
	source string
}

type tally struct {
	agree, oursOnly, theirsOnly, oursUnparsed int
}

type comparison struct {
	compared, stopped, unparsed, skipped int
	crashed                              []string
	tallies                              map[finding.Code]tally
	mismatches                           []mismatch
}

type outcome uint8

const (
	unsupported outcome = iota
	checked
	unparsed
	crashed
)

var shellcheckStrayTokenStops = []finding.Code{1070, 1088, 1089}

type checkResult struct {
	outcome      outcome
	stop         position
	ours, theirs []observation
	err          error
}

func implementedCodes() []finding.Code {
	codes := append(slices.DeleteFunc(lint.Codes(), func(c finding.Code) bool { return !c.ShellCheck() }), finding.ParseFailure)
	slices.Sort(codes)
	return codes
}

func shellcheckShell(d dialect.Dialect) (string, bool) {
	switch d {
	case dialect.Bash, dialect.Dash, dialect.Ksh, dialect.Busybox:
		return d.String(), true
	case dialect.Posix:
		return "sh", true
	case dialect.Zsh:
	}
	return "", false
}

func largestFirst(units []unit) []int {
	order := make([]int, len(units))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return len(units[b].text) - len(units[a].text) })
	return order
}

func compareWithShellcheck(ctx context.Context, listing unitListing, room int64) (comparison, error) {
	implemented := implementedCodes()
	known := map[finding.Code]bool{}
	for _, code := range implemented {
		known[code] = true
	}
	results := make([]checkResult, len(listing.units))
	order := largestFirst(listing.units)
	memory := parallel.NewBudget(room)
	parallel.For(runtime.NumCPU(), len(order), func(n int) {
		i := order[n]
		defer memory.Hold(shellcheckMemory(listing.units[i]))()
		results[i] = check(ctx, listing.units[i])
	})
	c := comparison{skipped: listing.skipped, tallies: map[finding.Code]tally{}}
	for _, code := range implemented {
		c.tallies[code] = tally{}
	}
	var errs []error
	for i, r := range results {
		u := listing.units[i]
		switch r.outcome {
		case unsupported:
		case crashed:
			c.crashed = append(c.crashed, u.name())
		case unparsed:
			c.unparsed++
			c.addUnparsed(keep(r.ours, known))
		case checked:
			c.compared++
			if r.stop != endOfScript {
				c.stopped++
			}
			reached, past := splitAt(keep(r.ours, known), r.stop)
			c.addUnparsed(past)
			c.add(u, reached, keep(r.theirs, known))
		}
		if r.err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", u.name(), r.err))
		}
	}
	slices.SortFunc(c.mismatches, cmpMismatch)
	return c, errors.Join(errs...)
}

func check(ctx context.Context, u unit) checkResult {
	shell, ok := shellcheckShell(u.detection.Dialect)
	if !ok {
		return checkResult{outcome: unsupported}
	}
	var args []string
	if u.detection.Named() {
		args = append(args, "--shell="+shell)
	}
	theirs, err := shellcheck(ctx, args, u.text)
	if errors.Is(err, errShellcheckCrashed) {
		return checkResult{outcome: crashed}
	}
	if err != nil {
		return checkResult{err: err}
	}
	result, stop := parseOutcome(theirs)
	return checkResult{outcome: result, stop: stop, ours: ours(u), theirs: theirs}
}

func parseOutcome(theirs []observation) (outcome, position) {
	ranChecks := slices.ContainsFunc(theirs, func(f observation) bool { return !f.code.Parser() })
	if !ranChecks && slices.ContainsFunc(theirs, func(f observation) bool { return f.code == finding.ParseFailure }) {
		return unparsed, endOfScript
	}
	stop := endOfScript
	for _, f := range theirs {
		if slices.Contains(shellcheckStrayTokenStops, f.code) && f.reachedBy(stop) {
			stop = position{line: f.line, col: f.col}
		}
	}
	return checked, stop
}

func splitAt(findings map[observation]bool, stop position) (reached, past map[observation]bool) {
	reached, past = map[observation]bool{}, map[observation]bool{}
	for f := range findings {
		if f.reachedBy(stop) {
			reached[f] = true
		} else {
			past[f] = true
		}
	}
	return reached, past
}

func cmpMismatch(a, b mismatch) int {
	if a.code != b.code {
		return int(a.code) - int(b.code)
	}
	if a.side != b.side {
		return int(a.side) - int(b.side)
	}
	if n := strings.Compare(a.path, b.path); n != 0 {
		return n
	}
	if a.line != b.line {
		return a.line - b.line
	}
	return a.col - b.col
}

func (c *comparison) addUnparsed(ours map[observation]bool) {
	for f := range ours {
		t := c.tallies[f.code]
		t.oursUnparsed++
		c.tallies[f.code] = t
	}
}

func (c *comparison) add(u unit, ours, theirs map[observation]bool) {
	lines := strings.Split(u.text, "\n")
	record := func(sd side, f observation) {
		source := ""
		if f.line >= 1 && f.line <= len(lines) {
			source = strings.TrimSpace(lines[f.line-1])
		}
		c.mismatches = append(c.mismatches, mismatch{side: sd, path: u.name(), observation: f, source: source})
	}
	for f := range ours {
		t := c.tallies[f.code]
		if theirs[f] {
			t.agree++
		} else {
			t.oursOnly++
			record(oursOnly, f)
		}
		c.tallies[f.code] = t
	}
	for f := range theirs {
		if ours[f] {
			continue
		}
		t := c.tallies[f.code]
		t.theirsOnly++
		c.tallies[f.code] = t
		record(theirsOnly, f)
	}
}

func keep(findings []observation, known map[finding.Code]bool) map[observation]bool {
	out := map[observation]bool{}
	for _, f := range findings {
		if known[f.code] {
			out[f] = true
		}
	}
	return out
}

type noSources struct{}

func (noSources) Load(path string) (*workspace.File, error) {
	return nil, fmt.Errorf("following %s from a corpus unit, which is linted alone like shellcheck reading standard input: %w", path, fs.ErrNotExist)
}

func (noSources) Lookups() uint64 { return 0 }

func ours(u unit) []observation {
	doc := docstore.NewDocument("", "", 0, u.text)
	file := workspace.Parse("", doc, nil, func(dialect.Input) dialect.Detection { return u.detection })
	var settings filelint.Settings
	if u.forced() {
		settings.Shell = &u.detection.Shell
	}
	at := doc.Positions(docstore.EncodingUTF32)
	var out []observation
	for _, f := range filelint.Check(file, navigation.Env{Loader: noSources{}}, settings).Findings {
		p := at.Position(f.Span.Start)
		out = append(out, observation{code: f.Code, line: int(p.Line) + 1, col: int(p.Character) + 1})
	}
	return out
}

func shellcheck(ctx context.Context, args []string, text string) ([]observation, error) {
	ctx, cancel := context.WithTimeout(ctx, shellcheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "shellcheck", slices.Concat([]string{"--format=json1", "--norc"}, args, []string{"-"})...) //nolint:gosec
	cmd.Stdin = strings.NewReader(text)
	cmd.Env = isolatedEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != 1 {
			return nil, fmt.Errorf("shellcheck %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		}
		if stdout.Len() == 0 && strings.HasPrefix(stderr.String(), "shellcheck: ") {
			return nil, fmt.Errorf("%w: %s", errShellcheckCrashed, strings.TrimSpace(stderr.String()))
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
		return nil, fmt.Errorf("decoding shellcheck output: %w", err)
	}
	out := make([]observation, 0, len(parsed.Comments))
	for _, c := range parsed.Comments {
		out = append(out, observation{code: finding.Code(c.Code), line: c.Line, col: c.Column}) //nolint:gosec
	}
	return out, nil
}
