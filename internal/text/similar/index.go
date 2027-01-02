package similar

import (
	"iter"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Index answers what Closest does for many names with one set of candidates.
type Index struct {
	sorted []string
	folded map[string]string
}

func NewIndex(candidates iter.Seq[string]) Index {
	ix := Index{folded: map[string]string{}}
	for candidate := range candidates {
		if allowedDistance(len(candidate)) > 0 {
			ix.sorted = append(ix.sorted, candidate)
		}
	}
	slices.Sort(ix.sorted)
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

// Closest walks the sorted candidates like a trie: those which share a prefix
// share its rows of the edit distances, and are skipped together once no name
// with that prefix can be close enough.
func (ix Index) Closest(name string) (string, bool) {
	best, found := ix.folded[foldCase(name)]
	settled := found
	limit := allowedDistance(len(name) + maxDistance)
	if settled {
		limit = 1
	}
	rows := append(make([]bandRow, 0, len(name)+maxDistance+2), firstRow(len(name)))
	for i := 0; i < len(ix.sorted); {
		candidate := ix.sorted[i]
		if settled && candidate >= best {
			break
		}
		for depth := len(rows); depth <= len(candidate) && rows[depth-1].smallest() <= limit; depth++ {
			rows = append(rows, rows[depth-1].next(name, candidate[depth-1], depth))
		}
		reached := len(rows) - 1
		if rows[reached].smallest() > limit {
			prefix := candidate[:reached]
			i += sort.Search(len(ix.sorted)-i, func(k int) bool { return !strings.HasPrefix(ix.sorted[i+k], prefix) })
		} else {
			if distance := rows[reached].distanceTo(len(name), len(candidate)); distance <= min(limit, allowedDistance(len(candidate))) {
				best, found = candidate, true
				if distance == 1 {
					break
				}
				limit = distance - 1
			}
			i++
		}
		if i < len(ix.sorted) {
			rows = rows[:min(len(rows), commonPrefix(candidate, ix.sorted[i])+1)]
		}
	}
	return best, found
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
