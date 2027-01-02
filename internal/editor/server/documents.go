package server

import (
	"context"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/files/platform"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/navigation"
)

func (s *Server) handleDidOpen(_ context.Context, openParams lsp.DidOpenTextDocumentParams) error {
	item := openParams.TextDocument
	if path, err := fileuri.ToPath(item.URI); err == nil {
		item.Text = s.workspace.KnownText(path, item.Text)
	}
	s.docs.Open(item)
	s.logger.Debug("document opened", "uri", item.URI, "version", item.Version)
	s.documentChanged(item.URI)
	if language, known := host.Of(item.URI, item.LanguageID); known && language == host.Nix {
		s.scheduleNixProjects()
	}
	go func() {
		if snap, err := s.snapshot(s.docs.View(), item.URI); err == nil {
			s.prefetchCommands(snap.Tree)
		}
		s.warmFlakeOf(docstore.LocationOf(item.URI), false)
	}()
	return nil
}

func (s *Server) handleDidSave(_ context.Context, saveParams lsp.DidSaveTextDocumentParams) error {
	go s.warmFlakeOf(docstore.LocationOf(saveParams.TextDocument.URI), true)
	return nil
}

func (s *Server) handleDidChange(_ context.Context, changeParams lsp.DidChangeTextDocumentParams) error {
	uri := changeParams.TextDocument.URI
	if err := s.docs.Change(uri, changeParams.TextDocument.Version, changeParams.ContentChanges); err != nil {
		s.logger.Warn("didChange rejected", "err", err)
		return nil
	}
	s.documentChanged(uri)
	return nil
}

func (s *Server) handleDidClose(_ context.Context, closeParams lsp.DidCloseTextDocumentParams) error {
	uri := closeParams.TextDocument.URI
	s.docs.Close(uri)
	last := s.snapshots.forget(uri)
	s.lintMemories.forget(uri)
	s.semantic.forget(uri)
	s.delivery.closed(uri)
	s.forgetNixClasses(uri)
	s.symbols.closes.Add(1)
	if path, err := fileuri.ToPath(uri); err == nil {
		s.projects.Forget(path)
		if last != nil {
			s.workspace.Adopt(path, last.File)
		}
	}
	return nil
}

func (s *Server) documentChanged(uri string) {
	s.warmth.schedule(uri)
	s.delivery.changed(uri)
	view := s.docs.View()
	doc, ok := view.Document(uri)
	if !ok {
		return
	}
	language, ok := host.Of(doc.URI, doc.Language)
	if !ok {
		return
	}
	var related []string
	for _, other := range view.Documents() {
		if l, ok := host.Of(other.URI, other.Language); ok && l == language && other.URI != uri {
			related = append(related, other.URI)
		}
	}
	if len(related) > 0 {
		s.delivery.refresh(context.Background(), related)
	}
}

func negotiateEncoding(preferred []string) docstore.Encoding {
	for _, name := range preferred {
		if enc, err := docstore.EncodingFromName(name); err == nil {
			return enc
		}
	}
	return docstore.EncodingUTF16
}

func (s *Server) openSourcing(uri string) []string {
	path, err := fileuri.ToPath(uri)
	if err != nil {
		return nil
	}
	view, env := s.docs.View(), s.navigationEnv()
	var sourcing []string
	for _, doc := range view.Documents() {
		if doc.URI == uri {
			continue
		}
		snap, err := s.snapshot(view, doc.URI)
		if err != nil {
			continue
		}
		if slices.ContainsFunc(navigation.Chain(snap.File, env), func(f *workspace.File) bool { return platform.Native.Fold(f.Path) == platform.Native.Fold(path) }) {
			sourcing = append(sourcing, doc.URI)
		}
	}
	return sourcing
}
