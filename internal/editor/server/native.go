package server

import (
	"context"
	"path/filepath"

	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/hostnav"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/host/nix/nixeval"
)

func sourcePositions(file *workspace.File, enc docstore.Encoding) docstore.Positions {
	return file.Doc.Source().Positions(enc)
}

type nativeHere struct {
	located
	host   hostnav.Host
	source int
	inside bool
}

func nativeLocation(here located, pos lsp.Position, inside bool) (nativeHere, bool) {
	h, ok := hostnav.Of(here.File)
	if !ok {
		return nativeHere{}, false
	}
	return nativeHere{located: here, host: h, source: here.File.Doc.Source().PositionToOffset(pos, here.encoding), inside: inside}, true
}

type nativeHit struct {
	group  *hostnav.Group
	symbol hostnav.Symbol
	found  bool
}

func (s *Server) nativeAt(ctx context.Context, docs *docstore.View, here nativeHere) (nativeHit, error) {
	g, err := s.group(ctx, docs, here.host)
	if err != nil {
		return nativeHit{}, err
	}
	hit := nativeHit{group: g}
	if here.inside {
		hit.symbol, hit.found = g.ShellSymbol(here.offset)
		return hit, nil
	}
	hit.symbol, hit.found = g.At(here.source)
	return hit, nil
}

func hostLocations(locations []hostnav.Location, enc docstore.Encoding) []lsp.Location {
	out := make([]lsp.Location, len(locations))
	for i, l := range locations {
		out[i] = lsp.Location{URI: l.File.URI, Range: sourcePositions(l.File, enc).Range(l.Span)}
	}
	return out
}

func hostOccurrences(occs []hostnav.Occurrence, enc docstore.Encoding) []lsp.Location {
	out := make([]lsp.Location, len(occs))
	for i, o := range occs {
		out[i] = lsp.Location{URI: o.File.URI, Range: sourcePositions(o.File, enc).Range(o.Span)}
	}
	return out
}

func (s *Server) nativeDefinition(ctx context.Context, docs *docstore.View, here nativeHere) ([]lsp.Location, bool, error) {
	if !here.inside {
		g, err := s.group(ctx, docs, here.host)
		if err != nil {
			return nil, true, err
		}
		locations := hostLocations(g.Definition(here.source), here.encoding)
		if here.host.Language() == host.Nix {
			locations = append(locations, s.nixElsewhere(ctx, docs, here)...)
			if len(locations) == 0 {
				if entry, _, ok := s.nixPackage(here); ok {
					locations = declarationLocations(entry.Declaration)
				}
			}
		}
		return locations, true, nil
	}
	hit, err := s.nativeAt(ctx, docs, here)
	if err != nil || !hit.found {
		return nil, err != nil, err
	}
	locations := hostLocations(hit.group.ShellDefinition(hit.symbol), here.encoding)
	if head, holed := hit.symbol.HoleHead(); holed && len(locations) == 0 {
		outside := here
		outside.source, outside.inside = head.Start, false
		return s.nativeDefinition(ctx, docs, outside)
	}
	return locations, true, nil
}

func (s *Server) nativeTypeDefinition(ctx context.Context, docs *docstore.View, here nativeHere) ([]lsp.Location, error) {
	if here.host.Language() != host.Nix {
		return nil, nil
	}
	g, err := s.group(ctx, docs, here.host)
	if err != nil {
		return nil, err
	}
	var out []hostnav.Location
	for _, l := range g.Definition(here.source) {
		if l.File.Native == nil || l.File.Native.Language != host.Nix {
			continue
		}
		if span, typed := l.File.Native.Nix().OptionTypeAt(l.Span.Start); typed {
			out = append(out, hostnav.Location{File: l.File, Span: span})
		}
	}
	return hostLocations(out, here.encoding), nil
}

func (s *Server) nixElsewhere(ctx context.Context, docs *docstore.View, here nativeHere) []lsp.Location {
	doc := here.Native.Nix()
	known := s.nixEvaluated(ctx, docs, here.snapshot)
	defer known.done()
	names, _, inNixpkgs := doc.NixpkgsPathAt(here.source)
	switch {
	case inNixpkgs && names[0] == nix.LibName:
		entry, ok := s.nixLibraryEntry(here.File, names[1:])
		if ok && entry.Builtin == "" {
			return declarationLocations(entry.Declaration)
		}
		if ok {
			return nil
		}
		return nixpkgsDeclared(known, names)
	case inNixpkgs:
		if pkg, ok := known.NixpkgsPackage(names); ok && pkg.Declaration.File != "" {
			return declarationLocations(known.realised([]nixeval.Declaration{pkg.Declaration})...)
		}
		return nixpkgsDeclared(known, names)
	}
	return declarationLocations(known.realised(doc.OptionDeclarations(here.source, known))...)
}

func nixpkgsDeclared(known *nixRequest, names []string) []lsp.Location {
	declaration, ok := known.NixpkgsDeclaration(names)
	if !ok {
		return nil
	}
	return declarationLocations(known.realised([]nixeval.Declaration{declaration})...)
}

func declarationLocations(declarations ...nixeval.Declaration) []lsp.Location {
	var out []lsp.Location
	for _, d := range declarations {
		if !filepath.IsAbs(d.File) {
			continue
		}
		at := lsp.Position{Line: uint32(max(d.Line-1, 0)), Character: uint32(max(d.Column-1, 0))} //nolint:gosec // lines and columns of a source file fit
		out = append(out, lsp.Location{URI: fileuri.FromPath(d.File), Range: lsp.Range{Start: at, End: at}})
	}
	return out
}

func (s *Server) nativeRename(hit nativeHit, enc docstore.Encoding, docs *docstore.View, newName string) (lsp.WorkspaceEdit, error) {
	occs, err := hit.group.Rename(hit.symbol, newName)
	if err != nil {
		return lsp.WorkspaceEdit{}, renameError(err)
	}
	var files []fileEdits
	index := map[string]int{}
	for _, o := range occs {
		i, ok := index[o.File.URI]
		if !ok {
			_, open := docs.Document(o.File.URI)
			i = len(files)
			index[o.File.URI] = i
			files = append(files, fileEdits{doc: o.File.Doc.Source(), versioned: open})
		}
		files[i].edits = append(files[i].edits, o.Edits(newName)...)
	}
	return s.multiFileEdit(enc, files)
}
