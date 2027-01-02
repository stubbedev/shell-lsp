package parser

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func (b *builder) function(n *syntax.FuncDecl) {
	within := b.scope()
	body := ScopeID(len(b.index.Scopes))
	b.index.Scopes = append(b.index.Scopes, Scope{Span: textspan.Span{Start: offset(n.Pos()), End: b.span(n.Body).End}, Parent: within})
	if ComputedName(n) {
		b.index.ComputedFunctions = append(b.index.ComputedFunctions, n)
	}
	for node, name := range FunctionNames(n) {
		if b.compounds > 0 {
			break
		}
		b.index.Functions = append(b.index.Functions, Function{
			Name:      name,
			NameSpan:  b.span(node),
			Span:      b.span(n),
			Body:      body,
			Within:    within,
			Namespace: strings.Join(b.namespaces, "."),
			Doc:       docComment(b.text, b.parsed.LineStart(offset(n.Pos()))),
			Decl:      n,
		})
	}
	b.scopes = append(b.scopes, body)
	for _, param := range n.Params {
		b.index.Definitions = append(b.index.Definitions, Definition{
			Name:     param.Value,
			NameSpan: b.span(param),
			Span:     b.span(param),
			Kind:     DefDeclare,
			Attrs:    AttrNameref,
			Local:    true,
			Within:   body,
			Node:     n,
		})
	}
}

// FunctionNames yields the names which decl declares, but for those which
// only the run of the script computes.
func FunctionNames(decl *syntax.FuncDecl) iter.Seq2[syntax.Node, string] {
	return func(yield func(syntax.Node, string) bool) {
		if decl.Name != nil {
			yield(decl.Name, decl.Name.Value)
			return
		}
		for _, w := range decl.Names {
			if name, ok := Literal(w); ok && !yield(w, name) {
				return
			}
		}
	}
}

// ComputedName reports whether an expansion computes a name of decl, which
// may then be called by any name.
func ComputedName(decl *syntax.FuncDecl) bool {
	return slices.ContainsFunc(decl.Names, func(w *syntax.Word) bool {
		_, ok := Literal(w)
		return !ok
	})
}

func (b *builder) test(n *syntax.TestDecl) {
	words := n.Description
	nameSpan := textspan.Span{Start: b.span(words[0]).Start, End: b.span(words[len(words)-1]).End}
	test := Test{NameSpan: nameSpan, Span: b.span(n)}
	if name, literal := b.literalName(words); literal {
		test.Name, test.Segments = name, []string{name}
	} else {
		test.Name, test.Segments = b.text[nameSpan.Start:nameSpan.End], b.nameSegments(words)
	}
	b.index.Tests = append(b.index.Tests, test)
}

func (b *builder) literalName(words []*syntax.Word) (string, bool) {
	var name strings.Builder
	for i, w := range words {
		text, ok := Literal(w)
		if !ok {
			return "", false
		}
		if i > 0 {
			name.WriteString(b.gap(words[i-1], w))
		}
		name.WriteString(text)
	}
	return name.String(), true
}

func (b *builder) gap(before, after *syntax.Word) string {
	return b.text[b.span(before).End:b.span(after).Start]
}

func (b *builder) nameSegments(words []*syntax.Word) []string {
	segments := []string{""}
	var run []syntax.WordPart
	flush := func(quoted bool) {
		if len(run) == 0 {
			return
		}
		parts := run
		if quoted {
			parts = []syntax.WordPart{&syntax.DblQuoted{Parts: run}}
		}
		text, _ := Literal(&syntax.Word{Parts: parts})
		segments[len(segments)-1] += text
		run = nil
	}
	var visit func(parts []syntax.WordPart, quoted bool)
	visit = func(parts []syntax.WordPart, quoted bool) {
		for _, part := range parts {
			switch part := part.(type) {
			case *syntax.Lit, *syntax.SglQuoted:
				run = append(run, part)
			case *syntax.DblQuoted:
				flush(quoted)
				visit(part.Parts, true)
				flush(true)
			default:
				flush(quoted)
				segments = append(segments, "")
			}
		}
	}
	for i, w := range words {
		if i > 0 {
			segments[len(segments)-1] += b.gap(words[i-1], w)
		}
		visit(w.Parts, false)
		flush(false)
	}
	return segments
}

func (b *builder) call(n *syntax.CallExpr) {
	kind := DefAssign
	if len(n.Args) > 0 {
		kind = DefCommandEnv
	}
	if b.compounds == 0 {
		b.assigns(n.Assigns, kind)
	}
	if len(n.Args) == 0 {
		return
	}
	name, ok := Literal(n.Args[0])
	if !ok {
		return
	}
	b.index.Commands = append(b.index.Commands, Command{
		Name:     name,
		NameSpan: b.span(n.Args[0]),
		Span:     b.span(n),
		Args:     n.Args[1:],
		Within:   b.scope(),
	})
	if b.compounds > 0 {
		return
	}
	start := Wrappers{}.Start(n.Args)
	if start < 0 {
		return
	}
	if name, ok = Literal(n.Args[start]); !ok {
		return
	}
	args := n.Args[start+1:]
	if variant, ok := declVariants[name]; ok {
		b.declarationWords(variant, args)
	}
	b.builtinAssignments(n, name, args)
	b.namedOperands(n, name, args)
	if b.features.ArithmeticStatus && ArithmeticStatusBuiltin(name) && len(args) == 1 {
		b.literalArithmetic(args[0])
	}
}

func assignedWord(n *syntax.Assign) *syntax.Word {
	if n.Naked || n.Append || n.Index != nil || n.Value == nil || len(n.Value.Parts) == 0 {
		return nil
	}
	return n.Value
}

// singleLit returns the text of w when it is one unquoted literal, which is
// how a builtin's name operand is spelled, as in `read a[i]`.
func singleLit(w *syntax.Word) (string, bool) {
	if len(w.Parts) != 1 {
		return "", false
	}
	l, ok := w.Parts[0].(*syntax.Lit)
	if !ok {
		return "", false
	}
	return l.Value, true
}
