package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestScriptsBeyondTheMemoryAreLeftOut(t *testing.T) {
	t.Parallel()

	bash := dialect.Detection{Shell: dialect.Bash.Shell()}
	listing := unitListing{skipped: 2, units: []unit{
		{id: "nvm/nvm.sh", text: "a", detection: bash},
		{id: "r/large.sh", text: strings.Repeat("a", 800*kibibyte), detection: bash},
		{id: "r/small.sh", text: "a", detection: bash},
		{id: "r/large.zsh", text: strings.Repeat("a", 800*kibibyte), detection: dialect.Detection{Shell: dialect.Zsh.Shell()}},
	}}
	tests := []struct {
		name    string
		room    int64
		leftOut []string
	}{
		{"enough for all", 16 * gibibyte, nil},
		{"an outsized script", 4 * gibibyte, []string{"nvm/nvm.sh"}},
		{"a long script too", gibibyte, []string{"nvm/nvm.sh", "r/large.sh"}},
		{"nothing", 0, []string{"nvm/nvm.sh", "r/large.sh", "r/small.sh"}},
	}
	for _, tt := range tests {
		fitting, leftOut := withinMemory(listing, tt.room)
		if !slices.Equal(leftOut, tt.leftOut) {
			t.Errorf("%s: left out %q, want %q", tt.name, leftOut, tt.leftOut)
		}
		if got := len(fitting.units) + len(leftOut); got != len(listing.units) || fitting.skipped != listing.skipped {
			t.Errorf("%s: %d units and %d skipped, want %d and %d", tt.name, got, fitting.skipped, len(listing.units), listing.skipped)
		}
	}
}
