package parser

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type subscriptKey struct {
	reference int
	array     string
}

func (b *builder) paramExp(n *syntax.ParamExp) {
	if n.Param == nil || n.Names != 0 || !n.Param.ValuePos.IsValid() {
		return
	}
	name, _, _ := strings.Cut(n.Param.Value, ".")
	if !IsName(name) || AssignedElement(n, b.stack) {
		return
	}
	b.referenceStart(n.Param, name, ParamReadRole(n, b.stack))
}

func (b *builder) referenceStart(lit *syntax.Lit, name string, role ReadRole) {
	start := offset(lit.Pos())
	b.reference(name, textspan.Span{Start: start, End: start + len(name)}, role)
}

func (b *builder) reference(name string, span textspan.Span, role ReadRole) {
	b.index.References = append(b.index.References, Reference{Name: name, Span: span, Within: b.scope(), Role: role})
}

func (b *builder) namesRead(reads []NameRead) {
	for _, r := range reads {
		b.reference(r.Name, r.Span, ValueRead)
		if r.Array != "" {
			b.keys = append(b.keys, subscriptKey{reference: len(b.index.References) - 1, array: r.Array})
		}
	}
}

func (b *builder) literalArithmetic(w *syntax.Word) {
	reads, _ := LiteralArithmeticReads(w)
	b.namesRead(reads)
}

func (b *builder) arithmeticWord(w *syntax.Word) {
	if name, array, ok := ArithmeticWordRead(b.stack, w); ok {
		b.namesRead([]NameRead{{Name: name.Value, Span: b.span(name), Array: array}})
	}
}

func (b *builder) arithmeticAssign(n *syntax.BinaryArithm) {
	if IsArithmeticAssignment(n.Op) {
		b.arithmeticDefinition(n.X, n)
	}
}

func (b *builder) arithmeticDefinition(target syntax.ArithmExpr, expr syntax.ArithmExpr) {
	name, ok := ArithmeticTarget(target)
	if !ok {
		return
	}
	b.index.Definitions = append(b.index.Definitions, Definition{
		Name:     name.Value,
		NameSpan: b.span(name),
		Span:     b.span(expr),
		Kind:     DefArithmetic,
		Within:   b.scope(),
		Node:     expr,
	})
}

func (b *builder) quotedLet(n *syntax.LetClause) {
	for _, expr := range n.Exprs {
		names, ok := QuotedArithmetic(expr)
		if !ok {
			continue
		}
		b.namesRead(names.Reads)
		for _, a := range names.Assignments {
			b.index.Definitions = append(b.index.Definitions, Definition{
				Name:     a.Name,
				NameSpan: a.NameSpan,
				Span:     a.Span,
				Kind:     DefArithmetic,
				Within:   b.scope(),
				Node:     a.Node,
			})
		}
	}
}
