package server

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/config"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/project/hostnav"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/actions"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func (s *Server) nativeFindings(h hostnav.Host, settings config.Settings, docker hostnav.Hadolint) []finding.Finding {
	if !settings.Lint.Enabled {
		return nil
	}
	file := h.File()
	findings := file.Native.Index.Findings
	if g, ok := s.hostGroup(h); ok {
		findings = g.Findings()
	}
	checks := s.lintSettings(file.Path, settings)
	locked, err := hostnav.FlakeLockFindings(h, s.configs.flakeLocks, checks)
	if err != nil {
		s.noticeOnce("flake-lock:"+err.Error(), lsp.MessageWarning, "Ignoring the flake.lock next to "+file.Path+": "+err.Error())
	}
	return hostnav.HostFindings(h, findings, locked, docker, checks)
}

func (s *Server) nativeFixes(ctx context.Context, docs *docstore.View, h hostnav.Host, p lsp.CodeActionParams) ([]lsp.CodeAction, error) {
	g, err := s.group(ctx, docs, h)
	if err != nil {
		return nil, err
	}
	file := h.File()
	enc := docs.Encoding()
	source := sourcePositions(file, enc)
	within, _ := source.Span(p.Range)
	caps := s.session.clientCapabilities().Workspace.WorkspaceEdit
	creates := caps.DocumentChanges && slices.Contains(caps.ResourceOperations, "create")
	_, open := docs.Document(file.URI)
	type reported struct {
		at   lsp.Range
		code string
	}
	diagnostics := make(map[reported][]lsp.Diagnostic, len(p.Context.Diagnostics))
	for _, d := range p.Context.Diagnostics {
		key := reported{d.Range, d.Code}
		diagnostics[key] = append(diagnostics[key], d)
	}
	var out []lsp.CodeAction
	for _, fix := range slices.Concat(g.Fixes(within), nixIgnoreFixes(g, h, within), s.nixProvenFixes(file, within)) {
		action := lsp.CodeAction{Title: fix.Title, Kind: lsp.CodeActionKind(actions.QuickFix), IsPreferred: fix.Preferred, Diagnostics: diagnostics[reported{source.Range(fix.Finding.Span), fix.Finding.Code.String()}]}
		edit := lsp.WorkspaceEdit{}
		switch {
		case fix.Create != "":
			if !creates {
				continue
			}
			edit.CreateFiles = []lsp.CreateFile{{URI: fileuri.FromPath(fix.Create)}}
		default:
			if edit, err = s.multiFileEdit(enc, []fileEdits{{doc: file.Doc.Source(), versioned: open, edits: fix.Edits}}); err != nil {
				return nil, err
			}
		}
		action.Edit = &edit
		out = append(out, action)
	}
	if wants(p.Context.Only, actions.SourceFlakeInput) {
		update, offered, err := s.nixUpdateInput(h, within.Start)
		if err != nil {
			return nil, err
		}
		if offered {
			out = append(out, update)
		}
	}
	return s.nixWorkspaceIgnores(out, g, h, within, enc)
}

func (s *Server) nixWorkspaceIgnores(out []lsp.CodeAction, g *hostnav.Group, h hostnav.Host, within textspan.Span, enc docstore.Encoding) ([]lsp.CodeAction, error) {
	if h.Language() != host.Nix || !h.File().Doc.Local {
		return out, nil
	}
	settings := func() (actions.SettingsFile, bool) { return s.settingsFileFor(h.File().Path) }
	seen := map[finding.Code]bool{}
	for _, f := range g.Findings() {
		if f.Span.End < within.Start || f.Span.Start > within.End || !f.Code.Nix() || f.Code == hostcheck.CodeNixSyntax || seen[f.Code] {
			continue
		}
		seen[f.Code] = true
		change, ok := actions.DisableForWorkspace(settings, f.Code)
		if !ok {
			continue
		}
		file, ok := settings()
		if !ok {
			continue
		}
		title := actions.WorkspaceDisableTitle(f.Code)
		edit, err := s.settingsEdit(enc, title, file, change)
		if err != nil {
			return nil, err
		}
		out = append(out, lsp.CodeAction{Title: title, Kind: lsp.CodeActionKind(actions.QuickFix), Edit: &edit})
	}
	return out, nil
}

func (s *Server) nixUpdateInput(h hostnav.Host, at int) (lsp.CodeAction, bool, error) {
	file := h.File()
	if h.Language() != host.Nix || !file.Doc.Local || filepath.Base(file.Path) != nix.FlakeFile {
		return lsp.CodeAction{}, false, nil
	}
	input, ok := file.Native.Nix().FlakeInputAt(at)
	if !ok {
		return lsp.CodeAction{}, false, nil
	}
	raw, err := json.Marshal(recipeRunArgs{URI: file.URI, Name: nix.InputRun(input)})
	if err != nil {
		return lsp.CodeAction{}, false, fmt.Errorf("encoding %s arguments for %s: %w", commandRunRecipe, file.URI, err)
	}
	title := "Update input " + input
	return lsp.CodeAction{Title: title, Kind: lsp.CodeActionKind(actions.SourceFlakeInput), Command: &lsp.Command{Title: title, Command: commandRunRecipe, Arguments: []json.RawMessage{raw}}}, true, nil
}

func (s *Server) nixProvenFindings(file *workspace.File) ([]finding.Finding, *workspace.File) {
	wrapped := s.nixProvenFile(file).file()
	if wrapped == nil {
		return nil, nil
	}
	settings, generation := s.settings.at(file.Doc.Location)
	findings, _ := s.findings(wrapped, settings, generation)
	return findings, wrapped
}

func (s *Server) nixProvenFixes(file *workspace.File, within textspan.Span) []hostnav.Fix {
	findings, wrapped := s.nixProvenFindings(file)
	var out []hostnav.Fix
	for _, f := range findings {
		start, end := wrapped.Doc.SourceOffset(f.Span.Start), wrapped.Doc.SourceOffset(f.Span.End)
		if end < within.Start || start > within.End {
			continue
		}
		for _, fix := range f.Fixes {
			if edits, ok := wrapped.Doc.SourceEdits(fix.Edits); ok {
				placed := f
				placed.Span = textspan.Span{Start: start, End: end}
				out = append(out, hostnav.Fix{Title: fix.Title, Finding: placed, Edits: edits})
			}
		}
	}
	return out
}

func nixIgnoreFixes(g *hostnav.Group, h hostnav.Host, within textspan.Span) []hostnav.Fix {
	if h.Language() != host.Nix {
		return nil
	}
	findings := slices.DeleteFunc(g.Findings(), func(f finding.Finding) bool { return f.Span.End < within.Start || f.Span.Start > within.End })
	var out []hostnav.Fix
	for i, fixes := range h.File().Native.Nix().IgnoreFixes(findings) {
		for _, fix := range fixes {
			out = append(out, hostnav.Fix{Title: fix.Title, Finding: findings[i], Edits: fix.Edits})
		}
	}
	return out
}
