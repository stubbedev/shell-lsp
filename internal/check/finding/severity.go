package finding

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/text/nametable"
)

type Severity uint8

const (
	SeverityError Severity = iota + 1
	SeverityWarning
	SeverityInfo
	SeverityStyle
)

var severityNames = nametable.Table[Severity]{SeverityError: "error", SeverityWarning: "warning", SeverityInfo: "info", SeverityStyle: "style"}

func (s Severity) String() string { return severityNames.Name(s) }

func SeverityNamed(name string) (Severity, bool) { return severityNames.Named(name) }

func SeverityNames() []string { return slices.Clone(severityNames) }
