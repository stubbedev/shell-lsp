package model

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/text/prose"
)

type Module struct {
	Files      []*Index
	Submodules map[string]*Module
	Complete   bool
	Builtins   Builtins
	Linker     func() Links
	Inclusions []Inclusion

	linking sync.Once
	links   Links
	names   *NameTable
	joining sync.Once
	joined  *kinship
	reading sync.Once
	ticks   *clock
}

// A Home is a scope of one file.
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
	expanded := sync.OnceValue(m.expansions)
	routes := newRouter(m)
	required := sync.OnceValue(m.required)
	dormant := func(r *Ref) bool {
		if !r.Edge {
			return false
		}
		return r.Owner < 0 || checks.Of(ix.Symbols[r.Owner].Kind).Expanded == OnUse && !expanded().expandsSince(node{file, int(r.Owner)}, r.Since)
	}
	var out []finding.Finding
	for i := range ix.Refs {
		r := &ix.Refs[i]
		if r.Soft || r.Inert {
			continue
		}
		rules := checks.Of(r.Kind)
		rt := routes.route(file, r)
		target := rt.first(func(s *Symbol) bool { return !rules.Exact || s.Kind == r.Kind || r.ModuleFirst && s.Kind == KindModule })
		switch {
		case rt.missing || dormant(r) || r.Declares && required()[r.key()]:
		case target != nil:
			out = append(out, arity(checks, r, target.Kind, target.Arity)...)
		case rt.builtin != nil:
			out = append(out, arity(checks, r, rt.builtin.Kind, rt.builtin.Arity)...)
			if rt.builtin.Deprecated != "" && checks.Deprecated != 0 {
				out = append(out, hostcheck.Finding(checks.Deprecated, r.Span, fmt.Sprintf("%s `%s` is deprecated: %s", r.Kind, r.Name, rt.builtin.Deprecated)))
			}
		case rules.Unknown != 0 && (certain || rules.UnknownWhen == Regardless):
			out = append(out, hostcheck.Finding(rules.Unknown, r.Span, fmt.Sprintf("unknown %s `%s`", r.Kind, qualified(*r))))
		}
	}
	out = append(out, m.cycles(file, checks, expanded)...)
	if checks.Absent != 0 {
		out = append(out, m.absent(file, checks.Absent)...)
	}
	if checks.NotPhony != 0 && certain {
		out = append(out, m.notPhony(file, checks.NotPhony)...)
	}
	for _, d := range ix.Deferred {
		code := d.Unused
		if expanded().expandsDuring(node{file, d.Symbol}, d.Fails) {
			code = d.Used
		}
		out = append(out, hostcheck.Finding(code, d.Span, d.Message))
	}
	for i := range ix.Symbols {
		s := &ix.Symbols[i]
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

func arity(checks Checks, r *Ref, kind Kind, a Arity) []finding.Finding {
	code := checks.Of(kind).Arity
	if code == 0 || int(r.Args) == NoArgs || a.Accepts(int(r.Args)) {
		return nil
	}
	return []finding.Finding{hostcheck.Finding(code, r.Span, fmt.Sprintf("%s `%s` takes %s but is given %d", kind, qualified(*r), a, r.Args))}
}

func (a Arity) String() string {
	const argument = "argument"
	switch {
	case a.Max == Variadic:
		return "at least " + prose.Count(int(a.Min), argument)
	case a.Min == a.Max:
		return prose.Count(int(a.Min), argument)
	}
	return fmt.Sprintf("%d to %s", a.Min, prose.Count(int(a.Max), argument))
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
