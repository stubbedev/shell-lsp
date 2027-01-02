package hostnav

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/host/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/shell/lint/filelint"
)

func HostFindings(h Host, own, locked []finding.Finding, docker Hadolint, settings filelint.Settings) []finding.Finding {
	excluded := settings.Excluded()
	return slices.DeleteFunc(slices.Concat(own, OptionalNixFindings(h, settings), locked, docker.Findings()), func(f finding.Finding) bool {
		return excluded.Has(f.Code) || !hostcheck.Keeps(settings.Profile, f)
	})
}
