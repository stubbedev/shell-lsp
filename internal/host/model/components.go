package model

import "iter"

type components struct {
	of      []int32
	members [][]int32
}

// Every component comes after the components it leads to.
func newComponents(count int, next func(v int32) iter.Seq[int32]) components {
	out := components{of: make([]int32, count)}
	const open = -1
	order := make([]int32, count)
	low := make([]int32, count)
	var stack []int32
	visited := int32(0)
	var connect func(v int32)
	connect = func(v int32) {
		visited++
		order[v], low[v], out.of[v] = visited, visited, open
		stack = append(stack, v)
		for w := range next(v) {
			switch {
			case order[w] == 0:
				connect(w)
				low[v] = min(low[v], low[w])
			case out.of[w] == open:
				low[v] = min(low[v], order[w])
			}
		}
		if low[v] != order[v] {
			return
		}
		first := len(stack) - 1
		for stack[first] != v {
			first--
		}
		id := Narrow(len(out.members))
		members := make([]int32, len(stack)-first)
		copy(members, stack[first:])
		for _, w := range members {
			out.of[w] = id
		}
		out.members = append(out.members, members)
		stack = stack[:first]
	}
	for v := range Narrow(count) {
		if order[v] == 0 {
			connect(v)
		}
	}
	return out
}
