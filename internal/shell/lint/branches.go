package lint

import (
	"math"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

// branch is the part of an if or case which holds a node. Only one of the arms
// of a container runs; its condition, with no arm, runs before all of them.
type branch struct {
	container syntax.Node
	arm       syntax.Node
	outer     *branch
	// jump skips branches outwards, so that finding an ancestor takes time
	// logarithmic in the depth. Its depth depends on that of the branch alone.
	jump  *branch
	depth int
}

func enterBranch(outer *branch, path []syntax.Node) *branch {
	n := above(path, 0)
	switch owner := above(path, 1).(type) {
	case *syntax.IfClause:
		return newBranch(outer, owner, ifArm(owner, n))
	case *syntax.CaseClause:
		if item, ok := n.(*syntax.CaseItem); ok {
			return newBranch(outer, owner, item)
		}
		return newBranch(outer, owner, nil)
	}
	return outer
}

func ifArm(n *syntax.IfClause, child syntax.Node) syntax.Node {
	if otherwise, ok := child.(*syntax.IfClause); ok {
		return otherwise
	}
	if len(n.Then) == 0 {
		return nil
	}
	if start := n.Then[0].Pos(); !start.IsValid() || start.After(child.Pos()) {
		return nil
	}
	return n.Then[0]
}

func newBranch(outer *branch, container, arm syntax.Node) *branch {
	b := &branch{container: container, arm: arm, outer: outer, jump: outer, depth: 1}
	if outer == nil {
		return b
	}
	b.depth = outer.depth + 1
	if near := outer.jump; near != nil && near.jump != nil && outer.depth-near.depth == near.depth-near.jump.depth {
		b.jump = near.jump
	}
	return b
}

func (b *branch) at(depth int) *branch {
	for b.depth > depth {
		if b.jump != nil && b.jump.depth >= depth {
			b = b.jump
		} else {
			b = b.outer
		}
	}
	return b
}

// inCommonContainer returns the branches around a and b in the innermost
// container which holds both, or nil if there is none.
func inCommonContainer(a, b *branch) (*branch, *branch) {
	depth := min(a.depth, b.depth)
	a, b = a.at(depth), b.at(depth)
	for a != nil && a.container != b.container {
		if a.jump != nil && a.jump.container != b.jump.container {
			a, b = a.jump, b.jump
		} else {
			a, b = a.outer, b.outer
		}
	}
	return a, b
}

const noWrite = math.MaxInt

// branchedWrites finds, for each of a sequence of writes in the order of the
// walk, the earliest one before it which may run in the same run of the script.
// Two writes exclude each other if they are in different arms of the innermost
// container which holds both.
type branchedWrites struct {
	earliest   int
	unbranched int
	last       int
	lastBranch *branch
	// forks are the containers around the last write, from the outermost in,
	// in which an earlier write took another way.
	forks []fork
}

type fork struct {
	depth       int
	outside     int
	earliest    int
	inCondition int
	arm         syntax.Node
	inArm       int
}

func newBranchedWrites() branchedWrites {
	return branchedWrites{earliest: noWrite, unbranched: noWrite}
}

func (f fork) compatibleWith(arm syntax.Node) int {
	switch arm {
	case nil:
		return min(f.outside, f.earliest)
	case f.arm:
		return min(f.outside, f.inCondition, f.inArm)
	}
	return min(f.outside, f.inCondition)
}

func (w *branchedWrites) add(write int, b *branch) int {
	if b == nil {
		compatible := w.earliest
		w.earliest, w.unbranched = min(w.earliest, write), min(w.unbranched, write)
		return compatible
	}
	compatible := w.earliest
	if w.lastBranch != nil {
		if before, now := inCommonContainer(w.lastBranch, b); now != nil {
			f := w.forkAt(before)
			compatible = min(w.unbranched, f.compatibleWith(now.arm))
			f.enter(write, now.arm)
		} else {
			w.forks = w.forks[:0]
		}
	}
	w.earliest = min(w.earliest, write)
	w.last, w.lastBranch = write, b
	return compatible
}

func (w *branchedWrites) forkAt(before *branch) *fork {
	earliest := w.last
	for len(w.forks) > 0 && w.forks[len(w.forks)-1].depth > before.depth {
		earliest = w.forks[len(w.forks)-1].earliest
		w.forks = w.forks[:len(w.forks)-1]
	}
	outside := w.earliest
	if len(w.forks) > 0 {
		enclosing := &w.forks[len(w.forks)-1]
		if enclosing.depth == before.depth {
			return enclosing
		}
		outside = enclosing.compatibleWith(enclosing.arm)
	}
	if outside >= earliest {
		outside = noWrite
	}
	f := fork{depth: before.depth, outside: outside, earliest: earliest, inCondition: noWrite, inArm: noWrite}
	f.enter(earliest, before.arm)
	w.forks = append(w.forks, f)
	return &w.forks[len(w.forks)-1]
}

func (f *fork) enter(write int, arm syntax.Node) {
	if arm == nil {
		f.inCondition = min(f.inCondition, write)
	}
	if f.inArm == noWrite || f.arm != arm {
		f.arm, f.inArm = arm, write
	}
}
