package parser

import (
	"iter"
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func (ix *Index) ScopeAt(offset int) ScopeID {
	last := sort.Search(len(ix.Scopes), func(i int) bool { return ix.Scopes[i].Span.Start > offset }) - 1
	if last <= int(FileScope) {
		return FileScope
	}
	s := ScopeID(last)
	for s != FileScope && !ix.Scopes[s].Span.Touches(offset) {
		s = ix.Scopes[s].Parent
	}
	return s
}

func (ix *Index) ShellAt(offset int) ShellID {
	last := sort.Search(len(ix.Shells), func(i int) bool { return ix.Shells[i].Span.Start > offset }) - 1
	if last <= int(FileShell) {
		return FileShell
	}
	s := ShellID(last)
	for s != FileShell && !ix.Shells[s].Span.HasByteAt(offset) {
		s = ix.Shells[s].Parent
	}
	return s
}

func (ix *Index) Inherits(shell, from ShellID) bool {
	for ; shell != from; shell = ix.Shells[shell].Parent {
		if shell == FileShell {
			return false
		}
	}
	return true
}

func (ix *Index) Binding(name string, scope ScopeID) (ScopeID, bool) {
	locals := ix.localScopes[name]
	if len(locals) == 0 {
		return FileScope, false
	}
	for s := scope; ; s = ix.Scopes[s].Parent {
		if _, local := slices.BinarySearch(locals, s); local {
			return s, true
		}
		if s == FileScope {
			return FileScope, false
		}
	}
}

type Definitions struct {
	all       []Definition
	positions []uint32
}

func (d Definitions) Len() int { return len(d.positions) }

func (d Definitions) At(i int) *Definition { return &d.all[d.positions[i]] }

func (d Definitions) All() iter.Seq[*Definition] {
	return func(yield func(*Definition) bool) {
		for _, p := range d.positions {
			if !yield(&d.all[p]) {
				return
			}
		}
	}
}

func (d Definitions) Backward() iter.Seq[*Definition] {
	return func(yield func(*Definition) bool) {
		for _, p := range slices.Backward(d.positions) {
			if !yield(&d.all[p]) {
				return
			}
		}
	}
}

func (ix *Index) visibleBinding(name string, scope ScopeID) binding {
	bound, local := ix.Binding(name, scope)
	key := binding{name: name}
	if local {
		key.scope, key.local = bound, true
	}
	return key
}

func (ix *Index) Visible(name string, scope ScopeID) Definitions {
	id, known := ix.bindings[ix.visibleBinding(name, scope)]
	if !known {
		return Definitions{}
	}
	return Definitions{all: ix.Definitions, positions: ix.definitionsByBinding.of(id)}
}

func (ix *Index) DefinitionBefore(name string, at int) (*Definition, bool) {
	shell := ix.ShellAt(at)
	for def := range ix.Visible(name, ix.ScopeAt(at)).Backward() {
		if def.Span.Start < at && ix.Inherits(shell, ix.ShellAt(def.Span.Start)) {
			return def, true
		}
	}
	return nil, false
}

func (ix *Index) VisibleAttrs(name string, scope ScopeID) Attr {
	id, known := ix.bindings[ix.visibleBinding(name, scope)]
	if !known {
		return 0
	}
	return ix.attrsByBinding[id]
}

func (ix *Index) Defines(name string) bool {
	_, ok := ix.attrsByName[name]
	return ok
}

func (ix *Index) AttrsAnywhere(name string) Attr {
	return ix.attrsByName[name]
}

func (ix *Index) DefinitionsIn(scope ScopeID) Definitions {
	return Definitions{all: ix.Definitions, positions: ix.definitionsByScope.of(number(int(scope)))}
}

func (ix *Index) FunctionNamed(name string) (Function, bool) {
	i, ok := ix.functionsByName[name]
	if !ok {
		return Function{}, false
	}
	return ix.Functions[i], true
}

func (ix *Index) FunctionOfBody(scope ScopeID) (Function, bool) {
	i, ok := ix.functionsByBody[scope]
	if !ok {
		return Function{}, false
	}
	return ix.Functions[i], true
}

func (ix *Index) EnclosingFunction(scope ScopeID) (Function, bool) {
	for s := scope; s != FileScope; s = ix.Scopes[s].Parent {
		if fn, ok := ix.FunctionOfBody(s); ok {
			return fn, true
		}
	}
	return Function{}, false
}

type HitKind uint8

const (
	HitFunction HitKind = iota
	HitCommand
	HitVariable
)

type Hit struct {
	Kind HitKind
	Name string
	Span textspan.Span
}

func (t *Tree) SymbolAt(offset int) (Hit, bool) {
	for _, fn := range t.Functions {
		if fn.NameSpan.Covers(offset) {
			return Hit{Kind: HitFunction, Name: fn.Name, Span: fn.NameSpan}, true
		}
	}
	for _, cmd := range t.Commands {
		if cmd.NameSpan.Covers(offset) {
			return Hit{Kind: HitCommand, Name: cmd.Name, Span: cmd.NameSpan}, true
		}
	}
	for _, ref := range t.References {
		if ref.Span.Covers(offset) {
			return Hit{Kind: HitVariable, Name: ref.Name, Span: ref.Span}, true
		}
	}
	for _, def := range t.Definitions {
		if def.NameSpan.Covers(offset) {
			return Hit{Kind: HitVariable, Name: def.Name, Span: def.NameSpan}, true
		}
	}
	for _, located := range slices.Backward(t.PathAt(offset)) {
		exp, ok := located.Node.(*syntax.ParamExp)
		if !ok || exp.Param == nil {
			continue
		}
		if span, ok := t.NodeSpan(exp.Param); ok {
			return Hit{Kind: HitVariable, Name: exp.Param.Value, Span: span}, true
		}
	}
	return Hit{}, false
}

type Located struct {
	Node syntax.Node
	Span textspan.Span
}

func (t *Tree) PathAt(offset int) []Located {
	var path []Located
	var visit func(syntax.Node) bool
	descend := func(stmts []*syntax.Stmt, last []syntax.Comment) {
		for _, stmt := range t.stmtsAround(stmts, offset) {
			t.WalkExpanding(stmt, visit)
		}
		walkComments(last, visit)
	}
	visit = func(node syntax.Node) bool {
		if node == nil {
			return false
		}
		file, isFile := node.(*syntax.File)
		span, ok := t.NodeSpan(node)
		touched := ok && span.Touches(offset)
		if !touched && !isFile {
			return false
		}
		if touched {
			path = append(path, Located{Node: node, Span: span})
		}
		switch n := node.(type) {
		case *syntax.File:
			descend(file.Stmts, file.Last)
		case *syntax.Block:
			descend(n.Stmts, n.Last)
		case *syntax.Subshell:
			descend(n.Stmts, n.Last)
		default:
			return true
		}
		return false
	}
	t.WalkExpanding(t.File, visit)
	return path
}

// stmtsAround leaves out statements that cannot touch offset. One that starts
// before another and ends after it has a here-document, whose body follows the
// line on which the later ones start.
func (t *Tree) stmtsAround(stmts []*syntax.Stmt, at int) []*syntax.Stmt {
	end := sort.Search(len(stmts), func(i int) bool { return offset(stmts[i].Pos()) > at })
	if end == 0 {
		return nil
	}
	line := textline.Start(t.text, offset(stmts[end-1].Pos()))
	start := sort.Search(end, func(i int) bool { return offset(stmts[i].Pos()) >= line })
	return stmts[max(start-1, 0):end]
}

func (t *Tree) Unexpandable(l *syntax.Lit) bool {
	return unexpandable(t.text, l)
}

func unexpandable(text string, l *syntax.Lit) bool {
	if !strings.HasPrefix(l.Value, "${") || !strings.HasSuffix(l.Value, "}") {
		return false
	}
	start, end := Offset(l.ValuePos), Offset(l.ValueEnd)
	return start <= end && end <= len(text) && text[start:end] == l.Value
}

func (t *Tree) SourceLine(offset int) int {
	if t.origin == nil {
		return t.Line(offset)
	}
	return t.origin.SourceLine(offset)
}

func (t *Tree) Synthetic(offset int) bool {
	return t.origin != nil && t.origin.Synthetic(offset)
}

func (t *Tree) SameScript(a, b int) bool {
	return t.origin == nil || t.origin.ShellOf(a) == t.origin.ShellOf(b)
}

func (t *Tree) VisibleAt(name string, scope ScopeID, at int) Definitions {
	defs := t.Visible(name, scope)
	if t.origin == nil {
		return defs
	}
	shell := t.origin.ShellOf(at)
	kept := make([]uint32, 0, len(defs.positions))
	for _, p := range defs.positions {
		if t.origin.ShellOf(defs.all[p].NameSpan.Start) == shell {
			kept = append(kept, p)
		}
	}
	return Definitions{all: defs.all, positions: kept}
}

func (t *Tree) HasStandIns() bool { return t.origin != nil }

func (t *Tree) StandIn(offset int) bool {
	return t.origin != nil && t.origin.StandIn(offset)
}

func (t *Tree) WrittenStmts() []*syntax.Stmt {
	return t.writtenStmts(t.File.Stmts, nil)
}

func (t *Tree) writtenStmts(list, out []*syntax.Stmt) []*syntax.Stmt {
	for _, stmt := range list {
		switch cmd := stmt.Cmd.(type) {
		case *syntax.Subshell:
			if t.Synthetic(offset(cmd.Lparen)) {
				out = t.writtenStmts(cmd.Stmts, out)
				continue
			}
		case *syntax.FuncDecl:
			if body, ok := cmd.Body.Cmd.(*syntax.Block); ok && t.Synthetic(offset(cmd.Pos())) {
				out = t.writtenStmts(body.Stmts, out)
				continue
			}
		}
		out = append(out, stmt)
	}
	return out
}

func (t *Tree) NodeSpan(node syntax.Node) (textspan.Span, bool) {
	if w, ok := node.(*syntax.Word); ok && len(w.Parts) == 0 {
		return textspan.Span{}, false
	}
	if stmt, ok := node.(*syntax.Stmt); ok && stmt.Cmd == nil && len(stmt.Redirs) == 0 {
		return textspan.Span{}, false
	}
	start := node.Pos()
	if !start.IsValid() || offset(start) > len(t.text) {
		return textspan.Span{}, false
	}
	return spanWithin(offset(start), node.End(), t.text), true
}

func (t *Tree) PairList(arr *syntax.ArrayExpr) bool {
	return t.Features().AssociativePairs && len(arr.Elems) > 0 && arr.Elems[0].Index == nil
}

func (t *Tree) LiteralKeys(name string) []string {
	associative := t.Associative(name, t.Dialect)
	var keys []string
	seen := map[string]bool{}
	add := func(index syntax.ArithmExpr) {
		w, ok := index.(*syntax.Word)
		if !ok {
			return
		}
		if key, ok := Literal(w); ok && key != "" && key != "@" && key != "*" && !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	Walk(t.File, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Assign:
			if n.Name == nil || n.Name.Value != name {
				return true
			}
			if n.Index != nil {
				add(n.Index)
			}
			if n.Array == nil {
				return true
			}
			if !associative || !t.PairList(n.Array) {
				for _, elem := range n.Array.Elems {
					if elem.Index != nil {
						add(elem.Index)
					}
				}
				return true
			}
			for i, elem := range n.Array.Elems {
				if elem.Index != nil || elem.Value == nil {
					break
				}
				if _, literal := Literal(elem.Value); !literal {
					break
				}
				if i%2 == 0 {
					add(elem.Value)
				}
			}
		case *syntax.ParamExp:
			if n.Param != nil && n.Param.Value == name && n.Index != nil {
				add(n.Index)
			}
		}
		return true
	})
	return keys
}

func (t *Tree) DefinitionDoc(d Definition) string {
	if d.Kind != DefAssign && d.Kind != DefDeclare {
		return ""
	}
	lines := docLinesAbove(t.text, t.LineStart(d.Span.Start))
	if trailing, ok := t.trailingDocLine(d.Span.End); ok {
		lines = append(lines, trailing)
	}
	return strings.Join(lines, "\n")
}

func (t *Tree) trailingDocLine(end int) (string, bool) {
	i, _ := slices.BinarySearchFunc(t.Comments, end, func(c Comment, at int) int { return c.Span.Start - at })
	if i == len(t.Comments) {
		return "", false
	}
	c := t.Comments[i]
	if strings.Trim(t.text[end:c.Span.Start], " \t") != "" {
		return "", false
	}
	body, ok := docLine(t.text[c.Span.Start:c.Span.End])
	return body, ok && body != ""
}
