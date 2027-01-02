package lint

import "github.com/stubbedev/shell-lsp/internal/shell/syntax"

// pathMemo keeps what a rule derives from the nodes above the walk, so that
// each of them is judged once however many nodes below it ask.
type pathMemo[T any] struct {
	path   []syntax.Node
	values []T
}

// along gives the value of the last node of path. derive makes the value of the
// node which path ends in from that of the one above it.
func (m *pathMemo[T]) along(path []syntax.Node, derive func(outer T, path []syntax.Node) T) T {
	kept := min(len(m.path), len(path))
	for kept > 0 && m.path[kept-1] != path[kept-1] {
		kept--
	}
	m.path, m.values = m.path[:kept], m.values[:kept]
	var value T
	if kept > 0 {
		value = m.values[kept-1]
	}
	for i := kept; i < len(path); i++ {
		value = derive(value, path[:i+1])
		m.path, m.values = append(m.path, path[i]), append(m.values, value)
	}
	return value
}
