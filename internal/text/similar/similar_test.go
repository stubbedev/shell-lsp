package similar

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestDistance(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, candidate string
		distance        int
		close           bool
	}{
		{"LOGLEVEL", "LOG_LEVEL", 1, true},
		{"RETRY_COUNT", "Retry_Count", 1, true},
		{"DATABSE_URI", "DATABASE_URL", 2, true},
		{"ABC", "ABD", 0, false},
		{"HOST", "PORT", 0, false},
	}
	for _, tc := range tests {
		distance, ok := Distance(tc.name, tc.candidate)
		if distance != tc.distance || ok != tc.close {
			t.Errorf("Distance(%q, %q) = %d, %t; want %d, %t", tc.name, tc.candidate, distance, ok, tc.distance, tc.close)
		}
	}
}

func TestClosest(t *testing.T) {
	t.Parallel()

	if got, ok := Closest("LOGLEVEL", slices.Values([]string{"HOST", "LOG_LEVEL", "LOG_LEVELS"})); !ok || got != "LOG_LEVEL" {
		t.Errorf("Closest = %q, %v", got, ok)
	}
	if _, ok := Closest("HOST", slices.Values([]string{"PORT"})); ok {
		t.Error("Closest found a name too far away")
	}
}

func TestIndexFindsWhatClosestDoes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		alphabet     []string
		start, end   string
		candidates   int
		length       int
		rounds       int
		lookups      int
		outgrowsWalk bool
	}{
		{"two letters", []string{"a", "b"}, "", "", 20, 12, 2000, 1, false},
		{"mixed case", []string{"a", "A", "b", "_"}, "", "", 20, 12, 2000, 1, false},
		{"letters that fold, and broken text", []string{"k", "K", "\u212a", "\xff", "\ufffd", "é", "É"}, "", "", 20, 12, 2000, 1, false},
		{"many names", []string{"a", "b", "c", "B"}, "", "", 1500, 9, 4, 400, true},
		{"many short names", []string{"a", "b", "c", "d", "e"}, "", "", 1500, 7, 4, 400, true},
		{"one start and end", []string{"1", "2", "3", "4", "5", "6"}, "name_", "_end", 1000, 7, 4, 400, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			random := rand.New(rand.NewPCG(1, 2))
			word := func() string {
				var name strings.Builder
				name.WriteString(tc.start)
				for range random.IntN(tc.length) {
					name.WriteString(tc.alphabet[random.IntN(len(tc.alphabet))])
				}
				name.WriteString(tc.end)
				return name.String()
			}
			outgrown := false
			for range tc.rounds {
				candidates := make([]string, random.IntN(tc.candidates))
				for i := range candidates {
					candidates[i] = word()
				}
				ix := NewIndex(slices.Values(candidates))
				for range tc.lookups {
					name := word()
					if random.IntN(2) == 0 {
						name += "x"
					}
					want, wantFound := Closest(name, slices.Values(candidates))
					if got, found := ix.Closest(name); got != want || found != wantFound {
						t.Fatalf("closest to %q among %d candidates = %q, %t; want %q, %t", name, len(candidates), got, found, want, wantFound)
					}
					_, _, settled := ix.first(name, "", maxDistance)
					outgrown = outgrown || !settled
				}
			}
			if outgrown != tc.outgrowsWalk {
				t.Errorf("a walk outgrew its budget: %t, want %t", outgrown, tc.outgrowsWalk)
			}
		})
	}
}

func TestIndexLooksUpNamesInTimeLinearInTheirNumber(t *testing.T) {
	cases := []struct {
		name               string
		candidate, missing func(i string) string
	}{
		{"close to none", func(i string) string { return "assigned_" + i }, func(i string) string { return "unknown_" + i }},
		{"close to many", func(i string) string { return "assigned_name_" + i }, func(i string) string { return "asigned_name_" + i }},
		{"two edits from many", func(i string) string { return "assigned_name_" + i }, func(i string) string { return "asigned_nme_" + i }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "looking up names "+tc.name, 400, func(n int) func() {
				candidates, missing := make([]string, n), make([]string, n)
				for i := range n {
					candidates[i], missing[i] = tc.candidate(strconv.Itoa(i)), tc.missing(strconv.Itoa(i))
				}
				return func() {
					ix := NewIndex(slices.Values(candidates))
					for _, name := range missing {
						ix.Closest(name)
					}
				}
			})
		})
	}
}

func TestNamesAlikeAtBothEndsAreTheOnlyOnesVisited(t *testing.T) {
	const lookups = 100
	visited := func(n int) int {
		ix := NewIndex(func(yield func(string) bool) {
			for i := range n {
				if !yield("assigned_" + strconv.Itoa(i) + "_directory") {
					return
				}
			}
		})
		visits := 0
		for i := range lookups {
			for range ix.prefixesNear("assigned_"+strconv.Itoa(i*n/lookups)+"_director_abc", maxDistance-1) {
				visits++
			}
		}
		return visits / lookups
	}
	few, many := visited(400), visited(25_600)
	t.Logf("a lookup visits %d prefixes among 400 names and %d among 25600", few, many)
	if many > 4*few {
		t.Errorf("a lookup visits %d prefixes among 400 names and %d among 25600", few, many)
	}
}
