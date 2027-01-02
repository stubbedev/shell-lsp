package model

import "slices"

type definition struct {
	list *list
	at   int
}

// Entry is the first definition that a group finds on its own cycles.
func (r *ring) entry(g int32, moment int) definition {
	key := [2]int32{g, Narrow(moment)}
	known, seen := r.entries[key]
	if !seen {
		known = r.enter(&r.groups[g], moment)
		r.entries[key] = known
	}
	return known
}

func (r *ring) enter(g *group, moment int) definition {
	live := r.live(g, moment)
	for _, l := range r.listsAt(g, moment) {
		for at := range l.candidates(r.moments[moment].tick) {
			from := l.node
			if l.tree != nil {
				from = l.tree.leaf(at)
			}
			if live[from] && !r.excluded(g, l, at) && slices.ContainsFunc(l.uses[at], func(u use) bool {
				return r.sets.has(u.when, moment) && r.graph.cyclicAt(u.edge, moment)
			}) {
				return definition{l, at}
			}
		}
	}
	panic("model: a group on a cycle finds no definition on it")
}

// Live is the nodes that a group leads to along its cycles, up to definitions.
func (r *ring) live(g *group, moment int) map[int32]bool {
	seen := map[int32]bool{g.node: true}
	open := []int32{g.node}
	for len(open) > 0 {
		v := open[len(open)-1]
		open = open[:len(open)-1]
		for _, edge := range r.graph.out[v] {
			if to := r.graph.edges[edge].to; !seen[to] && !r.used[to] && r.graph.cyclicAt(edge, moment) {
				seen[to] = true
				open = append(open, to)
			}
		}
	}
	return seen
}

// Trail follows the references in order from the entry of a group to the
// definition that uses it. A short search of its own comes first, as most
// trails are short. Long ones are read off one tour of the whole ring.
func (r *ring) trail(to definition, g int32, moment int) trail {
	from := r.entry(g, moment)
	if from == to {
		return trail{length: 1, name: func(int) string { return to.list.name() }}
	}
	const brief = 128
	s := r.search(to, moment, brief)
	if !s.from(from) {
		if long, found := r.tourAt(moment).trail(from, to, moment); found {
			return long
		}
		s = r.search(to, moment, Never)
		if !s.from(from) {
			panic("model: a definition on a cycle is not reached from its own references")
		}
	}
	return trail{length: len(s.path), name: func(i int) string { return s.path[i].list.name() }}
}

// A search looks for one definition depth first.
type search struct {
	*ring
	to      definition
	moment  int
	steps   int
	groups  map[int32]bool
	visited map[definition]bool
	path    []definition
}

func (r *ring) search(to definition, moment, steps int) *search {
	return &search{ring: r, to: to, moment: moment, steps: steps, groups: map[int32]bool{}, visited: map[definition]bool{}}
}

func (s *search) from(d definition) bool {
	s.visited[d] = true
	s.path = append(s.path, d)
	for _, u := range d.list.uses[d.at] {
		if !s.groups[u.group] && s.sets.has(u.when, s.moment) && s.through(u.group) {
			return true
		}
		if s.steps < 0 {
			return false
		}
	}
	s.path = s.path[:len(s.path)-1]
	return false
}

func (s *search) through(number int32) bool {
	s.groups[number] = true
	g := &s.ring.groups[number]
	lists := s.listsAt(g, s.moment)
	holds := slices.Contains(lists, s.to.list) && !s.excluded(g, s.to.list, s.to.at)
	if holds && !slices.ContainsFunc(s.to.list.holders, func(other int32) bool { return !s.groups[other] }) {
		s.path = append(s.path, s.to)
		return true
	}
	for _, l := range lists {
		for at := range l.candidates(s.moments[s.moment].tick) {
			if s.steps--; s.steps < 0 {
				return false
			}
			d := definition{l, at}
			if holds && d == s.to {
				s.path = append(s.path, d)
				return true
			}
			if s.visited[d] || s.excluded(g, l, at) || !slices.ContainsFunc(l.uses[at], func(u use) bool { return !s.groups[u.group] }) {
				continue
			}
			if s.from(d) {
				return true
			}
			if s.steps < 0 {
				return false
			}
		}
	}
	return false
}
