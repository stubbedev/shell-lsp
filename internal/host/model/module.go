package model

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
)

type Module struct {
	Files      []*Index
	Submodules map[string]*Module
	Complete   bool
	Builtins   Builtins
	Linker     func() Links

	linking sync.Once
	links   Links
	names   *NameTable
}

type Home struct {
	File  int
	Scope Scope
}

type Links interface {
	Homes(file int, scope Scope, name string) ([]Home, bool)
	Shared(file int, scope Scope, name string) (Home, bool)
	Refusal(file, symbol int) (string, bool)
	Conflict(file, symbol int, newName string) string
	Sources(file, symbol int) []string
	Script(file, symbol int) (Script, bool)
	Shells(file int) []Shell
	Installable(path []string) []Home
	Package(name string) []Home
}

func (m *Module) Links() Links {
	if m.Linker == nil {
		return nil
	}
	m.linking.Do(func() { m.links = m.Linker() })
	return m.links
}

type Place struct {
	File int32
	Item int32
}

type NameTable struct {
	building sync.Once
	symbols  placesByName
	refs     placesByName
}

func (t *NameTable) of(m *Module) *NameTable {
	t.building.Do(func() {
		t.symbols = newPlaces(m.Files, func(ix *Index, visit func(name string, item int)) {
			for i := range ix.Symbols {
				visit(ix.Symbols[i].Name, i)
			}
		})
		t.refs = newPlaces(m.Files, func(ix *Index, visit func(name string, item int)) {
			for i := range ix.Refs {
				visit(ix.Refs[i].Name, i)
			}
		})
	})
	return t
}

type placeRun struct{ start, end int32 }

type placesByName struct {
	runs   map[string]placeRun
	places []Place
}

func newPlaces(files []*Index, items func(ix *Index, visit func(name string, item int))) placesByName {
	counts := map[string]int32{}
	total := int32(0)
	for _, ix := range files {
		items(ix, func(name string, _ int) {
			counts[name]++
			total++
		})
	}
	out := placesByName{runs: make(map[string]placeRun, len(counts)), places: make([]Place, total)}
	next := int32(0)
	for f, ix := range files {
		items(ix, func(name string, item int) {
			run, seen := out.runs[name]
			if !seen {
				run = placeRun{start: next, end: next}
				next += counts[name]
			}
			out.places[run.end] = Place{File: Narrow(f), Item: Narrow(item)}
			run.end++
			out.runs[name] = run
		})
	}
	return out
}

func (p placesByName) named(name string) []Place {
	run := p.runs[name]
	return p.places[run.start:run.end]
}

func (m *Module) ShareNames(t *NameTable) { m.names = t }

func (m *Module) table() *NameTable {
	if m.names == nil {
		m.names = &NameTable{}
	}
	return m.names.of(m)
}

func (m *Module) SymbolsNamed(name string) []Place { return m.table().symbols.named(name) }

func (m *Module) RefsNamed(name string) []Place { return m.table().refs.named(name) }

var linkedNamespaces = [...]Namespace{NamespaceAttributes, NamespaceFunctions, NamespaceValues}

func (m *Module) AtHomes(homes []Home, name string) []Target {
	var out []Target
	for _, h := range homes {
		ix := m.Files[h.File]
		for _, ns := range linkedNamespaces {
			for _, i := range ix.namedIn(ns, name, h.Scope) {
				out = append(out, Target{Module: m, File: h.File, Symbol: int(i)})
			}
		}
	}
	slices.SortFunc(out, func(a, b Target) int { return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Symbol, b.Symbol)) })
	return slices.Compact(out)
}

type Target struct {
	Module *Module
	File   int
	Symbol int
}

func (t Target) Info() Symbol { return t.Module.Files[t.File].Symbols[t.Symbol] }

type Resolution struct {
	Targets []Target
	Builtin *Builtin
	Missing bool
}

func (r Resolution) Found() bool { return len(r.Targets) > 0 || r.Builtin != nil }

type reach uint8

const (
	reachAncestors reach = iota
	reachScope
)

func (m *Module) Resolve(file int, ref Ref) Resolution { return m.resolve(file, ref, reachAncestors) }

func (m *Module) resolve(file int, ref Ref, within reach) Resolution {
	if links := m.Links(); links != nil {
		if homes, linked := links.Homes(file, ref.Scope, ref.Name); linked {
			return Resolution{Targets: m.AtHomes(homes, ref.Name)}
		}
	}
	module := m
	for _, name := range ref.Qualifier() {
		sub := module.Submodules[name]
		if sub == nil {
			return Resolution{Missing: true}
		}
		module = sub
	}
	if _, declared := module.Submodules[ref.Name]; ref.ModuleFirst && declared {
		ref.Kind = KindModule
	}
	if ref.Kind == KindModule {
		sub, ok := module.Submodules[ref.Name]
		if ok && sub == nil {
			return Resolution{Missing: true}
		}
		return Resolution{Targets: module.lookup(-1, ref.Name, NamespaceModules, Global, 0, within)}
	}
	ns := ref.Kind.Namespace()
	scope := ref.Scope
	from := file
	if ref.Qualified() {
		scope, from = Global, -1
	}
	if targets := module.lookup(from, ref.Name, ns, scope, int(ref.Horizon), within); len(targets) > 0 {
		return Resolution{Targets: targets}
	}
	if b, ok := m.Builtins.Lookup(ref.Kind, ref.Name); ok {
		return Resolution{Builtin: &b}
	}
	return Resolution{}
}

func (m *Module) lookup(file int, name string, ns Namespace, scope Scope, horizon int, within reach) []Target {
	if members := m.members(file, scope); len(members) > 0 {
		if within == reachScope || !m.Files[file].scopedName(ns, name) {
			return m.global(name, ns)
		}
		var out []Target
		for _, member := range members {
			for _, t := range m.lookup(file, name, ns, member, horizon, within) {
				if !slices.Contains(out, t) {
					out = append(out, t)
				}
			}
		}
		return out
	}
	if file >= 0 && scope != Global {
		var local []Target
		for _, i := range m.Files[file].namedIn(ns, name, scope) {
			if s := &m.Files[file].Symbols[i]; !s.Inert && (horizon == 0 || s.Span.End <= horizon) {
				local = append(local, Target{Module: m, File: file, Symbol: int(i)})
			}
		}
		if len(local) > 0 {
			return local
		}
		if within == reachScope {
			return m.global(name, ns)
		}
		if inherited := m.inherited(file, m.Files[file].Extends, name, ns, scope); len(inherited) > 0 {
			return inherited
		}
		if !m.Files[file].scopedName(ns, name) {
			return m.global(name, ns)
		}
		if inherited := m.inherited(file, m.Files[file].Inherits, name, ns, scope); len(inherited) > 0 {
			return append(m.global(name, ns), inherited...)
		}
	}
	return m.global(name, ns)
}

func (m *Module) members(file int, scope Scope) []Scope {
	if file < 0 || scope == Global {
		return nil
	}
	return m.Files[file].Members[scope]
}

func (m *Module) global(name string, ns Namespace) []Target {
	var out []Target
	for f, ix := range m.Files {
		for _, i := range ix.namedIn(ns, name, Global) {
			out = append(out, Target{Module: m, File: f, Symbol: int(i)})
		}
	}
	return out
}

func (m *Module) inherited(file int, parentsOf map[Scope][]Scope, name string, ns Namespace, scope Scope) []Target {
	ix := m.Files[file]
	if len(ix.named(ns, name)) == 0 {
		return nil
	}
	seen := map[Scope]bool{scope: true}
	parents := slices.Clone(parentsOf[scope])
	for len(parents) > 0 {
		parent := parents[0]
		parents = parents[1:]
		if seen[parent] {
			continue
		}
		seen[parent] = true
		var found []Target
		for _, i := range ix.namedIn(ns, name, parent) {
			if s := &ix.Symbols[i]; !s.Local && !s.Inert {
				found = append(found, Target{Module: m, File: file, Symbol: int(i)})
			}
		}
		if len(found) > 0 {
			return found
		}
		parents = append(parents, parentsOf[parent]...)
	}
	return nil
}

type Usage map[Target]bool

func (m *Module) Usage() Usage {
	used := Usage{}
	for f, ix := range m.Files {
		for _, r := range ix.Refs {
			for _, t := range m.Resolve(f, r).Targets {
				if !r.Edge || int(r.Owner) != t.Symbol || t.File != f {
					used[t] = true
				}
			}
		}
	}
	return used
}

type moment struct {
	file, offset int
}

var whenever = moment{file: -1}

func (t Target) before(at moment) bool {
	return at == whenever || t.File != at.file || t.Info().Span.End <= at.offset
}

func (r Ref) expandedAt(file int, at moment) bool {
	return r.Since != Never && (at.file != file || int(r.Since) <= at.offset)
}

func (d Deferred) failsAt(file int, at moment) bool {
	return slices.ContainsFunc(d.Fails, func(w Window) bool {
		if at.file != file {
			return w.Until == 0
		}
		return w.Since <= at.offset && (w.Until == 0 || at.offset < w.Until)
	})
}

func effective(targets []Target, at moment) []Target {
	switch len(targets) {
	case 0:
		return nil
	case 1:
		if !targets[0].before(at) || targets[0].Info().Inert {
			return nil
		}
		return slices.Clone(targets)
	}
	var out []Target
	byFile := map[int][]Target{}
	var files []int
	for _, t := range targets {
		if !t.before(at) || t.Info().Inert {
			continue
		}
		if _, ok := byFile[t.File]; !ok {
			files = append(files, t.File)
		}
		byFile[t.File] = append(byFile[t.File], t)
	}
	for _, f := range files {
		visible := byFile[f]
		slices.SortFunc(visible, func(a, b Target) int { return a.Info().Span.Start - b.Info().Span.Start })
		for i, t := range visible {
			if !shadowed(t, visible[i+1:]) {
				out = append(out, t)
			}
		}
	}
	return out
}

func shadowed(t Target, later []Target) bool {
	var covered []string
	for _, u := range later {
		info := u.Info()
		if info.Appends {
			continue
		}
		if len(info.Systems) == 0 {
			return true
		}
		covered = append(covered, info.Systems...)
	}
	systems := t.Info().Systems
	return len(systems) > 0 && len(covered) > 0 && !slices.ContainsFunc(systems, func(s string) bool { return !slices.Contains(covered, s) })
}

type context struct {
	at    moment
	chain string
}

func chainOf(scopes []Scope) string {
	var sb strings.Builder
	for _, s := range scopes {
		sb.WriteString(strconv.Itoa(int(s)) + ",")
	}
	return sb.String()
}

func (c context) scopes() []Scope {
	if c.chain == "" {
		return nil
	}
	var out []Scope
	for part := range strings.SplitSeq(strings.TrimSuffix(c.chain, ","), ",") {
		n, err := strconv.ParseInt(part, 10, 32)
		if err != nil {
			panic(fmt.Sprintf("model: scope chain %q holds %q, which is not a scope: %v", c.chain, part, err))
		}
		out = append(out, Scope(n))
	}
	return out
}

const maxChains = 32

func (m *Module) chains(file int, scope Scope) []string {
	if scope == Global {
		return []string{""}
	}
	ix := m.Files[file]
	starts := []Scope{scope}
	if members := m.members(file, scope); len(members) > 0 {
		starts = members
	}
	var out []string
	seen := map[string]bool{}
	for _, start := range starts {
		walked := 0
		var walk func(path []Scope)
		walk = func(path []Scope) {
			if walked >= maxChains || len(out) >= maxChains {
				return
			}
			walked++
			if chain := chainOf(slices.DeleteFunc(slices.Clone(path), func(s Scope) bool { return !ix.bindsAny(s) })); !seen[chain] {
				seen[chain] = true
				out = append(out, chain)
			}
			for _, parent := range ix.Inherits[path[len(path)-1]] {
				if !slices.Contains(path, parent) {
					walk(append(slices.Clone(path), parent))
				}
			}
		}
		walk([]Scope{start})
	}
	return out
}

func (m *Module) resolveIn(file, from int, r Ref, c context) []Target {
	var scopes []Scope
	switch {
	case r.Base:
		chain := c.scopes()
		if at := slices.Index(chain, m.Files[file].Symbols[from].Scope); at >= 0 {
			scopes = chain[at+1:]
		}
	case r.Scope != Global && len(m.members(file, r.Scope)) == 0:
		scopes = append(scopes, r.Scope)
		fallthrough
	default:
		for _, s := range c.scopes() {
			if !slices.Contains(scopes, s) {
				scopes = append(scopes, s)
			}
		}
	}
	for _, scope := range append(scopes, Global) {
		r.Scope = scope
		targets := slices.DeleteFunc(effective(m.resolve(file, r, reachScope).Targets, c.at), func(t Target) bool { return t.Info().Scope != scope })
		if len(targets) > 0 {
			return targets
		}
	}
	return nil
}

func (m *Module) expansions() map[Target][]context {
	out := map[Target][]context{}
	type visit struct {
		target Target
		c      context
	}
	seen := map[visit]bool{}
	var queue []visit
	mark := func(t Target, c context) {
		v := visit{t, c}
		if t.Module != m || !t.before(c.at) || seen[v] {
			return
		}
		seen[v], out[t] = true, append(out[t], c)
		queue = append(queue, v)
	}
	for f, ix := range m.Files {
		chains := map[Scope][]string{}
		for _, r := range ix.Refs {
			if r.Edge || r.Inert || r.Declares {
				continue
			}
			at := moment{file: f, offset: ix.settled(r.Span.Start)}
			if r.Late {
				at = whenever
			}
			of, known := chains[r.Scope]
			if !known {
				of = m.chains(f, r.Scope)
				chains[r.Scope] = of
			}
			for _, chain := range of {
				c := context{at: at, chain: chain}
				for _, t := range m.resolveIn(f, int(r.Owner), r, c) {
					mark(t, c)
				}
			}
		}
	}
	if slices.ContainsFunc(m.Files, func(ix *Index) bool { return ix.Recipes }) {
		for f, ix := range m.Files {
			for i, sym := range ix.Symbols {
				if !sym.Inert && (sym.Exported || ix.ExportAll && sym.Kind == KindVariable) {
					mark(Target{Module: m, File: f, Symbol: i}, context{at: whenever})
				}
			}
		}
	}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		ix := m.Files[v.target.File]
		for _, i := range ix.edgesOf(v.target.Symbol) {
			if ix.Refs[i].Inert || !ix.Refs[i].expandedAt(v.target.File, v.c.at) {
				continue
			}
			for _, next := range m.resolveIn(v.target.File, v.target.Symbol, ix.Refs[i], v.c) {
				mark(next, v.c)
			}
		}
	}
	return out
}

type nameKey struct {
	namespace Namespace
	name      string
}

func (r Ref) key() nameKey { return nameKey{namespace: r.Kind.Namespace(), name: r.Name} }

func (m *Module) required() map[nameKey]bool {
	out := map[nameKey]bool{}
	for _, ix := range m.Files {
		for _, r := range ix.Refs {
			if !r.Declares {
				out[r.key()] = true
			}
		}
	}
	return out
}

func (m *Module) Broken() bool {
	return slices.ContainsFunc(m.Files, func(ix *Index) bool { return ix.Broken })
}

func (m *Module) opaque() bool {
	return slices.ContainsFunc(m.Files, func(ix *Index) bool { return ix.Opaque })
}

func (m *Module) Findings(file int, checks Checks, used Usage) []finding.Finding {
	ix := m.Files[file]
	certain := m.Complete && !m.Broken() && !m.opaque()
	expansions := m.expansions()
	required := sync.OnceValue(m.required)
	dormant := func(r Ref) bool {
		if !r.Edge {
			return false
		}
		if r.Owner < 0 {
			return true
		}
		owner := ix.Symbols[r.Owner]
		return checks.Of(owner.Kind).Expanded == OnUse && !slices.ContainsFunc(expansions[Target{Module: m, File: file, Symbol: int(r.Owner)}], func(c context) bool {
			return r.expandedAt(file, c.at)
		})
	}
	var out []finding.Finding
	for _, r := range ix.Refs {
		res := m.Resolve(file, r)
		if checks.Of(r.Kind).Exact {
			res.Targets = slices.DeleteFunc(slices.Clone(res.Targets), func(t Target) bool {
				kind := t.Info().Kind
				return kind != r.Kind && (!r.ModuleFirst || kind != KindModule)
			})
		}
		switch {
		case res.Missing || r.Soft || r.Inert || dormant(r) || r.Declares && required()[r.key()]:
		case !res.Found():
			if rules := checks.Of(r.Kind); rules.Unknown != 0 && (certain || rules.UnknownWhen == Regardless) {
				out = append(out, hostcheck.Finding(rules.Unknown, r.Span, fmt.Sprintf("unknown %s `%s`", r.Kind, qualified(r))))
			}
		case res.Builtin != nil:
			out = append(out, arity(checks, r, res.Builtin.Kind, res.Builtin.Arity)...)
			if res.Builtin.Deprecated != "" && checks.Deprecated != 0 {
				out = append(out, hostcheck.Finding(checks.Deprecated, r.Span, fmt.Sprintf("%s `%s` is deprecated: %s", r.Kind, r.Name, res.Builtin.Deprecated)))
			}
		default:
			s := res.Targets[0].Info()
			out = append(out, arity(checks, r, s.Kind, s.Arity)...)
		}
	}
	out = append(out, m.cycles(file, checks, expansions)...)
	if checks.Absent != 0 {
		out = append(out, m.absent(file, checks.Absent)...)
	}
	if checks.NotPhony != 0 && certain {
		out = append(out, m.notPhony(file, checks.NotPhony)...)
	}
	for _, d := range ix.Deferred {
		code := d.Unused
		contexts := expansions[Target{Module: m, File: file, Symbol: d.Symbol}]
		if slices.ContainsFunc(contexts, func(c context) bool { return d.failsAt(file, c.at) }) {
			code = d.Used
		}
		out = append(out, hostcheck.Finding(code, d.Span, d.Message))
	}
	for i, s := range ix.Symbols {
		code := checks.Of(s.Kind).Unused
		if code != 0 && s.Unused && certain && !used[Target{Module: m, File: file, Symbol: i}] {
			out = append(out, hostcheck.Finding(code, s.Selection, fmt.Sprintf("%s `%s` is never used", s.Kind, s.Name)))
		}
	}
	return out
}

func qualified(r Ref) string {
	return strings.Join(append(slices.Clone(r.Qualifier()), r.Name), "::")
}

func arity(checks Checks, r Ref, kind Kind, a Arity) []finding.Finding {
	code := checks.Of(kind).Arity
	if code == 0 || int(r.Args) == NoArgs || a.Accepts(int(r.Args)) {
		return nil
	}
	return []finding.Finding{hostcheck.Finding(code, r.Span, fmt.Sprintf("%s `%s` takes %s but is given %d", kind, qualified(r), a, r.Args))}
}

func (a Arity) String() string {
	plural := func(n int) string {
		if n == 1 {
			return "1 argument"
		}
		return fmt.Sprintf("%d arguments", n)
	}
	switch {
	case a.Max == Variadic:
		return "at least " + plural(int(a.Min))
	case a.Min == a.Max:
		return plural(int(a.Min))
	}
	return fmt.Sprintf("%d to %s", a.Min, plural(int(a.Max)))
}

type node struct {
	file, symbol int
}

type edge struct {
	to  node
	ref Ref
}

type edgeKey struct {
	from node
	in   context
}

type cycleSearch struct {
	module *Module
	edges  map[edgeKey][]edge
	graphs map[context]*componentGraph
}

type vertex struct {
	index, low      int
	onStack, cyclic bool
}

type componentGraph struct {
	vertices map[node]*vertex
	stack    []*vertex
}

func newCycleSearch(m *Module) *cycleSearch {
	return &cycleSearch{module: m, edges: map[edgeKey][]edge{}, graphs: map[context]*componentGraph{}}
}

func (s *cycleSearch) from(n node, c context) []edge {
	key := edgeKey{n, c}
	if known, ok := s.edges[key]; ok {
		return known
	}
	out := s.module.edges(n, c)
	s.edges[key] = out
	return out
}

func (s *cycleSearch) onCycle(n node, c context) bool {
	if len(s.from(n, c)) == 0 {
		return false
	}
	g := s.graphs[c]
	if g == nil {
		g = &componentGraph{vertices: map[node]*vertex{}}
		s.graphs[c] = g
	}
	v := g.vertices[n]
	if v == nil {
		v = s.connect(g, n, c)
	}
	return v.cyclic
}

func (s *cycleSearch) connect(g *componentGraph, n node, c context) *vertex {
	order := len(g.vertices)
	v := &vertex{index: order, low: order, onStack: true}
	g.vertices[n] = v
	g.stack = append(g.stack, v)
	for _, e := range s.from(n, c) {
		if e.to == n {
			v.cyclic = true
		}
		next := g.vertices[e.to]
		switch {
		case next == nil:
			next = s.connect(g, e.to, c)
			v.low = min(v.low, next.low)
		case next.onStack:
			v.low = min(v.low, next.index)
		}
	}
	if v.low != v.index {
		return v
	}
	first := len(g.stack) - 1
	for g.stack[first] != v {
		first--
	}
	members := g.stack[first:]
	for _, member := range members {
		member.onStack = false
		member.cyclic = member.cyclic || len(members) > 1
	}
	g.stack = g.stack[:first]
	return v
}

func (m *Module) edges(n node, c context) []edge {
	var out []edge
	ix := m.Files[n.file]
	for _, i := range ix.edgesOf(n.symbol) {
		r := ix.Refs[i]
		if r.Qualified() || r.Inert || !r.expandedAt(n.file, c.at) {
			continue
		}
		for _, t := range m.resolveIn(n.file, n.symbol, r, c) {
			if t.Module == m && (t.File != n.file || !ix.Branches.Exclusive(r.Span.Start, ix.Symbols[t.Symbol].Span.Start)) {
				out = append(out, edge{node{t.File, t.Symbol}, r})
			}
		}
	}
	return out
}

func (m *Module) cycles(file int, checks Checks, expansions map[Target][]context) []finding.Finding {
	var out []finding.Finding
	search := newCycleSearch(m)
	for i, s := range m.Files[file].Symbols {
		rules := checks.Of(s.Kind)
		code := rules.Circular
		contexts := []context{{at: whenever}}
		if rules.Expanded == OnUse {
			contexts = expansions[Target{Module: m, File: file, Symbol: i}]
		}
		if code == 0 {
			continue
		}
		start := node{file, i}
		if e, path, found := search.cycle(start, contexts); found {
			names := []string{s.Name}
			for _, n := range path {
				names = append(names, m.Files[n.file].Symbols[n.symbol].pathName())
			}
			message := fmt.Sprintf("%s `%s` depends on itself", s.Kind, s.Name)
			if len(names) > 2 {
				message = fmt.Sprintf("%s `%s` is circular: `%s`", s.Kind, s.Name, strings.Join(names, " -> "))
			}
			out = append(out, hostcheck.Finding(code, e.ref.Span, message))
		}
	}
	return out
}

func (s *cycleSearch) cycle(start node, contexts []context) (edge, []node, bool) {
	for _, c := range contexts {
		if !s.onCycle(start, c) {
			continue
		}
		for _, e := range s.from(start, c) {
			if path, found := s.pathBack(e.to, start, map[node]bool{}, c); found {
				return e, path, true
			}
		}
	}
	return edge{}, nil, false
}

func (s *cycleSearch) pathBack(from, goal node, seen map[node]bool, c context) ([]node, bool) {
	if from == goal {
		return []node{goal}, true
	}
	if seen[from] {
		return nil, false
	}
	seen[from] = true
	for _, e := range s.from(from, c) {
		if rest, ok := s.pathBack(e.to, goal, seen, c); ok {
			return append([]node{from}, rest...), true
		}
	}
	return nil, false
}

func (m *Module) absent(file int, code finding.Code) []finding.Finding {
	type blocker struct {
		via    string
		module string
	}
	blocked := map[node]blocker{}
	for changed := true; changed; {
		changed = false
		for f, ix := range m.Files {
			for _, r := range ix.Refs {
				owner := node{f, int(r.Owner)}
				if !r.Edge || r.Owner < 0 || ix.Symbols[r.Owner].Kind.Namespace() != r.Kind.Namespace() {
					continue
				}
				if _, done := blocked[owner]; done {
					continue
				}
				res := m.Resolve(f, r)
				if sub, declared := m.Submodules[r.FirstQualifier()]; res.Missing && declared && sub == nil {
					blocked[owner], changed = blocker{via: qualified(r), module: r.Call.Qualifier[0]}, true
					continue
				}
				for _, t := range res.Targets {
					if b, ok := blocked[node{t.File, t.Symbol}]; ok && t.Module == m {
						blocked[owner], changed = blocker{via: t.Info().Name, module: b.module}, true
						break
					}
				}
			}
		}
	}
	var out []finding.Finding
	ix := m.Files[file]
	for i, s := range ix.Symbols {
		b, ok := blocked[node{file, i}]
		if !ok {
			continue
		}
		message := fmt.Sprintf("%s `%s` cannot run: it depends on `%s` of the absent module `%s`", s.Kind, s.Name, b.via, b.module)
		if !strings.Contains(b.via, "::") {
			message = fmt.Sprintf("%s `%s` cannot run: it depends on `%s`, which needs the absent module `%s`", s.Kind, s.Name, b.via, b.module)
		}
		out = append(out, hostcheck.Finding(code, s.Selection, message))
	}
	return out
}

func (m *Module) notPhony(file int, code finding.Code) []finding.Finding {
	phony := map[string]bool{}
	for _, ix := range m.Files {
		for _, name := range ix.Phony {
			phony[name] = true
		}
	}
	var out []finding.Finding
	ix := m.Files[file]
	for _, i := range ix.Fileless {
		if s := ix.Symbols[i]; !phony[s.Name] {
			phony[s.Name] = true
			out = append(out, hostcheck.Finding(code, s.Selection, fmt.Sprintf("`%s` creates no file of that name; list it in .PHONY so a file called `%s` cannot keep it from running", s.Name, s.Name)))
		}
	}
	return out
}

func MissingInclude(checks Checks, inc Include) finding.Finding {
	if inc.Module != "" {
		return hostcheck.Finding(checks.Missing, inc.Span, fmt.Sprintf("no source file for module `%s`; looked for %s", inc.Module, strings.Join(quoted(inc.Candidates), ", ")))
	}
	return hostcheck.Finding(checks.Missing, inc.Span, fmt.Sprintf("`%s` is not found", inc.Path))
}

func UnreadableInclude(checks Checks, inc Include, err error) finding.Finding {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		err = pathErr.Err
	}
	return hostcheck.Finding(checks.Missing, inc.Span, fmt.Sprintf("`%s` cannot be read: %v", inc.Path, err))
}

func quoted(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "`" + n + "`"
	}
	return out
}

func (s Symbol) pathName() string {
	if s.Kind == KindFunction {
		return s.Name + "()"
	}
	return s.Name
}
