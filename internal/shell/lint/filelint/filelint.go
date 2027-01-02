package filelint

import (
	"cmp"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/navigation"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckrc"
)

type Settings struct {
	RC       shellcheckrc.File
	Shell    *dialect.Shell
	Exclude  finding.CodeSet
	Optional []string
	Profile  rule.Profile
	Extended *bool

	Environment []string
}

func (s Settings) Forced() *dialect.Detection {
	switch {
	case s.Shell != nil:
		return dialect.Forced(*s.Shell, dialect.SourceOverride)
	case s.RC.Shell != nil:
		return dialect.Forced(*s.RC.Shell, dialect.SourceShellcheckrc)
	}
	return nil
}

func (s Settings) Excluded() finding.CodeSet { return s.Exclude.Union(s.RC.Disabled) }

func (s Settings) DialectSource(file *workspace.File) lint.DialectSource {
	switch {
	case s.Forced() != nil || file.Doc.Projected():
		return lint.DialectForced
	case !file.Detection.Named():
		return lint.DialectGuessed
	}
	return lint.DialectDetected
}

func Check(file *workspace.File, env navigation.Env, s Settings) lint.Report {
	return NewMemory().Check(file, env, s)
}

const ParseFailure = finding.Code(1072)

func ParseFailures(file *workspace.File, s Settings) []finding.Finding {
	if excluded(file, s).Has(ParseFailure) {
		return nil
	}
	var out []finding.Finding
	for _, variant := range file.Variants() {
		if lint.Foreign(variant.Tree, s.DialectSource(variant)) {
			continue
		}
		for _, e := range variant.Tree.Errors {
			out = append(out, finding.Finding{Code: ParseFailure, Severity: finding.SeverityError, Span: e.Span, Message: e.Message})
		}
	}
	return out
}

func merge(into *lint.Report, report lint.Report) {
	for _, d := range report.Disabled {
		for i := range d.Suppressed {
			d.Suppressed[i] += len(into.Suppressed)
		}
		into.Disabled = append(into.Disabled, d)
	}
	into.Findings = append(into.Findings, report.Findings...)
	into.Suppressed = append(into.Suppressed, report.Suppressed...)
}

func options(file *workspace.File, s Settings) lint.Options {
	return lint.Options{
		Exclude:             excluded(file, s),
		Optional:            slices.Concat(s.Optional, s.RC.Enabled),
		Profile:             s.Profile,
		DialectSource:       s.DialectSource(file),
		SourcedByConvention: dialect.IsSourced(file.Path),

		Normalized: lint.Normalized{
			ByteOrderMark:   file.Doc.ByteOrderMark(),
			CarriageReturns: file.Doc.CarriageReturns(),
		},

		NoExtendedAnalysis: !*cmp.Or(s.Extended, s.RC.Extended, new(true)),

		Sourced:    file.Doc.Sourced,
		ReadByHost: file.Doc.ReadByHost,

		Environment: s.Environment,
	}
}

func shown(file *workspace.File, report lint.Report) lint.Report {
	if file.Doc.Projected() {
		report.Findings = slices.DeleteFunc(report.Findings, func(f finding.Finding) bool {
			return file.Doc.Synthetic(f.Span.Start) || file.Doc.OnlyStandIn(f.Span.Start, f.Span.End)
		})
		for i, f := range report.Findings {
			report.Findings[i].Fixes = expressible(file.Doc, f.Fixes)
		}
	}
	return report
}

var unresolvableSources = finding.CodesOf(1090, 1091)

func excluded(file *workspace.File, s Settings) finding.CodeSet {
	if file.Native != nil && file.Native.Language == host.Nix {
		return s.Excluded().Union(unresolvableSources)
	}
	return s.Excluded()
}

func expressible(doc *docstore.Document, fixes []finding.Fix) []finding.Fix {
	var out []finding.Fix
	for _, fix := range fixes {
		if _, ok := doc.SourceEdits(fix.Edits); ok {
			out = append(out, fix)
		}
	}
	return out
}

func followed(file *workspace.File, env navigation.Env) []lint.Source {
	var out []lint.Source
	for _, ref := range navigation.Sources(file, env) {
		if ref.Target != nil {
			out = append(out, lint.Source{Command: ref.Command.Span, Tree: ref.Target.Tree, Options: navigation.OptionsOf(ref.Target, env)})
		}
	}
	return out
}
