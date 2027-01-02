package diagnostics

import (
	"fmt"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
)

func severity(s finding.Severity) lsp.DiagnosticSeverity {
	switch s {
	case finding.SeverityError:
		return lsp.SeverityError
	case finding.SeverityWarning:
		return lsp.SeverityWarning
	case finding.SeverityInfo:
		return lsp.SeverityInformation
	case finding.SeverityStyle:
		return lsp.SeverityHint
	}
	panic(fmt.Sprintf("diagnostics: lint severity %d has no LSP severity", s))
}

var tags = map[finding.Tag]lsp.DiagnosticTag{
	finding.TagUnnecessary: lsp.TagUnnecessary,
	finding.TagDeprecated:  lsp.TagDeprecated,
}

func Lint(findings []finding.Finding, at docstore.Positions, codeDescriptions bool) []lsp.Diagnostic {
	out := make([]lsp.Diagnostic, 0, len(findings))
	for _, f := range findings {
		d := lsp.Diagnostic{
			Range:    at.Range(f.Span),
			Severity: severity(f.Severity),
			Code:     f.Code.String(),
			Source:   Source,
			Message:  f.Message,
		}
		if codeDescriptions {
			d.CodeDescription = &lsp.CodeDescription{Href: f.Code.Docs()}
		}
		if tag, ok := tags[f.Tag]; ok {
			d.Tags = []lsp.DiagnosticTag{tag}
		}
		out = append(out, d)
	}
	return out
}
