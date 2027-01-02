package server

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/actions"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

func (s *Server) nixRefactorings(snap *snapshot, p lsp.CodeActionParams) ([]lsp.CodeAction, error) {
	source := snap.Doc.Source()
	selection, _ := source.Positions(snap.encoding).Span(p.Range)
	var out []lsp.CodeAction
	doc := snap.Native.Nix()
	for _, r := range slices.Concat(doc.Refactorings(selection), doc.HostedRefactorings(selection)) {
		kind := nixActionKind(r.Kind)
		if !wants(p.Context.Only, kind) {
			continue
		}
		if r.Create != nil {
			extracted, offered, err := s.nixExtractEdit(snap, r)
			if err != nil {
				return nil, err
			}
			if offered {
				out = append(out, lsp.CodeAction{Title: r.Title, Kind: lsp.CodeActionKind(kind), Edit: &extracted})
			}
			continue
		}
		edit, err := s.workspaceEdit(source, snap.encoding, r.Edits)
		if err != nil {
			return nil, err
		}
		out = append(out, lsp.CodeAction{Title: r.Title, Kind: lsp.CodeActionKind(kind), Edit: &edit})
	}
	return out, nil
}

func (s *Server) nixExtractEdit(snap *snapshot, r nix.Refactoring) (lsp.WorkspaceEdit, bool, error) {
	caps := s.session.clientCapabilities().Workspace.WorkspaceEdit
	if !snap.Doc.Local || !caps.DocumentChanges || !slices.Contains(caps.ResourceOperations, "create") {
		return lsp.WorkspaceEdit{}, false, nil
	}
	path := filepath.Join(filepath.Dir(snap.Path), r.Create.Name)
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return lsp.WorkspaceEdit{}, false, nil
	}
	uri := fileuri.FromPath(path)
	created := docstore.NewDocument(uri, "nix", 0, "")
	edit, err := s.multiFileEdit(snap.encoding, []fileEdits{
		{doc: snap.Doc.Source(), edits: r.Edits},
		{doc: created, edits: []textedit.Edit{{Start: 0, End: 0, NewText: r.Create.Text}}},
	})
	if err != nil {
		return lsp.WorkspaceEdit{}, false, err
	}
	edit.CreateFiles = []lsp.CreateFile{{URI: uri}}
	return edit, true, nil
}

func nixActionKind(kind nix.RefactorKind) actions.Kind {
	switch kind {
	case nix.RefactorExtract:
		return actions.RefactorExtract
	case nix.RefactorInline:
		return actions.RefactorInline
	case nix.RefactorRewrite:
		return actions.RefactorRewrite
	}
	panic(fmt.Sprintf("server: Nix refactoring kind %d has no action kind", kind))
}
