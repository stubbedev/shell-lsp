package lint

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

const typicalNesting = 32

// openNodes is the path from the file to where the walk is. Each node on it
// links to the nearest one of its kind above it, so that asking for the
// innermost one of a kind takes no search.
type openNodes struct {
	stack     []syntax.Node
	links     []kindLink
	innermost [nodeKinds]int32
}

// kindLink holds the kind of a node and the height of the nearest node of that
// kind above it, or 0 if there is none.
type kindLink struct {
	outer int32
	kind  nodeKind
}

func newOpenNodes() openNodes {
	return openNodes{stack: make([]syntax.Node, 0, typicalNesting), links: make([]kindLink, 0, typicalNesting)}
}

func (o *openNodes) enter(n syntax.Node, kind nodeKind) {
	o.stack = append(o.stack, n)
	o.links = append(o.links, kindLink{outer: o.innermost[kind], kind: kind})
	o.innermost[kind] = int32(len(o.stack)) //nolint:gosec
}

func (o *openNodes) leave() {
	top := len(o.links) - 1
	o.innermost[o.links[top].kind] = o.links[top].outer
	o.stack, o.links = o.stack[:top], o.links[:top]
}

func (o *openNodes) inside(kind nodeKind) bool { return o.innermost[kind] != 0 }

func (o *openNodes) enclosing[T syntax.Node]() T {
	var none T
	height := o.innermost[nodeKindOf(none)]
	if height == 0 {
		return none
	}
	found, _ := o.stack[height-1].(T)
	return found
}

func (o *openNodes) nearestCommand() syntax.Node {
	height := max(o.innermost[kindCallExpr], o.innermost[kindDeclClause], o.innermost[kindStmt])
	if height == 0 {
		return nil
	}
	return commandOfNode(o.stack[height-1])
}

func commandOfNode(n syntax.Node) syntax.Node {
	if stmt, ok := n.(*syntax.Stmt); ok {
		return stmt.Cmd
	}
	return n
}

func above(path []syntax.Node, depth int) syntax.Node {
	i := len(path) - 1 - depth
	if i < 0 {
		return nil
	}
	return path[i]
}

// stmtIndex finds stmt in a list, which holds its statements in the order of
// the text, or gives -1.
func stmtIndex(list []*syntax.Stmt, stmt *syntax.Stmt) int {
	at := parser.Offset(stmt.Pos())
	i, _ := slices.BinarySearchFunc(list, at, func(s *syntax.Stmt, at int) int { return parser.Offset(s.Pos()) - at })
	for ; i < len(list) && parser.Offset(list[i].Pos()) == at; i++ {
		if list[i] == stmt {
			return i
		}
	}
	return -1
}
