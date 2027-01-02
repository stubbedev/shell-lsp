package model

// A forest holds nodes below one root, node 0, and climbs in a logarithmic
// number of steps.
type forest struct {
	parent []int32
	jump   []int32
	depth  []int32
}

func newForest() *forest {
	return &forest{parent: []int32{0}, jump: []int32{0}, depth: []int32{0}}
}

func (f *forest) add(parent int32) int32 {
	node, jump := Narrow(len(f.parent)), parent
	if over := f.jump[parent]; f.depth[parent]-f.depth[over] == f.depth[over]-f.depth[f.jump[over]] {
		jump = f.jump[over]
	}
	f.parent = append(f.parent, parent)
	f.jump = append(f.jump, jump)
	f.depth = append(f.depth, f.depth[parent]+1)
	return node
}

func (f *forest) ancestor(node, depth int32) int32 {
	for f.depth[node] > depth {
		if f.depth[f.jump[node]] >= depth {
			node = f.jump[node]
		} else {
			node = f.parent[node]
		}
	}
	return node
}

func (f *forest) meet(a, b int32) int32 {
	a, b = f.ancestor(a, f.depth[b]), f.ancestor(b, f.depth[a])
	for a != b {
		if f.jump[a] != f.jump[b] {
			a, b = f.jump[a], f.jump[b]
		} else {
			a, b = f.parent[a], f.parent[b]
		}
	}
	return a
}
