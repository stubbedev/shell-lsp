package hcl

import (
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/host/hcl/syntax"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func inside(s Span, offset int) bool { return s.Start <= offset && offset <= s.End }

func (d *Document) scopeAt(offset int) model.Scope {
	scope, width := model.Global, -1
	for _, s := range d.scopes {
		if inside(s.span, offset) && (width < 0 || s.span.End-s.span.Start < width) {
			scope, width = s.scope, s.span.End-s.span.Start
		}
	}
	return scope
}

func (d *Document) inComment(offset int) bool {
	for _, t := range d.File.Tokens {
		if t.Kind == syntax.TokComment && t.Span.Start < offset && offset <= t.Span.End {
			return !strings.HasSuffix(t.Text(d.File.Text), "\n") || offset < t.Span.End
		}
	}
	return false
}

func wordChar(r rune) bool { return syntax.IdentPart(r) }

func (d *Document) wordAt(offset int) Span {
	text := d.File.Text
	start, end := offset, offset
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:start])
		if !wordChar(r) {
			break
		}
		start -= size
	}
	for end < len(text) {
		r, size := utf8.DecodeRuneInString(text[end:])
		if !wordChar(r) {
			break
		}
		end += size
	}
	return Span{Start: start, End: end}
}

type site struct {
	blocks    []*syntax.Block
	attribute *syntax.Attribute
	value     bool
	header    bool
}

func locate(body *syntax.Body, offset int, s site) site {
	for _, it := range body.Items {
		switch x := it.(type) {
		case *syntax.Attribute:
			if !inside(x.Span, offset) {
				continue
			}
			s.attribute = x
			s.value = offset > x.Name.Span.End
			return s
		case *syntax.Block:
			if x.Open.End <= offset && offset <= x.Close.Start {
				s.blocks = append(s.blocks, x)
				return locate(x.Body, offset, s)
			}
			if inside(Span{Start: x.Span.Start, End: x.Open.Start}, offset) {
				s.header = true
				return s
			}
		}
	}
	return s
}

func (d *Document) lineStart(offset int) bool {
	text := d.File.Text
	for i := offset - 1; i >= 0 && text[i] != char.Newline; i-- {
		if text[i] != char.Space && text[i] != char.Tab {
			return false
		}
	}
	return true
}

func (d *Document) Expect(offset int) (model.Expect, bool) {
	if d.Flavour != Bake || d.inComment(offset) {
		return model.Expect{}, false
	}
	word := d.wordAt(offset)
	s := locate(d.File.Body, offset, site{})
	switch {
	case s.header:
		return model.Expect{}, false
	case s.attribute == nil || !s.value:
		if !d.lineStart(word.Start) {
			return model.Expect{}, false
		}
		if len(s.blocks) == 0 {
			return model.Expect{Kinds: []model.Kind{model.KindKeyword}, Span: word}, true
		}
		return model.Expect{Kinds: []model.Kind{model.KindAttribute}, Span: word}, true
	}
	return d.expectValue(s, word, offset)
}

func (d *Document) expectValue(s site, word Span, offset int) (model.Expect, bool) {
	block := ""
	if len(s.blocks) > 0 {
		block = s.blocks[len(s.blocks)-1].Type.Name
	}
	name := s.attribute.Name.Name
	if block == blockVariable && name == attrType || block == blockFunction && (name == attrParams || name == attrVariadic) {
		return model.Expect{}, false
	}
	if text, ok := stringAt(s.attribute.Value, offset); ok {
		if block == blockTarget && name == attrInherits || block == blockGroup && name == attrTargets {
			return model.Expect{Kinds: []model.Kind{model.KindTarget}, Span: text}, true
		}
		return model.Expect{}, false
	}
	before := strings.TrimRight(d.File.Text[:word.Start], " \t")
	if prefix, dotted := strings.CutSuffix(before, "."); dotted {
		root := d.wordAt(len(prefix))
		if d.File.Text[root.Start:root.End] == targetTraversal && (root.Start == 0 || d.File.Text[root.Start-1] != char.Dot) {
			return model.Expect{Kinds: []model.Kind{model.KindTarget}, Span: word}, true
		}
		return model.Expect{}, false
	}
	return model.Expect{Kinds: []model.Kind{model.KindVariable, model.KindFunction}, Span: word, Scope: d.scopeAt(offset)}, true
}

func stringAt(e syntax.Expr, offset int) (Span, bool) {
	var found Span
	ok := false
	var inParts func(parts []syntax.Part)
	inParts = func(parts []syntax.Part) {
		for _, p := range parts {
			switch x := p.(type) {
			case *syntax.Text:
				if inside(x.At, offset) {
					found, ok = x.At, true
				}
			case *syntax.IfPart:
				inParts(x.Then)
				inParts(x.Else)
			case *syntax.ForPart:
				inParts(x.Body)
			}
		}
	}
	syntax.Inspect(e, func(e syntax.Expr) bool {
		t, isTemplate := e.(*syntax.Template)
		if !isTemplate || !inside(t.At, offset) {
			return true
		}
		if t.Heredoc == nil && len(t.Parts) == 0 && offset == t.At.Start+1 {
			found, ok = Span{Start: offset, End: offset}, true
		}
		inParts(t.Parts)
		return true
	})
	return found, ok
}

func (d *Document) Invocation(offset int) (model.Invocation, bool) {
	var best *syntax.Call
	visit := func(e syntax.Expr) bool {
		if c, ok := e.(*syntax.Call); ok && c.Name.Span.End < offset && offset < c.End {
			best = c
		}
		return true
	}
	for _, e := range d.expressions() {
		syntax.Inspect(e, visit)
	}
	if best == nil || strings.Contains(best.Name.Name, "::") {
		return model.Invocation{}, false
	}
	active := 0
	for i, a := range best.Args {
		if offset > a.Span().End {
			active = i + 1
		}
	}
	return model.Invocation{Name: best.Name.Name, Kind: model.KindFunction, Active: active, Scope: d.scopeAt(offset)}, true
}

func (d *Document) expressions() []syntax.Expr {
	var out []syntax.Expr
	var visit func(body *syntax.Body)
	visit = func(body *syntax.Body) {
		for _, it := range body.Items {
			switch x := it.(type) {
			case *syntax.Attribute:
				out = append(out, x.Value)
			case *syntax.Block:
				visit(x.Body)
			}
		}
	}
	visit(d.File.Body)
	return out
}

func (d *Document) Enclosing(offset int) []Span {
	spans := []Span{{Start: 0, End: len(d.File.Text)}}
	var visit func(body *syntax.Body)
	visit = func(body *syntax.Body) {
		for _, it := range body.Items {
			switch x := it.(type) {
			case *syntax.Attribute:
				spans = append(spans, x.Span, x.Name.Span)
				syntax.Inspect(x.Value, func(e syntax.Expr) bool {
					spans = append(spans, e.Span())
					if t, ok := e.(*syntax.Template); ok {
						for _, p := range t.Parts {
							spans = append(spans, p.PartSpan())
						}
					}
					return true
				})
			case *syntax.Block:
				spans = append(spans, x.Span, x.Body.Span, x.Type.Span)
				for _, l := range x.Labels {
					spans = append(spans, l.Span)
				}
				visit(x.Body)
			}
		}
	}
	visit(d.File.Body)
	return model.Nested(offset, spans)
}
