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

	random := rand.New(rand.NewPCG(1, 2))
	word := func(alphabet []string) string {
		var name strings.Builder
		for range random.IntN(12) {
			name.WriteString(alphabet[random.IntN(len(alphabet))])
		}
		return name.String()
	}
	for _, alphabet := range [][]string{{"a", "b"}, {"a", "A", "b", "_"}, {"k", "K", "\u212a", "\xff", "\ufffd", "é", "É"}} {
		for range 2000 {
			candidates := make([]string, random.IntN(20))
			for i := range candidates {
				candidates[i] = word(alphabet)
			}
			name := word(alphabet)
			want, wantFound := Closest(name, slices.Values(candidates))
			if got, found := NewIndex(slices.Values(candidates)).Closest(name); got != want || found != wantFound {
				t.Fatalf("closest to %q in %q = %q, %t; want %q, %t", name, candidates, got, found, want, wantFound)
			}
		}
	}
}

func TestIndexLooksUpNamesInTimeLinearInTheirNumber(t *testing.T) {
	cases := []struct {
		name      string
		candidate string
		missing   string
	}{
		{"close to none", "assigned_", "unknown_"},
		{"close to many", "assigned_name_", "asigned_name_"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scalingtest.Linear(t, "looking up names "+tc.name, 400, func(n int) func() {
				candidates, missing := make([]string, n), make([]string, n)
				for i := range n {
					candidates[i], missing[i] = tc.candidate+strconv.Itoa(i), tc.missing+strconv.Itoa(i)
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
