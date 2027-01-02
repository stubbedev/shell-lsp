package similar

import (
	"iter"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// Index answers what Closest does for many names with one set of candidates.
type Index struct {
	sorted    []string
	folded    map[string]string
	deletions func() *deletionTable
}

func NewIndex(candidates iter.Seq[string]) Index {
	ix := Index{folded: map[string]string{}}
	for candidate := range candidates {
		if allowedDistance(len(candidate)) > 0 {
			ix.sorted = append(ix.sorted, candidate)
		}
	}
	slices.Sort(ix.sorted)
	ix.deletions = sync.OnceValue(func() *deletionTable { return newDeletionTable(ix.sorted) })
	for _, candidate := range ix.sorted {
		key := foldCase(candidate)
		if _, taken := ix.folded[key]; !taken {
			ix.folded[key] = candidate
		}
	}
	return ix
}

func foldCase(s string) string {
	return strings.Map(func(r rune) rune {
		smallest := r
		for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
			smallest = min(smallest, other)
		}
		return smallest
	}, s)
}

func (ix Index) Closest(name string) (string, bool) {
	best, found := ix.folded[foldCase(name)]
	near, closer, settled := ix.first(name, best, 1)
	if !settled {
		near, closer = ix.deletions().oneEdit(ix, name, best)
	}
	switch {
	case closer:
		return near, true
	case found:
		return best, true
	}
	if settled {
		near, closer, settled = ix.first(name, "", maxDistance)
	}
	if !settled {
		near, closer = ix.deletions().twoEdits(ix, name)
	}
	return near, closer
}

// walkBudget is how many prefixes a walk may visit before the deletion table
// takes over. Names which share their start and their end make a walk for two
// edits visit most of them for every lookup.
const walkBudget = 256

// first finds the first candidate in order, and before the one named if any,
// that is at most limit edits away. It is settled unless the budget ran out.
func (ix Index) first(name, before string, limit int) (candidate string, found, settled bool) {
	budget := walkBudget
	for p := range ix.prefixesNear(name, limit) {
		candidate := ix.sorted[p.at]
		if before != "" && candidate >= before {
			break
		}
		if p.length == len(candidate) && p.row.distanceTo(len(name), len(candidate)) <= min(limit, allowedDistance(len(candidate))) {
			return candidate, true, true
		}
		if budget--; budget < 0 {
			return "", false, false
		}
	}
	return "", false, true
}

type nearPrefix struct {
	at     int
	length int
	row    bandRow
}

// prefixesNear walks the sorted candidates like a trie: those which share a
// prefix share its rows of the edit distances, and are skipped together once no
// name with that prefix can be close enough.
func (ix Index) prefixesNear(name string, limit int) iter.Seq[nearPrefix] {
	return func(yield func(nearPrefix) bool) {
		rows := append(make([]bandRow, 0, len(name)+maxDistance+2), firstRow(len(name)))
		if len(ix.sorted) == 0 || !yield(nearPrefix{row: rows[0]}) {
			return
		}
		for i := 0; i < len(ix.sorted); {
			candidate := ix.sorted[i]
			for length := len(rows); length <= len(candidate) && rows[length-1].smallest() <= limit; length++ {
				rows = append(rows, rows[length-1].next(name, candidate[length-1], length))
				if !yield(nearPrefix{at: i, length: length, row: rows[length]}) {
					return
				}
			}
			reached := len(rows) - 1
			if rows[reached].smallest() > limit {
				i = ix.afterPrefix(i, candidate[:reached])
			} else {
				i++
			}
			if i < len(ix.sorted) {
				rows = rows[:min(len(rows), commonPrefix(candidate, ix.sorted[i])+1)]
			}
		}
	}
}

// afterPrefix doubles its steps, as most prefixes have few candidates.
func (ix Index) afterPrefix(at int, prefix string) int {
	starts := func(i int) bool { return strings.HasPrefix(ix.sorted[i], prefix) }
	step := 1
	for at+step < len(ix.sorted) && starts(at+step) {
		at += step
		step *= 2
	}
	ahead := min(step, len(ix.sorted)-at)
	return at + 1 + sort.Search(ahead-1, func(k int) bool { return !starts(at + 1 + k) })
}

func commonPrefix(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// bandRow is the part of a row of the edit distances which can be at most
// maxDistance: between a prefix of a candidate, and the prefixes of the name
// which are up to maxDistance bytes shorter or longer.
type bandRow [2*maxDistance + 1]uint8

const tooFar = maxDistance + 1

func firstRow(nameLength int) bandRow {
	var row bandRow
	for k := range row {
		row[k] = tooFar
		if j := k - maxDistance; j >= 0 && j <= nameLength {
			row[k] = uint8(j)
		}
	}
	return row
}

func (r bandRow) next(name string, added byte, depth int) bandRow {
	var row bandRow
	left := uint8(tooFar)
	for k := range row {
		j := depth + k - maxDistance
		distance := uint8(tooFar)
		if j >= 0 && j <= len(name) {
			distance = min(distance, left+1)
			if after := r[k+1:]; len(after) > 0 {
				distance = min(distance, after[0]+1)
			}
			if j > 0 {
				substitution := uint8(1)
				if name[j-1] == added {
					substitution = 0
				}
				distance = min(distance, r[k]+substitution)
			}
		}
		row[k], left = distance, distance
	}
	return row
}

func (r bandRow) smallest() int { return int(slices.Min(r[:])) }

func (r bandRow) distanceTo(nameLength, candidateLength int) int {
	k := nameLength - candidateLength + maxDistance
	if k < 0 || k >= len(r) {
		return tooFar
	}
	return int(r[k])
}
