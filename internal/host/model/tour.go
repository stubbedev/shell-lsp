package model

import "github.com/stubbedev/shell-lsp/internal/host/model/rangemin"

type tourEntry struct {
	list  *list
	entry int32
}

type tourScan struct {
	group int32
	list  *list
}

const noVertex = 0

// A tour visits a ring depth first at one of its states. Vertex 0 stands above
// the first entry. Every step is a visit or a touch of what is visited already.
type tour struct {
	*forest
	ring     *ring
	moment   int
	lists    []*list
	began    []int32
	ended    []int32
	touches  []int32
	touching []int32
	opened   []int32
	groups   map[int32]int32
	entries  map[tourEntry]int32
	scans    map[tourScan][]int32
	earliest *rangemin.Minima
}

func (r *ring) tourAt(moment int) *tour {
	state := int(r.stateAt[moment])
	known := r.tours[state]
	if known == nil {
		known = &tour{
			forest: newForest(), ring: r, moment: moment, lists: make([]*list, 1), began: make([]int32, 1), ended: make([]int32, 1),
			groups: map[int32]int32{}, entries: map[tourEntry]int32{}, scans: map[tourScan][]int32{},
		}
		for _, v := range r.members {
			l := r.lists[v]
			if l == nil {
				continue
			}
			for entry, class := range r.sequence.all(l.sequenceAt(r.moments[moment].tick)) {
				if _, visited := known.entries[tourEntry{l, Narrow(entry)}]; !visited {
					known.enter(noVertex, tourEntry{l, Narrow(entry)}, class)
				}
			}
		}
		known.earliest = rangemin.New(len(known.touches), func(i int) int32 { return known.touches[i] })
		r.tours[state] = known
	}
	return known
}

func (t *tour) step(from, touched, opened int32) {
	t.touching = append(t.touching, from)
	t.touches = append(t.touches, touched)
	t.opened = append(t.opened, opened)
}

func (t *tour) visit(from int32, l *list) int32 {
	v := t.add(from)
	t.lists = append(t.lists, l)
	t.began, t.ended = append(t.began, Narrow(len(t.touches))), append(t.ended, 0)
	t.step(from, Never, v)
	return v
}

func (t *tour) touch(from, to int32) { t.step(from, t.began[to], to) }

func (t *tour) enter(from int32, e tourEntry, class int32) {
	v := t.visit(from, e.list)
	t.entries[e] = v
	for _, item := range t.ring.classes.all(class) {
		if item < 0 {
			continue
		}
		if g := item - 1; t.groups[g] != noVertex {
			t.touch(v, t.groups[g])
		} else {
			t.open(v, g)
		}
	}
	t.ended[v] = Narrow(len(t.touches))
}

func (t *tour) open(from, number int32) {
	v := t.visit(from, nil)
	t.groups[number] = v
	g := &t.ring.groups[number]
	for _, l := range t.ring.listsAt(g, t.moment) {
		classes := t.ring.sequence.all(l.sequenceAt(t.ring.moments[t.moment].tick))
		starts := make([]int32, len(classes)+1)
		for entry, class := range classes {
			starts[entry] = Narrow(len(t.touches))
			if t.ring.excludes(g, l, class) {
				continue
			}
			e := tourEntry{l, Narrow(entry)}
			if visited := t.entries[e]; visited != noVertex {
				t.touch(v, visited)
				continue
			}
			t.enter(v, e, class)
		}
		starts[len(classes)] = Narrow(len(t.touches))
		t.scans[tourScan{number, l}] = starts
	}
	t.ended[v] = Narrow(len(t.touches))
}

func (r *ring) excludes(g *group, l *list, class int32) bool {
	arm := -r.classes.items[class][1]
	return arm > noArm && g.file == l.file && l.arms.exclusive(g.arm, arm)
}

// Discovered is the group from which a visit that starts at a vertex first
// finds a definition, and the step at which it does.
func (t *tour) discovered(start int32, to definition, rank int32) (group, step int32) {
	step = Never
	for _, number := range to.list.holders {
		v := t.groups[number]
		starts, scanned := t.scans[tourScan{number, to.list}]
		if !scanned || t.began[v] < t.began[start] || t.ended[v] > t.ended[start] || t.ring.excluded(&t.ring.groups[number], to.list, to.at) {
			continue
		}
		if at := starts[rank]; at < step {
			group, step = v, at
		}
	}
	return group, step
}

// Trail is the way that a visit which starts at a definition of its own would
// take. Until it touches what this tour saw before, the two are the same, and
// from there it goes on as the tour did from that vertex.
func (t *tour) trail(from, to definition, moment int) (trail, bool) {
	tick := t.ring.moments[moment].tick
	entry, _ := t.ring.place(from.list, from.at, tick)
	start := t.entries[tourEntry{from.list, entry}]
	if entry == noEntry || start == noVertex {
		return trail{}, false
	}
	_, rank := t.ring.place(to.list, to.at, tick)
	group, step := t.discovered(start, to, rank)
	back, met := t.earliest.FirstBelow(int(t.began[start]), t.began[start])
	met = met && Narrow(back) < t.ended[start]
	if group != noVertex && (!met || step <= Narrow(back)) {
		return t.along(to.list, [][2]int32{{start, group}}), true
	}
	if !met {
		return trail{}, false
	}
	again := t.opened[back]
	group, step = t.discovered(again, to, rank)
	blocked, met := t.earliest.FirstBelow(int(t.began[again]), t.began[again])
	if group == noVertex || step > t.began[start] || met && step > Narrow(blocked) {
		return trail{}, false
	}
	return t.along(to.list, [][2]int32{{start, t.touching[back]}, {again, group}}), true
}

// Along names the definitions on paths of the tour, each given by its top and
// its bottom, and then the last one.
func (t *tour) along(last *list, paths [][2]int32) trail {
	type stretch struct{ bottom, depth, count int32 }
	var stretches []stretch
	length := int32(1)
	for _, path := range paths {
		top, bottom := path[0], path[1]
		if t.lists[bottom] == nil {
			bottom = t.parent[bottom]
		}
		depth := t.depth[top]
		if t.lists[top] == nil {
			depth++
		}
		count := max((t.depth[bottom]-depth)/2+1, 0)
		if t.depth[bottom] < depth {
			count = 0
		}
		stretches = append(stretches, stretch{bottom, depth, count})
		length += count
	}
	return trail{length: int(length), name: func(i int) string {
		at := Narrow(i)
		for _, s := range stretches {
			if at < s.count {
				return t.lists[t.ancestor(s.bottom, s.depth+2*at)].name()
			}
			at -= s.count
		}
		return last.name()
	}}
}
