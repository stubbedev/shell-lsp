package rangemin

import "math"

// None is the smallest value where there is none.
const None = math.MaxInt32

// Minima answer for the smallest value of a range, and for the first value
// of a range that is below another one.
type Minima struct {
	size int
	tree []int32
}

func New(count int, value func(i int) int32) *Minima {
	m := &Minima{size: 1}
	for m.size < count {
		m.size *= 2
	}
	m.tree = make([]int32, 2*m.size)
	for i := range m.size {
		m.tree[m.size+i] = None
		if i < count {
			m.tree[m.size+i] = value(i)
		}
	}
	for i := m.size - 1; i > 0; i-- {
		m.tree[i] = min(m.tree[2*i], m.tree[2*i+1])
	}
	return m
}

func (m *Minima) Set(i int, value int32) {
	at := m.size + i
	for m.tree[at] = value; at > 1; at /= 2 {
		m.tree[at/2] = min(m.tree[at], m.tree[at^1])
	}
}

func (m *Minima) FirstBelow(from int, bound int32) (int, bool) {
	at := m.size + from
	if from >= m.size {
		return 0, false
	}
	for m.tree[at] >= bound {
		for at&1 == 1 {
			at >>= 1
		}
		if at == 0 {
			return 0, false
		}
		at++
	}
	for at < m.size {
		at *= 2
		if m.tree[at] >= bound {
			at++
		}
	}
	return at - m.size, true
}

func (m *Minima) Least(from, until int) int32 {
	out := int32(None)
	for a, b := m.size+from, m.size+until; a < b; a, b = a/2, b/2 {
		if a&1 == 1 {
			out = min(out, m.tree[a])
			a++
		}
		if b&1 == 1 {
			b--
			out = min(out, m.tree[b])
		}
	}
	return out
}
