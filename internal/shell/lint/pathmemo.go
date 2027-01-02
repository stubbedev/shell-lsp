package lint

import "github.com/stubbedev/shell-lsp/internal/shell/syntax"

// pathMemo keeps what a rule derives from the nodes above the walk, so that
// each of them is judged once however many nodes below it ask.
type pathMemo[T any] struct {
	path   []syntax.Node
	values []T
}

func (m *pathMemo[T]) along(path []syntax.Node, derive func(outer T, owner, n syntax.Node) T) T {
	kept := min(len(m.path), len(path))
	for kept > 0 && m.path[kept-1] != path[kept-1] {
		kept--
	}
	m.path, m.values = m.path[:kept], m.values[:kept]
	var value T
	var owner syntax.Node
	if kept > 0 {
		value, owner = m.values[kept-1], m.path[kept-1]
	}
	for _, n := range path[kept:] {
		value, owner = derive(value, owner, n), n
		m.path, m.values = append(m.path, n), append(m.values, value)
	}
	return value
}
