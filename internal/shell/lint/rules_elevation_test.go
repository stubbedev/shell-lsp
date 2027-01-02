package lint

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
)

func TestElevatedRedirectionSeverity(t *testing.T) {
	t.Parallel()

	for script, want := range map[string][]finding.Severity{
		"sudo wc -l < /etc/shadow\n":          {finding.SeverityInfo},
		"sudo echo 1 > /proc/sys/vm/swappy\n": {finding.SeverityWarning},
		"doas echo line >> /etc/hosts\n":      {finding.SeverityWarning},
		"run0 ls &> /var/log/listing\n":       {finding.SeverityWarning},
		"sudo sort < /etc/hosts > /etc/out\n": {finding.SeverityInfo, finding.SeverityWarning},
	} {
		var got []finding.Severity
		for _, f := range Check(parser.Parse(script, dialect.Bash), nil, Options{}) {
			if f.Code == 2024 {
				got = append(got, f.Severity)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: SC2024 severities %v, want %v", script, got, want)
		}
	}
}
