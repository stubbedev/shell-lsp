package lint

import (
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

type nameReads struct {
	names    map[string]bool
	prefixes []string
	anyName  bool
}

func (r *nameReads) reads(name string) bool {
	if r.anyName || r.names[name] {
		return true
	}
	for _, prefix := range r.prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (sc *script) namesReadByValue() *nameReads {
	if sc.nameReads == nil {
		trees := make([]*parser.Tree, 0, 1+len(sc.imports))
		trees = append(trees, sc.tree)
		for _, imp := range sc.imports {
			trees = append(trees, imp.Tree)
		}
		sc.nameReads = analyzeNameReads(trees)
	}
	return sc.nameReads
}

type heldName struct {
	tree *parser.Tree
	name scopedName
}

type nameFlow struct {
	current   *parser.Tree
	reads     nameReads
	params    map[string]map[int]bool
	shifts    map[string]bool
	printsAll map[string]bool
	held      map[heldName]bool
	changed   bool
}

func analyzeNameReads(trees []*parser.Tree) *nameReads {
	f := &nameFlow{
		current:   trees[0],
		reads:     nameReads{names: map[string]bool{}},
		params:    map[string]map[int]bool{},
		shifts:    map[string]bool{},
		printsAll: map[string]bool{},
		held:      map[heldName]bool{},
	}
	for _, tree := range trees {
		f.seed(tree)
	}
	for f.changed = true; f.changed; {
		f.changed = false
		for _, tree := range trees {
			f.calls(tree)
		}
	}
	return &f.reads
}

func (f *nameFlow) seed(tree *parser.Tree) {
	for _, cmd := range tree.Commands {
		if fn, ok := tree.FunctionOfBody(cmd.Within); ok && cmd.Name == "shift" {
			f.shifts[fn.Name] = true
		}
	}
	for i := range tree.Definitions {
		if def := &tree.Definitions[i]; def.Attrs.Has(parser.AttrNameref) && def.Value != nil {
			f.need(tree, def.Value, def.Within)
		}
	}
	tree.WalkExpanding(tree.File, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.ParamExp:
			f.indirect(tree, n)
		case *syntax.DeclClause:
			f.printed(tree, n)
		}
		return true
	})
}

func (f *nameFlow) indirect(tree *parser.Tree, pe *syntax.ParamExp) {
	if !pe.Excl || pe.Param == nil || pe.Index != nil || pe.Names != 0 || tree.Dialect != dialect.Bash {
		return
	}
	f.param(tree, pe.Param.Value, tree.ScopeAt(parser.Offset(pe.Pos())))
}

func (f *nameFlow) printed(tree *parser.Tree, d *syntax.DeclClause) {
	operands, printing := printedOperands(d)
	if !printing {
		return
	}
	scope := tree.ScopeAt(parser.Offset(d.Pos()))
	if len(operands) == 0 {
		f.printAll(tree, scope)
	}
	for _, arg := range operands {
		if arg.Name == nil && arg.Value != nil {
			f.need(tree, arg.Value, scope)
		}
	}
}

func (f *nameFlow) calls(tree *parser.Tree) {
	for _, cmd := range tree.Commands {
		if f.printsAll[cmd.Name] {
			f.printAll(tree, cmd.Within)
		}
		for position := range f.params[cmd.Name] {
			for _, arg := range f.arguments(cmd, position) {
				f.need(tree, arg, cmd.Within)
			}
		}
	}
}

func (f *nameFlow) arguments(cmd parser.Command, position int) []*syntax.Word {
	switch {
	case position == everyPosition:
		return cmd.Args
	case position > len(cmd.Args):
		return nil
	case f.shifts[cmd.Name]:
		return cmd.Args[position-1:]
	}
	return cmd.Args[position-1 : position]
}

func (f *nameFlow) need(tree *parser.Tree, w *syntax.Word, scope parser.ScopeID) {
	if lit, ok := parser.Literal(w); ok {
		if name, _, _ := strings.Cut(lit, "["); parser.IsName(name) {
			f.reads.names[name] = true
		}
		return
	}
	if pe, ok := parser.SolePart(w).(*syntax.ParamExp); ok {
		f.paramValue(tree, pe, scope)
		return
	}
	prefix := leadingLiteral(w)
	base, _, subscripted := strings.Cut(prefix, "[")
	switch {
	case subscripted && parser.IsName(base):
		f.reads.names[base] = true
	case !subscripted && parser.IsName(prefix):
		f.reads.prefixes = append(f.reads.prefixes, prefix)
	}
}

func (f *nameFlow) paramValue(tree *parser.Tree, pe *syntax.ParamExp, scope parser.ScopeID) {
	if pe.Param == nil {
		return
	}
	if pe.Excl && pe.Names != 0 && pe.Index == nil {
		f.reads.prefixes = append(f.reads.prefixes, pe.Param.Value)
		return
	}
	if plainOrElement(pe) {
		f.param(tree, pe.Param.Value, scope)
	}
}

func plainOrElement(pe *syntax.ParamExp) bool {
	whole := *pe
	whole.Index = nil
	return parser.IsPlainParam(&whole)
}

func (f *nameFlow) param(tree *parser.Tree, name string, scope parser.ScopeID) {
	switch kind, _ := parser.ParamKindOf(name); kind {
	case parser.ParamAll:
		f.positional(tree, everyPosition, scope)
	case parser.ParamPositional:
		if n, err := strconv.Atoi(name); err == nil {
			f.positional(tree, n, scope)
		}
	case parser.ParamName:
		f.hold(tree, name, scope)
	case parser.ParamZero, parser.ParamCount, parser.ParamSpecial:
	}
}

func (f *nameFlow) positional(tree *parser.Tree, n int, scope parser.ScopeID) {
	fn, ok := tree.FunctionOfBody(scope)
	if !ok {
		return
	}
	if f.params[fn.Name] == nil {
		f.params[fn.Name] = map[int]bool{}
	}
	if !f.params[fn.Name][n] {
		f.params[fn.Name][n] = true
		f.changed = true
	}
}

func (f *nameFlow) printAll(tree *parser.Tree, scope parser.ScopeID) {
	fn, ok := tree.FunctionOfBody(scope)
	switch {
	case ok && !f.printsAll[fn.Name]:
		f.printsAll[fn.Name] = true
		f.changed = true
	case !ok && tree == f.current:
		f.reads.anyName = true
	}
}

func (f *nameFlow) hold(tree *parser.Tree, name string, scope parser.ScopeID) {
	key := heldName{tree: tree, name: bindingKey(tree, name, scope)}
	if f.held[key] {
		return
	}
	f.held[key] = true
	for def := range tree.Visible(name, scope).All() {
		f.defined(tree, def)
	}
}

func (f *nameFlow) defined(tree *parser.Tree, def *parser.Definition) {
	switch def.Kind {
	case parser.DefAssign, parser.DefDeclare, parser.DefCommandEnv:
		if assign, ok := def.Node.(*syntax.Assign); ok && assign.Array != nil {
			for _, elem := range assign.Array.Elems {
				if elem.Value != nil {
					f.need(tree, elem.Value, def.Within)
				}
			}
			return
		}
		if def.Value != nil {
			f.need(tree, def.Value, def.Within)
		}
	case parser.DefLoop:
		iter, ok := def.Node.(*syntax.WordIter)
		if !ok {
			return
		}
		if !parser.ListsWords(iter) {
			f.positional(tree, everyPosition, def.Within)
			return
		}
		for _, item := range iter.Items {
			f.need(tree, item, def.Within)
		}
	case parser.DefArithmetic, parser.DefBuiltin, parser.DefDescriptor:
	}
}
