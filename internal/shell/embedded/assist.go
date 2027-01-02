package embedded

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/embedded/lang"
	"github.com/stubbedev/shell-lsp/internal/embedded/sed"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type ItemKind uint8

const (
	FunctionItem ItemKind = iota
	VariableItem
	CommandItem
	OperatorItem
	LabelItem
)

type Item struct {
	Label  string
	Detail string
	Doc    string
	Span   textspan.Span
	Kind   ItemKind
}

func CompletionsAt(programs []Program, source int) []Item {
	for i := range programs {
		p := &programs[i]
		cursor, ok := p.cursor(source)
		if !ok {
			continue
		}
		return languages[p.Language].complete(p, cursor, source)
	}
	return nil
}

func completeNames(names func() lang.Docs) func(*Program, int, int) []Item {
	return func(p *Program, cursor, _ int) []Item {
		at := cursor - 1
		tok, ok := p.Result.TokenAt(at)
		if !ok || tok.Kind != lang.Function && tok.Kind != lang.Variable {
			return nil
		}
		return p.completions(tok, p.Text[tok.Start:min(at+1, tok.End)], names())
	}
}

func (p *Program) completions(tok lang.Token, prefix string, names lang.Docs) []Item {
	span := p.Span(tok.Start, tok.End)
	var out []Item
	for _, b := range p.Bindings {
		if strings.HasPrefix(b.Name, prefix) {
			out = append(out, Item{Label: b.Name, Detail: b.Flag + " " + b.Name, Span: span, Kind: VariableItem})
		}
	}
	for name, doc := range names {
		if strings.HasPrefix(name, prefix) {
			out = append(out, Item{Label: name, Detail: doc.Signature, Doc: doc.Summary, Span: span, Kind: FunctionItem})
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int { return strings.Compare(a.Label, b.Label) })
	return slices.CompactFunc(out, func(a, b Item) bool { return a.Label == b.Label })
}

var sedItemKinds = [...]ItemKind{sed.Commands: CommandItem, sed.Operators: OperatorItem, sed.Labels: LabelItem}

func completeSed(p *Program, cursor, source int) []Item {
	c, ok := sed.Complete(p.Text, sedSyntax(p.extended), cursor)
	if !ok || len(c.Candidates) == 0 {
		return nil
	}
	span := textspan.Span{Start: source, End: source}
	if c.Start < cursor {
		span.Start = p.Span(c.Start, cursor).Start
	}
	out := make([]Item, len(c.Candidates))
	for i, candidate := range c.Candidates {
		out[i] = Item{Label: candidate.Label, Detail: candidate.Doc.Signature, Doc: candidate.Doc.Summary, Span: span, Kind: sedItemKinds[c.Context]}
	}
	return out
}

type Signature struct {
	Label  string
	Doc    string
	Params []textspan.Span
	Active int
}

func SignatureAt(programs []Program, source int) (Signature, bool) {
	for i := range programs {
		p := &programs[i]
		at, ok := p.offset(max(source-1, 0))
		if !ok {
			continue
		}
		return p.signature(at + 1)
	}
	return Signature{}, false
}

func (p *Program) signature(at int) (Signature, bool) {
	depth, active := 0, 0
	separator := languages[p.Language].argSeparator
	tokens := p.Result.Tokens
	next := len(tokens) - 1
	for i := min(at, len(p.Text)) - 1; i >= 0; i-- {
		for next >= 0 && tokens[next].Start > i {
			next--
		}
		if next >= 0 && i < tokens[next].End && opaqueToken(tokens[next].Kind) {
			i = tokens[next].Start
			continue
		}
		switch p.Text[i] {
		case char.RightParen:
			depth++
		case separator[0]:
			if depth == 0 {
				active++
			}
		case char.LeftParen:
			if depth > 0 {
				depth--
				continue
			}
			return p.calleeSignature(i, next, separator, active)
		}
	}
	return Signature{}, false
}

func opaqueToken(kind lang.Kind) bool {
	return kind == lang.String || kind == lang.Regexp || kind == lang.Comment
}

func (p *Program) calleeSignature(open, before int, separator string, active int) (Signature, bool) {
	if before < 0 {
		return Signature{}, false
	}
	callee := p.Result.Tokens[before]
	if callee.Kind != lang.Function || strings.TrimSpace(p.Text[callee.End:open]) != "" {
		return Signature{}, false
	}
	doc, known := languages[p.Language].doc(p.Text[callee.Start:callee.End], callee)
	if !known {
		return Signature{}, false
	}
	return signatureOf(doc, separator, active)
}

func signatureOf(doc lang.Doc, separator string, active int) (Signature, bool) {
	label := doc.Signature
	if i := strings.LastIndex(label, ", "); i >= 0 && !strings.Contains(label[:i], "(") {
		label = label[i+2:]
	}
	open, end := strings.IndexByte(label, char.LeftParen), strings.LastIndexByte(label, char.RightParen)
	if open < 0 || end <= open+1 {
		return Signature{}, false
	}
	var params []textspan.Span
	start := open + 1
	nested := 0
	for i := open + 1; i <= end; i++ {
		switch {
		case i < end && label[i] == char.LeftBracket:
			nested++
		case i < end && label[i] == char.RightBracket:
			nested--
		case i == end || nested == 0 && label[i] == separator[0]:
			params = append(params, trimmedParam(label, start, i))
			start = i + 1
		}
	}
	return Signature{Label: label, Doc: doc.Summary, Params: params, Active: min(active, len(params)-1)}, true
}

func trimmedParam(label string, start, end int) textspan.Span {
	for start < end && label[start] == char.Space {
		start++
	}
	return textspan.Span{Start: start, End: end}
}
