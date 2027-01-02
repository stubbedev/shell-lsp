package rule

import (
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

type Spec struct {
	Severity finding.Severity
	Shells   dialect.Set
	Tag      finding.Tag
	Optional Optional
	Summary  string
	Bug      bool
}
