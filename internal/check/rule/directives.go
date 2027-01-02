package rule

import "github.com/stubbedev/shell-lsp/internal/check/finding"

const (
	CodeBadDisabledCode finding.Code = 1125
	CodeUnusedDirective              = finding.NativeBase + 2009
)

// Directives are the checks of the directives themselves, which scripts and
// host language files share.
var Directives = map[finding.Code]Spec{
	CodeBadDisabledCode: {Severity: finding.SeverityError, Summary: "A disable list contains something that is not a check code or range."},
	CodeUnusedDirective: {Severity: finding.SeverityInfo, Optional: OptionalUnusedDirectives},
}
