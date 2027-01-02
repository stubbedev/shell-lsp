package lint

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/getopt"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/similar"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var variablesFamily = family{
	codes: map[finding.Code]rule.Spec{
		2034: {Severity: finding.SeverityWarning, Summary: "A variable is assigned but never read."},
		2153: {Severity: finding.SeverityInfo, Bug: true, Summary: "A variable is never assigned, but one with a similar name is."},
		2154: {Severity: finding.SeverityWarning, Summary: "A variable is read but never assigned in this script."},
	},
	nodes:  []nodeRule{onNodes(collectVariables, &syntax.ParamExp{}, &syntax.Word{}, &syntax.Assign{}, &syntax.ArrayElem{}, &syntax.ForClause{}, &syntax.LetClause{}, &syntax.DeclClause{}, &syntax.CallExpr{}, &syntax.TestClause{}, &syntax.TestDecl{}, &syntax.FlagsArithm{}, &syntax.RepeatClause{}, &syntax.SglQuoted{}, &syntax.Lit{})},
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
	span textspan.Span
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

func collectVariables(p *pass, n syntax.Node) {
	switch n := n.(type) {
	case *syntax.ParamExp:
		p.collectExpansion(n)
		p.readNames(parser.ZshReads(n))
	case *syntax.Lit:
		p.collectUnparsedExpansion(n)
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

func (p *pass) collectExpansion(pe *syntax.ParamExp) {
	if pe.Param == nil {
		return
	}
	name := pe.Param.Value
	if assignsParameter(pe) {
		p.variables.assign(name)
		if parser.ParamReadRole(pe, p.stack) == parser.DefaultAssign {
			if span, ok := p.span(pe); ok {
				p.variables.sites = append(p.variables.sites, variableSite{name: name, span: span})
			}
		}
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

func (p *pass) collectUnparsedExpansion(lit *syntax.Lit) {
	e, ok := unparsedExpansionOf(p.tree, lit)
	if !ok || !parser.IsName(e.name) {
		return
	}
	if e.assigns() {
		p.variables.assign(e.name)
	}
	p.variables.use(e.name)
	if p.shielded(e.name) {
		return
	}
	if span, ok := p.span(lit); ok {
		p.record(variableRead{name: e.name, span: span, guard: e.guarded()})
	}
}

func (p *pass) readNames(reads []parser.NameRead) {
	for _, r := range reads {
		if !p.shielded(r.Name) {
			p.readAt(r.Name, r.Span, r.Array)
		}
	}
}

func (p *pass) readLiteralArithmetic(w *syntax.Word) {
	reads, _ := parser.LiteralArithmeticReads(w)
	p.readNames(reads)
}

func (p *pass) collectWord(w *syntax.Word) {
	if name, ok := parser.ArithmeticRead(p.parent(), w); ok && !p.shielded(name) {
		p.read(name, w, parser.SubscriptOwner(p.stack, w))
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
	if !dereferenced {
		p.variables.use(name)
		return
	}
	if !p.shielded(name) {
		p.read(name, expr, array)
	}
}

func (p *pass) read(name string, n syntax.Node, array string) {
	if span, ok := p.span(n); ok {
		p.readAt(name, span, array)
	}
}

func (p *pass) readAt(name string, span textspan.Span, array string) {
	p.record(variableRead{name: name, span: span, array: array})
}

func (p *pass) record(r variableRead) {
	if p.insideUnparsedExpansion() {
		return
	}
	r.exit = r.span.End
	if start, ok := p.hoistedRedirect(); ok {
		r.exit = start
	}
	p.variables.reads = append(p.variables.reads, r)
}

func (sc *script) insideUnparsedExpansion() bool { return sc.inside(kindLit) }

func (sc *script) hoistedRedirect() (int, bool) {
	if !sc.inside(kindRedirect) {
		return 0, false
	}
	stmt := sc.redirecting.along(sc.stack, outermostRedirecting)
	if stmt == nil {
		return 0, false
	}
	return parser.Offset(stmt.Pos()), true
}

// outermostRedirecting gives the outermost statement with a redirection which a
// node is part of.
func outermostRedirecting(outer *syntax.Stmt, path []syntax.Node) *syntax.Stmt {
	if outer != nil {
		return outer
	}
	if _, ok := above(path, 0).(*syntax.Redirect); !ok {
		return nil
	}
	stmt, _ := above(path, 1).(*syntax.Stmt)
	return stmt
}

func (sc *script) shielded(name string) bool {
	if !sc.inside(kindParamExp) {
		return false
	}
	around := sc.shields.along(sc.stack, shieldedNames)
	return around.all || around.except != "" && around.except != name
}

// shield says which names an expansion inside others may read unset: none but
// the one they are all about.
type shield struct {
	except string
	all    bool
}

func shieldedNames(outer shield, path []syntax.Node) shield {
	pe, ok := above(path, 0).(*syntax.ParamExp)
	if !ok || pe.Short || pe.Param == nil {
		return outer
	}
	if alternativeOnName(pe) || outer.except != "" && outer.except != pe.Param.Value {
		return shield{all: true}
	}
	return shield{except: pe.Param.Value, all: outer.all}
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
	p.subscript(a.Index, name, true)
	if p.parameters.Is(name, shelldocs.PromptParameter) && a.Value != nil {
		if span, ok := p.span(a); ok {
			p.scanWord(a.Value, span)
		}
	}
}

func (p *pass) scanWord(w *syntax.Word, at textspan.Span) {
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

func (p *pass) scanText(text string, at textspan.Span) {
	for {
		i := strings.IndexByte(text, char.Dollar)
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
	names, ok := parser.QuotedArithmetic(expr)
	if !ok {
		return
	}
	for _, r := range names.Reads {
		if r.Array == "" || !p.associativeArray(r.Array) {
			p.variables.use(r.Name)
		}
		p.readAt(r.Name, r.Span, r.Array)
	}
	for _, a := range names.Assignments {
		p.variables.sites = append(p.variables.sites, variableSite{name: a.Name, span: a.OpSpan})
	}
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
	case p.tree.Lang() == dialect.LangKsh93 && strings.Contains(c.name, "."):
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

func (p *pass) scanAlias(w *syntax.Word, at textspan.Span) {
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
	case o.checksEmptiness():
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
	p.checkedNames(w, p.variables.assign)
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
	last     map[string]textspan.Span
}

func (p *pass) variableFacts() variableFacts {
	u := &p.variables
	f := variableFacts{assigned: map[string]bool{}, used: map[string]bool{}, last: map[string]textspan.Span{}}
	site := func(name string, span textspan.Span) {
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
	readValues(f.used, p.tree.References)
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
		readValues(f.used, imp.Tree.References)
	}
	return f
}

func readValues(used map[string]bool, refs []parser.Reference) {
	for _, r := range refs {
		if r.Role == parser.ValueRead {
			used[r.Name] = true
		}
	}
}

func (sc *script) associativeArray(name string) bool {
	return sc.tree.Associative(name, sc.tree.Dialect)
}

func (p *pass) definitionSite(def *parser.Definition) textspan.Span {
	switch node := def.Node.(type) {
	case *syntax.WordIter:
		if start, ok := p.variables.loops[node]; ok {
			return textspan.Span{Start: start, End: start}
		}
	case *syntax.BinaryArithm:
		start := parser.Offset(node.OpPos)
		return textspan.Span{Start: start, End: start + len(node.Op.String())}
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

func (sc *script) runsUnseenCommand() bool {
	return sc.tree.HasStandIns() && sc.tree.AnyExpanding(sc.tree.File, func(n syntax.Node) bool {
		call, ok := n.(*syntax.CallExpr)
		return ok && len(call.Args) == 1 && parser.SolePart(call.Args[0]) != nil && sc.tree.StandIn(parser.Offset(call.Args[0].Pos()))
	})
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

func (sc *script) hostReads(assigned textspan.Span, name string) bool {
	return sc.readByHost != nil && sc.readByHost(assigned.Start, name)
}

func (p *pass) reportUnassigned(f variableFacts) {
	reads := p.variables.reads
	slices.SortStableFunc(reads, func(a, b variableRead) int {
		return cmp.Or(cmp.Compare(a.exit, b.exit), cmp.Compare(a.span.End, b.span.End), cmp.Compare(b.span.Start, a.span.Start))
	})
	seen := map[string]bool{}
	unseenCommand := sync.OnceValue(p.runsUnseenCommand)
	assigned := sync.OnceValue(func() similar.Index { return similar.NewIndex(maps.Keys(f.assigned)) })
	for _, r := range reads {
		if seen[r.name] || f.assigned[r.name] || p.parameters.Has(r.name) || (r.array != "" && p.associativeArray(r.array)) {
			continue
		}
		seen[r.name] = true
		if r.guard || unseenCommand() {
			continue
		}
		p.reportUnassignedRead(r.variableSite, assigned())
	}
}

func (r *reporter) reportUnassignedRead(read variableSite, assigned similar.Index) {
	closest, found := assigned.Closest(read.name)
	if strings.ToUpper(read.name) == read.name && !r.settings.enabled(rule.OptionalUnassignedUppercase) {
		if found {
			r.report(2153, read.span, read.name+" is never assigned here; did you mean "+closest+"?")
		}
		return
	}
	message := read.name + " is read but never assigned in this script."
	switch {
	case namesUtility(read.name):
		message += " To run the " + read.name + " command, use $(" + read.name + ")."
	case found:
		message += " Did you mean " + closest + "?"
	}
	r.report(2154, read.span, message)
}
