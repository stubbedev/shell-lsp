package lint

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const snippetLimit = 40

// snippet gives the start of the first line of text. It reads no further, since
// every finding of a nest of expansions asks for one of all that is in it.
func snippet(text string) string {
	runes := 0
	for end, r := range text {
		if r == '\n' || runes == snippetLimit {
			return string([]rune(text[:end])) + "…"
		}
		runes++
	}
	return text
}

type Source struct {
	Command textspan.Span
	Tree    *parser.Tree
	Options shelloptions.Effect
}

type DialectSource uint8

const (
	DialectDetected DialectSource = iota
	DialectForced
	DialectGuessed
)

type Normalized struct {
	ByteOrderMark   bool
	CarriageReturns []int
}

type Options struct {
	Exclude             finding.CodeSet
	Optional            []string
	DialectSource       DialectSource
	Sources             []Source
	SourcedByConvention bool
	Profile             rule.Profile

	Normalized Normalized

	NoExtendedAnalysis bool

	Sourced func(offset int) bool

	ReadByHost func(offset int, name string) bool

	Environment []string
}

type Report struct {
	Findings   []finding.Finding
	Suppressed []finding.Finding
	Disabled   []DisabledCode
}

type DisabledCode struct {
	Span textspan.Span
	Text string

	scope    textspan.Span
	codes    finding.CodeSet
	silenced silencedFindings
	shift    int
}

// Suppressed gives the positions in [Report.Suppressed] of what the code
// silenced.
func (d DisabledCode) Suppressed() []int {
	var out []int
	for f := range d.silenced.within(d.scope, d.codes) {
		if f.index != unreported {
			out = append(out, f.index+d.shift)
		}
	}
	slices.Sort(out)
	return out
}

// Shifted is the code in a report whose suppressed findings follow count others.
func (d DisabledCode) Shifted(count int) DisabledCode {
	d.shift += count
	return d
}

func Check(tree *parser.Tree, imports []parser.Import, opts Options) []finding.Finding {
	return Run(tree, imports, opts).Findings
}

func Run(tree *parser.Tree, imports []parser.Import, opts Options) Report {
	p := newPass(tree, imports, opts)
	name, foreign := foreignInterpreter(p.text, p.shellChosen)
	if foreign {
		first, _, _ := strings.Cut(p.text, "\n")
		p.report(1071, textspan.Span{Start: 0, End: len(first)}, name+" is not a shell, so this file is not linted.")
	} else {
		p.run()
	}
	finding.Sort(p.findings)
	found := slices.CompactFunc(p.findings, sameFinding)
	suppressed := p.suppressions()
	for _, f := range p.probes {
		suppressed.silence(f, unreported)
	}
	report := Report{Findings: found[:0]}
	keep := func(f finding.Finding) {
		if suppressed.silence(f, len(report.Suppressed)) {
			report.Suppressed = append(report.Suppressed, f)
			return
		}
		if !opts.Exclude.Has(f.Code) && p.profileKeeps(f) {
			report.Findings = append(report.Findings, f)
		}
	}
	for _, f := range found {
		keep(f)
	}
	if !foreign {
		p.findings = nil
		p.reportUnusedDirectives(suppressed)
		for _, f := range p.findings {
			keep(f)
		}
		finding.Sort(report.Findings)
	}
	report.Disabled = suppressed.disabledCodes()
	return report
}

func sameFinding(a, b finding.Finding) bool { return a.Code == b.Code && a.Span == b.Span }

var foreignFamily = family{codes: map[finding.Code]rule.Spec{1071: {Severity: finding.SeverityError, Summary: "A file run by an interpreter that is not a shell is not linted."}}}

var foreignInterpreters = []string{"awk", "csh", "expect", "fish", "perl", "python", "ruby", "tcsh"}

func Foreign(tree *parser.Tree, source DialectSource) bool {
	_, foreign := foreignInterpreter(tree.Text(), shellChosen(source, namesShell(parseDirectives(tree))))
	return foreign
}

func shellChosen(source DialectSource, namesShell bool) bool {
	return source == DialectForced || namesShell
}

func foreignInterpreter(text string, shellChosen bool) (string, bool) {
	name, ok := dialect.Interpreter(text)
	if !ok || shellChosen {
		return "", false
	}
	return name, slices.ContainsFunc(foreignInterpreters, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}
