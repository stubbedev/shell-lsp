package lint

import (
	"container/heap"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/namemap"
)

const (
	codeEvalInjection       = finding.NativeBase + 1001
	codeShellInjection      = finding.NativeBase + 1002
	codeArithmeticInjection = finding.NativeBase + 1003
	codeSourceInjection     = finding.NativeBase + 1004
)

var injectionFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeEvalInjection:       {Severity: finding.SeverityWarning},
		codeShellInjection:      {Severity: finding.SeverityWarning},
		codeArithmeticInjection: {Severity: finding.SeverityWarning, Optional: rule.OptionalArithmeticInjection},
		codeSourceInjection:     {Severity: finding.SeverityWarning},
	},
	nodes: []nodeRule{
		onNode(checkInjectedCommand),
		onNodes(checkInjectedArithmetic, &syntax.ArithmCmd{}, &syntax.ArithmExp{}, &syntax.LetClause{}, &syntax.BinaryTest{}),
	},
}

type untrustedSource uint8

const (
	fromArguments untrustedSource = iota + 1
	fromInput
	fromOption
)

func (s untrustedSource) String() string {
	switch s {
	case fromArguments:
		return "the script's command-line arguments"
	case fromInput:
		return "input read at run time"
	case fromOption:
		return "a command-line option value (OPTARG)"
	}
	return "untrusted input"
}

const everyPosition = 0

type scopedName struct {
	scope parser.ScopeID
	name  string
}

type untrustedValues struct {
	tree   *parser.Tree
	vars   map[scopedName]untrustedSource
	params map[string]*untrustedArguments
	// validated holds where each variable is first checked.
	validated map[scopedName]int

	flows   []untrustedFlow
	waiting map[untrustedInput][]int
	asking  int
	due     flowRounds
}

// untrustedArguments holds what the calls of a function pass at each position.
type untrustedArguments struct {
	sources map[int]untrustedSource
	lowest  int
}

// untrustedFlow is a place which hands a value on: a definition, or an argument
// in the call of a function.
type untrustedFlow struct {
	def      *parser.Definition
	call     *parser.Command
	argument int
}

// untrustedInput is something a flow may take its value from: a variable, or the
// argument of a function at a position.
type untrustedInput struct {
	variable scopedName
	function string
	position int
}

const anyPosition = -1

// flowRounds holds the flows to judge in this pass over the file and in the
// next one.
type flowRounds struct {
	now, next flowQueue
	current   int
}

type flowQueue []int

func (q flowQueue) Len() int           { return len(q) }
func (q flowQueue) Less(i, j int) bool { return q[i] < q[j] }
func (q flowQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *flowQueue) Push(flow any) {
	added, _ := flow.(int)
	*q = append(*q, added)
}

func (q *flowQueue) Pop() any {
	last := len(*q) - 1
	flow := (*q)[last]
	*q = (*q)[:last]
	return flow
}

func (r *flowRounds) add(flow int) {
	if flow > r.current {
		heap.Push(&r.now, flow)
		return
	}
	heap.Push(&r.next, flow)
}

func (r *flowRounds) take() (int, bool) {
	if len(r.now) == 0 {
		r.now, r.next = r.next, r.now
	}
	if len(r.now) == 0 {
		return 0, false
	}
	r.current, _ = heap.Pop(&r.now).(int)
	return r.current, true
}

func (sc *script) untrusted() *untrustedValues {
	if sc.untrustedValues == nil {
		sc.untrustedValues = analyzeUntrusted(sc.tree)
	}
	return sc.untrustedValues
}

// analyzeUntrusted judges the definitions and calls in the order of the file, and
// again those which depend on what it has found out since, as if it passed over
// the file until nothing changes.
func analyzeUntrusted(tree *parser.Tree) *untrustedValues {
	t := &untrustedValues{
		tree: tree, vars: map[scopedName]untrustedSource{}, params: map[string]*untrustedArguments{}, validated: map[scopedName]int{},
		waiting: map[untrustedInput][]int{},
	}
	t.collectValidations()
	for i := range tree.Definitions {
		t.flows = append(t.flows, untrustedFlow{def: &tree.Definitions[i]})
	}
	for i := range tree.Commands {
		cmd := &tree.Commands[i]
		if _, isFunction := tree.FunctionNamed(cmd.Name); isFunction {
			for argument := range cmd.Args {
				t.flows = append(t.flows, untrustedFlow{call: cmd, argument: argument})
			}
		}
	}
	for i := range t.flows {
		t.due.now = append(t.due.now, i)
	}
	for flow, ok := t.due.take(); ok; flow, ok = t.due.take() {
		t.asking = flow
		t.judge(t.flows[flow])
	}
	t.asking = settled
	return t
}

const settled = -1

func (t *untrustedValues) judge(flow untrustedFlow) {
	if flow.def == nil {
		t.markArgument(*flow.call, flow.argument)
		return
	}
	if src, ok := t.definitionSource(flow.def); ok {
		t.markVar(t.key(flow.def.Name, flow.def.Within), src)
	}
}

// await has the flow which is being judged judged again once input is untrusted.
func (t *untrustedValues) await(input untrustedInput) {
	if t.asking != settled {
		t.waiting[input] = append(t.waiting[input], t.asking)
	}
}

func (t *untrustedValues) wake(inputs ...untrustedInput) {
	for _, input := range inputs {
		for _, flow := range t.waiting[input] {
			t.due.add(flow)
		}
		delete(t.waiting, input)
	}
}

func (t *untrustedValues) collectValidations() {
	t.tree.WalkExpanding(t.tree.File, func(n syntax.Node) bool {
		var subject *syntax.Word
		switch n := n.(type) {
		case *syntax.BinaryTest:
			if validatingTestOperators[n.Op] {
				subject, _ = n.X.(*syntax.Word)
			}
		case *syntax.CaseClause:
			subject = n.Word
		case *syntax.Assign:
			if n.Name != nil && n.Value != nil && rewritesItself(n) {
				subject = n.Value
			}
		}
		if subject == nil {
			return true
		}
		if pe, ok := parser.SolePart(subject).(*syntax.ParamExp); ok && pe.Param != nil {
			offset := parser.Offset(n.Pos())
			key := t.key(pe.Param.Value, t.tree.ScopeAt(offset))
			if first, known := t.validated[key]; !known || offset < first {
				t.validated[key] = offset
			}
		}
		return true
	})
}

func rewritesItself(a *syntax.Assign) bool {
	pe, ok := parser.SolePart(a.Value).(*syntax.ParamExp)
	return ok && pe.Param != nil && pe.Param.Value == a.Name.Value && pe.Repl != nil
}

var validatingTestOperators = map[syntax.BinTestOperator]bool{
	syntax.TsReMatch: true, syntax.TsMatch: true, syntax.TsMatchShort: true, syntax.TsNoMatch: true,
}

func (t *untrustedValues) validatedBefore(name string, at int, scope parser.ScopeID) bool {
	first, validated := t.validated[t.key(name, scope)]
	return validated && first < at
}

func (t *untrustedValues) key(name string, scope parser.ScopeID) scopedName {
	return bindingKey(t.tree, name, scope)
}

func bindingKey(tree *parser.Tree, name string, scope parser.ScopeID) scopedName {
	if !parser.IsName(name) {
		return scopedName{scope: scope, name: name}
	}
	bound, local := tree.Binding(name, scope)
	if !local {
		return scopedName{scope: parser.FileScope, name: name}
	}
	return scopedName{scope: bound, name: name}
}

func (t *untrustedValues) markVar(key scopedName, src untrustedSource) {
	if _, known := t.vars[key]; known {
		return
	}
	t.vars[key] = src
	t.wake(untrustedInput{variable: key})
}

func (t *untrustedValues) markArgument(cmd parser.Command, argument int) {
	arg := cmd.Args[argument]
	_, src, tainted := t.expansion(arg, cmd.Within)
	if !tainted {
		return
	}
	position := argument + 1
	if expandsAllPositionals(arg) {
		position = everyPosition
	}
	params := t.params[cmd.Name]
	if params == nil {
		params = &untrustedArguments{sources: map[int]untrustedSource{}, lowest: position}
		t.params[cmd.Name] = params
	}
	if _, known := params.sources[position]; known {
		return
	}
	params.sources[position] = src
	params.lowest = min(params.lowest, position)
	t.wake(untrustedInput{function: cmd.Name, position: position}, untrustedInput{function: cmd.Name, position: anyPosition})
}

func expandsAllPositionals(w *syntax.Word) bool {
	pe, ok := parser.SoleParam(w)
	if !ok {
		return false
	}
	kind, _ := parser.ParamKindOf(pe.Param.Value)
	return kind == parser.ParamAll
}

func (t *untrustedValues) definitionSource(def *parser.Definition) (untrustedSource, bool) {
	switch def.Kind {
	case parser.DefAssign, parser.DefDeclare, parser.DefCommandEnv:
		if assign, ok := def.Node.(*syntax.Assign); ok && assign.Array != nil {
			for _, elem := range assign.Array.Elems {
				if elem.Value == nil {
					continue
				}
				if _, src, tainted := t.expansion(elem.Value, def.Within); tainted {
					return src, true
				}
			}
		}
		if def.Value == nil {
			return 0, false
		}
		_, src, tainted := t.expansion(def.Value, def.Within)
		return src, tainted
	case parser.DefLoop:
		iter, ok := def.Node.(*syntax.WordIter)
		if !ok {
			return 0, false
		}
		if !parser.ListsWords(iter) {
			return t.positional(everyPosition, def.Within)
		}
		for _, item := range iter.Items {
			if _, src, tainted := t.expansion(item, def.Within); tainted {
				return src, true
			}
		}
	case parser.DefBuiltin:
		call, ok := def.Node.(*syntax.CallExpr)
		if !ok {
			return 0, false
		}
		c, ok := commandOf(call)
		if !ok {
			return 0, false
		}
		switch c.name {
		case "read", "mapfile", "readarray":
			return fromInput, true
		case "printf":
			if printsOnlyNumbers(c.args) {
				return 0, false
			}
			for _, arg := range c.args {
				if _, src, tainted := t.expansion(arg, def.Within); tainted {
					return src, true
				}
			}
		}
	case parser.DefArithmetic, parser.DefDescriptor:
	}
	return 0, false
}

func (t *untrustedValues) expansion(root syntax.Node, scope parser.ScopeID) (*syntax.ParamExp, untrustedSource, bool) {
	var found *syntax.ParamExp
	var src untrustedSource
	parser.Walk(root, func(n syntax.Node) bool {
		if found != nil || producesOutput(n) {
			return false
		}
		pe, ok := n.(*syntax.ParamExp)
		if !ok || pe.Param == nil || pe.Length || isAlternativeExpansion(pe) {
			return true
		}
		if s, tainted := t.param(pe.Param.Value, scope); tainted {
			found, src = pe, s
			return false
		}
		return true
	})
	return found, src, found != nil
}

func producesOutput(n syntax.Node) bool {
	switch n.(type) {
	case *syntax.CmdSubst, *syntax.ProcSubst:
		return true
	}
	return false
}

func (t *untrustedValues) param(name string, scope parser.ScopeID) (untrustedSource, bool) {
	kind, _ := parser.ParamKindOf(name)
	switch {
	case name == "OPTARG":
		return fromOption, true
	case kind == parser.ParamAll:
		return t.positional(everyPosition, scope)
	case kind == parser.ParamPositional:
		n, err := strconv.Atoi(name)
		if err != nil {
			return 0, false
		}
		return t.positional(n, scope)
	case parser.IsName(name):
		key := t.key(name, scope)
		src, tainted := t.vars[key]
		if !tainted {
			t.await(untrustedInput{variable: key})
		}
		return src, tainted
	}
	return 0, false
}

func (t *untrustedValues) positional(n int, scope parser.ScopeID) (untrustedSource, bool) {
	fn, inFunction := t.tree.FunctionOfBody(scope)
	if !inFunction {
		return fromArguments, true
	}
	params := t.params[fn.Name]
	if params == nil {
		params = &untrustedArguments{}
	}
	if src, ok := params.sources[everyPosition]; ok {
		return src, true
	}
	if n == everyPosition {
		src, ok := params.sources[params.lowest]
		if !ok {
			t.await(untrustedInput{function: fn.Name, position: anyPosition})
		}
		return src, ok
	}
	src, ok := params.sources[n]
	if !ok {
		t.await(untrustedInput{function: fn.Name, position: n})
		t.await(untrustedInput{function: fn.Name, position: everyPosition})
	}
	return src, ok
}

func checkInjectedCommand(p *pass, call *syntax.CallExpr) {
	command, ok := p.runs(call.Args)
	if !ok {
		return
	}
	name, args := command.name, command.args
	scope := p.tree.ScopeAt(parser.Offset(call.Pos()))
	switch {
	case name == "eval":
		if len(args) == 1 && wholeExpansion(args[0]) {
			return
		}
		for _, arg := range args {
			p.reportInjection(codeEvalInjection, arg, scope, "is pasted into the code eval runs")
		}
	case parser.IsSourceName(name):
		if len(args) > 0 && !wholeExpansion(args[0]) {
			p.reportInjection(codeSourceInjection, args[0], scope, "is pasted into the path of the file "+name+" runs, so ../ or an absolute path can load any file")
		}
	default:
		if shell, script, ok := shellScript(name, args); ok && !wholeExpansion(script) {
			p.reportInjection(codeShellInjection, script, scope, "is pasted into the script "+shell+" -c runs")
		}
	}
}

func wholeExpansion(w *syntax.Word) bool {
	_, ok := parser.SolePart(w).(*syntax.ParamExp)
	return ok
}

func shellScript(name string, args []*syntax.Word) (string, *syntax.Word, bool) {
	base := path.Base(name)
	if inv, ok := shellInvocationOf(base, args); ok {
		return base, inv.operand, inv.mode == runsCommandString
	}
	if base != "su" {
		return "", nil, false
	}
	for _, opt := range parseOptions(base, args).Options {
		if (opt.Name == "-c" || opt.Name == "--command") && opt.Argument != nil {
			return base, opt.Argument.Word, true
		}
	}
	return "", nil, false
}

func (p *pass) reportInjection(code finding.Code, w *syntax.Word, scope parser.ScopeID, sink string) {
	t := p.untrusted()
	pe, src, tainted := t.expansion(w, scope)
	if !tainted || t.validatedBefore(pe.Param.Value, parser.Offset(pe.Pos()), scope) || p.restrictedByCase(pe.Param.Value) {
		return
	}
	span, ok := p.span(pe)
	if !ok {
		return
	}
	text := p.spanText(span)
	p.report(code, span, text+" comes from "+src.String()+" and "+sink+"; whoever controls it can run arbitrary commands. Check it against a fixed set of values first, or pass it as an argument instead of building code from it.")
}

// withRestricted adds the variable which a case compares to the names whose
// value is known in one of its branches, if that branch has no wildcard.
func withRestricted(outer namemap.Map[bool], path []syntax.Node) namemap.Map[bool] {
	item, ok := above(path, 0).(*syntax.CaseItem)
	if !ok {
		return outer
	}
	clause, ok := above(path, 1).(*syntax.CaseClause)
	if !ok {
		return outer
	}
	subject, ok := parser.SolePart(clause.Word).(*syntax.ParamExp)
	if !ok || subject.Param == nil || slices.ContainsFunc(item.Patterns, func(w *syntax.Word) bool {
		lit, ok := parser.Literal(w)
		return !ok || strings.ContainsAny(lit, "*?[")
	}) {
		return outer
	}
	return outer.Set(subject.Param.Value, true)
}

func (sc *script) restrictedByCase(name string) bool {
	restricted, _ := sc.restricted.along(sc.stack, withRestricted).Get(name)
	return restricted
}

func checkInjectedArithmetic(p *pass, n syntax.Node) {
	if !p.active(codeArithmeticInjection) || !p.tree.Features().SubscriptsRunCode {
		return
	}
	scope := p.tree.ScopeAt(parser.Offset(n.Pos()))
	t := p.untrusted()
	if test, ok := n.(*syntax.BinaryTest); ok {
		if !arithmeticTestOperators[test.Op] {
			return
		}
		for _, operand := range []syntax.TestExpr{test.X, test.Y} {
			if w, ok := operand.(*syntax.Word); ok {
				name, read := parser.ArithmeticName(w)
				p.checkArithmeticName(t, w, name, read, scope)
			}
		}
	}
	var stack []syntax.Node
	parser.Walk(n, func(child syntax.Node) bool {
		if child == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if producesOutput(child) {
			return false
		}
		switch child := child.(type) {
		case *syntax.ParamExp:
			if child.Param != nil && !child.Length && !isAlternativeExpansion(child) && !t.validatedBefore(child.Param.Value, parser.Offset(child.Pos()), scope) {
				if src, tainted := t.param(child.Param.Value, scope); tainted {
					p.reportArithmeticInjection(child, src)
				}
			}
		case *syntax.Word:
			if len(stack) > 0 {
				name, read := parser.ArithmeticRead(stack[len(stack)-1], child)
				p.checkArithmeticName(t, child, name, read, scope)
			}
		}
		stack = append(stack, child)
		return true
	})
}

func (p *pass) checkArithmeticName(t *untrustedValues, w *syntax.Word, name string, read bool, scope parser.ScopeID) {
	if !read || t.validatedBefore(name, parser.Offset(w.Pos()), scope) {
		return
	}
	if src, tainted := t.param(name, scope); tainted {
		p.reportArithmeticNameInjection(w, name, src)
	}
}

var arithmeticTestOperators = map[syntax.BinTestOperator]bool{
	syntax.TsEql: true, syntax.TsNeq: true, syntax.TsLss: true, syntax.TsLeq: true, syntax.TsGtr: true, syntax.TsGeq: true,
}

func (sc *script) arithmeticRisk() string {
	return " is evaluated as an arithmetic expression, and " + sc.dialect.String() + " runs any command substitution inside an array subscript such as a[$(cmd)]; check that it is a plain number first."
}

func (p *pass) reportArithmeticInjection(pe *syntax.ParamExp, src untrustedSource) {
	if span, ok := p.span(pe); ok {
		p.report(codeArithmeticInjection, span, p.spanText(span)+" comes from "+src.String()+" and"+p.arithmeticRisk())
	}
}

func (p *pass) reportArithmeticNameInjection(w *syntax.Word, name string, src untrustedSource) {
	if span, ok := p.span(w); ok {
		p.report(codeArithmeticInjection, span, "The value of "+name+" comes from "+src.String()+" and"+p.arithmeticRisk())
	}
}
