package model

import (
	"iter"
	"slices"
	"sort"
	"strings"
)

// A TargetNames finds the names that a pattern matches from the longer of its
// two ends.
type TargetNames struct {
	forward  []string
	backward []string
}

func NewTargetNames(names []string) TargetNames {
	t := TargetNames{forward: slices.Clone(names), backward: make([]string, len(names))}
	for i, name := range names {
		t.backward[i] = reversed(name)
	}
	slices.Sort(t.forward)
	slices.Sort(t.backward)
	return t
}

func reversed(s string) string {
	out := []byte(s)
	slices.Reverse(out)
	return string(out)
}

func startingWith(sorted []string, prefix string) []string {
	first := sort.SearchStrings(sorted, prefix)
	count := sort.Search(len(sorted)-first, func(i int) bool { return !strings.HasPrefix(sorted[first+i], prefix) })
	return sorted[first : first+count]
}

func (t TargetNames) Matching(pattern string) iter.Seq[string] {
	return func(yield func(string) bool) {
		prefix, suffix, _ := strings.Cut(pattern, "%")
		names, ending := startingWith(t.forward, prefix), startingWith(t.backward, reversed(suffix))
		if len(ending) < len(names) {
			names = make([]string, len(ending))
			for i, name := range ending {
				names[i] = reversed(name)
			}
			slices.Sort(names)
		}
		for _, name := range names {
			if MatchesRulePattern(pattern, name) && !yield(name) {
				return
			}
		}
	}
}
