package hcl

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/syntax"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/semantic"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

const maxDetail = 80

type indexer struct {
	doc    *Document
	src    string
	lines  *textline.Table
	ix     *model.Index
	scopes model.Scope
	idents map[int]semantic.Token
}

type use struct {
	scope model.Scope
	owner int
	edge  bool
}

func detail(text string) string {
	text, _, _ = strings.Cut(text, "\n")
	if len([]rune(text)) > maxDetail {
		return string([]rune(text)[:maxDetail]) + "…"
	}
	return text
}

func (d *Document) index(shells []model.Shell) *model.Index {
	f := d.File
	ix := &model.Index{Shells: shells, Extends: map[model.Scope][]model.Scope{}, Broken: len(f.Errors) > 0}
	in := &indexer{doc: d, src: f.Text, lines: textline.NewTable(f.Text), ix: ix, idents: map[int]semantic.Token{}}
	if d.Flavour == Bake {
		in.bakeBody(f.Body)
	} else {
		in.genericBody(f.Body, model.Global, model.NoParent)
	}
	for _, e := range f.Errors {
		ix.Findings = append(ix.Findings, hostcheck.Finding(hostcheck.CodeHCLSyntax, e.Span, e.Message))
	}
	in.duplicates(f.Body)
	in.tokens()
	in.folds()
	slices.SortFunc(ix.Tokens, func(a, b semantic.Token) int { return a.Span.Start - b.Span.Start })
	return ix
}

func (in *indexer) newScope(span Span) model.Scope {
	in.scopes++
	in.doc.scopes = append(in.doc.scopes, scoped{span: span, scope: in.scopes})
	return in.scopes
}

func (in *indexer) symbol(s model.Symbol) int {
	in.ix.Symbols = append(in.ix.Symbols, s)
	return len(in.ix.Symbols) - 1
}

func (in *indexer) ref(r model.Ref) {
	in.ix.Refs = append(in.ix.Refs, r)
}

func (in *indexer) mark(span Span, t semantic.Type, mods semantic.Modifier) {
	if span.End > span.Start {
		in.idents[span.Start] = semantic.Token{Span: span, Type: t, Modifiers: mods}
	}
}

func (in *indexer) text(s Span) string { return in.src[s.Start:s.End] }

func labelSelection(l syntax.Label) Span {
	if l.Quoted {
		return Span{Start: l.Span.Start + 1, End: l.Span.End - 1}
	}
	return l.Span
}

func blockHeader(b *syntax.Block) string {
	parts := []string{b.Type.Name}
	for _, l := range b.Labels {
		if l.Quoted {
			parts = append(parts, `"`+l.Name+`"`)
			continue
		}
		parts = append(parts, l.Name)
	}
	return strings.Join(parts, " ")
}

func (in *indexer) attributeDetail(a *syntax.Attribute) string {
	return detail(a.Name.Name + " = " + in.text(a.Value.Span()))
}

func (in *indexer) genericBody(body *syntax.Body, scope model.Scope, parent int) {
	for _, it := range body.Items {
		switch x := it.(type) {
		case *syntax.Attribute:
			in.symbol(model.Symbol{Arity: model.NoArity, Name: x.Name.Name, Kind: model.KindAttribute, Span: x.Span, Selection: x.Name.Span, Scope: scope, Parent: parent, Detail: in.attributeDetail(x)})
			in.mark(x.Name.Span, semantic.TypeProperty, semantic.ModDeclaration)
			in.plainExpr(x.Value)
		case *syntax.Block:
			in.genericBlock(x, scope, parent)
		}
	}
}

func (in *indexer) genericBlock(b *syntax.Block, scope model.Scope, parent int) {
	header := blockHeader(b)
	selection := b.Type.Span
	if len(b.Labels) > 0 {
		selection = labelSelection(b.Labels[len(b.Labels)-1])
	}
	sym := in.symbol(model.Symbol{Arity: model.NoArity, Name: header, Kind: model.KindModule, Span: b.Span, Selection: selection, Scope: scope, Parent: parent, Detail: header})
	in.mark(b.Type.Span, semantic.TypeKeyword, 0)
	in.labels(b)
	in.genericBody(b.Body, in.newScope(b.Body.Span), sym)
}

func (in *indexer) labels(b *syntax.Block) {
	for _, l := range b.Labels {
		if !l.Quoted {
			in.mark(l.Span, semantic.TypeNamespace, semantic.ModDeclaration)
		}
	}
}

func (in *indexer) plainExpr(e syntax.Expr) {
	syntax.Inspect(e, func(e syntax.Expr) bool {
		switch x := e.(type) {
		case *syntax.Variable:
			in.mark(x.Name.Span, semantic.TypeVariable, 0)
		case *syntax.Word:
			in.mark(x.Name.Span, semantic.TypeProperty, 0)
		case *syntax.GetAttr:
			in.mark(x.Name.Span, semantic.TypeProperty, 0)
		case *syntax.Call:
			in.mark(x.Name.Span, semantic.TypeFunction, 0)
		case *syntax.For:
			in.iterators(x.Key, x.Value, 0)
		case *syntax.Template:
			in.templateIterators(x.Parts)
		}
		return true
	})
}

func (in *indexer) templateIterators(parts []syntax.Part) {
	for _, p := range parts {
		switch x := p.(type) {
		case *syntax.ForPart:
			in.iterators(x.Key, x.Value, 0)
			in.templateIterators(x.Body)
		case *syntax.IfPart:
			in.templateIterators(x.Then)
			in.templateIterators(x.Else)
		}
	}
}

func (in *indexer) iterators(key *syntax.Ident, value syntax.Ident, scope model.Scope) {
	for _, id := range []*syntax.Ident{key, &value} {
		if id == nil {
			continue
		}
		in.mark(id.Span, semantic.TypeVariable, semantic.ModDeclaration)
		if scope != 0 {
			in.symbol(model.Symbol{Arity: model.NoArity, Name: id.Name, Kind: model.KindVariable, Span: id.Span, Selection: id.Span, Scope: scope, Parent: model.NoParent, Detail: "for " + id.Name, Hidden: true, Local: true})
		}
	}
}

func (in *indexer) bakeBody(body *syntax.Body) {
	for _, it := range body.Items {
		switch x := it.(type) {
		case *syntax.Attribute:
			sym := in.symbol(model.Symbol{Arity: model.NoArity, Name: x.Name.Name, Kind: model.KindVariable, Span: x.Span, Selection: x.Name.Span, Parent: model.NoParent, Detail: in.attributeDetail(x), Value: in.text(x.Value.Span())})
			in.mark(x.Name.Span, semantic.TypeVariable, semantic.ModDeclaration)
			in.expr(x.Value, use{owner: sym, edge: true})
		case *syntax.Block:
			in.bakeBlock(x)
		}
	}
}

func (in *indexer) keyword(b *syntax.Block) {
	in.mark(b.Type.Span, semantic.TypeKeyword, 0)
	in.ref(model.Ref{Args: model.NoArgs, Name: b.Type.Name, Kind: model.KindKeyword, Span: b.Type.Span, Owner: model.NoSymbol, Soft: true})
}

func (in *indexer) docOf(body *syntax.Body) string {
	if a, ok := body.Attribute(attrDescription); ok {
		if t, isTemplate := a.Value.(*syntax.Template); isTemplate {
			if text, plain := t.Plain(); plain {
				return text
			}
		}
	}
	return ""
}

func (in *indexer) bakeBlock(b *syntax.Block) {
	in.keyword(b)
	label := b.Labels[0]
	selection := labelSelection(label)
	scope := in.newScope(b.Body.Span)
	head := blockHeader(b)
	s := model.Symbol{Arity: model.NoArity, Name: label.Name, Span: b.Span, Selection: selection, Parent: model.NoParent, Detail: head, Doc: in.docOf(b.Body)}
	in.mark(selection, semantic.TypeFunction, semantic.ModDeclaration)
	switch b.Type.Name {
	case blockTarget, blockGroup:
		s.Kind = model.KindTarget
		if b.Type.Name == blockTarget {
			in.mark(selection, semantic.TypeNamespace, semantic.ModDeclaration)
		}
	case blockVariable:
		s.Kind = model.KindVariable
		in.mark(selection, semantic.TypeVariable, semantic.ModDeclaration)
		if a, ok := b.Body.Attribute(attrDefault); ok {
			s.Value = in.text(a.Value.Span())
			s.Detail = detail(head + " { default = " + s.Value + " }")
		}
	case blockFunction:
		s.Kind = model.KindFunction
	}
	sym := in.symbol(s)
	if b.Type.Name == blockFunction {
		in.function(b, sym, scope)
		return
	}
	if b.Type.Name == blockTarget {
		in.matrix(b.Body, sym, scope)
	}
	for _, it := range b.Body.Items {
		switch x := it.(type) {
		case *syntax.Attribute:
			in.bakeAttribute(b, x, sym, scope)
		case *syntax.Block:
			in.nested(x, sym, scope)
		}
	}
}

func (in *indexer) attributeSymbol(a *syntax.Attribute, parent int, scope model.Scope) {
	in.symbol(model.Symbol{Arity: model.NoArity, Name: a.Name.Name, Kind: model.KindAttribute, Span: a.Span, Selection: a.Name.Span, Scope: scope, Parent: parent, Detail: in.attributeDetail(a), Passive: true})
	in.ref(model.Ref{Args: model.NoArgs, Name: a.Name.Name, Kind: model.KindAttribute, Span: a.Name.Span, Owner: model.NoSymbol, Soft: true})
	in.mark(a.Name.Span, semantic.TypeProperty, 0)
}

func (in *indexer) nested(b *syntax.Block, parent int, scope model.Scope) {
	in.keyword(b)
	in.labels(b)
	header := blockHeader(b)
	sym := in.symbol(model.Symbol{Arity: model.NoArity, Name: header, Kind: model.KindModule, Span: b.Span, Selection: b.Type.Span, Scope: scope, Parent: parent, Detail: header, Passive: true})
	for _, it := range b.Body.Items {
		switch x := it.(type) {
		case *syntax.Attribute:
			in.attributeSymbol(x, sym, scope)
			in.expr(x.Value, use{scope: scope, owner: model.NoSymbol})
		case *syntax.Block:
			in.nested(x, sym, scope)
		}
	}
}

func (in *indexer) bakeAttribute(b *syntax.Block, a *syntax.Attribute, sym int, scope model.Scope) {
	in.attributeSymbol(a, sym, scope)
	plain := use{scope: scope, owner: model.NoSymbol}
	switch {
	case b.Type.Name == blockTarget && a.Name.Name == attrInherits, b.Type.Name == blockGroup && a.Name.Name == attrTargets:
		in.targetList(a.Value, sym, plain)
	case b.Type.Name == blockTarget && a.Name.Name == attrContexts:
		in.contexts(a.Value, plain)
	case b.Type.Name == blockTarget && a.Name.Name == attrMatrix:
		in.matrixValues(a.Value, plain)
	case b.Type.Name == blockVariable && a.Name.Name == attrType:
		in.plainExpr(a.Value)
	case b.Type.Name == blockVariable && a.Name.Name == attrDefault:
		in.expr(a.Value, use{scope: scope, owner: sym, edge: true})
	default:
		in.expr(a.Value, plain)
	}
}

func plainString(e syntax.Expr) (string, Span, bool) {
	t, ok := e.(*syntax.Template)
	if !ok || t.Heredoc != nil || len(t.Parts) > 1 {
		return "", Span{}, false
	}
	if len(t.Parts) == 0 {
		return "", Span{Start: t.At.Start + 1, End: t.At.Start + 1}, true
	}
	lit, ok := t.Parts[0].(*syntax.Text)
	if !ok {
		return "", Span{}, false
	}
	return lit.Text, lit.At, true
}

func (in *indexer) targetRef(name string, span Span, u use) {
	if in.text(span) != name || !validTargetName(name) {
		return
	}
	in.ref(model.Ref{Args: model.NoArgs, Name: name, Kind: model.KindTarget, Span: span, Scope: u.scope, Owner: model.Narrow(u.owner), Edge: u.edge})
}

func (in *indexer) targetList(e syntax.Expr, owner int, u use) {
	t, ok := e.(*syntax.Tuple)
	if !ok {
		in.expr(e, u)
		return
	}
	for _, item := range t.Items {
		if name, span, plain := plainString(item); plain {
			in.targetRef(name, span, use{scope: u.scope, owner: owner, edge: true})
			continue
		}
		in.expr(item, u)
	}
}

func (in *indexer) contexts(e syntax.Expr, u use) {
	o, ok := e.(*syntax.Object)
	if !ok {
		in.expr(e, u)
		return
	}
	for _, item := range o.Items {
		in.expr(item.Key, u)
		text, span, plain := plainString(item.Value)
		if name, isTarget := strings.CutPrefix(text, targetContextTag); plain && isTarget {
			in.targetRef(name, Span{Start: span.Start + len(targetContextTag), End: span.End}, u)
			continue
		}
		in.expr(item.Value, u)
	}
}

func (in *indexer) matrix(body *syntax.Body, sym int, scope model.Scope) {
	a, ok := body.Attribute(attrMatrix)
	if !ok {
		return
	}
	o, ok := a.Value.(*syntax.Object)
	if !ok {
		return
	}
	for _, item := range o.Items {
		name, span, ok := keyName(item.Key)
		if !ok {
			continue
		}
		in.symbol(model.Symbol{Arity: model.NoArity, Name: name, Kind: model.KindVariable, Span: Span{Start: item.Key.Span().Start, End: item.Value.Span().End}, Selection: span, Scope: scope, Parent: sym, Detail: detail(name + " = " + in.text(item.Value.Span())), Local: true})
		in.mark(span, semantic.TypeVariable, semantic.ModDeclaration)
	}
}

func (in *indexer) matrixValues(e syntax.Expr, u use) {
	o, ok := e.(*syntax.Object)
	if !ok {
		in.expr(e, u)
		return
	}
	for _, item := range o.Items {
		if _, _, named := keyName(item.Key); !named {
			in.expr(item.Key, u)
		}
		in.expr(item.Value, use{scope: model.Global, owner: model.NoSymbol})
	}
}

func keyName(e syntax.Expr) (string, Span, bool) {
	switch x := e.(type) {
	case *syntax.Word:
		return x.Name.Name, x.Name.Span, true
	case *syntax.Template:
		if text, span, plain := plainString(x); plain && syntax.IsIdentifier(text) {
			return text, span, true
		}
	}
	return "", Span{}, false
}

func (in *indexer) function(b *syntax.Block, sym int, scope model.Scope) {
	var names []string
	variadic := false
	for _, a := range b.Body.Attributes() {
		in.attributeSymbol(a, sym, scope)
		switch a.Name.Name {
		case attrParams:
			t, ok := a.Value.(*syntax.Tuple)
			if !ok {
				in.expr(a.Value, use{scope: scope, owner: model.NoSymbol})
				continue
			}
			for _, item := range t.Items {
				if v, ok := item.(*syntax.Variable); ok {
					names = append(names, v.Name.Name)
					in.parameter(v.Name, sym, scope)
				}
			}
		case attrVariadic:
			if v, ok := a.Value.(*syntax.Variable); ok {
				variadic = true
				names = append(names, v.Name.Name+"...")
				in.parameter(v.Name, sym, scope)
			}
		default:
			in.expr(a.Value, use{scope: scope, owner: model.NoSymbol})
		}
	}
	s := &in.ix.Symbols[sym]
	fixed := len(names)
	s.Arity = model.Arity{Min: model.Narrow(fixed), Max: model.Narrow(fixed)}
	if variadic {
		s.Arity = model.Arity{Min: model.Narrow(fixed - 1), Max: model.Variadic}
	}
	s.Detail = detail(blockHeader(b) + " (" + strings.Join(names, ", ") + ")")
}

func (in *indexer) parameter(id syntax.Ident, parent int, scope model.Scope) {
	in.symbol(model.Symbol{Arity: model.NoArity, Name: id.Name, Kind: model.KindParameter, Span: id.Span, Selection: id.Span, Scope: scope, Parent: parent, Detail: id.Name, Local: true})
	in.mark(id.Span, semantic.TypeParameter, semantic.ModDeclaration)
}

func (in *indexer) expr(e syntax.Expr, u use) {
	switch x := e.(type) {
	case nil:
	case *syntax.Variable:
		in.variable(x.Name, u)
	case *syntax.Word:
		in.mark(x.Name.Span, semantic.TypeProperty, 0)
	case *syntax.GetAttr:
		if root, ok := x.Target.(*syntax.Variable); ok && root.Name.Name == targetTraversal {
			in.mark(root.Name.Span, semantic.TypeKeyword, 0)
			in.mark(x.Name.Span, semantic.TypeNamespace, 0)
			in.targetRef(x.Name.Name, x.Name.Span, use{scope: u.scope, owner: model.NoSymbol})
			return
		}
		in.mark(x.Name.Span, semantic.TypeProperty, 0)
		in.expr(x.Target, u)
	case *syntax.Call:
		in.call(x, u)
	case *syntax.For:
		inner := in.newScope(x.At)
		in.ix.Extends[inner] = []model.Scope{u.scope}
		in.iterators(x.Key, x.Value, inner)
		in.expr(x.Coll, u)
		within := use{scope: inner, owner: u.owner, edge: u.edge}
		for _, part := range []syntax.Expr{x.KeyExpr, x.ValueExpr, x.Cond} {
			in.expr(part, within)
		}
	case *syntax.Template:
		in.parts(x.Parts, u)
	default:
		for _, c := range syntax.Children(e) {
			in.expr(c, u)
		}
	}
}

func (in *indexer) variable(id syntax.Ident, u use) {
	in.mark(id.Span, semantic.TypeVariable, 0)
	in.ref(model.Ref{Args: model.NoArgs, Name: id.Name, Kind: model.KindVariable, Span: id.Span, Scope: u.scope, Owner: model.Narrow(u.owner), Edge: u.edge})
}

func (in *indexer) call(c *syntax.Call, u use) {
	in.mark(c.Name.Span, semantic.TypeFunction, 0)
	if !strings.Contains(c.Name.Name, "::") {
		args := model.Narrow(len(c.Args))
		if c.Expand {
			args = model.NoArgs
		}
		in.ref(model.Ref{Name: c.Name.Name, Kind: model.KindFunction, Span: c.Name.Span, Scope: u.scope, Args: args, Owner: model.NoSymbol})
	}
	for _, a := range c.Args {
		in.expr(a, u)
	}
}

func (in *indexer) parts(parts []syntax.Part, u use) {
	for _, p := range parts {
		switch x := p.(type) {
		case *syntax.Interp:
			in.expr(x.Expr, u)
		case *syntax.IfPart:
			in.expr(x.Cond, u)
			in.parts(x.Then, u)
			in.parts(x.Else, u)
		case *syntax.ForPart:
			inner := in.newScope(x.At)
			in.ix.Extends[inner] = []model.Scope{u.scope}
			in.iterators(x.Key, x.Value, inner)
			in.expr(x.Coll, u)
			in.parts(x.Body, use{scope: inner, owner: u.owner, edge: u.edge})
		}
	}
}

func (in *indexer) report(code finding.Code, span Span, format string, args ...any) {
	in.ix.Findings = append(in.ix.Findings, hostcheck.Finding(code, span, fmt.Sprintf(format, args...)))
}

func (in *indexer) line(offset int) int { return in.lines.Line(offset) }

func (in *indexer) duplicates(body *syntax.Body) {
	attributes := map[string]*syntax.Attribute{}
	blocks := map[string]*syntax.Block{}
	for _, it := range body.Items {
		switch x := it.(type) {
		case *syntax.Attribute:
			if first, seen := attributes[x.Name.Name]; seen {
				in.report(hostcheck.CodeHCLDuplicateAttribute, x.Name.Span, "`%s` is already set on line %d", x.Name.Name, in.line(first.Span.Start))
				continue
			}
			attributes[x.Name.Name] = x
		case *syntax.Block:
			in.duplicates(x.Body)
			if len(x.Labels) == 0 {
				continue
			}
			key := blockHeader(x)
			first, seen := blocks[key]
			if !seen {
				blocks[key] = x
				continue
			}
			if in.doc.Flavour == Bake && body == in.doc.File.Body {
				in.report(hostcheck.CodeHCLDuplicateBlock, labelSelection(x.Labels[0]), "%s `%s` is defined again; bake merges it into the one on line %d", x.Type.Name, x.Labels[0].Name, in.line(first.Span.Start))
				continue
			}
			in.report(hostcheck.CodeHCLDuplicateBlock, x.Type.Span, "`%s` is already defined on line %d", key, in.line(first.Span.Start))
		}
	}
}

func (in *indexer) tokens() {
	for _, t := range in.doc.File.Tokens {
		switch t.Kind {
		case syntax.TokComment:
			in.ix.Tokens = append(in.ix.Tokens, semantic.Token{Span: t.Span, Type: semantic.TypeComment})
		case syntax.TokNumber:
			in.ix.Tokens = append(in.ix.Tokens, semantic.Token{Span: t.Span, Type: semantic.TypeNumber})
		case syntax.TokOQuote, syntax.TokCQuote, syntax.TokQuotedLit, syntax.TokOHeredoc, syntax.TokStringLit, syntax.TokCHeredoc:
			in.ix.Tokens = append(in.ix.Tokens, semantic.Token{Span: t.Span, Type: semantic.TypeString})
		case syntax.TokIdent:
			if tok, ok := in.idents[t.Span.Start]; ok {
				in.ix.Tokens = append(in.ix.Tokens, tok)
				continue
			}
			switch in.text(t.Span) {
			case "true", "false", "null", "for", "in", "if", "else", "endif", "endfor":
				in.ix.Tokens = append(in.ix.Tokens, semantic.Token{Span: t.Span, Type: semantic.TypeKeyword})
			}
		default:
		}
	}
}

func (in *indexer) multiline(s Span) bool { return strings.Contains(in.src[s.Start:s.End], "\n") }

func (in *indexer) folds() {
	for _, t := range in.doc.File.Tokens {
		if t.Kind == syntax.TokComment && strings.HasPrefix(in.text(t.Span), "/*") && in.multiline(t.Span) {
			in.ix.Folds = append(in.ix.Folds, model.Fold{Span: t.Span, Comment: true})
		}
	}
	var visit func(body *syntax.Body)
	visit = func(body *syntax.Body) {
		for _, it := range body.Items {
			switch x := it.(type) {
			case *syntax.Block:
				if in.multiline(x.Span) {
					in.ix.Folds = append(in.ix.Folds, model.Fold{Span: x.Span})
				}
				visit(x.Body)
			case *syntax.Attribute:
				syntax.Inspect(x.Value, func(e syntax.Expr) bool {
					switch e.(type) {
					case *syntax.Object, *syntax.Tuple, *syntax.Template, *syntax.Call, *syntax.For:
						if in.multiline(e.Span()) {
							in.ix.Folds = append(in.ix.Folds, model.Fold{Span: e.Span()})
						}
					}
					return true
				})
			}
		}
	}
	visit(in.doc.File.Body)
}
