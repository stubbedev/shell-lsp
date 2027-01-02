package syntax

import "github.com/stubbedev/memory-go/heapslab"

const (
	minChunk      = 8
	maxChunk      = 64
	bytesPerChunk = 64
)

type wordAlloc struct {
	word  Word
	parts [1]WordPart
}

type callAlloc struct {
	call CallExpr
	args [4]*Word
}

type quotedAlloc struct {
	quoted DblQuoted
	parts  [1]WordPart
}

// nodeSlabs allocates the nodes of one tree in chunks. Chunks are never shared
// between trees, as any node keeps its whole chunk in memory.
type nodeSlabs struct {
	lits      slab[Lit]
	words     slab[wordAlloc]
	stmts     slab[Stmt]
	stmtLists slab[*Stmt]
	calls     slab[callAlloc]
	quoted    slab[quotedAlloc]
	single    slab[SglQuoted]
	assigns   slab[Assign]
	redirects slab[Redirect]
	substs    slab[CmdSubst]
}

// slab makes its arena when the tree holds a first node of the type, as most
// snippets hold few types.
type slab[T any] struct{ arena *heapslab.Arena[T] }

// chunkSize fits the chunks to a text of the given length, as a short one
// would leave most of a large chunk unused.
func chunkSize(length int) int { return min(max(length/bytesPerChunk, minChunk), maxChunk) }

func (s *slab[T]) in(text string) *heapslab.Arena[T] {
	if s.arena == nil {
		arena, err := heapslab.NewArena[T](chunkSize(len(text)))
		if err != nil {
			panic(err)
		}
		s.arena = arena
	}
	return s.arena
}
