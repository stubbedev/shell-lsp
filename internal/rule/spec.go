package rule

import (
	"github.com/stubbedev/shell-lsp/internal/dialect"
	"github.com/stubbedev/shell-lsp/internal/finding"
)

type Spec struct {
	Severity finding.Severity
	Shells   dialect.Set
	Tag      finding.Tag
	Optional Optional
	Summary  string
	Bug      bool
}
