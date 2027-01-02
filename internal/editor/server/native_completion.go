package server

import (
	"context"
	"fmt"

	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/hostnav"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func nativeCompletionKind(kind model.Kind) lsp.CompletionItemKind {
	switch kind {
	case model.KindRecipe, model.KindAlias, model.KindFunction, model.KindTarget:
		return lsp.CompletionFunction
	case model.KindVariable, model.KindParameter:
		return lsp.CompletionVariable
	case model.KindModule, model.KindStage:
		return lsp.CompletionModule
	case model.KindSetting, model.KindAttribute:
		return lsp.CompletionProperty
	case model.KindKeyword:
		return lsp.CompletionKeyword
	}
	panic(fmt.Sprintf("server: host kind %s has no LSP completion kind", kind))
}

func nativeItem(label string, kind model.Kind, detail string, span textspan.Span, at docstore.Positions) lsp.CompletionItem {
	return plainItem(label, nativeCompletionKind(kind), detail, span, at)
}

func plainItem(label string, kind lsp.CompletionItemKind, detail string, span textspan.Span, at docstore.Positions) lsp.CompletionItem {
	return lsp.CompletionItem{
		Label:            label,
		Kind:             kind,
		Detail:           detail,
		InsertTextFormat: lsp.InsertPlainText,
		TextEdit:         &lsp.CompletionEdit{NewText: label, Insert: at.Range(span)},
	}
}

func (s *Server) nativeCompletion(ctx context.Context, docs *docstore.View, here nativeHere) (lsp.CompletionList, error) {
	if here.host.Language() == host.Nix {
		return s.nixCompletion(ctx, docs, here)
	}
	g, err := s.group(ctx, docs, here.host)
	if err != nil {
		return lsp.CompletionList{}, err
	}
	at := sourcePositions(here.File, here.encoding)
	items := []lsp.CompletionItem{}
	for _, it := range g.Complete(here.source) {
		item := nativeItem(it.Label, it.Kind, it.Detail, it.Span, at)
		if it.Doc != "" {
			item.Documentation = lsp.Markdown(it.Doc)
		}
		items = append(items, item)
	}
	return lsp.CompletionList{Items: items}, nil
}

func (s *Server) nixCompletion(ctx context.Context, docs *docstore.View, here nativeHere) (lsp.CompletionList, error) {
	at := sourcePositions(here.File, here.encoding)
	if items, hosted := hostnav.EmbeddedComplete(here.File, here.source); hosted {
		out := make([]lsp.CompletionItem, 0, len(items))
		for _, it := range items {
			item := nativeItem(it.Label, it.Kind, it.Detail, it.Span, at)
			if it.Doc != "" {
				item.Documentation = lsp.Markdown(it.Doc)
			}
			out = append(out, item)
		}
		return lsp.CompletionList{Items: out}, nil
	}
	known := s.nixEvaluated(ctx, docs, here.snapshot)
	defer known.done()
	text := here.File.Doc.Source().Text()
	cursor, located := nix.Locate(text, here.source, s.nixFiles(docs, here.File))
	if !located {
		return lsp.CompletionList{IsIncomplete: known.incomplete, Items: []lsp.CompletionItem{}}, nil
	}
	found := cursor.Complete(known)
	linking := false
	if req, wanted := cursor.MembersWanted(); wanted && here.Doc.Local {
		g, err := s.group(ctx, docs, here.host)
		if err != nil {
			return lsp.CompletionList{}, err
		}
		linking = g.Linking()
		found = withProjectMembers(found, g.NixMembers(req))
	}
	if parent, word, wanted := cursor.LibraryMembersWanted(); wanted {
		if library, ok := s.nixLibrary(here.File); ok {
			found = withProjectMembers(found, nix.LibraryItems(library.Members(parent), parent, word))
		}
	}
	if withs, word := cursor.LibraryWiths(); len(withs) > 0 {
		if library, ok := s.nixLibrary(here.File); ok {
			for _, parent := range withs {
				found = withProjectMembers(found, nix.LibraryItems(library.Members(parent), parent, word))
			}
		}
	}
	items := make([]lsp.CompletionItem, 0, len(found))
	for _, it := range found {
		item := nativeItem(it.Label, it.Kind, it.Detail, it.Span, at)
		if it.HasDoc() {
			data, err := encodeData(completionData{Name: it.Label, URI: here.URI, Offset: here.source, Nix: true})
			if err != nil {
				return lsp.CompletionList{}, err
			}
			item.Data = data
		}
		items = append(items, item)
	}
	return lsp.CompletionList{IsIncomplete: known.incomplete || linking, Items: items}, nil
}

func withProjectMembers(found, members []nix.Item) []nix.Item {
	seen := make(map[string]bool, len(found)+len(members))
	for _, it := range found {
		seen[it.Label] = true
	}
	for _, member := range members {
		if !seen[member.Label] {
			seen[member.Label] = true
			found = append(found, member)
		}
	}
	return found
}

func (s *Server) resolveNixCompletion(ctx context.Context, docs *docstore.View, item lsp.CompletionItem, data completionData) lsp.CompletionItem {
	snap, err := s.snapshot(docs, data.URI)
	if err != nil {
		return item
	}
	known := s.nixEvaluated(ctx, docs, snap)
	defer known.done()
	if doc, ok := nix.ItemDoc(snap.Doc.Source().Text(), data.Offset, data.Name, s.nixFiles(docs, snap.File), known); ok {
		item.Documentation = lsp.Markdown(doc)
	}
	return item
}

func (s *Server) nixFiles(docs *docstore.View, file *workspace.File) nix.Files {
	return hostnav.NixFiles(s.hostEnv(docs, host.Nix).Loader, file)
}
