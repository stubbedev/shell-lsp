package fixturelabel

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const (
	CaseHeader   = "### "
	Both         = ">>> "
	OursOnly     = ">>+ "
	TheirsOnly   = ">>- "
	MasterMisses = ">^+ "
	MasterOnly   = ">^- "
	None         = "none"
	ReasonSep    = " -- "
)

var marks = []string{Both, OursOnly, TheirsOnly, MasterMisses, MasterOnly}

type Reporters uint8

const (
	Ours Reporters = 1 << iota
	Pinned
	Master
)

type Oracle struct {
	unreleased *regexp.Regexp
}

var (
	ShellCheck = newOracle("koalaman/shellcheck")
	Hadolint   = newOracle("hadolint/hadolint")
)

func newOracle(upstream string) Oracle {
	return Oracle{unreleased: regexp.MustCompile(regexp.QuoteMeta(upstream) + `#[0-9]+, unreleased after `)}
}

func (o Oracle) reporters(mark, reason string) Reporters {
	cited := o.unreleased.MatchString(reason)
	switch mark {
	case Both:
		return Ours | Pinned | Master
	case OursOnly:
		if cited {
			return Ours | Master
		}
		return Ours
	case TheirsOnly:
		if cited {
			return Pinned
		}
		return Pinned | Master
	case MasterMisses:
		return Ours | Pinned
	case MasterOnly:
		return Master
	}
	panic("unknown fixture mark " + strconv.Quote(mark))
}

type Expectation struct {
	Finding   string
	Reporters Reporters
	Reason    string
}

type Case struct {
	File     string
	Line     int
	Name     string
	Script   string
	Expected []Expectation
	Labeled  bool
	End      int
}

func (c Case) ID() string {
	return fmt.Sprintf("%s:%d %s", filepath.Base(c.File), c.Line, c.Name)
}

func (c Case) Want(by Reporters) []string {
	var out []string
	for _, e := range c.Expected {
		if e.Reporters&by != 0 {
			out = append(out, e.Finding)
		}
	}
	slices.Sort(out)
	return out
}

func (o Oracle) ParseFile(path string) ([]Case, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the path is a fixture file the test names
	if err != nil {
		return nil, fmt.Errorf("reading fixture file: %w", err)
	}
	return o.Parse(path, string(raw))
}

func trimTrailingBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (o Oracle) Parse(path, raw string) ([]Case, error) {
	var out []Case
	var current *Case
	var script []string
	agreedNone := false
	flush := func() {
		if current == nil {
			return
		}
		script = trimTrailingBlank(script)
		current.Script = strings.Join(script, "\n") + "\n"
		current.End = current.Line + len(script)
		out = append(out, *current)
		current, script = nil, nil
	}
	firstLine := map[string]int{}
	for i, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, CaseHeader):
			flush()
			name := strings.TrimPrefix(line, CaseHeader)
			if first, seen := firstLine[name]; seen {
				return nil, fmt.Errorf("%s:%d: case %q already appears at line %d", path, i+1, name, first)
			}
			firstLine[name] = i + 1
			current = &Case{File: path, Line: i + 1, Name: name}
			agreedNone = false
		case current == nil:
			if strings.TrimSpace(line) != "" {
				return nil, fmt.Errorf("%s:%d: text before the first %q header", path, i+1, CaseHeader)
			}
		case slices.ContainsFunc(marks, func(mark string) bool { return strings.HasPrefix(line, mark) }):
			script = trimTrailingBlank(script)
			mark, body := line[:len(Both)], line[len(Both):]
			finding, reason, _ := strings.Cut(body, ReasonSep)
			finding = strings.TrimSpace(finding)
			switch {
			case agreedNone || (mark == Both && finding == None && current.Labeled):
				return nil, fmt.Errorf("%s:%d: %q must be the only label of case %q", path, i+1, Both+None, current.Name)
			case mark == Both && reason != "":
				return nil, fmt.Errorf("%s:%d: an agreement takes no reason after %q", path, i+1, ReasonSep)
			case mark == Both && finding == None:
				current.Labeled, agreedNone = true, true
				continue
			case mark != Both && reason == "":
				return nil, fmt.Errorf("%s:%d: a divergence needs a reason after %q", path, i+1, ReasonSep)
			case finding == None:
				return nil, fmt.Errorf("%s:%d: %q needs a finding, not %q", path, i+1, mark, None)
			}
			current.Labeled = true
			current.Expected = append(current.Expected, Expectation{Finding: finding, Reporters: o.reporters(mark, reason), Reason: reason})
		default:
			if current.Labeled {
				if strings.TrimSpace(line) == "" {
					continue
				}
				return nil, fmt.Errorf("%s:%d: script text after expectations in case %q", path, i+1, current.Name)
			}
			script = append(script, line)
		}
	}
	flush()
	return out, nil
}

type Labels struct {
	Case  Case
	Lines []string
}

func Label(file string, labels []Labels) error {
	insertAfter := make(map[int][]string, len(labels))
	for _, l := range labels {
		if l.Case.File != file || l.Case.Labeled {
			return fmt.Errorf("labeling %s: case %s is not an unlabeled case of the file", file, l.Case.ID())
		}
		insertAfter[l.Case.End] = l.Lines
	}
	raw, err := os.ReadFile(file) //nolint:gosec // G304: the path is a fixture file the test names
	if err != nil {
		return fmt.Errorf("labeling fixture file: %w", err)
	}
	var out strings.Builder
	for i, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		out.WriteString(line)
		out.WriteByte(char.Newline)
		for _, l := range insertAfter[i+1] {
			out.WriteString(l)
			out.WriteByte(char.Newline)
		}
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(out.String()), 0o600); err != nil {
		return fmt.Errorf("labeling %s: %w", file, err)
	}
	if err := os.Rename(tmp, file); err != nil {
		return fmt.Errorf("labeling %s: %w", file, err)
	}
	return nil
}
