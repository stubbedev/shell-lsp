package hostnav

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/filelint"
	"github.com/stubbedev/shell-lsp/internal/finding"
	"github.com/stubbedev/shell-lsp/internal/hostcheck"
)

func HostFindings(h Host, own, locked []finding.Finding, docker Hadolint, settings filelint.Settings) []finding.Finding {
	excluded := settings.Excluded()
	return slices.DeleteFunc(slices.Concat(own, OptionalNixFindings(h, settings), locked, docker.Findings()), func(f finding.Finding) bool {
		return excluded.Has(f.Code) || !hostcheck.Keeps(settings.Profile, f)
	})
}
