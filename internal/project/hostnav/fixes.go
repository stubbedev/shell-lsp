package hostnav

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/similar"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Fix struct {
	Title     string
	Finding   finding.Finding
	Edits     []textedit.Edit
	Create    string
	Preferred bool
}

var unknownNames = map[finding.Code]model.Kind{
	hostcheck.CodeJustUnknownRecipe:     model.KindRecipe,
	hostcheck.CodeJustUnknownVariable:   model.KindVariable,
	hostcheck.CodeJustUnknownFunction:   model.KindFunction,
	hostcheck.CodeJustUnknownModule:     model.KindModule,
	hostcheck.CodeJustUnknownSetting:    model.KindSetting,
	hostcheck.CodeJustUnknownAttribute:  model.KindAttribute,
	hostcheck.CodeMakeUndefinedVariable: model.KindVariable,
	hostcheck.CodeMakeUnknownFunction:   model.KindFunction,
	hostcheck.CodeMakePhonyWithoutRule:  model.KindTarget,
	hostcheck.CodeHCLUnknownVariable:    model.KindVariable,
	hostcheck.CodeHCLUnknownTarget:      model.KindTarget,
	hostcheck.CodeHCLUnknownFunction:    model.KindFunction,
}

var stubbed = []finding.Code{hostcheck.CodeJustUnknownRecipe, hostcheck.CodeMakePhonyWithoutRule}

func (g *Group) Fixes(within textspan.Span) []Fix {
	var out []Fix
	for _, f := range g.Findings() {
		if !touches(f.Span, within) {
			continue
		}
		for i, fix := range f.Fixes {
			out = append(out, Fix{Title: fix.Title, Finding: f, Edits: fix.Edits, Preferred: i == 0 && fix.Safety == finding.Safe})
		}
		if g.Language != host.Nix {
			out = append(out, g.derivedFixes(f)...)
		}
	}
	if g.Language == host.Nix {
		out = append(out, embeddedFixes(g.Self, within)...)
	}
	return out
}

func touches(span, within textspan.Span) bool {
	return span.End >= within.Start && span.Start <= within.End
}

func (g *Group) derivedFixes(f finding.Finding) []Fix {
	var out []Fix
	text := g.Self.Doc.Source().Text()
	name := text[f.Span.Start:f.Span.End]
	if kind, ok := unknownNames[f.Code]; ok {
		if closest, found := similar.Closest(name, slices.Values(g.namesOf(kind, f.Span.Start))); found {
			out = append(out, Fix{Title: "Change to `" + closest + "`", Finding: f, Edits: []textedit.Edit{{Start: f.Span.Start, End: f.Span.End, NewText: closest}}, Preferred: true})
		}
	}
	switch {
	case slices.Contains(stubbed, f.Code) && g.Language.ValidName(unknownNames[f.Code], name):
		out = append(out, Fix{Title: "Add " + unknownNames[f.Code].String() + " `" + name + "`", Finding: f, Edits: []textedit.Edit{g.appended(name + ":\n")}})
	case f.Code == hostcheck.CodeJustMissingFile || f.Code == hostcheck.CodeMakeMissingInclude:
		if path, ok := g.creatable(f.Span); ok {
			out = append(out, Fix{Title: "Create `" + filepath.Base(path) + "`", Finding: f, Create: path})
		}
	case f.Code == hostcheck.CodeMakeNotPhony:
		start := strings.LastIndexByte(text[:f.Span.Start], char.Newline) + 1
		out = append(out, Fix{Title: "Add `" + name + "` to .PHONY", Finding: f, Edits: []textedit.Edit{{Start: start, End: start, NewText: ".PHONY: " + name + "\n"}}, Preferred: true})
	case f.Code == hostcheck.CodeMakeRecipePrefix && !g.setsRecipePrefix():
		start := strings.LastIndexByte(text[:f.Span.Start], char.Newline) + 1
		end := start + len(text[start:]) - len(strings.TrimLeft(text[start:], " \t"))
		out = append(out, Fix{Title: "Start the recipe line with a tab", Finding: f, Edits: []textedit.Edit{{Start: start, End: end, NewText: "\t"}}, Preferred: true})
	}
	return out
}

func (g *Group) namesOf(kind model.Kind, at int) []string {
	ns := kind.Namespace()
	self := g.Index()
	scope, _ := self.ScopeAt(at)
	var out []string
	for f, ix := range g.Module.Files {
		for _, s := range ix.Symbols {
			if s.Kind.Namespace() == ns && (s.Scope == model.Global || f == g.selfAt() && self.Covers(scope, s.Scope)) {
				out = append(out, s.Name)
			}
		}
	}
	for _, b := range g.Module.Builtins.Of(kind) {
		out = append(out, b.Name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (g *Group) appended(text string) textedit.Edit {
	source := g.Self.Doc.Source().Text()
	prefix := "\n"
	if source != "" && !strings.HasSuffix(source, "\n") {
		prefix = "\n\n"
	}
	return textedit.Edit{Start: len(source), End: len(source), NewText: prefix + text}
}

func (g *Group) creatable(span textspan.Span) (string, bool) {
	for _, r := range g.missing {
		inc := r.include
		if inc.Span != span || r.unreadable != nil || len(inc.Candidates) == 0 {
			continue
		}
		path := inc.Candidates[0]
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(g.Self.Path), path)
		}
		return path, true
	}
	return "", false
}

func (g *Group) setsRecipePrefix() bool {
	return slices.ContainsFunc(g.Index().Symbols, func(s model.Symbol) bool { return s.Name == ".RECIPEPREFIX" })
}
