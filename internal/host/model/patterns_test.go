package model

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestTargetNamesFindWhatAPatternMatches(t *testing.T) {
	t.Parallel()

	random := rand.New(rand.NewPCG(1, 3))
	word := func(letters string) string {
		out := make([]byte, random.IntN(5))
		for i := range out {
			out[i] = letters[random.IntN(len(letters))]
		}
		return string(out)
	}
	for range 2000 {
		var names []string
		for range random.IntN(12) {
			names = append(names, word("ab/."))
		}
		slices.Sort(names)
		names = slices.Compact(names)
		pattern := word("ab/") + "%" + word("ab.")
		var want []string
		for _, name := range names {
			if MatchesRulePattern(pattern, name) {
				want = append(want, name)
			}
		}
		if got := slices.Collect(NewTargetNames(names).Matching(pattern)); !slices.Equal(got, want) {
			t.Fatalf("%s matches %q of %q, want %q", pattern, got, names, want)
		}
	}
}
