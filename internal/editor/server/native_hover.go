package server

import (
	"context"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/config"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/project/hostnav"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/hover"
)

func (s *Server) nativeHover(snap *snapshot, h hostnav.Hover) lsp.Hover {
	r := sourcePositions(snap.File, snap.encoding).Range(h.Span)
	return lsp.Hover{Contents: lsp.MarkupContent{Kind: s.hoverFormat(), Value: h.Markdown}, Range: &r}
}

func (s *Server) nativeHoverAt(ctx context.Context, docs *docstore.View, here nativeHere) (any, bool, error) {
	if here.host.Language() == host.Nix && !here.inside {
		known := s.nixEvaluated(ctx, docs, here.snapshot)
		defer known.done()
		if h, ok := here.File.Native.Nix().Hover(here.source, known); ok {
			return s.nativeHover(here.snapshot, hostnav.Hover{Markdown: h.Markdown, Span: h.Span}), true, nil
		}
		if h, ok := s.nixLibraryHover(here); ok {
			return h, true, nil
		}
	}
	g, err := s.group(ctx, docs, here.host)
	if err != nil {
		return nil, true, err
	}
	if here.inside {
		sym, ok := g.ShellSymbol(here.offset)
		if !ok || sym.AcrossPhases() {
			return nil, false, nil
		}
		described := g.Describe(sym)
		described.Markdown += linkingNote(g)
		described.Markdown = s.findingsAbove(here.File, here.File, here.offset, here.settings, here.generation, described.Markdown)
		return s.nativeHover(here.snapshot, described), true, nil
	}
	h, ok := g.Hover(here.source)
	if proven, held := s.nixProvenOffset(here); held {
		if !ok {
			result, err := s.provenShellHover(ctx, here, proven)
			return result, true, err
		}
		h.Markdown = s.findingsAbove(proven.whole, proven.variant, proven.offset, here.settings, here.generation, h.Markdown)
	}
	if !ok {
		if here.host.Language() == host.Nix {
			if _, packaged, found := s.nixPackage(here); found {
				return s.nativeHover(here.snapshot, packaged), true, nil
			}
		}
		return nil, true, nil
	}
	if here.host.Language() == host.Nix {
		h.Markdown += nixComments(g, here)
	}
	h.Markdown += linkingNote(g)
	return s.nativeHover(here.snapshot, h), true, nil
}

func (s *Server) findingsAbove(whole, variant *workspace.File, offset int, settings config.Settings, generation uint64, markdown string) string {
	return hover.WithFindings(hover.Input{Tree: variant.Tree, Offset: offset, Lint: s.lintOf(whole, settings, generation)}, hover.Result{Markdown: markdown}).Markdown
}

type provenOffset struct {
	whole, variant *workspace.File
	offset         int
}

func (s *Server) nixProvenOffset(here nativeHere) (provenOffset, bool) {
	if here.host.Language() != host.Nix {
		return provenOffset{}, false
	}
	proven := s.nixProvenFile(here.File)
	if proven.wrapped == nil || !here.File.Native.Nix().InProvenString(here.source, proven.proof.On(here.Doc.Source())) {
		return provenOffset{}, false
	}
	wrapped := proven.file()
	if wrapped == nil {
		return provenOffset{}, false
	}
	offset, inside := wrapped.Doc.Positions(here.encoding).Offset(here.File.Doc.Source().OffsetToPosition(here.source, here.encoding))
	if !inside {
		return provenOffset{}, false
	}
	return provenOffset{whole: wrapped, variant: wrapped.At(offset), offset: offset}, true
}

func (s *Server) provenShellHover(ctx context.Context, here nativeHere, proven provenOffset) (any, error) {
	result, ok, err := s.shellHover(ctx, proven.whole, proven.variant, proven.offset, here.settings, here.generation)
	if err != nil || !ok {
		return nil, err
	}
	r := proven.whole.Doc.Positions(here.encoding).Range(result.Span)
	return lsp.Hover{Contents: lsp.MarkupContent{Kind: s.hoverFormat(), Value: result.Markdown}, Range: &r}, nil
}

func nixComments(g *hostnav.Group, here nativeHere) string {
	sym, ok := g.At(here.source)
	if !ok {
		return ""
	}
	doc := here.Native.Nix()
	var out strings.Builder
	seen := map[string]bool{}
	for _, d := range g.Declarations(sym) {
		comment := doc.CommentAbove(d.Span.Start)
		if comment != "" && !seen[comment] {
			seen[comment] = true
			out.WriteString("\n\n")
			out.WriteString(comment)
		}
	}
	return out.String()
}
