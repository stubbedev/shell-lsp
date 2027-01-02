package parser

import (
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func (b *builder) descriptorVariable(n *syntax.Redirect) {
	if n.N == nil || len(n.N.Value) < 3 || n.N.Value[0] != char.LeftBrace || n.N.Value[len(n.N.Value)-1] != char.RightBrace {
		return
	}
	name := n.N.Value[1 : len(n.N.Value)-1]
	if !IsName(name) {
		return
	}
	start := offset(n.N.Pos()) + 1
	span := textspan.Span{Start: start, End: start + len(name)}
	if target, _ := Literal(n.Word); target == "-" {
		b.reference(name, span, ValueRead)
		return
	}
	b.index.Definitions = append(b.index.Definitions, Definition{
		Name:     name,
		NameSpan: span,
		Span:     b.span(n),
		Kind:     DefDescriptor,
		Within:   b.scope(),
		Node:     n,
	})
}

func (b *builder) redirect(n *syntax.Redirect) {
	opStart := offset(n.OpPos)
	opSpan := textspan.Span{Start: opStart, End: opStart + len(n.Op.String())}
	target := textspan.Span{Start: opSpan.End, End: opSpan.End}
	if n.Word != nil && len(n.Word.Parts) > 0 && n.Word.Pos().IsValid() {
		target = b.span(n.Word)
	}
	b.index.Redirects = append(b.index.Redirects, Redirect{
		Op:     n.Op,
		OpSpan: opSpan,
		Span:   textspan.Span{Start: offset(n.Pos()), End: target.End},
		Target: target,
	})
	b.descriptorVariable(n)
	if !IsHeredoc(n.Op) {
		return
	}
	delimiter, quoted := HeredocDelimiter(n.Word)
	body := textspan.Span{Start: target.End, End: target.End}
	if n.Hdoc != nil && len(n.Hdoc.Parts) > 0 {
		body = b.span(n.Hdoc)
		if !b.closedAtEnd[n] {
			body.End = max(body.Start, textline.Start(b.text, body.End))
		}
	}
	b.index.Heredocs = append(b.index.Heredocs, Heredoc{
		Delimiter: delimiter,
		Quoted:    quoted,
		Strip:     heredocStrip(n.Op),
		Span:      textspan.Span{Start: opSpan.Start, End: target.End},
		Body:      body,
		Redirect:  n,
	})
}
