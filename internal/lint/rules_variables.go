package lint

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/getopt"
	"github.com/stubbedev/shell-lsp/internal/parser"
	"github.com/stubbedev/shell-lsp/internal/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/similar"
	"github.com/stubbedev/shell-lsp/third_party/mvdan-sh/syntax"
)

var variablesFamily = family{
	codes: map[Code]meta{
		2034: {severity: SeverityWarning, summary: "A variable is assigned but never read."},
		2153: {severity: SeverityInfo, bug: true, summary: "A variable is never assigned, but one with a similar name is."},
		2154: {severity: SeverityWarning, summary: "A variable is read but never assigned in this script."},
	},
	nodes:  []nodeRule{onNodes(collectVariables, &syntax.ParamExp{}, &syntax.Word{}, &syntax.Assign{}, &syntax.ArrayElem{}, &syntax.ForClause{}, &syntax.LetClause{}, &syntax.DeclClause{}, &syntax.CallExpr{}, &syntax.TestClause{}, &syntax.TestDecl{}, &syntax.FlagsArithm{}, &syntax.RepeatClause{}, &syntax.SglQuoted{}, &syntax.IfClause{}, &syntax.BinaryCmd{})},
	finish: []func(*pass){reportVariables},
}

const batsRunCommand = "run"

var (
	batsRunVariables    = []string{"status", "output", "lines"}
	batsStderrVariables = []string{"stderr", "stderr_lines"}
	batsVariables       = slices.Concat(batsRunVariables, batsStderrVariables)
)

var shflagsDefiners = setOf("DEFINE_string", "DEFINE_boolean", "DEFINE_integer", "DEFINE_float")

var stdenvNameReaders = map[string]struct{ first, last int }{
	"appendToVar":      {1, 1},
	"prependToVar":     {1, 1},
	"concatStringsSep": {2, 2},
	"concatTo":         {2, math.MaxInt},
}

type variableSite struct {
	name string
	span parser.Span
}

type variableRead struct {
	variableSite
	exit  int
	array string
	guard bool
}

type variableUsage struct {
	sites    []variableSite
	reads    []variableRead
	assigned map[string]bool
	used     map[string]bool
	loops    map[*syntax.WordIter]int
	inert    map[int]bool
	bats     bool
}

func (u *variableUsage) assign(name string) {
	if u.assigned == nil {
		u.assigned = map[string]bool{}
	}
	u.assigned[name] = true
}

func (u *variableUsage) use(name string) {
	if u.used == nil {
		u.used = map[string]bool{}
	}
	u.used[name] = true
}

func (u *variableUsage) inertRead(pe *syntax.ParamExp) {
	if u.inert == nil {
		u.inert = map[int]bool{}
	}
	u.inert[parser.Offset(pe.Param.Pos())] = true
}

func collectVariables(p *pass, n syntax.Node) {
	switch n := n.(type) {
	case *syntax.ParamExp:
		p.collectExpansion(n)
		p.readNames(parser.ZshReads(n))
	case *syntax.FlagsArithm:
		p.readNames(parser.ZshReads(n))
	case *syntax.RepeatClause:
		p.readLiteralArithmetic(n.Count)
	case *syntax.SglQuoted:
		if !p.evaluatedByExpansion() {
			return
		}
		if span, ok := p.span(n); ok {
			p.scanText(n.Value, span)
		}
	case *syntax.Word:
		p.collectWord(n)
	case *syntax.Assign:
		p.collectAssign(n)
	case *syntax.ArrayElem:
		if owner, ok := p.ancestor(1).(*syntax.Assign); ok && owner.Name != nil {
			p.subscript(n.Index, owner.Name.Value, true)
		}
	case *syntax.ForClause:
		if iter, ok := n.Loop.(*syntax.WordIter); ok {
			if p.variables.loops == nil {
				p.variables.loops = map[*syntax.WordIter]int{}
			}
			p.variables.loops[iter] = parser.Offset(n.Pos())
		}
	case *syntax.LetClause:
		for _, expr := range n.Exprs {
			p.collectQuotedLet(expr)
		}
	case *syntax.DeclClause:
		p.collectPrinted(n)
	case *syntax.CallExpr:
		p.collectCall(n)
	case *syntax.TestClause:
		if t, ok := testCommandOf(n); ok {
			p.collectTest(t)
		}
	case *syntax.TestDecl:
		p.variables.bats = true
	case *syntax.IfClause:
		if n.Else == nil && len(n.Cond) == 1 {
			p.collectDefaultGuard(n.Cond[0], n.Then)
		}
	case *syntax.BinaryCmd:
		if stmt, ok := p.parent().(*syntax.Stmt); ok && (n.Op == syntax.AndStmt || n.Op == syntax.OrStmt) && !p.statusChecked(stmt, 0) {
			p.collectDefaultGuard(n.X, []*syntax.Stmt{n.Y})
		}
	}
}

func (p *pass) collectBatsRun(args []*syntax.Word) {
	assigned := batsRunVariables
	for _, arg := range args {
		opt, _ := parser.Literal(arg)
		if opt != "!" && (opt == getopt.EndOfOptions || !strings.HasPrefix(opt, "-")) {
			break
		}
		if opt == "--separate-stderr" {
			assigned = batsVariables
		}
	}
	for _, name := range assigned {
		p.variables.assign(name)
	}
}

func (p *pass) collectDefaultGuard(guard *syntax.Stmt, body []*syntax.Stmt) {
	pe, ok := existenceTest(guard)
	if ok && len(body) > 0 && !slices.ContainsFunc(body, func(stmt *syntax.Stmt) bool { return !onlyAssigns(stmt, pe.Param.Value) }) {
		p.variables.inertRead(pe)
	}
}

func existenceTest(stmt *syntax.Stmt) (*syntax.ParamExp, bool) {
	if !foreground(stmt) {
		return nil, false
	}
	t, ok := testCommandOf(stmt.Cmd)
	if !ok || t.malformed() || t.unterminated {
		return nil, false
	}
	test, ok := t.expr.(*syntax.UnaryTest)
	if ok && test.Op == syntax.TsNot {
		test, ok = test.X.(*syntax.UnaryTest)
	}
	if !ok || test.Op != syntax.TsEmpStr && test.Op != syntax.TsNempStr {
		return nil, false
	}
	w, ok := test.X.(*syntax.Word)
	if !ok {
		return nil, false
	}
	return soleBareExpansion(w)
}

func foreground(stmt *syntax.Stmt) bool {
	return !stmt.Background && !stmt.Coprocess && !stmt.Disown && len(stmt.Redirs) == 0
}

func onlyAssigns(stmt *syntax.Stmt, name string) bool {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || stmt.Negated || !foreground(stmt) || len(call.Args) > 0 || len(call.Assigns) == 0 {
		return false
	}
	return !slices.ContainsFunc(call.Assigns, func(a *syntax.Assign) bool {
		return a.Name == nil || a.Name.Value != name || a.Append || a.Index != nil || a.Array != nil
	})
}

func (p *pass) collectExpansion(pe *syntax.ParamExp) {
	if pe.Param == nil {
		return
	}
	name := pe.Param.Value
	if assignsParameter(pe) {
		p.variables.assign(name)
	}
	p.subscript(pe.Index, name, pe.Short)
	if pe.Slice != nil {
		p.subscript(pe.Slice.Offset, "", false)
		p.subscript(pe.Slice.Length, "", false)
	}
	if pe.Names != 0 || !parser.IsName(name) || p.shielded(name) {
		return
	}
	if span, ok := p.span(pe); ok {
		p.record(variableRead{name: name, span: span, guard: guarded(pe)})
	}
}

func (p *pass) readNames(reads []parser.NameRead) {
	for _, r := range reads {
		if !p.shielded(r.Name) {
			p.readAt(r.Name, r.Span, "")
		}
	}
}

func (p *pass) readLiteralArithmetic(w *syntax.Word) {
	reads, _ := parser.LiteralArithmeticReads(w)
	p.readNames(reads)
}

func (p *pass) collectWord(w *syntax.Word) {
	if name, ok := parser.ArithmeticRead(p.parent(), w); ok && !p.shielded(name) {
		p.read(name, w, p.subscriptOwner())
	}
}

func (p *pass) subscript(expr syntax.ArithmExpr, array string, dereferenced bool) {
	if expr == nil {
		return
	}
	name, ok := parser.ArithmeticName(expr)
	if !ok {
		return
	}
	p.variables.use(name)
	if dereferenced && !p.shielded(name) {
		p.read(name, expr, array)
	}
}

func (p *pass) read(name string, n syntax.Node, array string) {
	if span, ok := p.span(n); ok {
		p.readAt(name, span, array)
	}
}

func (p *pass) readAt(name string, span parser.Span, array string) {
	p.record(variableRead{name: name, span: span, array: array})
}

func (p *pass) record(r variableRead) {
	r.exit = r.span.End
	if start, ok := p.hoistedRedirect(); ok {
		r.exit = start
	}
	p.variables.reads = append(p.variables.reads, r)
}

func (p *pass) subscriptOwner() string {
	for i, n := range slices.Backward(p.stack) {
		switch n := n.(type) {
		case *syntax.BinaryArithm, *syntax.UnaryArithm, *syntax.ParenArithm, *syntax.CallArithm:
			continue
		case *syntax.ArrayElem:
			if owner, ok := p.ancestor(len(p.stack) - i + 1).(*syntax.Assign); ok && owner.Name != nil {
				return owner.Name.Value
			}
		case *syntax.Assign:
			if n.Name != nil && n.Index != nil {
				return n.Name.Value
			}
		case *syntax.ParamExp:
			if n.Param != nil && n.Index != nil {
				return n.Param.Value
			}
		}
		return ""
	}
	return ""
}

func (p *pass) hoistedRedirect() (int, bool) {
	for i := 0; i+1 < len(p.stack); i++ {
		stmt, ok := p.stack[i].(*syntax.Stmt)
		if !ok {
			continue
		}
		if _, ok := p.stack[i+1].(*syntax.Redirect); ok {
			return parser.Offset(stmt.Pos()), true
		}
	}
	return 0, false
}

func (p *pass) shielded(name string) bool {
	for _, n := range slices.Backward(p.stack) {
		pe, ok := n.(*syntax.ParamExp)
		if !ok || pe.Short || pe.Param == nil {
			continue
		}
		if pe.Param.Value != name || alternativeOnName(pe) {
			return true
		}
	}
	return false
}

func alternativeOnName(pe *syntax.ParamExp) bool {
	return isAlternativeExpansion(pe) && pe.Index == nil
}

func guarded(pe *syntax.ParamExp) bool {
	if pe.IsSet {
		return true
	}
	if pe.Exp == nil {
		return false
	}
	switch pe.Exp.Op {
	case syntax.DefaultUnset, syntax.DefaultUnsetOrNull, syntax.ErrorUnset, syntax.ErrorUnsetOrNull:
		return true
	}
	return alternativeOnName(pe)
}

const nameChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"

func leadingName(s string) string {
	end := len(s) - len(strings.TrimLeft(s, nameChars))
	if !parser.IsName(s[:end]) {
		return ""
	}
	return s[:end]
}

func (p *pass) collectAssign(a *syntax.Assign) {
	if a.Name == nil {
		return
	}
	name := a.Name.Value
	if a.Append {
		p.variables.use(name)
	}
	if pe, ok := selfDefault(a); ok && !p.commandEnvironment() {
		p.variables.inertRead(pe)
	}
	p.subscript(a.Index, name, true)
	if p.parameters.Is(name, shelldocs.PromptParameter) && a.Value != nil {
		if span, ok := p.span(a); ok {
			p.scanWord(a.Value, span)
		}
	}
}

func (p *pass) commandEnvironment() bool {
	call, ok := p.parent().(*syntax.CallExpr)
	return ok && len(call.Args) > 0
}

func selfDefault(a *syntax.Assign) (*syntax.ParamExp, bool) {
	if a.Append || a.Index != nil || a.Array != nil {
		return nil, false
	}
	pe, ok := parser.SoleParam(a.Value)
	if !ok || pe.Param.Value != a.Name.Value || pe.Exp == nil {
		return nil, false
	}
	switch pe.Exp.Op {
	case syntax.DefaultUnset, syntax.DefaultUnsetOrNull, syntax.AssignUnset, syntax.AssignUnsetOrNull:
	default:
		return nil, false
	}
	bare := *pe
	bare.Exp = nil
	return pe, parser.IsPlainParam(&bare)
}

func (p *pass) scanWord(w *syntax.Word, at parser.Span) {
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			p.scanText(part.Value, at)
		case *syntax.SglQuoted:
			p.scanText(part.Value, at)
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); ok {
					p.scanText(lit.Value, at)
				}
			}
		}
	}
}

func (p *pass) scanText(text string, at parser.Span) {
	for {
		i := strings.IndexByte(text, '$')
		if i < 0 {
			return
		}
		text = strings.TrimPrefix(text[i+1:], "{")
		if name := leadingName(text); name != "" {
			p.variables.use(name)
			p.readAt(name, at, "")
		}
	}
}

func (p *pass) collectQuotedLet(expr syntax.ArithmExpr) {
	w, ok := expr.(*syntax.Word)
	if !ok || len(w.Parts) != 1 {
		return
	}
	var start syntax.Pos
	switch part := w.Parts[0].(type) {
	case *syntax.SglQuoted:
		start = part.Left
	case *syntax.DblQuoted:
		start = part.Left
	default:
		return
	}
	text, ok := parser.Literal(w)
	if !ok {
		return
	}
	parsed, err := syntax.NewParser().Arithmetic(strings.NewReader(text))
	if err != nil || parsed == nil {
		return
	}
	p.collectArithmetic(parsed, parser.Offset(start)+1)
}

func (p *pass) collectArithmetic(expr syntax.ArithmExpr, base int) {
	var stack []syntax.Node
	at := func(pos syntax.Pos, length int) parser.Span {
		start := base + parser.Offset(pos)
		return parser.Span{Start: start, End: start + length}
	}
	parser.Walk(expr, func(n syntax.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		var parent syntax.Node
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		switch n := n.(type) {
		case *syntax.Word:
			if name, ok := parser.ArithmeticRead(parent, n); ok {
				p.variables.use(name)
				p.readAt(name, at(n.Pos(), len(name)), "")
			}
		case *syntax.ParamExp:
			if n.Param != nil && parser.IsName(n.Param.Value) {
				p.variables.use(n.Param.Value)
				p.readAt(n.Param.Value, at(n.Pos(), len(n.Param.Value)), "")
			}
		case *syntax.BinaryArithm:
			if name, ok := parser.ArithmeticName(n.X); ok && parser.IsArithmeticAssignment(n.Op) {
				p.variables.sites = append(p.variables.sites, variableSite{name: name, span: at(n.OpPos, len(n.Op.String()))})
			}
		case *syntax.UnaryArithm:
			if name, ok := parser.ArithmeticName(n.X); ok && (n.Op == syntax.Inc || n.Op == syntax.Dec) {
				p.variables.sites = append(p.variables.sites, variableSite{name: name, span: at(n.OpPos, len(n.Op.String()))})
			}
		}
		stack = append(stack, n)
		return true
	})
}

func (p *pass) collectPrinted(d *syntax.DeclClause) {
	operands, printing := printedOperands(d)
	if !printing {
		return
	}
	for _, arg := range operands {
		if arg.Name != nil {
			p.variables.use(arg.Name.Value)
			p.read(arg.Name.Value, arg, "")
		}
	}
}

func printedOperands(d *syntax.DeclClause) ([]*syntax.Assign, bool) {
	if d.Variant.Value != "declare" && d.Variant.Value != "typeset" {
		return nil, false
	}
	printing := len(d.Args) == 0
	var operands []*syntax.Assign
	for _, arg := range d.Args {
		if flags, ok := parser.Literal(arg.Value); ok && arg.Name == nil && strings.HasPrefix(flags, "-") {
			printing = printing || strings.Contains(flags, "p")
			continue
		}
		operands = append(operands, arg)
	}
	return operands, printing
}

func (p *pass) collectCall(call *syntax.CallExpr) {
	if t, ok := p.bracketTail(call); ok {
		p.collectTest(t)
		return
	}
	if len(call.Args) > 0 && parser.LiteralIs(call.Args[0], batsRunCommand) {
		p.collectBatsRun(call.Args[1:])
	}
	c, ok := commandOf(call)
	if !ok {
		return
	}
	switch {
	case c.name == "@test":
		p.variables.bats = true
	case p.tree.Features().ArithmeticStatus && parser.ArithmeticStatusBuiltin(c.name) && len(c.args) == 1:
		p.readLiteralArithmetic(c.args[0])
	case c.is("trap") && len(c.args) > 0:
		if span, ok := p.span(c.args[0]); ok {
			p.scanWord(c.args[0], span)
		}
	case c.is("alias"):
		for _, arg := range c.args {
			if span, ok := p.span(arg); ok {
				p.scanAlias(arg, span)
			}
		}
	case p.tree.Lang() == syntax.LangKsh93 && strings.Contains(c.name, "."):
		if root, _, _ := strings.Cut(c.name, "."); parser.IsName(root) {
			p.variables.use(root)
		}
	case stdenvNameReaders[c.name].first > 0:
		readers := stdenvNameReaders[c.name]
		for i := readers.first - 1; i < min(readers.last, len(c.args)); i++ {
			if name, ok := parser.Literal(c.args[i]); ok && parser.IsName(name) {
				p.variables.use(name)
			}
		}
	case shflagsDefiners[c.name] && len(c.args) > 0:
		if flag, ok := parser.Literal(c.args[0]); ok && parser.IsName(flag) {
			if span, ok := p.span(c.args[0]); ok {
				p.variables.sites = append(p.variables.sites, variableSite{name: "FLAGS_" + flag, span: span})
			}
		}
	}
	if t, ok := testCommandOf(call); ok && !p.redirectInside(call) {
		p.collectTest(t)
	}
}

func (p *pass) scanAlias(w *syntax.Word, at parser.Span) {
	for i, part := range w.Parts {
		lit, ok := part.(*syntax.Lit)
		if !ok {
			continue
		}
		if _, body, found := strings.Cut(lit.Value, "="); found {
			p.scanText(body, at)
			p.scanWord(&syntax.Word{Parts: w.Parts[i+1:]}, at)
			return
		}
	}
}

func (p *pass) collectTest(t testCommand) {
	if !t.complete {
		for _, w := range t.args {
			p.checkedOperand(w)
		}
		return
	}
	p.testOperands(t, p.collectTestOperand)
}

func (p *pass) collectTestOperand(o testOperand) {
	switch {
	case o.shape == shapeNullary, o.shape == shapeUnary && (o.op == "-n" || o.op == "-z"):
		p.checkedOperand(o.word)
	case o.shape == shapeUnary && o.op == "-v":
		if name := leadingName(leadingLiteral(o.word)); name != "" {
			p.variables.use(name)
			p.variables.assign(name)
		}
	case o.shape == shapeUnary && o.op == "-R":
		if name := leadingName(leadingLiteral(o.word)); name != "" {
			p.variables.use(name)
			p.read(name, o.word, "")
		}
	case o.double && o.binary() && testOperators[o.op].kind == arithmeticTest:
		p.comparedName(o.word)
	}
}

func leadingLiteral(w *syntax.Word) string {
	if len(w.Parts) == 0 {
		return ""
	}
	part := w.Parts[0]
	if dq, ok := part.(*syntax.DblQuoted); ok && len(dq.Parts) > 0 {
		part = dq.Parts[0]
	}
	switch part := part.(type) {
	case *syntax.Lit:
		return part.Value
	case *syntax.SglQuoted:
		return part.Value
	}
	return ""
}

func (p *pass) checkedOperand(w *syntax.Word) {
	for _, part := range w.Parts {
		if dq, ok := part.(*syntax.DblQuoted); ok {
			for _, inner := range dq.Parts {
				p.checkedPart(inner)
			}
			continue
		}
		p.checkedPart(part)
	}
}

func (p *pass) checkedPart(part syntax.WordPart) {
	if pe, ok := part.(*syntax.ParamExp); ok && pe.Param != nil && pe.Names == 0 {
		p.variables.assign(pe.Param.Value)
	}
}

func (p *pass) comparedName(w *syntax.Word) {
	lit, ok := parser.Literal(w)
	if !ok {
		return
	}
	if name := leadingName(lit); name != "" {
		p.variables.use(name)
		if !p.shielded(name) {
			p.read(name, w, "")
		}
	}
}

type variableFacts struct {
	assigned map[string]bool
	used     map[string]bool
	last     map[string]parser.Span
}

func (p *pass) variableFacts() variableFacts {
	u := &p.variables
	f := variableFacts{assigned: map[string]bool{}, used: map[string]bool{}, last: map[string]parser.Span{}}
	site := func(name string, span parser.Span) {
		f.assigned[name] = true
		if prev, ok := f.last[name]; !ok || span.Start >= prev.Start {
			f.last[name] = span
		}
	}
	for i := range p.tree.Definitions {
		def := &p.tree.Definitions[i]
		if def.Kind == parser.DefCommandEnv {
			continue
		}
		site(def.Name, p.definitionSite(def))
		if def.Attrs.Has(parser.AttrExport) {
			f.used[def.Name] = true
		}
	}
	for _, s := range u.sites {
		site(s.name, s.span)
	}
	for _, r := range p.tree.References {
		if !u.inert[r.Span.Start] {
			f.used[r.Name] = true
		}
	}
	for name := range u.assigned {
		f.assigned[name] = true
	}
	for _, name := range p.environment {
		f.assigned[name] = true
	}
	for name := range u.used {
		f.used[name] = true
	}
	if u.bats {
		for _, name := range batsVariables {
			f.assigned[name] = true
		}
	}
	for _, imp := range p.imports {
		for _, def := range imp.Tree.Definitions {
			if def.Kind != parser.DefCommandEnv {
				f.assigned[def.Name] = true
			}
		}
		for _, r := range imp.Tree.References {
			f.used[r.Name] = true
		}
	}
	return f
}

func (p *pass) associativeArray(name string) bool {
	if p.tree.AttrsAnywhere(name).Has(parser.AttrAssoc) {
		return true
	}
	return p.parameters.Is(name, shelldocs.AssociativeParameter) && !p.declares(name)
}

func (p *pass) declares(name string) bool {
	for i := range p.tree.Definitions {
		if def := &p.tree.Definitions[i]; def.Kind == parser.DefDeclare && def.Name == name {
			return true
		}
	}
	return false
}

func (p *pass) definitionSite(def *parser.Definition) parser.Span {
	switch node := def.Node.(type) {
	case *syntax.WordIter:
		if start, ok := p.variables.loops[node]; ok {
			return parser.Span{Start: start, End: start}
		}
	case *syntax.BinaryArithm:
		start := parser.Offset(node.OpPos)
		return parser.Span{Start: start, End: start + len(node.Op.String())}
	}
	return def.Span
}

func reportVariables(p *pass) {
	if len(p.tree.Errors) > 0 {
		return
	}
	f := p.variableFacts()
	p.reportUnused(f)
	p.reportUnassigned(f)
}

func (p *pass) runsUnseenCommand() bool {
	found := false
	parser.Walk(p.tree.File, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok && len(call.Args) == 1 && parser.SolePart(call.Args[0]) != nil {
			found = found || p.tree.StandIn(parser.Offset(call.Args[0].Pos()))
		}
		return !found
	})
	return found
}

func (p *pass) reportUnused(f variableFacts) {
	names := make([]string, 0, len(f.last))
	for name := range f.last {
		if !f.used[name] && !strings.HasPrefix(name, "_") && !p.parameters.Has(name) && !p.hostReads(f.last[name], name) && !p.shellOptions().At(f.last[name].Start).Allexport {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		reads := p.namesReadByValue()
		names = slices.DeleteFunc(names, reads.reads)
	}
	if len(names) == 0 || p.runsUnseenCommand() {
		return
	}
	slices.Sort(names)
	for _, name := range names {
		p.report(2034, f.last[name], name+" is assigned but never read; remove it, or export it if another program needs it.")
	}
}

func (p *pass) hostReads(assigned parser.Span, name string) bool {
	return p.readByHost != nil && p.readByHost(assigned.Start, name)
}

func (p *pass) reportUnassigned(f variableFacts) {
	reads := p.variables.reads
	slices.SortStableFunc(reads, func(a, b variableRead) int {
		return cmp.Or(cmp.Compare(a.exit, b.exit), cmp.Compare(a.span.End, b.span.End), cmp.Compare(b.span.Start, a.span.Start))
	})
	seen := map[string]bool{}
	unseenCommand := sync.OnceValue(p.runsUnseenCommand)
	for _, r := range reads {
		if seen[r.name] || f.assigned[r.name] || p.parameters.Has(r.name) || (r.array != "" && p.associativeArray(r.array)) {
			continue
		}
		seen[r.name] = true
		if r.guard || unseenCommand() {
			continue
		}
		p.reportUnassignedRead(r.variableSite, f)
	}
}

func (p *pass) reportUnassignedRead(r variableSite, f variableFacts) {
	closest, found := similar.Closest(r.name, maps.Keys(f.assigned))
	if strings.ToUpper(r.name) == r.name && !p.settings.enabled(optionalUnassignedUppercase) {
		if found {
			p.report(2153, r.span, r.name+" is never assigned here; did you mean "+closest+"?")
		}
		return
	}
	message := r.name + " is read but never assigned in this script."
	switch {
	case namesUtility(r.name):
		message += " To run the " + r.name + " command, use $(" + r.name + ")."
	case found:
		message += " Did you mean " + closest + "?"
	}
	p.report(2154, r.span, message)
}
