package lint

import (
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

// subtreeMemo answers whether a node for which a predicate holds is in a
// subtree. It remembers the answer for the nodes which can hold commands or
// words again, so that asking about a node and then about those nested in it
// judges each of them once.
type subtreeMemo struct {
	known map[syntax.Node]bool
}

func (m *subtreeMemo) any(root syntax.Node, pred func(syntax.Node) bool) bool {
	if found, ok := m.known[root]; ok {
		return found
	}
	found := false
	parser.Walk(root, func(n syntax.Node) bool {
		switch {
		case found || n == nil:
			return false
		case n != root && nests(n):
			found = m.any(n, pred)
			return false
		}
		found = pred(n)
		return !found
	})
	if nests(root) {
		if m.known == nil {
			m.known = map[syntax.Node]bool{}
		}
		m.known[root] = found
	}
	return found
}

func nests(n syntax.Node) bool {
	switch n.(type) {
	case *syntax.CmdSubst, *syntax.ProcSubst, *syntax.ParamExp, *syntax.ArithmExp, *syntax.BinaryCmd, *syntax.Block, *syntax.Subshell,
		*syntax.IfClause, *syntax.WhileClause, *syntax.ForClause, *syntax.CaseClause, *syntax.FuncDecl, *syntax.ArrayExpr:
		return true
	}
	return false
}
