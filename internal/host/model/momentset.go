package model

import (
	"iter"
	"math/bits"
	"sort"
)

type momentSet int32

const noMoments momentSet = 0

const leafSize = 64

type momentNode struct {
	early, late momentSet
	bits        uint64
}

type momentSets struct {
	nodes []momentNode
	known map[momentNode]momentSet
	full  []momentSet
	all   momentSet
}

func newMomentSets(count int) *momentSets {
	s := &momentSets{nodes: make([]momentNode, 1), known: map[momentNode]momentSet{}}
	s.full = append(s.full, s.node(momentNode{bits: ^uint64(0)}))
	for s.size(s.top()) < count {
		half := s.full[s.top()]
		s.full = append(s.full, s.node(momentNode{early: half, late: half}))
	}
	s.all = s.between(0, count)
	return s
}

func (s *momentSets) top() int { return len(s.full) - 1 }

func (s *momentSets) size(level int) int { return leafSize << level }

func (s *momentSets) node(n momentNode) momentSet {
	if n == (momentNode{}) {
		return noMoments
	}
	if known, ok := s.known[n]; ok {
		return known
	}
	set := momentSet(Narrow(len(s.nodes)))
	s.nodes = append(s.nodes, n)
	s.known[n] = set
	return set
}

func (s *momentSets) between(from, until int) momentSet { return s.spanned(s.top(), from, until) }

func (s *momentSets) spanned(level, from, until int) momentSet {
	from, until = max(from, 0), min(until, s.size(level))
	switch {
	case from >= until:
		return noMoments
	case until-from == s.size(level):
		return s.full[level]
	case level == 0:
		return s.node(momentNode{bits: (^uint64(0) >> (leafSize - (until - from))) << from})
	}
	half := s.size(level - 1)
	return s.node(momentNode{early: s.spanned(level-1, from, until), late: s.spanned(level-1, from-half, until-half)})
}

func (s *momentSets) of(sorted []int32) momentSet { return s.gathered(s.top(), 0, sorted) }

func (s *momentSets) gathered(level, base int, sorted []int32) momentSet {
	if len(sorted) == 0 {
		return noMoments
	}
	if level == 0 {
		var n momentNode
		for _, at := range sorted {
			n.bits |= 1 << (int(at) - base)
		}
		return s.node(n)
	}
	middle := base + s.size(level-1)
	cut := sort.Search(len(sorted), func(i int) bool { return int(sorted[i]) >= middle })
	return s.node(momentNode{early: s.gathered(level-1, base, sorted[:cut]), late: s.gathered(level-1, middle, sorted[cut:])})
}

func (s *momentSets) union(a, b momentSet) momentSet { return s.united(s.top(), a, b) }

func (s *momentSets) united(level int, a, b momentSet) momentSet {
	switch {
	case a == b, b == noMoments, a == s.full[level]:
		return a
	case a == noMoments, b == s.full[level]:
		return b
	}
	x, y := s.nodes[a], s.nodes[b]
	if level == 0 {
		return s.node(momentNode{bits: x.bits | y.bits})
	}
	return s.node(momentNode{early: s.united(level-1, x.early, y.early), late: s.united(level-1, x.late, y.late)})
}

func (s *momentSets) common(a, b momentSet) momentSet { return s.shared(s.top(), a, b) }

func (s *momentSets) shared(level int, a, b momentSet) momentSet {
	switch {
	case a == b, a == noMoments, b == s.full[level]:
		return a
	case b == noMoments, a == s.full[level]:
		return b
	}
	x, y := s.nodes[a], s.nodes[b]
	if level == 0 {
		return s.node(momentNode{bits: x.bits & y.bits})
	}
	return s.node(momentNode{early: s.shared(level-1, x.early, y.early), late: s.shared(level-1, x.late, y.late)})
}

func (s *momentSets) without(a, b momentSet) momentSet { return s.remaining(s.top(), a, b) }

func (s *momentSets) remaining(level int, a, b momentSet) momentSet {
	switch {
	case a == b, b == s.full[level]:
		return noMoments
	case a == noMoments, b == noMoments:
		return a
	}
	x, y := s.nodes[a], s.nodes[b]
	if level == 0 {
		return s.node(momentNode{bits: x.bits &^ y.bits})
	}
	return s.node(momentNode{early: s.remaining(level-1, x.early, y.early), late: s.remaining(level-1, x.late, y.late)})
}

func (s *momentSets) runs(set momentSet) iter.Seq2[int, int] {
	return func(yield func(from, until int) bool) {
		from, until := 0, 0
		extend := func(a, b int) bool {
			if a == until {
				until = b
				return true
			}
			if until > from && !yield(from, until) {
				return false
			}
			from, until = a, b
			return true
		}
		if s.pieces(s.top(), 0, set, extend) && until > from {
			yield(from, until)
		}
	}
}

func (s *momentSets) pieces(level, base int, set momentSet, visit func(from, until int) bool) bool {
	switch set {
	case noMoments:
		return true
	case s.full[level]:
		return visit(base, base+s.size(level))
	}
	n := s.nodes[set]
	if level > 0 {
		return s.pieces(level-1, base, n.early, visit) && s.pieces(level-1, base+s.size(level-1), n.late, visit)
	}
	for rest, at := n.bits, 0; rest != 0; {
		gap := bits.TrailingZeros64(rest)
		at, rest = at+gap, rest>>gap
		length := bits.TrailingZeros64(^rest)
		if !visit(base+at, base+at+length) {
			return false
		}
		at, rest = at+length, rest>>length
	}
	return true
}
