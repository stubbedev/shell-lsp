package server

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/nix/highlight"
	"github.com/stubbedev/shell-lsp/internal/project/navigation"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/semantic"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/structure"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type semanticLegend struct {
	TokenTypes     []string `json:"tokenTypes"`
	TokenModifiers []string `json:"tokenModifiers"`
}

type semanticFull struct {
	Delta bool `json:"delta"`
}

type SemanticTokensOptions struct {
	Legend semanticLegend `json:"legend"`
	Range  bool           `json:"range"`
	Full   *semanticFull  `json:"full,omitempty"`
}

func semanticTokens(c *ServerCapabilities) *SemanticTokensOptions {
	options := ensure(&c.SemanticTokensProvider)
	options.Legend = semanticLegend{TokenTypes: semantic.TypeNames[:], TokenModifiers: semantic.ModifierNames}
	return options
}

type semanticCache struct {
	open    func(uri string) bool
	mu      sync.Mutex
	results map[string]lsp.SemanticTokens
	next    atomic.Uint64
}

func newSemanticCache(open func(uri string) bool) *semanticCache {
	return &semanticCache{open: open, results: map[string]lsp.SemanticTokens{}}
}

func (c *semanticCache) remember(uri string, data []uint32) lsp.SemanticTokens {
	tokens := lsp.SemanticTokens{ResultID: strconv.FormatUint(c.next.Add(1), 10), Data: data}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open(uri) {
		c.results[uri] = tokens
	}
	return tokens
}

func (c *semanticCache) previous(uri, resultID string) ([]uint32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	prev, ok := c.results[uri]
	return prev.Data, ok && prev.ResultID == resultID
}

func (c *semanticCache) forget(uri string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.results, uri)
}

type placedToken struct {
	r         lsp.Range
	kind      semantic.Type
	modifiers semantic.Modifier
}

func place(out []placedToken, at docstore.Positions, tokens []semantic.Token) []placedToken {
	out = slices.Grow(out, len(tokens))
	for _, t := range tokens {
		r := at.Range(t.Span)
		if r.End.Line == r.Start.Line && r.End.Character > r.Start.Character {
			out = append(out, placedToken{r: r, kind: t.Type, modifiers: t.Modifiers})
		}
	}
	return out
}

func before(a, b lsp.Position) bool { return comparePositions(a, b) < 0 }

func encodeTokens(placed []placedToken, within *lsp.Range) []uint32 {
	slices.SortStableFunc(placed, func(a, b placedToken) int {
		return comparePositions(a.r.Start, b.r.Start)
	})
	data := make([]uint32, 0, len(placed)*5)
	var prevLine, prevChar uint32
	for _, p := range placed {
		start, end := p.r.Start, p.r.End
		if within != nil && (!before(within.Start, end) || !before(start, within.End)) {
			continue
		}
		deltaChar := start.Character
		if start.Line == prevLine {
			deltaChar -= prevChar
		}
		data = append(data, start.Line-prevLine, deltaChar, end.Character-start.Character, uint32(p.kind), uint32(p.modifiers))
		prevLine, prevChar = start.Line, start.Character
	}
	return data
}

func placeOrdered(at docstore.Positions, tokens []semantic.Token) []placedToken {
	text := at.Document().Text()
	enc := at.Encoding()
	from := 0
	var here lsp.Position
	advance := func(offset int) lsp.Position {
		between := text[from:offset]
		if strings.IndexByte(between, char.Newline) >= 0 {
			here = at.Position(offset)
		} else {
			here.Character += enc.Units(between)
		}
		from = offset
		return here
	}
	out := make([]placedToken, len(tokens))
	for i, t := range tokens {
		start := advance(t.Span.Start)
		out[i] = placedToken{r: lsp.Range{Start: start, End: advance(t.Span.End)}, kind: t.Type, modifiers: t.Modifiers}
	}
	return out
}

// tokensWithin takes the tokens in their order, of which none overlap, and a
// range or nil for all of them.
func tokensWithin(tokens []semantic.Token, at docstore.Positions, within *lsp.Range) []semantic.Token {
	if within == nil {
		return tokens
	}
	span, _ := at.Span(*within)
	first := sort.Search(len(tokens), func(i int) bool { return tokens[i].Span.End >= span.Start })
	last := first + sort.Search(len(tokens)-first, func(i int) bool { return tokens[first+i].Span.Start > span.End })
	return tokens[first:last]
}

func (s *Server) placedTokens(snap *snapshot, within *lsp.Range) []placedToken {
	if snap.Native == nil {
		return place(nil, snap.positions(), tokensWithin(s.semanticTokens(snap.File), snap.positions(), within))
	}
	source := sourcePositions(snap.File, snap.encoding)
	if snap.Native.Language == host.Nix {
		return placeOrdered(source, tokensWithin(s.nixTokens(snap.File), source, within))
	}
	var shell []placedToken
	for _, variant := range snap.Variants() {
		shell = place(shell, snap.positions(), tokensWithin(s.semanticTokens(variant), snap.positions(), within))
	}
	shell = slices.DeleteFunc(shell, func(p placedToken) bool {
		_, inside := snap.positions().Offset(p.r.Start)
		return !inside
	})
	return place(shell, source, snap.Native.Index.Tokens)
}

func (s *Server) semanticTokens(file *workspace.File) []semantic.Token {
	return file.Memo("semantic.tokens", s.sharedStamp(file), func() []semantic.Token {
		return semantic.Tokens(file.Tree, s.imports(file), s.sourcedOptions(file), embeddedPrograms(file))
	})
}

func (s *Server) sharedStamp(files ...*workspace.File) uint64 {
	stamp, env := s.workspace.Generation(), s.navigationEnv()
	for _, file := range files {
		stamp += navigation.SourcesStamp(file, env)
	}
	return stamp
}

func (s *Server) nixTokens(file *workspace.File) []semantic.Token {
	proven := s.nixProvenFile(file)
	return file.Memo("semantic.nix", s.sharedStamp(file.Variants()...)+proven.revision, func() []semantic.Token {
		tree, table := file.Native.Nix().Syntax()
		variants := file.Variants()
		shells := file.Native.Index.Shells
		if wrapped := proven.file(); wrapped != nil {
			variants = slices.Concat(variants, wrapped.Variants())
			shells = slices.Concat(shells, wrapped.Native.Index.Shells)
		}
		pieces := make([]textspan.Span, len(shells))
		for i, shell := range shells {
			pieces[i] = shell.Span
		}
		slices.SortFunc(pieces, func(a, b textspan.Span) int { return cmp.Compare(a.Start, b.Start) })
		return highlight.Tokens(tree, table, s.hostShellTokens(variants), pieces)
	})
}

func (s *Server) hostShellTokens(variants []*workspace.File) []semantic.Token {
	var out []semantic.Token
	out = append(out, variants[0].Native.Index.Tokens...)
	for _, variant := range variants {
		for _, t := range s.semanticTokens(variant) {
			t.Span = textspan.Span{Start: variant.Doc.SourceOffset(t.Span.Start), End: variant.Doc.SourceOffset(t.Span.End)}
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b semantic.Token) int { return cmp.Compare(a.Span.Start, b.Span.Start) })
	return out
}

func (s *Server) handleSemanticTokensFull(_ context.Context, docs *docstore.View, p lsp.SemanticTokensParams) (any, error) {
	snap, err := s.snapshot(docs, p.TextDocument.URI)
	if err != nil {
		return nil, err
	}
	return s.semantic.remember(p.TextDocument.URI, encodeTokens(s.placedTokens(snap, nil), nil)), nil
}

func (s *Server) handleSemanticTokensDelta(_ context.Context, docs *docstore.View, p lsp.SemanticTokensDeltaParams) (any, error) {
	snap, err := s.snapshot(docs, p.TextDocument.URI)
	if err != nil {
		return nil, err
	}
	data := encodeTokens(s.placedTokens(snap, nil), nil)
	previous, ok := s.semantic.previous(p.TextDocument.URI, p.PreviousResultID)
	current := s.semantic.remember(p.TextDocument.URI, data)
	if !ok {
		return current, nil
	}
	return lsp.SemanticTokensDelta{ResultID: current.ResultID, Edits: tokenEdits(previous, data)}, nil
}

func tokenEdits(before, after []uint32) []lsp.SemanticTokensEdit {
	prefix := 0
	for prefix < len(before) && prefix < len(after) && before[prefix] == after[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(before)-prefix && suffix < len(after)-prefix && before[len(before)-1-suffix] == after[len(after)-1-suffix] {
		suffix++
	}
	if prefix == len(before) && prefix == len(after) {
		return []lsp.SemanticTokensEdit{}
	}
	return []lsp.SemanticTokensEdit{{
		Start:       uint32(prefix),
		DeleteCount: uint32(len(before) - prefix - suffix), //nolint:gosec
		Data:        append([]uint32{}, after[prefix:len(after)-suffix]...),
	}}
}

func (s *Server) handleSemanticTokensRange(_ context.Context, docs *docstore.View, p lsp.SemanticTokensRangeParams) (any, error) {
	snap, err := s.snapshot(docs, p.TextDocument.URI)
	if err != nil {
		return nil, err
	}
	return lsp.SemanticTokens{Data: encodeTokens(s.placedTokens(snap, &p.Range), &p.Range)}, nil
}

func spansCross(a, b textspan.Span) bool {
	return a.Start < b.Start && b.Start < a.End && a.End < b.End || b.Start < a.Start && a.Start < b.End && b.End < a.End
}

func (s *Server) handleSelectionRange(_ context.Context, docs *docstore.View, p lsp.SelectionRangeParams) (any, error) {
	snap, err := s.snapshot(docs, p.TextDocument.URI)
	if err != nil {
		return nil, err
	}
	out := make([]lsp.SelectionRange, len(p.Positions))
	source := sourcePositions(snap.File, snap.encoding)
	for i, pos := range p.Positions {
		offset, inside := snap.positions().Offset(pos)
		var ranges []lsp.Range
		at := snap.Doc.Source().PositionToOffset(pos, snap.encoding)
		outer := textspan.Span{Start: at, End: at}
		if inside {
			at = snap.Doc.SourceOffset(offset)
		}
		var enclosing []textspan.Span
		if snap.Native != nil {
			enclosing = snap.Native.Enclosing(at)
		}
		if inside {
			path := structure.SelectionPath(snap.Tree, offset)
			if snap.Native != nil {
				path = path[:len(path)-1]
			}
			for _, span := range path {
				authored := textspan.Span{Start: snap.Doc.SourceOffset(span.Start), End: snap.Doc.SourceOffset(span.End)}
				if slices.ContainsFunc(enclosing, func(host textspan.Span) bool { return spansCross(host, authored) }) {
					break
				}
				ranges = append(ranges, snap.positions().Range(span))
				outer = authored
			}
		}
		if snap.Native != nil {
			for _, span := range enclosing {
				if span.Start <= outer.Start && outer.End <= span.End && span != outer {
					ranges = append(ranges, source.Range(span))
				}
			}
		}
		if len(ranges) == 0 {
			position := source.Position(at)
			ranges = []lsp.Range{{Start: position, End: position}}
		}
		ranges = slices.Compact(ranges)
		var parent *lsp.SelectionRange
		for _, r := range slices.Backward(ranges) {
			parent = &lsp.SelectionRange{Range: r, Parent: parent}
		}
		out[i] = *parent
	}
	return out, nil
}
