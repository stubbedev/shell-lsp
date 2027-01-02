package hostnav

import (
	"cmp"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/model/rangemin"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type CallSite struct {
	Peer  Extent
	Name  string
	Kind  model.Kind
	File  *workspace.File
	Spans []textspan.Span
}

func (g *Group) callable(kind model.Kind) bool {
	return kind.Namespace() == g.Language.Recursion().Kind.Namespace()
}

func (g *Group) CallTarget(offset int) (Symbol, bool) {
	sym, ok := g.At(offset)
	if !ok || !sym.Defined() || len(sym.targets) == 0 {
		return Symbol{}, false
	}
	if !g.callable(sym.Kind) && !g.isScript(sym.targets[0]) {
		return Symbol{}, false
	}
	return sym, true
}

func (g *Group) SymbolAt(path string, offset int) (Symbol, bool) {
	for _, module := range g.modules() {
		for f, ix := range module.Files {
			file := g.fileOf(module, f)
			if file == nil || file.Path != path {
				continue
			}
			for i, s := range ix.Symbols {
				if s.Selection.Start != offset {
					continue
				}
				t := model.Target{Module: module, File: f, Symbol: i}
				if g.callable(s.Kind) || g.isScript(t) {
					return Symbol{Name: s.Name, Kind: s.Kind, Span: s.Selection, id: identityOf(t), targets: []model.Target{t}}, true
				}
			}
		}
	}
	return Symbol{}, false
}

type Extent struct {
	File      *workspace.File
	Span      textspan.Span
	Selection textspan.Span
}

func (g *Group) Extent(sym Symbol) Extent {
	if !sym.Defined() {
		panic("hostnav: " + sym.Name + " has no declaration")
	}
	t := sym.targets[0]
	return Extent{File: g.fileOf(t.Module, t.File), Span: t.Info().Span, Selection: t.Info().Selection}
}

// A site is a place that calls something. Only scripts are called from the
// shells of a Nix file.
type site struct {
	caller  model.Target
	ref     model.Ref
	scripts bool
	file    *workspace.File
	span    textspan.Span
}

func (g *Group) sites(module *model.Module) []site {
	var out []site
	for f, ix := range module.Files {
		file := g.fileOf(module, f)
		for _, r := range ix.Refs {
			if r.Owner >= 0 && g.callable(r.Kind) && g.callable(ix.Symbols[r.Owner].Kind) {
				out = append(out, site{caller: model.Target{Module: module, File: f, Symbol: int(r.Owner)}, ref: r, file: file, span: r.Span})
			}
		}
		if g.builder != nil {
			out = append(out, g.nixSites(module, f)...)
			continue
		}
		owners := owners(ix, firstDeclared, func(_ int, s *model.Symbol) bool { return g.callable(s.Kind) })
		for _, region := range regions(file) {
			owner, owned := owners.Lowest(region.shell.Span)
			if !owned {
				continue
			}
			for _, c := range region.calls {
				out = append(out, site{caller: model.Target{Module: module, File: f, Symbol: int(owner)}, ref: c, file: file, span: c.Span})
			}
		}
	}
	return out
}

func owners(ix *model.Index, rank func(i int) int32, owns func(i int, s *model.Symbol) bool) *rangemin.Enclosures {
	var items []rangemin.Enclosure
	for i := range ix.Symbols {
		if s := &ix.Symbols[i]; owns(i, s) {
			items = append(items, rangemin.Enclosure{Span: s.Span, Rank: rank(i)})
		}
	}
	return rangemin.NewEnclosures(items)
}

func (g *Group) nixSites(module *model.Module, f int) []site {
	ix := module.Files[f]
	file := g.fileOf(module, f)
	running := slices.DeleteFunc(slices.Clone(g.allRegions(module, f)), func(r region) bool { return len(r.commands) == 0 })
	if len(running) == 0 {
		return nil
	}
	named := func(_ int, s *model.Symbol) bool {
		return !s.Hidden && s.Kind != model.KindModule && s.Kind != model.KindParameter
	}
	innermost := owners(ix, lastDeclared, named)
	calling := owners(ix, lastDeclared, func(i int, s *model.Symbol) bool {
		return named(i, s) && (g.callable(s.Kind) || g.isScript(model.Target{Module: module, File: f, Symbol: i}))
	})
	order := make([]int, len(running))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return cmp.Compare(running[a].shell.Span.Start, running[b].shell.Span.Start) })
	callers := make([]int, len(running))
	for _, i := range order {
		span := running[i].shell.Span
		owner, owned := calling.Lowest(span)
		if !owned {
			owner, owned = innermost.Lowest(span)
		}
		callers[i] = model.NoSymbol
		if owned {
			callers[i] = int(-owner)
		}
	}
	var out []site
	hits := headHits(ix, running)
	for i, r := range running {
		if callers[i] == model.NoSymbol {
			continue
		}
		for _, cmd := range r.commands {
			if cmd.hole == nil {
				continue
			}
			if hit, found := hits[cmd.hole.Head.Start]; found && !hit.Declaration {
				ref := model.Ref{Name: hit.Name, Kind: hit.Kind, Scope: hit.Scope, Call: model.Qualified(hit.Qualifier)}
				out = append(out, site{caller: model.Target{Module: module, File: f, Symbol: callers[i]}, ref: ref, scripts: true, file: file, span: cmd.span})
			}
		}
	}
	return out
}

func firstDeclared(i int) int32 { return model.Narrow(i) }

func lastDeclared(i int) int32 { return -model.Narrow(i) }

// HeadHits are what stands at the heads of the commands that come from Nix.
func headHits(ix *model.Index, running []region) map[int]model.Hit {
	var heads []int
	for _, r := range running {
		for _, cmd := range r.commands {
			if cmd.hole != nil {
				heads = append(heads, cmd.hole.Head.Start)
			}
		}
	}
	slices.Sort(heads)
	return ix.Hits(slices.Compact(heads))
}

func (g *Group) symbolOf(t model.Target) Symbol {
	s := t.Info()
	return Symbol{Name: s.Name, Kind: s.Kind, Span: s.Selection, id: identityOf(t), targets: []model.Target{t}}
}

func (g *Group) Incoming(sym Symbol) []CallSite {
	sites := newCallSites(g)
	for _, module := range g.modules() {
		all := module.Search(sym.names)
		scripts := module.Search(func(t model.Target) bool { return sym.names(t) && g.isScript(t) })
		for _, c := range g.sites(module) {
			among := all
			if c.scripts {
				among = scripts
			}
			sites.add(c.caller, c, among.Of(c.caller.File, c.ref).Count)
		}
	}
	return sites.sorted()
}

func (g *Group) Outgoing(sym Symbol) []CallSite {
	sites := newCallSites(g)
	for _, module := range g.modules() {
		if module != sym.id.module {
			continue
		}
		for _, c := range g.sites(module) {
			if identityOf(c.caller) != sym.id {
				continue
			}
			for _, t := range module.Resolve(c.caller.File, c.ref).Targets {
				if !c.scripts || g.isScript(t) {
					sites.add(t, c, 1)
				}
			}
		}
	}
	return sites.sorted()
}

type callSites struct {
	group  *Group
	byPeer map[identity]*CallSite
	order  []identity
}

func newCallSites(g *Group) *callSites {
	return &callSites{group: g, byPeer: map[identity]*CallSite{}}
}

// Add lists a place once for every definition it may call.
func (c *callSites) add(peer model.Target, from site, times int) {
	if times == 0 {
		return
	}
	id := identityOf(peer)
	known, seen := c.byPeer[id]
	if !seen {
		s := c.group.symbolOf(peer)
		known = &CallSite{Peer: c.group.Extent(s), Name: s.Name, Kind: s.Kind, File: from.file}
		c.byPeer[id] = known
		c.order = append(c.order, id)
	}
	for range times {
		known.Spans = append(known.Spans, from.span)
	}
}

func (c *callSites) sorted() []CallSite {
	out := make([]CallSite, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, *c.byPeer[id])
	}
	slices.SortFunc(out, func(a, b CallSite) int {
		return cmp.Or(cmp.Compare(a.Peer.File.Path, b.Peer.File.Path), cmp.Compare(a.Peer.Selection.Start, b.Peer.Selection.Start))
	})
	return out
}
