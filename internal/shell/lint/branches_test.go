package lint

import (
	"math/rand/v2"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

func exclusive(a, b *branch) bool {
	for x := a; x != nil; x = x.outer {
		for y := b; y != nil; y = y.outer {
			if x.container == y.container {
				return x.arm != y.arm && x.arm != nil && y.arm != nil
			}
		}
	}
	return false
}

func TestBranchedWritesFindTheEarliestWriteOfTheSameRun(t *testing.T) {
	t.Parallel()

	for seed := range uint64(3000) {
		random := rand.New(rand.NewPCG(seed, 0))
		writes := newBranchedWrites()
		var branches []*branch
		var visit func(around *branch, depth int)
		visit = func(around *branch, depth int) {
			for range random.IntN(4) {
				if depth > 0 && len(branches) < 200 && random.IntN(3) == 0 {
					container := &syntax.CaseClause{}
					visit(newBranch(around, container, nil), depth-1)
					for range random.IntN(3) {
						visit(newBranch(around, container, &syntax.CaseItem{}), depth-1)
					}
					continue
				}
				write := len(branches)
				want := noWrite
				for earlier, other := range branches {
					if !exclusive(other, around) {
						want = earlier
						break
					}
				}
				if got := writes.add(write, around); got != want {
					t.Fatalf("seed %d: write %d may follow write %d, want %d", seed, write, got, want)
				}
				branches = append(branches, around)
			}
		}
		visit(nil, 40)
	}
}
