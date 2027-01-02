package main

import (
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
)

type unit struct {
	id        string
	text      string
	detection dialect.Detection
	listed    string
}

func (u unit) forced() bool { return u.listed != "" }

func (u unit) name() string {
	if !u.forced() {
		return u.id
	}
	return u.id + "@" + u.listed
}

type unitListing struct {
	units   []unit
	skipped int
}

func corpusUnits(repos []corpus.Repo, cache string) (unitListing, error) {
	listing, err := corpus.Scripts(repos, cache)
	if err != nil {
		return unitListing{}, err
	}
	cases, err := corpus.SpecCases(repos, cache)
	if err != nil {
		return unitListing{}, err
	}
	out := scriptUnits(listing)
	out.units = append(out.units, specUnits(cases)...)
	return out, nil
}

func specUnits(cases []corpus.SpecCase) []unit {
	var out []unit
	for _, c := range cases {
		for _, name := range c.Shells {
			if shell, ok := oilsShell(name); ok {
				out = append(out, unit{id: c.ID(), text: c.Code, detection: dialect.Detection{Shell: realShells[shell].ours, Source: dialect.SourceOverride, Evidence: shell.String()}, listed: shell.String()})
			}
		}
	}
	return out
}

func scriptUnits(listing corpus.Listing) unitListing {
	out := unitListing{units: make([]unit, 0, len(listing.Scripts)), skipped: listing.Skipped}
	for _, s := range listing.Scripts {
		out.units = append(out.units, unit{id: s.Path, text: s.Text, detection: s.Detection})
	}
	return out
}
