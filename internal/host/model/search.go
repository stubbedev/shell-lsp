package model

// A Search finds wanted definitions among those that many references of a
// module lead to. It looks at each definition once.
type Search struct {
	router *router
	wanted func(Target) bool
	routes map[*route]*Matches
	shared map[*reading]Matches
	own    map[reading]Matches
}

// Matches are the wanted definitions of one reference.
type Matches struct {
	First   Target
	Count   int
	Builtin *Builtin
}

func (m Matches) Found() bool { return m.Count > 0 || m.Builtin != nil }

func (m Matches) and(other Matches) Matches {
	if m.Count == 0 {
		m.First = other.First
	}
	m.Count += other.Count
	return m
}

func (m *Module) Search(wanted func(Target) bool) *Search {
	return &Search{router: newRouter(m), wanted: wanted, routes: map[*route]*Matches{}, shared: map[*reading]Matches{}, own: map[reading]Matches{}}
}

func (s *Search) Of(file int, ref Ref) Matches {
	rt := s.router.route(file, &ref)
	known := s.routes[rt]
	if known == nil {
		found := s.along(rt)
		found.Builtin = rt.builtin
		known = &found
		s.routes[rt] = known
	}
	return *known
}

func (s *Search) along(rt *route) Matches {
	var out Matches
	if len(rt.homes) > 0 || rt.overlaps() {
		for _, t := range rt.targets() {
			if s.wanted(t) {
				out = out.and(Matches{First: t, Count: 1})
			}
		}
		return out
	}
	if len(rt.shared) > 0 {
		at := &rt.shared[0]
		found, known := s.shared[at]
		if !known {
			for _, r := range rt.shared {
				found = found.and(s.in(rt.module, r))
			}
			s.shared[at] = found
		}
		out = found
	}
	for _, r := range rt.readings {
		if rt.module != s.router.direct.module {
			out = out.and(s.in(rt.module, r))
			continue
		}
		found, known := s.own[r]
		if !known {
			found = s.in(rt.module, r)
			s.own[r] = found
		}
		out = out.and(found)
	}
	return out
}

func (s *Search) in(m *Module, r reading) Matches {
	var out Matches
	m.read(r, func(t Target, _ *Symbol) bool {
		if s.wanted(t) {
			out = out.and(Matches{First: t, Count: 1})
		}
		return true
	})
	return out
}
