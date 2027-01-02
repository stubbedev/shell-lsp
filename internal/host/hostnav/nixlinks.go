package hostnav

import (
	"path/filepath"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/assist"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
	"github.com/stubbedev/shell-lsp/internal/shell/lint/filelint"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func (g *Group) nixDocument() *nix.Document { return g.Self.Native.Nix() }

func (g *Group) NixClasses() []nix.OptionClass {
	project, ok := g.Module.Links().(*nix.Project)
	if !ok {
		return nil
	}
	return project.OptionClasses(g.Self.Path)
}

func (g *Group) NixMembers(req nix.MemberRequest) []nix.Item {
	project, ok := g.Module.Links().(*nix.Project)
	if !ok {
		return nil
	}
	return project.Members(g.Self.Path, req)
}

func (g *Group) NixModuleSites(start int) []nix.OptionSite {
	project, ok := g.Module.Links().(*nix.Project)
	if !ok {
		return nil
	}
	return project.ModuleSites(g.Self.Path, start)
}

func checksNixOptional(settings filelint.Settings, check string) bool {
	enabled := func(names []string) bool {
		return slices.Contains(names, check) || slices.Contains(names, finding.All)
	}
	return settings.Profile == rule.ProfileStrict || enabled(settings.Optional) || enabled(settings.RC.Enabled)
}

func OptionalNixFindings(h Host, settings filelint.Settings) []finding.Finding {
	if h.Language() != host.Nix {
		return nil
	}
	text := h.File().Doc.Source().Text()
	var out []finding.Finding
	if checksNixOptional(settings, nix.UnusedDirectivesCheck()) {
		out = nix.UnusedDirectiveFindings(text)
	}
	if checksNixOptional(settings, nix.UnescapedAntiquotationsCheck()) {
		out = append(out, nix.UnescapedAntiquotationFindings(text)...)
	}
	var lints []finding.Code
	for _, code := range nix.OptionalLintCodes() {
		if info, known := lint.Describe(code); known && checksNixOptional(settings, info.Optional) {
			lints = append(lints, code)
		}
	}
	if len(lints) > 0 {
		out = append(out, nix.OptionalLintFindings(text, finding.CodesOf(lints...))...)
	}
	return out
}

func (g *Group) SourceLinks() []assist.Link {
	if g.Language != host.Nix {
		return nil
	}
	doc := g.nixDocument()
	var out []assist.Link
	for _, p := range doc.PathLiterals() {
		if path, ok := g.nixFile(p); ok {
			out = append(out, assist.Link{Span: p.Span, Target: fileuri.FromPath(path)})
		}
	}
	for _, link := range doc.FlakeLinks() {
		out = append(out, assist.Link{Span: link.Span, Target: link.Target})
	}
	text := g.Self.Doc.Source().Text()
	for _, run := range doc.Prose() {
		for url := range assist.WebURLs(text[run.Span.Start:run.Span.End]) {
			span := textspan.Span{Start: run.Span.Start + url.Start, End: run.Span.Start + url.End}
			if !run.Continues || span.End != run.Span.End {
				out = append(out, assist.Link{Span: span, Target: text[span.Start:span.End]})
			}
		}
	}
	return out
}

func (g *Group) nixPath(p nix.PathLiteral) string {
	return nix.Within(filepath.Dir(g.Self.Path), p.Path)
}

func (g *Group) nixFile(p nix.PathLiteral) (string, bool) {
	if g.exists == nil {
		return "", false
	}
	if path := g.nixPath(p); g.exists(path) {
		return path, true
	}
	return g.nixDirectoryEntry(p)
}

func (g *Group) nixDirectoryEntry(p nix.PathLiteral) (string, bool) {
	if g.exists == nil || !p.Loaded {
		return "", false
	}
	path := g.nixPath(p)
	if g.exists(path) {
		return "", false
	}
	entry := filepath.Join(path, nix.DirectoryEntry)
	return entry, g.exists(entry)
}

func FlakeLockFindings(h Host, locks *nix.LockFiles, settings filelint.Settings) ([]finding.Finding, error) {
	if h.Language() != host.Nix {
		return nil, nil
	}
	file := h.File()
	var enabled finding.CodeSet
	if info, known := lint.Describe(hostcheck.CodeNixMissingNixpkgsFollows); known && checksNixOptional(settings, info.Optional) {
		enabled = finding.CodesOf(hostcheck.CodeNixMissingNixpkgsFollows)
	}
	return locks.FindingsFor(file.Path, file.Doc.Source().Text(), enabled)
}
