package rule

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/text/nametable"
)

type Profile uint8

const (
	ProfileRecommended Profile = iota
	ProfileMinimal
	ProfileStrict
)

var profileNames = nametable.Table[Profile]{ProfileRecommended: "recommended", ProfileMinimal: "minimal", ProfileStrict: "strict"}

func (p Profile) String() string { return profileNames.Name(p) }

func ProfileNamed(name string) (Profile, bool) { return profileNames.Named(name) }

func ProfileNames() []string { return slices.Clone(profileNames) }

func (p Profile) Enables(optional Optional) bool {
	return p == ProfileStrict && !optionalSpecs[optional].notStrict
}

func (p Profile) Keeps(f finding.Finding, m Spec, chosen bool) bool {
	return p != ProfileMinimal || chosen || KeptByMinimal(f.Severity, m.Bug)
}

func KeptByMinimal(severity finding.Severity, bug bool) bool {
	return severity <= finding.SeverityWarning || severity == finding.SeverityInfo && bug
}
