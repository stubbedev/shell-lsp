package rule

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
)

func TestProfileNamesRoundTrip(t *testing.T) {
	t.Parallel()

	for _, name := range ProfileNames() {
		profile, ok := ProfileNamed(name)
		if !ok || profile.String() != name {
			t.Errorf("ProfileNamed(%q) = %v, %t", name, profile, ok)
		}
	}
	if _, ok := ProfileNamed("loud"); ok {
		t.Error("ProfileNamed accepted an unknown profile")
	}
	if p, _ := ProfileNamed("recommended"); p != ProfileRecommended {
		t.Errorf("recommended is %v, want the zero profile so it is the default", p)
	}
}

func TestUnnamedValuesPanic(t *testing.T) {
	t.Parallel()

	for name, value := range map[string]func() string{
		"zero severity":    finding.Severity(0).String,
		"severity past":    (finding.SeverityStyle + 1).String,
		"profile past end": (ProfileStrict + 1).String,
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("the %s was given a name", name)
				}
			}()
			value()
		}()
	}
}
