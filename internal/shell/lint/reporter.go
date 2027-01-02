package lint

import (
	"fmt"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

// reporter keeps the findings of the checks which the settings turn on.
type reporter struct {
	settings fileWide
	findings []finding.Finding
	probes   []finding.Finding
}

func (r *reporter) report(code finding.Code, span textspan.Span, message string, fixes ...finding.Fix) {
	r.reportWithSeverity(code, specOf(code).Severity, span, message, fixes...)
}

func (r *reporter) reportWithSeverity(code finding.Code, severity finding.Severity, span textspan.Span, message string, fixes ...finding.Fix) {
	if !r.active(code) {
		return
	}
	r.findings = append(r.findings, finding.Finding{Code: code, Severity: severity, Tag: specOf(code).Tag, Span: span, Message: message, Fixes: fixes})
}

func (r *reporter) profileKeeps(f finding.Finding) bool {
	m := specOf(f.Code)
	return r.settings.profile.Keeps(f, m, m.Optional != rule.NotOptional && r.settings.chosen(m.Optional))
}

func (r *reporter) active(code finding.Code) bool {
	return r.settings.runs(specOf(code).Optional)
}

func specOf(code finding.Code) rule.Spec {
	m, ok := catalog[code]
	if !ok {
		panic(fmt.Sprintf("lint: %s is reported but missing from the catalog", code))
	}
	return m
}
