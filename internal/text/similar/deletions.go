package similar

import (
	"iter"
	"math/bits"
	"slices"
)

const (
	hashBase  = 0x9E3779B97F4A7C15
	noVariant = -1
)

// deletionTable finds the candidates which are a given text, or that text with
// one byte more anywhere in it.
type deletionTable struct {
	heads    []int32
	variants []deletionVariant
}

type deletionVariant struct {
	check     uint32
	candidate int32
	next      int32
}

func newDeletionTable(sorted []string) *deletionTable {
	total := 0
	for _, candidate := range sorted {
		total += len(candidate) + 1
	}
	t := &deletionTable{heads: make([]int32, 1<<bits.Len(uint(total))), variants: make([]deletionVariant, 0, total)}
	for i := range t.heads {
		t.heads[i] = noVariant
	}
	for i, candidate := range slices.Backward(sorted) {
		t.add(candidate, int32(i)) //nolint:gosec // counts the names of one file, which the transport caps well below 2^31
	}
	return t
}

func (t *deletionTable) add(candidate string, at int32) {
	for variant := range oneLess(candidate) {
		t.insert(variant, at)
	}
}

// oneLess yields the hash of a text, and of the text without each of its bytes.
func oneLess(text string) iter.Seq[uint64] {
	return func(yield func(uint64) bool) {
		before := uint64(0)
		for i := range len(text) {
			before = extended(before, text[i])
		}
		if !yield(before) {
			return
		}
		after := hashedRest{power: 1}
		for i := len(text) - 1; i >= 0; i-- {
			before = (before - byteHash(text[i])) * inverseOfBase
			if (i+1 == len(text) || text[i] != text[i+1]) && !yield(after.behind(before)) {
				return
			}
			after = after.preceded(text[i])
		}
	}
}

var inverseOfBase = func() uint64 {
	inverse := uint64(hashBase)
	for range bits.Len(64) {
		inverse *= 2 - hashBase*inverse
	}
	return inverse
}()

func byteHash(b byte) uint64 { return uint64(b) + 1 }

func extended(hash uint64, b byte) uint64 { return hash*hashBase + byteHash(b) }

func (t *deletionTable) slot(hash uint64) (head uint64, check uint32) {
	mixed := (hash ^ hash>>32) * hashBase
	return mixed >> 32 & uint64(len(t.heads)-1), uint32(mixed) //nolint:gosec // the low half is the check
}

func (t *deletionTable) insert(hash uint64, candidate int32) {
	head, check := t.slot(hash)
	t.variants = append(t.variants, deletionVariant{check: check, candidate: candidate, next: t.heads[head]})
	t.heads[head] = int32(len(t.variants) - 1) //nolint:gosec // counts the bytes of the names of one file, which the transport caps well below 2^31
}

func (t *deletionTable) oneEdit(ix Index, name, before string) (string, bool) {
	limit := len(ix.sorted)
	if before != "" {
		limit, _ = slices.BinarySearch(ix.sorted, before)
	}
	best := limit
	for variant := range oneLess(name) {
		best = t.firstOf(ix, name, variant, 1, best)
	}
	if best == limit {
		return "", false
	}
	return ix.sorted[best], true
}

// twoEdits knows that no candidate is closer. What stands before the last edit
// of a candidate is at most one edit from the start of the name, and what stands
// after it is the rest of the name.
func (t *deletionTable) twoEdits(ix Index, name string) (string, bool) {
	rests := make([]hashedRest, len(name)+1)
	rests[len(name)].power = 1
	for i := len(name) - 1; i >= 0; i-- {
		rests[i] = rests[i+1].preceded(name[i])
	}
	best := len(ix.sorted)
	prefixes := make([]uint64, len(name)+maxDistance+2)
	for p := range ix.prefixesNear(name, maxDistance-1) {
		if p.length > 0 {
			prefixes[p.length] = extended(prefixes[p.length-1], ix.sorted[p.at][p.length-1])
		}
		for k, distance := range p.row {
			read := p.length + k - maxDistance
			if distance != maxDistance-1 || read < 0 || read > len(name) {
				continue
			}
			for _, rest := range rests[read:min(read+2, len(rests))] {
				best = t.firstOf(ix, name, rest.behind(prefixes[p.length]), maxDistance, best)
			}
		}
	}
	if best == len(ix.sorted) {
		return "", false
	}
	return ix.sorted[best], true
}

type hashedRest struct{ hash, power uint64 }

func (r hashedRest) preceded(b byte) hashedRest {
	return hashedRest{hash: r.hash + byteHash(b)*r.power, power: r.power * hashBase}
}

func (r hashedRest) behind(prefix uint64) uint64 { return prefix*r.power + r.hash }

func (t *deletionTable) firstOf(ix Index, name string, variant uint64, limit, best int) int {
	head, check := t.slot(variant)
	for at := t.heads[head]; at != noVariant; at = t.variants[at].next {
		v := t.variants[at]
		if int(v.candidate) >= best {
			break
		}
		if v.check == check && within(name, ix.sorted[v.candidate], limit) {
			return int(v.candidate)
		}
	}
	return best
}

func within(name, candidate string, limit int) bool {
	if limit > allowedDistance(len(candidate)) {
		return false
	}
	row := firstRow(len(name))
	for i := range len(candidate) {
		if row = row.next(name, candidate[i], i+1); row.smallest() > limit {
			return false
		}
	}
	return row.distanceTo(len(name), len(candidate)) <= limit
}
