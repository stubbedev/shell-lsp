package server

import (
	"fmt"

	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/host/model"
)

func nativeKind(kind model.Kind) lsp.SymbolKind {
	switch kind {
	case model.KindRecipe, model.KindAlias, model.KindFunction, model.KindTarget:
		return lsp.SymbolFunction
	case model.KindVariable:
		return lsp.SymbolVariable
	case model.KindParameter:
		return lsp.SymbolVariable
	case model.KindModule, model.KindStage:
		return lsp.SymbolModule
	case model.KindSetting, model.KindAttribute, model.KindKeyword:
		return lsp.SymbolProperty
	}
	panic(fmt.Sprintf("server: host kind %s has no LSP symbol kind", kind))
}

func (s *Server) nativeSymbols(snap *snapshot) []lsp.DocumentSymbol {
	ix := snap.Native.Index
	at := sourcePositions(snap.File, snap.encoding)
	var build func(parent int) []lsp.DocumentSymbol
	build = func(parent int) []lsp.DocumentSymbol {
		out := []lsp.DocumentSymbol{}
		for _, i := range ix.Children(parent) {
			sym := ix.Symbols[i]
			out = append(out, lsp.DocumentSymbol{
				Name:           sym.Name,
				Detail:         sym.Description(),
				Kind:           nativeKind(sym.Kind),
				Range:          at.Range(sym.Span),
				SelectionRange: at.Range(sym.Selection),
				Children:       build(int(i)),
			})
		}
		return out
	}
	return build(model.NoParent)
}

func flatten(out []lsp.SymbolInformation, uri string, symbols []lsp.DocumentSymbol, container string) []lsp.SymbolInformation {
	for _, sym := range symbols {
		out = append(out, lsp.SymbolInformation{Name: sym.Name, Kind: sym.Kind, Location: lsp.Location{URI: uri, Range: sym.Range}, ContainerName: container})
		out = flatten(out, uri, sym.Children, sym.Name)
	}
	return out
}

func nativeFolds(snap *snapshot) []lsp.FoldingRange {
	at := sourcePositions(snap.File, snap.encoding)
	var out []lsp.FoldingRange
	for _, f := range snap.Native.Index.AllFolds() {
		r := at.Range(f.Span)
		if r.End.Line <= r.Start.Line {
			continue
		}
		fold := lsp.FoldingRange{StartLine: r.Start.Line, EndLine: r.End.Line}
		if f.Comment {
			fold.Kind = lsp.FoldingComment
		}
		out = append(out, fold)
	}
	return out
}
