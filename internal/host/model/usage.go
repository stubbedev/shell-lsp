package model

import "iter"

type Usage map[Target]bool

type claimant struct{ file, symbol int32 }

var nobody = claimant{symbol: NoSymbol}

type claim struct {
	by      claimant
	horizon int32
}

// The widest claim and the widest one of anybody else answer for every
// definition whether something other than itself claims it.
type claims struct{ widest, other claim }

func (c *claims) add(n claim) {
	switch {
	case n.horizon <= c.other.horizon:
	case c.widest.horizon == 0 || n.by == c.widest.by:
		c.widest = claim{n.by, max(n.horizon, c.widest.horizon)}
	case n.horizon > c.widest.horizon:
		c.widest, c.other = n, c.widest
	default:
		c.other = n
	}
}

func (c *claims) horizonBesides(self claimant) int32 {
	if c.widest.by == self {
		return c.other.horizon
	}
	return c.widest.horizon
}

type claimKey struct {
	from     definitions
	admits   admission
	exported bool
}

type usageScan struct {
	module  *Module
	router  *router
	claimed map[claimKey]*claims
	routed  map[*route]*claims
	shared  map[*reading]*claims
	used    Usage
}

func (m *Module) Usage() Usage { return m.UsageWith(func(func(int, Ref) bool) {}) }

func (m *Module) UsageWith(readByShells iter.Seq2[int, Ref]) Usage {
	u := &usageScan{module: m, router: newRouter(m), claimed: map[claimKey]*claims{}, used: Usage{}}
	u.routed, u.shared = map[*route]*claims{}, map[*reading]*claims{}
	for f, ix := range m.Files {
		for i := range ix.Refs {
			r := &ix.Refs[i]
			by := nobody
			if r.Edge {
				by = claimant{file: Narrow(f), symbol: r.Owner}
			}
			u.claim(u.router.route(f, r), by, false)
		}
	}
	u.routed, u.shared = map[*route]*claims{}, map[*reading]*claims{}
	for f, r := range readByShells {
		u.claim(u.router.route(f, &r), nobody, true)
	}
	u.settle()
	return u.used
}

func (u *usageScan) claim(rt *route, by claimant, exported bool) {
	if rt.module != u.module {
		return
	}
	prior := u.routed[rt]
	if prior == nil {
		prior = &claims{}
		u.routed[rt] = prior
	}
	before := *prior
	if prior.add(claim{by, anytime}); *prior == before {
		return
	}
	for _, t := range rt.homes {
		if s := t.Info(); (by != claimant{Narrow(t.File), Narrow(t.Symbol)}) && (!exported || u.exports(t.File, &s)) {
			u.used[t] = true
		}
	}
	u.claimAll(rt.readings, by, exported)
	if len(rt.shared) == 0 {
		return
	}
	shared := u.shared[&rt.shared[0]]
	if shared == nil {
		shared = &claims{}
		u.shared[&rt.shared[0]] = shared
	}
	before = *shared
	if shared.add(claim{by, anytime}); *shared != before {
		u.claimAll(rt.shared, by, exported)
	}
}

func (u *usageScan) claimAll(readings []reading, by claimant, exported bool) {
	for _, r := range readings {
		key := claimKey{from: r.from, admits: r.admits, exported: exported}
		c := u.claimed[key]
		if c == nil {
			c = &claims{}
			u.claimed[key] = c
		}
		horizon := r.horizon
		if horizon == 0 {
			horizon = anytime
		}
		c.add(claim{by, horizon})
	}
}

func (u *usageScan) exports(file int, s *Symbol) bool {
	return s.Exported || u.module.Files[file].ExportAll
}

func (u *usageScan) settle() {
	for key, c := range u.claimed {
		ix := u.module.Files[key.from.file]
		for _, i := range u.module.listed(key.from) {
			s := &ix.Symbols[i]
			horizon := c.horizonBesides(claimant{key.from.file, i})
			if horizon > 0 && key.admits.admits(s, horizon) && (!key.exported || u.exports(int(key.from.file), s)) {
				u.used[Target{Module: u.module, File: int(key.from.file), Symbol: int(i)}] = true
			}
		}
	}
}
