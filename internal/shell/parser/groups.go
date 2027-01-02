package parser

type groups struct {
	members []uint32
	starts  []uint32
}

func number(i int) uint32 {
	return uint32(i) //nolint:gosec // G115: i counts things found in a text whose offsets fit 32 bits
}

func groupBy(groupOf []uint32, count int) groups {
	g := groups{members: make([]uint32, len(groupOf)), starts: make([]uint32, count+1)}
	for _, group := range groupOf {
		g.starts[group+1]++
	}
	for i := range count {
		g.starts[i+1] += g.starts[i]
	}
	next := make([]uint32, count)
	copy(next, g.starts)
	for member, group := range groupOf {
		g.members[next[group]] = number(member)
		next[group]++
	}
	return g
}

func (g groups) of(group uint32) []uint32 {
	return g.members[g.starts[group]:g.starts[group+1]]
}
