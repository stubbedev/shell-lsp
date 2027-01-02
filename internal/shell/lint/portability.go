package lint

import (
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var (
	strictShells = dialect.SetOf(dialect.Posix, dialect.Dash, dialect.Busybox)
	posixOrDash  = dialect.SetOf(dialect.Posix, dialect.Dash)
	posixOnly    = dialect.SetOf(dialect.Posix)
	ashShells    = dialect.SetOf(dialect.Dash, dialect.Busybox)
)

const (
	dashBefore      = "dash before "
	dashRelease0513 = "0.5.13"
)

type portabilityIssue struct {
	code        finding.Code
	feature     string
	alternative string
	replacement string
	dashSince   string
}

func (sc *script) replacementFix(issue portabilityIssue, span textspan.Span) []finding.Fix {
	if issue.replacement == "" {
		return nil
	}
	return []finding.Fix{finding.SafeFix("Replace "+sc.spanText(span)+" with "+issue.replacement, textedit.Edit{Start: span.Start, End: span.End, NewText: issue.replacement})}
}

func (p *pass) nonPortable(issue portabilityIssue, span textspan.Span, fixes ...finding.Fix) {
	if !specOf(issue.code).Shells.Has(p.dialect) {
		return
	}
	severity, message := finding.SeverityError, issue.feature+" is not supported in "+unsupportedShell(p.dialect, issue.dashSince)+"."
	if p.dialect == dialect.Posix {
		severity, message = finding.SeverityWarning, issue.feature+" is undefined in POSIX sh."
	}
	if issue.alternative != "" {
		message += " Use " + issue.alternative + " instead."
	}
	p.reportWithSeverity(issue.code, severity, span, message, fixes...)
}

func (p *pass) nonPortableNode(issue portabilityIssue, n syntax.Node, fixes ...finding.Fix) {
	if !specOf(issue.code).Shells.Has(p.dialect) {
		return
	}
	if span, ok := p.span(n); ok {
		p.nonPortable(issue, span, fixes...)
	}
}

func (sc *script) busyboxProvides(provided map[string]bool, name string) bool {
	return sc.dialect == dialect.Busybox && provided[name]
}

func unsupportedShell(d dialect.Dialect, dashSince string) string {
	if d == dialect.Dash && dashSince != "" {
		return dashBefore + dashSince
	}
	return shellLabel(d)
}

func shellLabel(d dialect.Dialect) string {
	if d == dialect.Busybox {
		return "busybox sh"
	}
	return d.String()
}

func posSpan(pos syntax.Pos, length int) textspan.Span {
	start := parser.Offset(pos)
	return textspan.Span{Start: start, End: start + length}
}
