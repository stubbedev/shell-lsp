package lint

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
)

const profileScript = "#!/bin/bash\nx=`date`\necho $x\ny=1\necho \"a\\tb\"\necho \"$HOME_DIR\"\n"

func profileCodes(t *testing.T, src string, opts Options) []finding.Code {
	t.Helper()
	var out []finding.Code
	for _, f := range Check(parser.Parse(src, dialect.Bash), nil, opts) {
		if !slices.Contains(out, f.Code) {
			out = append(out, f.Code)
		}
	}
	slices.Sort(out)
	return out
}

func TestProfiles(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		src     string
		opts    Options
		want    []finding.Code
		missing []finding.Code
	}{
		{"recommended", profileScript, Options{}, []finding.Code{2006, 2028, 2034, 2086}, []finding.Code{2250, 2154}},
		{"minimal", profileScript, Options{Profile: rule.ProfileMinimal}, []finding.Code{2034, 2086}, []finding.Code{2006, 2028, 2250}},
		{"strict", profileScript, Options{Profile: rule.ProfileStrict}, []finding.Code{2006, 2028, 2034, 2086, 2250}, []finding.Code{2154}},
		{"minimal keeps an optional check named in settings", profileScript, Options{Profile: rule.ProfileMinimal, Optional: []string{"require-variable-braces"}}, []finding.Code{2250, 2086}, []finding.Code{2006}},
		{"minimal keeps an optional check a directive enables", "#!/bin/bash\n# shellcheck enable=require-variable-braces\nx=1\necho \"$x\"\n", Options{Profile: rule.ProfileMinimal}, []finding.Code{2250}, nil},
		{"exclude wins over strict", profileScript, Options{Profile: rule.ProfileStrict, Exclude: finding.CodesOf(2250)}, []finding.Code{2086}, []finding.Code{2250}},
		{"a disable directive wins over minimal", "#!/bin/bash\n# shellcheck disable=SC2086\nx=$1\necho $x\n", Options{Profile: rule.ProfileMinimal}, nil, []finding.Code{2086}},
		{"strict leaves style-guide preferences out", "#!/bin/bash\nmode=a\nmode=b\necho \"$mode\"\n", Options{Profile: rule.ProfileStrict}, nil, []finding.Code{codeReassignedGlobal}},
		{"strict reports stale directives", "#!/bin/bash\n# shellcheck disable=SC2086\necho hi\n", Options{Profile: rule.ProfileStrict}, []finding.Code{rule.CodeUnusedDirective}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := profileCodes(t, tt.src, tt.opts)
			for _, code := range tt.want {
				if !slices.Contains(got, code) {
					t.Errorf("findings %v lack %s", got, code)
				}
			}
			for _, code := range tt.missing {
				if slices.Contains(got, code) {
					t.Errorf("findings %v include %s", got, code)
				}
			}
		})
	}
}

func TestOnlyInformationalChecksAreMarkedAsBugs(t *testing.T) {
	t.Parallel()

	for code, m := range catalog {
		if m.Bug && m.Severity != finding.SeverityInfo {
			t.Errorf("%s is marked as a bug at severity %s; errors and warnings are always in the minimal profile", code, m.Severity)
		}
	}
}
