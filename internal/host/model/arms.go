package model

import (
	"cmp"
	"slices"
	"sort"
)

// Branches are the arms of one conditional, of which one is read.
type Branches []Span

const noArm = 0

type boundary struct {
	offset int
	arm    int32
}

// Arms nests arms in conditionals and conditionals in arms, below the
// file itself, which is noArm. No arms at all are nil.
type Arms struct {
	*forest
	boundaries  []boundary
	conditional []bool
	spans       []Span
}

func NewArms(alternatives []Branches) *Arms {
	if len(alternatives) == 0 {
		return nil
	}
	t := &Arms{forest: newForest(), conditional: []bool{false}, spans: []Span{{Start: 0, End: Never}}}
	type arm struct {
		Span
		of int
	}
	var arms []arm
	for of, branches := range alternatives {
		for _, span := range branches {
			if span.End > span.Start {
				arms = append(arms, arm{span, of})
			}
		}
	}
	slices.SortFunc(arms, func(a, b arm) int { return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(b.End, a.End)) })
	nodes := make([]int32, len(alternatives))
	open := int32(noArm)
	closeUntil := func(offset int) {
		for open != noArm && t.spans[open].End <= offset {
			outer := t.outer(open)
			t.boundaries = append(t.boundaries, boundary{t.spans[open].End, outer})
			open = outer
		}
	}
	add := func(parent int32, conditional bool, span Span) int32 {
		t.conditional, t.spans = append(t.conditional, conditional), append(t.spans, span)
		return t.add(parent)
	}
	for _, a := range arms {
		closeUntil(a.Start)
		if nodes[a.of] == noArm {
			branches := alternatives[a.of]
			nodes[a.of] = add(open, true, Span{Start: branches[0].Start, End: branches[len(branches)-1].End})
		}
		open = add(nodes[a.of], false, a.Span)
		t.boundaries = append(t.boundaries, boundary{a.Start, open})
	}
	closeUntil(Never)
	return t
}

func (t *Arms) outer(arm int32) int32 { return t.parent[t.parent[arm]] }

func (t *Arms) innermost(offset int) int32 {
	if t == nil {
		return noArm
	}
	i := sort.Search(len(t.boundaries), func(i int) bool { return t.boundaries[i].offset > offset })
	if i == 0 {
		return noArm
	}
	return t.boundaries[i-1].arm
}

func (t *Arms) Exclusive(x, y int) bool { return t.exclusive(t.innermost(x), t.innermost(y)) }

func (t *Arms) exclusive(a, b int32) bool {
	return a != noArm && b != noArm && t.conditional[t.meet(a, b)]
}

// Around lists what lies around the conditional of an arm within the arm that
// holds the conditional.
func (t *Arms) around(arm int32) [2]Span {
	outer, whole := t.spans[t.outer(arm)], t.spans[t.parent[arm]]
	return [2]Span{{Start: outer.Start, End: whole.Start}, {Start: whole.End, End: outer.End}}
}

// Together lists the spans that are read along with an offset, or may be.
func (t *Arms) Together(offset int) []Span {
	if t == nil {
		return []Span{{Start: 0, End: Never}}
	}
	arm := t.innermost(offset)
	out := []Span{t.spans[arm]}
	for ; arm != noArm; arm = t.outer(arm) {
		around := t.around(arm)
		out = append(out, around[:]...)
	}
	return out
}
