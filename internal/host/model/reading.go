package model

import (
	"cmp"
	"slices"
	"sort"
)

// An Inclusion is the offset at which a file of the module reads another.
type Inclusion struct {
	File, At, Target int
}

// A stretch is a part of a file that is read without a break. Shift is what
// its offsets and its ticks differ by.
type stretch struct {
	from  int32
	until int32
	shift int32
}

// A clock numbers the offsets of every file in the order in which the files are
// read. A file that is read more than once counts where it is read first. What is
// certain is read whatever the conditions are.
type clock struct {
	stretches [][]stretch
	once      []bool
	certain   []bool
}

func (m *Module) clock() *clock {
	m.reading.Do(func() { m.ticks = newClock(m) })
	return m.ticks
}

func newClock(m *Module) *clock {
	c := &clock{stretches: make([][]stretch, len(m.Files)), once: make([]bool, len(m.Files)), certain: make([]bool, len(m.Files))}
	targets := make([][]Inclusion, len(m.Files))
	times := make([]int, len(m.Files))
	for _, inc := range m.Inclusions {
		targets[inc.File] = append(targets[inc.File], inc)
		times[inc.Target]++
	}
	roots := 0
	for _, n := range times {
		if n == 0 {
			roots++
		}
	}
	now := int32(0)
	var read func(file int, once, certain bool)
	read = func(file int, once, certain bool) {
		c.once[file], c.certain[file] = once, once && certain
		from := int32(0)
		pass := func(until int32) {
			c.stretches[file] = append(c.stretches[file], stretch{from: from, until: until, shift: now - from})
			now, from = now+until-from+1, until+1
		}
		slices.SortStableFunc(targets[file], func(a, b Inclusion) int { return cmp.Compare(a.At, b.At) })
		for _, inc := range targets[file] {
			if at := Narrow(inc.At); at >= from {
				pass(at)
			}
			if c.stretches[inc.Target] == nil && inc.Target != file {
				read(inc.Target, once && times[inc.Target] == 1, certain && !m.Files[file].conditional(inc.At))
			}
		}
		if until := Narrow(m.Files[file].extent()); until >= from || c.stretches[file] == nil {
			pass(max(until, from))
		}
	}
	for _, root := range []bool{true, false} {
		for file := range m.Files {
			if c.stretches[file] == nil && (times[file] == 0 || !root) {
				read(file, root && roots == 1, true)
			}
		}
	}
	return c
}

// Extent is the last offset that an index speaks of.
func (ix *Index) extent() int {
	last := 0
	for i := range ix.Symbols {
		last = max(last, ix.Symbols[i].Span.End)
	}
	for i := range ix.Refs {
		last = max(last, ix.Refs[i].Span.End, int(ix.Refs[i].Since))
	}
	return last
}

// Conditional tells whether an offset is read only on a condition. The spans are
// in order and apart from each other.
func (ix *Index) conditional(offset int) bool {
	i := sort.Search(len(ix.Conditional), func(i int) bool { return ix.Conditional[i].End > offset })
	return i < len(ix.Conditional) && ix.Conditional[i].Start <= offset
}

func (c *clock) tick(file, offset int32) int32 {
	read := c.stretches[file]
	i := sort.Search(len(read), func(i int) bool { return read[i].until >= offset })
	return read[min(i, len(read)-1)].shift + offset
}

// Horizon is the offset up to which a file is read at a tick.
func (c *clock) horizon(file, tick int32) int32 {
	read := c.stretches[file]
	i := sort.Search(len(read), func(i int) bool { return read[i].from+read[i].shift > tick })
	switch i {
	case 0:
		return 0
	case len(read):
		return anytime
	}
	return min(tick-read[i-1].shift, read[i-1].until)
}
