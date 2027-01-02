package makefile

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/document/projection"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/semantic"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const maxDetail = 80

var Checks = model.Checks{Of: rules, Missing: hostcheck.CodeMakeMissingInclude, NotPhony: hostcheck.CodeMakeNotPhony}

func rules(kind model.Kind) model.Rules {
	switch kind {
	case model.KindVariable:
		return model.Rules{Unknown: hostcheck.CodeMakeUndefinedVariable, Circular: hostcheck.CodeMakeRecursiveVariable, Expanded: model.OnUse, Unused: hostcheck.CodeMakeUnusedVariable}
	case model.KindFunction:
		return model.Rules{Unknown: hostcheck.CodeMakeUnknownFunction, UnknownWhen: model.Regardless, Arity: hostcheck.CodeMakeFunctionArguments}
	case model.KindTarget:
		return model.Rules{Unknown: hostcheck.CodeMakePhonyWithoutRule}
	case model.KindRecipe, model.KindAlias, model.KindParameter, model.KindModule, model.KindSetting, model.KindAttribute, model.KindKeyword, model.KindStage:
		return model.Rules{}
	}
	panic(fmt.Sprintf("makefile: kind %s has no rules", kind))
}

type Analysis struct {
	File      *File
	Map       *projection.Map
	Detection dialect.Detection
	Index     *model.Index
}

func Analyze(text string) Analysis {
	f := Parse(text)
	m, detection, shells := project(f)
	return Analysis{File: f, Map: m, Detection: detection, Index: f.Index(shells)}
}

type indexer struct {
	f            *File
	source       string
	covers       func(at int) bool
	owners       map[*Assignment]int
	ix           *model.Index
	scopes       map[string]model.Scope
	lastScope    model.Scope
	exports      exportState
	dynamic      bool
	arguments    []int
	called       map[string]bool
	bound        map[string]int
	redefined    []string
	overridden   map[*Rule]bool
	usedPatterns map[*Rule]bool
	evaluator    *reader
	ruled        func() model.TargetNames
}

type exportState struct {
	all   bool
	marks map[string]bool
}

type exportMark struct {
	at   int
	name string
	on   bool
}

func (f *File) exportState() exportState {
	var order []exportMark
	for _, a := range f.Assignments {
		if k := slices.IndexFunc(a.Modifiers, exports); k >= 0 && len(a.Targets) == 0 {
			order = append(order, exportMark{at: a.Span.Start, name: a.Name.Text, on: a.Modifiers[k].Text == exportWord})
		}
	}
	for _, d := range f.Directives {
		if !exports(d.Keyword) {
			continue
		}
		for _, n := range d.Names {
			order = append(order, exportMark{at: d.Span.Start, name: n.Text, on: d.Keyword.Text == exportWord})
		}
	}
	slices.SortStableFunc(order, func(a, b exportMark) int { return cmp.Compare(a.at, b.at) })
	marks := make(map[string]bool, len(order))
	for _, m := range order {
		marks[m.name] = m.on
	}
	return exportState{all: f.ExportAll, marks: marks}
}

func (x exportState) covers(a *Assignment) bool {
	if len(a.Targets) > 0 && slices.ContainsFunc(a.Modifiers, func(w Word) bool { return w.Text == exportWord }) {
		return true
	}
	if on, marked := x.marks[a.Name.Text]; marked {
		return on
	}
	return x.all
}

func (f *File) exported() []string {
	state := f.exportState()
	names := make([]string, 0, len(state.marks))
	for name, on := range state.marks {
		if on && shellName(name) {
			names = append(names, name)
		}
	}
	for _, a := range f.Assignments {
		if state.covers(a) && shellName(a.Name.Text) {
			names = append(names, a.Name.Text)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func shellName(name string) bool {
	if name == "" || name[0] != char.Underscore && !char.Letter(name[0]) {
		return false
	}
	return strings.Trim(name, "_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") == ""
}

func detail(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "\\\n", " ")), " ")
	if len(s) > maxDetail {
		return s[:maxDetail-1] + "…"
	}
	return s
}

func (f *File) Index(shells map[*Rule]bool) *model.Index {
	ix := &model.Index{Broken: slices.ContainsFunc(f.Errors, func(e Error) bool {
		return e.Kind != ErrUnterminated && e.Kind != ErrDeferredUnterminated && e.Kind != ErrPatternUnterminated && e.Kind != ErrPatternMismatch
	})}
	ix.Exports = f.exported()
	ix.Arms = model.NewArms(f.alternatives())
	ix.Conditional = f.conditional()
	ix.Removed = f.removed()
	ix.Inherits = map[model.Scope][]model.Scope{}
	ix.Members = map[model.Scope][]model.Scope{}
	ix.SharesValue = map[int]int{}
	replacements := f.replacements(ix.Arms)
	in := &indexer{evaluator: f.evaluator(), overridden: f.overridden(replacements), usedPatterns: f.usedPatterns(), f: f, source: f.Text, owners: map[*Assignment]int{}, ix: ix, scopes: map[string]model.Scope{}, exports: f.exportState(), called: map[string]bool{}, bound: map[string]int{}}
	in.ruled = sync.OnceValue(func() model.TargetNames { return model.NewTargetNames(in.ruleTargets()) })
	for _, a := range f.Assignments {
		in.assignment(a)
	}
	in.joined()
	for _, r := range f.Rules {
		in.rule(r, shells[r])
	}
	for _, inc := range f.Includes {
		in.include(inc)
	}
	for _, d := range f.Directives {
		in.directive(d)
	}
	for _, c := range f.Conditionals {
		in.conditional(c)
	}
	for _, e := range f.Expressions {
		in.walk(e, model.Global, model.NoSymbol, false)
	}
	for _, c := range f.Comments {
		in.token(c, semantic.TypeComment, 0)
	}
	in.commentFolds()
	if in.dynamic {
		for i := range ix.Symbols {
			ix.Symbols[i].Unused = false
		}
	}
	in.dropCallArguments()
	ix.Findings = f.check(replacements, in.overridden)
	in.deferred()
	ix.Targets = in.targets()
	slices.SortFunc(ix.Tokens, func(a, b semantic.Token) int { return a.Span.Start - b.Span.Start })
	return ix
}

func (in *indexer) dropCallArguments() {
	drop := map[int]bool{}
	for _, i := range in.arguments {
		if r := in.ix.Refs[i]; r.Owner >= 0 && in.called[in.ix.Symbols[r.Owner].Name] {
			drop[i] = true
		}
	}
	refs := in.ix.Refs[:0]
	for i, r := range in.ix.Refs {
		if !drop[i] {
			refs = append(refs, r)
		}
	}
	in.ix.Refs = refs
}

func (in *indexer) deferred() {
	for _, e := range in.f.Errors {
		if e.Kind != ErrDeferredUnterminated {
			continue
		}
		holder := sort.Search(len(in.f.Assignments), func(i int) bool { return e.Span.End <= in.f.Assignments[i].Span.End })
		owner, known := in.owners[in.f.Assignments[holder]]
		if !known || owner < 0 {
			panic(fmt.Sprintf("makefile: no assignment holds the deferred reference at %d", e.Span.Start))
		}
		in.ix.Deferred = append(in.ix.Deferred, model.Deferred{Symbol: owner, Span: e.Span, Message: e.Message, Used: hostcheck.CodeMakeUnterminatedReference, Unused: hostcheck.CodeMakeDeferredUnterminatedReference, Fails: in.f.Assignments[holder].unterminatedDuring(e.Span.Start)})
	}
}

var standardTargets = []string{"check", "clean", "dist", "distclean", "install", "install-strip", "installcheck", "installdirs", "maintainer-clean", "mostlyclean", "uninstall"}

func (in *indexer) namesTarget(r *Rule) bool {
	return slices.ContainsFunc(r.Recipe, func(l RecipeLine) bool {
		found := false
		Walk(l.Expr, func(n Node) bool {
			name, ok := n.Name.Literal(in.f.Text)
			found = found || n.Kind == NodeReference && ok && (name == "@" || name == "@F")
			return !found
		})
		return found
	})
}

func (in *indexer) unescaped(arg Expr) (*File, []int, bool) {
	text, ok := arg.Literal(in.source)
	if !ok {
		return nil, nil, false
	}
	var sb strings.Builder
	at := make([]int, 0, len(text)+1)
	for i := 0; i < len(text); i++ {
		at = append(at, arg.Span.Start+i)
		sb.WriteByte(text[i])
		if text[i] == char.Dollar && i+1 < len(text) && text[i+1] == char.Dollar {
			i++
		}
	}
	at = append(at, arg.Span.Start+len(text))
	sub := Parse(sb.String())
	return sub, at, len(sub.Errors) == 0
}

func (in *indexer) redefines(arg Expr) []string {
	sub, _, ok := in.unescaped(arg)
	if !ok {
		in.ix.Opaque = true
		return nil
	}
	names := make([]string, 0, len(sub.Assignments))
	for _, a := range sub.Assignments {
		if len(a.Targets) == 0 && literal(a.Name) {
			names = append(names, a.Name.Text)
		}
	}
	return names
}

func (in *indexer) evaluated(arg Expr) {
	sub, at, ok := in.unescaped(arg)
	if !ok || len(sub.Includes) > 0 {
		in.ix.Opaque = true
		return
	}
	shift := func(s Span) Span { return Span{Start: at[s.Start], End: at[s.End]} }
	ix := sub.Index(nil)
	if ix.Opaque || slices.ContainsFunc(ix.Symbols, func(s model.Symbol) bool { return s.Scope != model.Global }) || slices.ContainsFunc(ix.Refs, func(r model.Ref) bool { return r.Scope != model.Global }) {
		in.ix.Opaque = true
		return
	}
	base := len(in.ix.Symbols)
	for _, sym := range ix.Symbols {
		sym.Span, sym.Selection, sym.Parent = shift(sym.Span), shift(sym.Selection), model.NoParent
		in.ix.Symbols = append(in.ix.Symbols, sym)
	}
	first := len(in.ix.Refs)
	for _, r := range ix.Refs {
		if r.Owner >= 0 {
			r.Owner += model.Narrow(base)
		}
		if r.Since != model.Never {
			r.Since = model.Narrow(at[r.Since])
		}
		in.ix.Refs = append(in.ix.Refs, r)
	}
	relocate(in.ix.Refs[first:], shift)
	for _, part := range ix.NameParts {
		in.ix.NameParts = append(in.ix.NameParts, shift(part))
	}
}

func relocate(refs []model.Ref, shift func(Span) Span) {
	for i := range refs {
		refs[i].Span = shift(refs[i].Span)
		for j, a := range refs[i].ArgSpans() {
			refs[i].Call.ArgSpans[j] = shift(a)
		}
	}
}

func (in *indexer) covered(at int) bool { return in.covers == nil || in.covers(at) }

func (in *indexer) refer(r model.Ref) {
	if in.covered(r.Span.Start) {
		in.ix.Refs = append(in.ix.Refs, r)
	}
}

func (in *indexer) joined() {
	for _, a := range in.f.Assignments {
		if len(a.Readings) == 0 {
			continue
		}
		r := a.latest()
		if !r.joins() || r.Fragments[len(r.Fragments)-1].Assignment != a {
			continue
		}
		firstRef, firstToken := len(in.ix.Refs), len(in.ix.Tokens)
		in.source, in.covers = r.Text, r.expands
		in.walk(r.Value, model.Global, model.NoSymbol, true)
		in.source, in.covers, in.redefined = in.f.Text, nil, nil
		refs := in.ix.Refs[firstRef:]
		for i := range refs {
			at := refs[i].Span.Start
			holder := r.fragment(at).Assignment
			refs[i].Owner, refs[i].Since = model.Narrow(in.owners[holder]), model.Narrow(holder.expandedSince(r.source(at)))
		}
		relocate(refs, r.sourceSpan)
		for i := firstToken; i < len(in.ix.Tokens); i++ {
			in.ix.Tokens[i].Span = r.sourceSpan(in.ix.Tokens[i].Span)
		}
	}
}

func searchDirs(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == char.Colon || r == char.Space || r == char.Tab })
}

func (in *indexer) ruleTargets() []string {
	var out []string
	for _, r := range in.f.Rules {
		for _, t := range writtenFiles(r.Targets) {
			if t.literal() {
				out = append(out, fileName(t.name))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (in *indexer) targets() map[string]model.TargetScope {
	out := make(map[string]model.TargetScope, len(in.scopes))
	for name, scope := range in.scopes {
		out[name] = model.TargetScope{Scope: scope}
	}
	if slices.ContainsFunc(in.f.Assignments, func(a *Assignment) bool { return len(a.Targets) > 0 }) {
		for _, name := range in.ruleTargets() {
			if scope, known := in.scopes[name]; known {
				out[name] = model.TargetScope{Scope: scope, Ruled: true}
			}
		}
	}
	return out
}

func (in *indexer) text(s Span) string { return in.source[s.Start:s.End] }

func (in *indexer) token(span Span, t semantic.Type, mods semantic.Modifier) {
	if span.End > span.Start && in.covered(span.Start) {
		in.ix.Tokens = append(in.ix.Tokens, semantic.Token{Span: span, Type: t, Modifiers: mods})
	}
}

func (in *indexer) scope(target string) model.Scope {
	if s, ok := in.scopes[target]; ok {
		return s
	}
	s := in.freshScope()
	in.scopes[target] = s
	return s
}

func (in *indexer) freshScope() model.Scope {
	in.lastScope++
	return in.lastScope
}

func (in *indexer) eachOf(scopes []model.Scope) model.Scope {
	switch len(scopes) {
	case 0:
		return model.Global
	case 1:
		return scopes[0]
	}
	s := in.freshScope()
	in.ix.Members[s] = scopes
	return s
}

func (in *indexer) symbol(s model.Symbol) int {
	in.ix.Symbols = append(in.ix.Symbols, s)
	return len(in.ix.Symbols) - 1
}

func readByMake(name string) bool {
	_, builtin := Builtins.Lookup(model.KindVariable, name)
	return builtin && !automatic(name) || strings.HasSuffix(name, "FLAGS") || strings.HasPrefix(name, ".")
}

func automatic(name string) bool {
	return slices.ContainsFunc(automaticVariables, func(v model.Builtin) bool {
		return name == v.Name || name == v.Name+"D" || name == v.Name+"F"
	})
}

func (in *indexer) assignment(a *Assignment) {
	if a.Name.Expr.Dynamic() {
		in.ix.Opaque = true
	}
	for _, m := range a.Modifiers {
		in.token(m.Span, semantic.TypeKeyword, 0)
	}
	if a.Define {
		in.token(a.Keyword, semantic.TypeKeyword, 0)
		in.token(a.End, semantic.TypeKeyword, 0)
		in.ix.Folds = append(in.ix.Folds, model.Fold{Span: a.Span})
	}
	exported := in.exports.covers(a)
	header := in.text(Span{Start: a.Name.Span.Start, End: a.Value.Span.End})
	if a.Define {
		header = "define " + a.Name.Text + " " + a.Op
	}
	scopes := []model.Scope{model.Global}
	if len(a.Targets) > 0 {
		scopes = scopes[:0]
		for _, t := range writtenFiles(a.Targets) {
			scopes = append(scopes, in.scope(fileName(t.name)))
			if !t.symbolic && hasPercent(t.name) {
				for name := range in.ruled().Matching(t.name) {
					if name != t.name {
						scopes = append(scopes, in.scope(name))
					}
				}
			}
			in.walk(t.word.Expr, model.Global, model.NoSymbol, false)
			if t.literal() {
				in.targetRef(t, model.Ref{Owner: model.NoSymbol, Soft: true, Declares: true})
				in.token(t.word.Span, semantic.TypeFunction, 0)
			}
		}
	}
	owner := model.NoSymbol
	firstSymbol := len(in.ix.Symbols)
	for _, scope := range scopes {
		i := in.symbol(model.Symbol{
			Name: a.Name.Text, Kind: model.KindVariable, Span: a.Span, Selection: a.Name.Span, Scope: scope, Parent: model.NoParent,
			Detail: detail(header), Exported: exported, Unused: !exported && !readByMake(a.Name.Text) && scope == model.Global, Appends: a.Op == "+=", Binding: a.binding(), Arity: model.NoArity,
		})
		if owner == model.NoSymbol {
			owner = i
			continue
		}
		in.ix.SharesValue[i] = owner
	}
	if value, ok := a.Value.Literal(in.f.Text); ok && owner != model.NoSymbol && !a.Define && a.Op != "+=" && a.Op != "!=" {
		in.ix.Symbols[owner].Value, in.ix.Symbols[owner].Constant = strings.TrimSpace(value), true
	}
	if value, ok := a.Value.Literal(in.f.Text); ok && a.Name.Text == "VPATH" && len(a.Targets) == 0 {
		in.ix.Search = append(in.ix.Search, model.SearchPath{Dirs: searchDirs(value)})
	}
	in.token(a.Name.Span, semantic.TypeVariable, semantic.ModDeclaration)
	edge := a.Deferred
	in.walk(a.Name.Expr, model.Global, owner, false)
	if a.Op == "+=" && len(a.Targets) > 0 && owner != model.NoSymbol {
		in.ix.Refs = append(in.ix.Refs, model.Ref{Name: a.Name.Text, Kind: model.KindVariable, Span: a.Name.Span, Scope: model.Global, Args: model.NoArgs, Owner: model.Narrow(owner), Edge: true, Soft: true, Base: true})
	}
	first := len(in.ix.Refs)
	in.owners[a] = owner
	if a.Deferred {
		if r := a.latest(); r.joins() {
			in.covers = func(at int) bool { return !r.expands(r.offset(a, at)) }
		}
	}
	in.walk(a.Value, in.eachOf(scopes), owner, edge)
	in.covers = nil
	if a.Deferred {
		for i := first; i < len(in.ix.Refs); i++ {
			in.ix.Refs[i].Since = model.Narrow(a.expandedSince(in.ix.Refs[i].Span.Start))
		}
	}
	if !a.Deferred && len(a.Targets) > 0 {
		for i := first; i < len(in.ix.Refs); i++ {
			in.ix.Refs[i].Horizon = model.Narrow(max(a.Span.Start, 1))
		}
	}
	if a.Op == "?=" && (slices.Contains(predefined, a.Name.Text) || in.definedBefore(a)) {
		for i := first; i < len(in.ix.Refs); i++ {
			in.ix.Refs[i].Inert = true
		}
		for i := firstSymbol; i < len(in.ix.Symbols); i++ {
			in.ix.Symbols[i].Inert = true
		}
	}
	in.redefined = nil
}

var namingFunctions = []string{"call", "value", "origin", "flavor"}

func (in *indexer) walk(e Expr, scope model.Scope, owner int, edge bool) {
	for _, n := range e.Nodes {
		switch n.Kind {
		case NodeText:
		case NodeCall:
			in.call(n, scope, owner, edge)
		case NodeReference, NodeSubstitution:
			in.reference(n, scope, owner, edge)
			for _, a := range n.Args {
				in.walk(a, scope, owner, edge)
			}
		}
	}
}

func (in *indexer) nameSpan(e Expr, name string) Span {
	at := e.Span.Start + strings.Index(in.text(e.Span), name)
	return Span{Start: at, End: at + len(name)}
}

func (in *indexer) reference(n Node, scope model.Scope, owner int, edge bool) {
	raw, literal := n.Name.Literal(in.source)
	name := strings.TrimSpace(raw)
	in.dynamic = in.dynamic || (n.Unbalanced || !literal) && in.covered(n.Span.Start)
	switch {
	case n.Unbalanced && n.Kind == NodeReference:
	case !literal:
		in.walk(n.Name, scope, owner, edge)
	case name == "" || in.bound[name] > 0:
	case name != raw && !strings.ContainsAny(name, " \t"):
		in.refer(model.Ref{Name: raw, Kind: model.KindVariable, Span: in.nameSpan(n.Name, name), Scope: scope, Args: model.NoArgs, Owner: model.Narrow(owner)})
	case strings.ContainsAny(name, " \t"):
		word := firstWord(name)
		in.refer(model.Ref{Name: word, Kind: model.KindFunction, Span: in.nameSpan(n.Name, word), Scope: scope, Args: model.NoArgs, Owner: model.Narrow(owner)})
	default:
		span := in.nameSpan(n.Name, name)
		edge := edge && !slices.Contains(in.redefined, name)
		if edge && strings.Trim(name, "0123456789") == "" && in.covered(span.Start) {
			in.arguments = append(in.arguments, len(in.ix.Refs))
		}
		in.refer(model.Ref{Name: name, Kind: model.KindVariable, Span: span, Scope: scope, Args: model.NoArgs, Owner: model.Narrow(owner), Edge: edge})
		mods := semantic.Modifier(0)
		if _, builtin := Builtins.Lookup(model.KindVariable, name); builtin {
			mods = semantic.ModDefaultLibrary
		}
		in.token(span, semantic.TypeVariable, mods)
	}
}

func (in *indexer) call(n Node, scope model.Scope, owner int, edge bool) {
	name, _ := n.Name.Literal(in.source)
	call := model.Ref{Name: name, Kind: model.KindFunction, Span: n.Name.Span, Scope: scope, Args: model.Narrow(len(n.Args)), Owner: model.Narrow(owner), Edge: edge}
	for _, a := range n.Args {
		call.AddArg(a.Span)
	}
	in.refer(call)
	in.token(n.Name.Span, semantic.TypeFunction, semantic.ModDefaultLibrary)
	if name == "eval" && len(n.Args) == 1 {
		if edge {
			defer func() { in.redefined = append(in.redefined, in.redefines(n.Args[0])...) }()
		} else {
			in.evaluated(n.Args[0])
		}
	}
	args := n.Args
	switch {
	case slices.Contains(namingFunctions, name):
		if variable, ok := args[0].Literal(in.source); ok && strings.TrimSpace(variable) != "" {
			variable = strings.TrimSpace(variable)
			if name == "call" {
				in.called[variable] = true
			}
			span := in.nameSpan(args[0], variable)
			in.refer(model.Ref{Name: variable, Kind: model.KindVariable, Span: span, Scope: scope, Args: model.NoArgs, Owner: model.Narrow(owner), Edge: edge})
			in.token(span, semantic.TypeVariable, 0)
			args = args[1:]
		}
	case (name == "foreach" || name == "let") && len(args) >= 3:
		names, _ := args[0].Literal(in.source)
		for _, a := range args[0:1] {
			in.walk(a, scope, owner, edge)
		}
		in.walk(args[1], scope, owner, edge)
		bound := strings.Fields(names)
		for _, name := range bound {
			in.bound[name]++
		}
		for _, a := range args[2:] {
			in.walk(a, scope, owner, edge)
		}
		for _, name := range bound {
			in.bound[name]--
		}
		return
	}
	for _, a := range args {
		in.walk(a, scope, owner, edge)
	}
}

func literal(w Word) bool { return !w.Expr.Dynamic() && !hasPercent(w.Text) }

func (in *indexer) targetScopes(r *Rule) []model.Scope {
	named := in.evaluator.namedFiles(r.Targets)
	scopes := make([]model.Scope, 0, len(named))
	for _, n := range named {
		if _, special := specialTargets[n.name]; !special {
			scopes = append(scopes, in.scope(n.name))
		}
	}
	return scopes
}

func (in *indexer) inherit(r *Rule, parents []model.Scope) {
	for _, n := range slices.Concat(in.evaluator.namedFiles(r.Prereqs), in.evaluator.namedFiles(r.OrderOnly)) {
		child := in.scope(n.name)
		for _, parent := range parents {
			if !slices.Contains(in.ix.Inherits[child], parent) {
				in.ix.Inherits[child] = append(in.ix.Inherits[child], parent)
			}
		}
	}
}

func (in *indexer) namePart(t namedFile) {
	if t.partOfName() {
		in.ix.NameParts = append(in.ix.NameParts, t.word.Span)
	}
}

func (in *indexer) targetRef(t namedFile, r model.Ref) {
	in.namePart(t)
	r.Name, r.Kind, r.Span, r.Args = fileName(t.name), model.KindTarget, t.word.Span, model.NoArgs
	in.ix.Refs = append(in.ix.Refs, r)
}

func (in *indexer) rule(r *Rule, shell bool) {
	scopes := in.targetScopes(r)
	scope := in.eachOf(scopes)
	in.inherit(r, scopes)
	owner := model.NoSymbol
	phony, declaring := false, false
	header := detail(in.text(r.Header))
	for _, t := range writtenFiles(r.Targets) {
		in.walk(t.word.Expr, model.Global, model.NoSymbol, false)
		if !t.literal() {
			continue
		}
		if _, special := specialTargets[t.name]; special {
			phony, declaring = phony || t.name == phonyTarget, true
			in.targetRef(t, model.Ref{Owner: model.NoSymbol, Soft: true})
			in.token(t.word.Span, semantic.TypeKeyword, 0)
			continue
		}
		in.namePart(t)
		i := in.symbol(model.Symbol{Name: fileName(t.name), Kind: model.KindTarget, Span: r.Span, Selection: t.word.Span, Parent: model.NoParent, Detail: header, Arity: model.NoArity})
		in.token(t.word.Span, semantic.TypeFunction, semantic.ModDeclaration)
		if owner == model.NoSymbol {
			owner = i
		}
		in.ix.Runnables = append(in.ix.Runnables, model.Runnable{Name: t.name, Span: t.word.Span})
	}
	for _, w := range r.Patterns {
		in.walk(w.Expr, model.Global, owner, false)
	}
	for _, prereqs := range [][]Word{r.Prereqs, r.OrderOnly} {
		for _, t := range writtenFiles(prereqs) {
			in.walk(t.word.Expr, model.Global, owner, false)
			if !t.literal() {
				continue
			}
			if phony {
				in.ix.Phony = append(in.ix.Phony, fileName(t.name))
			}
			in.targetRef(t, model.Ref{Owner: model.Narrow(owner), Soft: !phony, Declares: declaring})
			in.token(t.word.Span, semantic.TypeFunction, 0)
		}
	}
	if len(r.Recipe) == 0 {
		return
	}
	if owner != model.NoSymbol && slices.Contains(standardTargets, in.ix.Symbols[owner].Name) && !in.namesTarget(r) {
		in.ix.Fileless = append(in.ix.Fileless, owner)
	}
	in.ix.Recipes = true
	body := Span{Start: r.Recipe[0].Span.Start, End: r.Recipe[len(r.Recipe)-1].Span.End}
	if shell {
		in.ix.Shells = append(in.ix.Shells, model.Shell{Span: body, Scope: scope})
	}
	if strings.Contains(in.text(r.Span), "\n") {
		in.ix.Folds = append(in.ix.Folds, model.Fold{Span: r.Span})
	}
	if r.MayBeUpToDate {
		owner = model.NoSymbol
	}
	for _, l := range r.Recipe {
		text := in.text(l.Span)
		flags := len(text) - len(strings.TrimLeft(text, recipeFlags))
		in.token(Span{Start: l.Span.Start, End: l.Span.Start + len(strings.TrimRight(text[:flags], " \t"))}, semantic.TypeOperator, 0)
		first := len(in.ix.Refs)
		in.walk(l.Expr, scope, owner, false)
		for j := first; j < len(in.ix.Refs); j++ {
			in.ix.Refs[j].Late = true
			in.ix.Refs[j].Edge = r.Pattern() && !in.usedPatterns[r] || r.MayBeUpToDate
			in.ix.Refs[j].Inert = in.overridden[r] || r.NoTargets
		}
	}
}

func (in *indexer) include(inc *Include) {
	in.token(inc.Keyword.Span, semantic.TypeKeyword, 0)
	for _, w := range inc.Files {
		in.walk(w.Expr, model.Global, model.NoSymbol, false)
		path, dynamic := in.expand(w.Expr)
		in.ix.Includes = append(in.ix.Includes, model.Include{Span: w.Span, Path: path, Candidates: []string{path}, Optional: inc.Kind == IncludeOptional, Dynamic: dynamic})
	}
}

func (in *indexer) expand(e Expr) (string, bool) {
	var sb strings.Builder
	for _, n := range e.Nodes {
		if n.Kind == NodeText {
			sb.WriteString(in.text(n.Span))
			continue
		}
		name, literal := n.Name.Literal(in.f.Text)
		if n.Kind != NodeReference || !literal {
			return in.text(e.Span), true
		}
		value, ok := in.literalValue(strings.TrimSpace(name))
		if !ok {
			return in.text(e.Span), true
		}
		sb.WriteString(value)
	}
	return sb.String(), false
}

func (in *indexer) literalValue(name string) (string, bool) {
	var found []string
	for _, a := range in.f.assigned[name] {
		if len(a.Targets) == 0 && !a.Define {
			found = append(found, strings.TrimSpace(in.text(a.Value.Span)))
			if a.Op == "+=" || a.Op == "!=" {
				return "", false
			}
		}
	}
	if len(found) != 1 || strings.ContainsAny(found[0], "$ \t") {
		return "", false
	}
	return found[0], true
}

func (in *indexer) directive(d *Directive) {
	in.token(d.Keyword.Span, semantic.TypeKeyword, 0)
	if args, ok := d.Args.Literal(in.f.Text); ok && d.Keyword.Text == "vpath" {
		if fields := strings.Fields(args); len(fields) > 1 {
			in.ix.Search = append(in.ix.Search, model.SearchPath{Pattern: fields[0], Dirs: searchDirs(strings.Join(fields[1:], " "))})
		}
	}
	if len(d.Names) == 0 {
		in.walk(d.Args, model.Global, model.NoSymbol, false)
		return
	}
	for _, n := range d.Names {
		if literal(n) {
			in.ix.Refs = append(in.ix.Refs, model.Ref{Name: n.Text, Kind: model.KindVariable, Span: n.Span, Args: model.NoArgs, Owner: model.NoSymbol, Soft: true, Declares: true})
			in.token(n.Span, semantic.TypeVariable, 0)
			continue
		}
		in.walk(n.Expr, model.Global, model.NoSymbol, false)
	}
}

func (a *Assignment) binding() model.Binding {
	var out model.Binding
	if a.Op == "?=" {
		out |= model.Yields
	}
	if slices.ContainsFunc(a.Modifiers, func(m Word) bool { return m.Text == overrideWord }) {
		out |= model.Overrides
	}
	if !a.Deferred {
		out |= model.Immediate
	}
	return out
}

func (in *indexer) definedBefore(a *Assignment) bool {
	return slices.ContainsFunc(in.f.assigned[a.Name.Text], func(prior *Assignment) bool {
		return prior.Span.Start < a.Span.Start && (len(prior.Targets) == 0 || len(a.Targets) > 0)
	}) || in.f.declares(a.Name.Text, 0, a.Span.Start)
}

func (in *indexer) conditional(c *Conditional) {
	for _, d := range slices.Concat([]Directive{c.Open}, c.Else) {
		in.token(d.Keyword.Span, semantic.TypeKeyword, 0)
		if len(d.Names) == 1 && literal(d.Names[0]) {
			n := d.Names[0]
			in.ix.Refs = append(in.ix.Refs, model.Ref{Name: n.Text, Kind: model.KindVariable, Span: n.Span, Args: model.NoArgs, Owner: model.NoSymbol, Soft: true})
			in.token(n.Span, semantic.TypeVariable, 0)
			continue
		}
		for _, n := range d.Names {
			in.walk(n.Expr, model.Global, model.NoSymbol, false)
		}
		in.walk(d.Args, model.Global, model.NoSymbol, false)
	}
	if c.End != nil {
		in.token(c.End.Keyword.Span, semantic.TypeKeyword, 0)
	}
	if strings.Contains(in.text(c.Span), "\n") {
		in.ix.Folds = append(in.ix.Folds, model.Fold{Span: c.Span})
	}
}

func (in *indexer) commentFolds() {
	comments := in.f.Comments
	for i := 0; i < len(comments); {
		j := i + 1
		for j < len(comments) && strings.TrimSpace(in.f.Text[comments[j-1].End:comments[j].Start]) == "" && strings.Count(in.f.Text[comments[j-1].End:comments[j].Start], "\n") == 1 {
			j++
		}
		if j-i > 1 {
			in.ix.Folds = append(in.ix.Folds, model.Fold{Span: Span{Start: comments[i].Start, End: comments[j-1].End}, Comment: true})
		}
		i = j
	}
}
