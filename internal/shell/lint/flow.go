package lint

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/namemap"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const (
	maxLoopRounds = 3
	batsStatus    = "status"
)

type space uint8

const (
	spaceEmpty space = 1 << iota
	spaceClean
	spaceDirty
	spaceEntry
)

func (s space) clean() bool { return s == spaceClean }

func (s space) normalize() space {
	entry := s & spaceEntry
	switch {
	case s&spaceDirty != 0:
		return spaceDirty | entry
	case s&spaceClean != 0:
		return spaceClean | entry
	}
	return s
}

func appendSpace(a, b space) space {
	switch {
	case a == 0:
		return b
	case b == 0:
		return a
	}
	var out space
	for _, x := range []space{spaceEmpty, spaceClean, spaceDirty, spaceEntry} {
		if a&x == 0 {
			continue
		}
		for _, y := range []space{spaceEmpty, spaceClean, spaceDirty, spaceEntry} {
			if b&y != 0 {
				out |= appendOne(x, y)
			}
		}
	}
	return out
}

func appendOne(a, b space) space {
	switch {
	case a == spaceEmpty:
		return b
	case b == spaceEmpty:
		return a
	case a == spaceClean && b == spaceClean:
		return spaceClean
	}
	return spaceDirty
}

type integerAttr uint8

const (
	integerYes integerAttr = 1 << iota
	integerNo
	integerEntry
)

type value struct {
	space        space
	integer      integerAttr
	holdsInteger integerAttr
	readonly     bool
}

func (v value) join(o value) value {
	space := (v.space | o.space).normalize()
	if v.space == 0 || o.space == 0 {
		space = 0
	}
	return value{space: space, integer: v.integer | o.integer, holdsInteger: v.holdsInteger | o.holdsInteger, readonly: v.readonly && o.readonly}
}

func (v value) substitute(entry value) value {
	out := value{space: v.space &^ spaceEntry, integer: v.integer &^ integerEntry, holdsInteger: v.holdsInteger &^ integerEntry, readonly: v.readonly || entry.readonly}
	if v.space&spaceEntry != 0 {
		out.space = (out.space | entry.space).normalize()
	}
	if v.integer&integerEntry != 0 {
		out.integer |= entry.integer
	}
	if v.holdsInteger&integerEntry != 0 {
		out.holdsInteger |= entry.holdsInteger
	}
	return out
}

func (v value) expands() space {
	switch {
	case v.integer == integerYes:
		return spaceClean
	case v.space == 0:
		return spaceDirty
	}
	return v.space
}

type funcRef struct {
	decl  *syntax.FuncDecl
	maybe bool
}

type subshellKind uint8

const (
	notSubshell subshellKind = iota
	subshellGroup
	subshellPipeline
	subshellSubstitution
	subshellBackticks
	subshellBackground
	subshellCoproc
	subshellBats
	subshellProcess
	subshellScript
)

func (k subshellKind) label() string {
	switch k {
	case subshellGroup:
		return "( ) group"
	case subshellPipeline:
		return "pipeline"
	case subshellSubstitution:
		return "command substitution"
	case subshellBackticks:
		return "backtick expansion"
	case subshellBackground:
		return "background job"
	case subshellCoproc:
		return "coprocess"
	case subshellBats:
		return "Bats test"
	case subshellProcess:
		return "process substitution"
	case subshellScript:
		return "separate shell"
	case notSubshell:
	}
	panic(fmt.Sprintf("lint: subshell kind %d has no label", k))
}

func (k subshellKind) implicit() bool {
	return k == subshellSubstitution || k == subshellBackticks || k == subshellPipeline
}

type lostWrite struct {
	site textspan.Span
	kind subshellKind
}

func (w lostWrite) later(o lostWrite) lostWrite {
	if o.site.Start > w.site.Start {
		return o
	}
	return w
}

type subshellWrite struct {
	name string
	site textspan.Span
}

const stateChunk = 16

type stateArena struct{ free []state }

type state struct {
	arena    *stateArena
	live     bool
	symbolic bool
	vars     namemap.Map[value]
	// readonly holds the variables which are readonly; what vars holds for them
	// does not say so.
	readonly namemap.Map[bool]
	funcs    namemap.Map[funcRef]
	status   statusSet
	pending  namemap.Map[callSet]
	lost     namemap.Map[lostWrite]
}

func newState(symbolic bool) *state {
	return &state{live: true, symbolic: symbolic}
}

func deadState(symbolic bool) *state {
	s := newState(symbolic)
	s.live = false
	return s
}

func (s *state) clone() *state {
	if s.arena == nil {
		s.arena = &stateArena{}
	}
	if len(s.arena.free) == 0 {
		s.arena.free = make([]state, stateChunk)
	}
	out := &s.arena.free[0]
	s.arena.free = s.arena.free[1:]
	*out = *s
	return out
}

func (s *state) get(name string) value {
	if v, ok := s.lookup(name); ok {
		return v
	}
	if s.symbolic {
		return value{space: spaceEntry, integer: integerEntry, holdsInteger: integerEntry}
	}
	return environment(name)
}

func (s *state) lookup(name string) (value, bool) {
	v, ok := s.vars.Get(name)
	if ok && !s.readonly.Empty() {
		_, v.readonly = s.readonly.Get(name)
	}
	return v, ok
}

func (s *state) set(name string, v value) {
	switch {
	case v.readonly:
		s.readonly = s.readonly.Set(name, true)
	case !s.readonly.Empty():
		s.readonly = s.readonly.Remove(name)
	}
	v.readonly = false
	s.vars = s.vars.Set(name, v)
}

func (s *state) remove(name string) {
	s.vars = s.vars.Remove(name)
	if !s.readonly.Empty() {
		s.readonly = s.readonly.Remove(name)
	}
}

func (s *state) lose(name string, w lostWrite) {
	if prev, ok := s.lost.Get(name); ok {
		w = prev.later(w)
	}
	s.lost = s.lost.Set(name, w)
}

func (s *state) forget(name string) { s.lost = s.lost.Remove(name) }

// join gives what holds after either of two states. Where most of what differs
// comes from a, as after a branch which may be left out, its result shares more
// with a, and the other way round for [joinLater].
func join(a, b *state) *state { return joinOnto(a, b, a) }

func joinLater(a, b *state) *state { return joinOnto(a, b, b) }

func joinOnto(a, b, shared *state) *state {
	switch {
	case !a.live:
		return b.clone()
	case !b.live:
		return a.clone()
	}
	out := a.clone()
	out.status = a.status.union(b.status)
	out.pending = unionPending(a.pending, b.pending)
	out.vars, out.readonly = shared.vars, shared.readonly
	a.vars.Diff(b.vars, func(name string) {
		out.set(name, a.get(name).join(b.get(name)))
	})
	a.readonly.Diff(b.readonly, func(name string) { out.readonly = out.readonly.Remove(name) })
	a.lost.Diff(b.lost, func(name string) {
		if w, ok := b.lost.Get(name); ok {
			out.lose(name, w)
		}
	})
	a.funcs.Diff(b.funcs, func(name string) {
		mine, inA := a.funcs.Get(name)
		theirs, inB := b.funcs.Get(name)
		switch {
		case !inB:
			out.funcs = out.funcs.Set(name, funcRef{decl: mine.decl, maybe: true})
		case !inA || mine.decl != theirs.decl:
			out.funcs = out.funcs.Set(name, funcRef{decl: theirs.decl, maybe: true})
		default:
			out.funcs = out.funcs.Set(name, funcRef{decl: theirs.decl, maybe: mine.maybe || theirs.maybe})
		}
	})
	return out
}

// joinAll joins halves rather than one state after another, so that a variable
// which one of many branches sets is compared a logarithmic number of times.
func joinAll(states []*state) *state {
	if len(states) == 1 {
		return states[0]
	}
	half := len(states) / 2
	return join(joinAll(states[:half]), joinAll(states[half:]))
}

func (s *state) equal(o *state) bool {
	if s.live != o.live || !slices.Equal(s.status, o.status) {
		return false
	}
	return samePending(s.pending, o.pending) && s.vars.Equal(o.vars) && s.readonly.Equal(o.readonly) &&
		s.funcs.Equal(o.funcs) && s.lost.Equal(o.lost)
}

func environment(name string) value {
	if spacelessVariables[name] {
		return value{space: spaceClean, integer: integerNo}
	}
	return value{integer: integerNo}
}

var spacelessVariables = setOf(
	"$", "?", "!", "#", "-",
	"BASHPID", "BASH_ARGC", "BASH_LINENO", "BASH_SUBSHELL", "EUID", "EPOCHREALTIME", "EPOCHSECONDS",
	"LINENO", "OPTIND", "PPID", "RANDOM", "READLINE_ARGUMENT", "READLINE_MARK", "READLINE_POINT",
	"SECONDS", "SHELLOPTS", "SHLVL", "SRANDOM", "UID", "COLUMNS", "HISTFILESIZE", "HISTSIZE", "LINES",
	"BASH_MONOSECONDS", "BASH_TRAPSIG",
)

func setOf(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

type flowResult struct {
	expansions map[*syntax.ParamExp]space
	unparsed   map[*syntax.Lit]space
	reached    map[*syntax.Stmt]bool
	called     map[*syntax.FuncDecl]bool
	lostReads  map[syntax.Node]lostWrite
	flowFacts
}

func (r *flowResult) expansion(pe *syntax.ParamExp) space {
	if r == nil {
		return spaceDirty
	}
	if s, ok := r.expansions[pe]; ok {
		return s
	}
	return spaceDirty
}

func (r *flowResult) unparsedExpansion(lit *syntax.Lit) space {
	if r == nil {
		return spaceDirty
	}
	if s, ok := r.unparsed[lit]; ok {
		return s
	}
	return spaceDirty
}

func (r *flowResult) lostRead(read syntax.Node) (lostWrite, bool) {
	if r == nil {
		return lostWrite{}, false
	}
	w, ok := r.lostReads[read]
	return w, ok
}

type loopFrame struct {
	breaks    *state
	continues *state
}

type funcFrame struct {
	locals  map[string]*value
	returns *state
}

type summary struct {
	exit *state
}

type interpreter struct {
	tree     *parser.Tree
	dialect  dialect.Dialect
	writes   nodeWrites
	imported map[string]value
	result   *flowResult
	record   bool
	loops    []*loopFrame
	// loopNesting counts the loops around the walk, those outside of a subshell
	// too, unlike loops.
	loopNesting int
	loopReads   *loopReads
	loopRuns    map[syntax.Node]loopRun
	frames      []*funcFrame
	summaries   map[*syntax.FuncDecl]*summary
	computing   map[*syntax.FuncDecl]bool
	globals     namemap.Map[value]
	staticFunc  map[string]*syntax.FuncDecl
	final       *state
	bats        bool
	walk        []syntax.Node
	deferred    []syntax.Node
	eval        evaluation
	visitor     func(syntax.Node) bool
	options     shelloptions.PerShell
	subshells   [][]subshellWrite

	trackStatus   bool
	trackCalls    bool
	trackReadonly bool
	readonlyEntry map[*syntax.FuncDecl]*readonlyEntry
	unreachable   bool
	definitions   map[*syntax.FuncDecl]bool
	subshellExits []namemap.Map[callSet]
	subshellDepth int
	sourceReturns *state
	// functionsExit says that a call was seen to a function which never returns.
	functionsExit bool
}

func analyzeFlow(tree *parser.Tree, imports []parser.Import, bats bool, sourced map[textspan.Span]shelloptions.Effect) *flowResult {
	in := &interpreter{
		bats:       bats,
		tree:       tree,
		dialect:    tree.Dialect,
		writes:     indexWrites(tree),
		imported:   importedGlobals(imports),
		result:     &flowResult{expansions: map[*syntax.ParamExp]space{}, unparsed: map[*syntax.Lit]space{}, reached: make(map[*syntax.Stmt]bool, tree.Statements), called: map[*syntax.FuncDecl]bool{}, lostReads: map[syntax.Node]lostWrite{}, flowFacts: newFlowFacts()},
		summaries:  map[*syntax.FuncDecl]*summary{},
		computing:  map[*syntax.FuncDecl]bool{},
		staticFunc: map[string]*syntax.FuncDecl{},
		options:    shelloptions.Scan(tree, sourced),

		readonlyEntry: map[*syntax.FuncDecl]*readonlyEntry{},
	}
	in.visitor = in.visit
	for _, fn := range tree.Functions {
		if _, seen := in.staticFunc[fn.Name]; !seen && fn.Decl != nil {
			in.staticFunc[fn.Name] = fn.Decl
		}
	}
	in.trackStatus = readsStatus(tree.Text())
	in.trackCalls = len(tree.Functions)+len(tree.ComputedFunctions) > 0
	in.trackReadonly = declaresReadonly(tree.Definitions) || slices.ContainsFunc(imports, func(imp parser.Import) bool { return declaresReadonly(imp.Tree.Definitions) })
	in.definitions = map[*syntax.FuncDecl]bool{}
	in.record = true
	in.sourceReturns = deadState(false)
	in.final = join(in.stmts(tree.File.Stmts, newState(false)), in.sourceReturns)
	if in.final.live {
		in.escape(in.final)
	}
	in.runFunctionBodies()
	return in.result
}

func (in *interpreter) runFunctionBodies() {
	done := make(map[*syntax.FuncDecl]bool, len(in.tree.Functions))
	for progress := true; progress; {
		progress = false
		for decl := range in.functionDecls() {
			if done[decl] || !in.invokable(decl) {
				continue
			}
			done[decl] = true
			progress = true
			in.runBody(decl, in.entryOf(decl))
		}
	}
	in.unreachable = true
	for decl := range in.functionDecls() {
		if done[decl] {
			continue
		}
		in.result.deadFunctions[decl] = !parser.ComputedName(decl)
		in.runBody(decl, in.entryOf(decl))
	}
	in.unreachable = false
}

func (in *interpreter) functionDecls() iter.Seq[*syntax.FuncDecl] {
	return func(yield func(*syntax.FuncDecl) bool) {
		for _, fn := range in.tree.Functions {
			if fn.Decl != nil && fn.Decl.Body != nil && !yield(fn.Decl) {
				return
			}
		}
		for _, decl := range in.tree.ComputedFunctions {
			if decl.Body != nil && !yield(decl) {
				return
			}
		}
	}
}

func (in *interpreter) invokable(decl *syntax.FuncDecl) bool {
	if in.result.called[decl] || in.definitions[decl] && parser.ComputedName(decl) {
		return true
	}
	if !in.final.live {
		return false
	}
	for _, name := range parser.FunctionNames(decl) {
		if ref, ok := in.final.funcs.Get(name); ok && (ref.decl == decl || (ref.maybe && in.definitions[decl])) {
			return true
		}
	}
	return false
}

func importedGlobals(imports []parser.Import) map[string]value {
	out := map[string]value{}
	for _, imp := range imports {
		for _, def := range imp.Tree.Definitions {
			if def.Local {
				continue
			}
			v := value{space: spaceDirty, integer: integerNo}
			if def.Value != nil {
				v = value{space: literalWordSpace(def.Value), integer: integerNo}
			}
			v.readonly = def.Attrs.Has(parser.AttrReadonly)
			if prev, ok := out[def.Name]; ok {
				v = prev.join(v)
			}
			out[def.Name] = v
		}
	}
	return out
}

func literalWordSpace(w *syntax.Word) space {
	lit, ok := parser.Literal(w)
	if !ok {
		return spaceDirty
	}
	return literalSpace(lit)
}

func literalSpace(s string) space {
	switch {
	case s == "":
		return spaceEmpty
	case strings.ContainsAny(s, " \t\n*?["):
		return spaceDirty
	}
	return spaceClean
}

func (in *interpreter) entryOf(decl *syntax.FuncDecl) *state {
	s := &state{live: true, vars: in.globals, funcs: in.final.funcs}
	if entry, seen := in.readonlyEntry[decl]; seen {
		s.readonly = entry.names()
	}
	return s
}

func declaresReadonly(defs []parser.Definition) bool {
	return slices.ContainsFunc(defs, func(def parser.Definition) bool { return def.Attrs.Has(parser.AttrReadonly) })
}

func (in *interpreter) assign(s *state, name string, v value) {
	if in.trackReadonly {
		v.readonly = v.readonly || s.get(name).readonly
	}
	s.set(name, v)
	s.forget(name)
	if s.symbolic {
		return
	}
	v.readonly = false
	if prev, ok := in.globals.Get(name); ok {
		v = prev.join(v)
	}
	in.globals = in.globals.Set(name, v)
}

func (in *interpreter) stmts(list []*syntax.Stmt, s *state) *state {
	for _, stmt := range list {
		s = in.stmt(stmt, s)
	}
	return s
}

func (in *interpreter) stmt(stmt *syntax.Stmt, s *state) *state {
	if !s.live {
		return s
	}
	if in.record && !s.symbolic && !in.unreachable {
		in.result.reached[stmt] = true
	}
	if stmt.Background || stmt.Coprocess {
		kind := subshellBackground
		if stmt.Coprocess {
			kind = subshellCoproc
		}
		in.subshell(kind, func(sub *state) *state { return in.command(stmt, sub) }, s)
		in.setStatus(s, stmt)
		return s
	}
	return in.command(stmt, s)
}

// subshell runs a part of the script whose variables do not come back. It starts
// with no pending calls, as those before it stay pending whatever it does.
func (in *interpreter) subshell(kind subshellKind, run func(*state) *state, s *state) *state {
	saved := in.loops
	in.loops = nil
	in.subshellDepth++
	if in.trackCalls {
		in.subshellExits = append(in.subshellExits, namemap.Map[callSet]{})
	}
	in.subshells = append(in.subshells, nil)
	inner := s.clone()
	inner.pending = namemap.Map[callSet]{}
	end := run(inner)
	in.loseWrites(kind, s)
	in.subshellDepth--
	in.loops = saved
	if in.trackCalls {
		exits := in.subshellExits[len(in.subshellExits)-1]
		in.subshellExits = in.subshellExits[:len(in.subshellExits)-1]
		if end.live {
			exits = unionPending(exits, end.pending)
		}
		s.pending = unionPending(s.pending, exits)
	}
	return end
}

func (in *interpreter) loseWrites(kind subshellKind, s *state) {
	top := len(in.subshells) - 1
	if kind != subshellProcess {
		for _, w := range in.subshells[top] {
			s.lose(w.name, lostWrite{site: w.site, kind: kind})
		}
	}
	in.subshells = in.subshells[:top]
}

func (in *interpreter) noteWrite(name string, site textspan.Span) {
	if top := len(in.subshells) - 1; top >= 0 && name != "IFS" && name != "_" {
		in.subshells[top] = append(in.subshells[top], subshellWrite{name: name, site: site})
	}
}

func writeSite(def *parser.Definition) textspan.Span {
	switch n := def.Node.(type) {
	case *syntax.BinaryArithm:
		return textspan.Span{Start: parser.Offset(n.OpPos), End: def.Span.End}
	case *syntax.UnaryArithm, *syntax.CallExpr:
		return def.NameSpan
	}
	return def.Span
}

func (in *interpreter) command(stmt *syntax.Stmt, s *state) *state {
	switch cmd := stmt.Cmd.(type) {
	case nil:
		s = in.evaluate(stmt, s)
		in.setStatus(s, stmt)
	case *syntax.CallExpr:
		s = in.call(stmt, cmd, s)
		in.setStatus(s, stmt)
	case *syntax.DeclClause:
		s = in.evaluate(stmt, s)
		in.setStatus(s, stmt)
	case *syntax.IfClause:
		s = in.ifClause(cmd, s)
		s = in.redirects(stmt, s)
	case *syntax.WhileClause:
		s = in.whileClause(cmd, s)
		s = in.redirects(stmt, s)
	case *syntax.ForClause:
		s = in.forClause(cmd, s)
		s = in.redirects(stmt, s)
	case *syntax.RepeatClause:
		s = in.repeatClause(cmd, s)
		s = in.redirects(stmt, s)
	case *syntax.TryClause:
		s = in.tryClause(cmd, s)
		s = in.redirects(stmt, s)
	case *syntax.NamespaceClause:
		s = in.stmts(cmd.Body.Stmts, s)
		s = in.redirects(stmt, s)
	case *syntax.CaseClause:
		s = in.caseClause(cmd, s)
		s = in.redirects(stmt, s)
	case *syntax.Block:
		s = in.stmts(cmd.Stmts, s)
		s = in.redirects(stmt, s)
	case *syntax.Subshell:
		kind := subshellGroup
		if in.tree.Synthetic(parser.Offset(cmd.Lparen)) {
			kind = subshellScript
		}
		if end := in.subshell(kind, func(sub *state) *state { return in.stmts(cmd.Stmts, sub) }, s); end.live {
			s.status = end.status
		}
		s = in.redirects(stmt, s)
	case *syntax.BinaryCmd:
		s = in.binary(cmd, s)
	case *syntax.FuncDecl:
		if cmd.Name == nil && len(cmd.Names) == 0 {
			s = in.anonymousFunction(stmt, cmd, s)
		} else {
			s = in.define(cmd, s)
		}
	case *syntax.TimeClause:
		if cmd.Stmt != nil {
			s = in.stmt(cmd.Stmt, s)
		}
	case *syntax.CoprocClause:
		in.subshell(subshellCoproc, func(sub *state) *state { return in.stmt(cmd.Stmt, sub) }, s)
		in.setStatus(s, stmt)
	case *syntax.TestDecl:
		s = in.testBody(cmd, s)
	default:
		s = in.evaluate(stmt, s)
		in.setStatus(s, stmt)
	}
	return s
}

func (in *interpreter) testBody(cmd *syntax.TestDecl, s *state) *state {
	saved := in.loops
	in.loops = nil
	in.subshells = append(in.subshells, nil)
	after := in.stmt(cmd.Body, s.clone())
	in.loops = saved
	if !after.live {
		after = s
	}
	in.loseWrites(subshellBats, after)
	return after
}

func (in *interpreter) redirects(stmt *syntax.Stmt, s *state) *state {
	for _, r := range stmt.Redirs {
		s = in.evaluate(r, s)
	}
	return s
}

type evaluation struct {
	s            *state
	base         int
	deferredBase int
}

func (in *interpreter) evaluate(node syntax.Node, s *state) *state {
	saved := in.eval
	in.eval = evaluation{s: s, base: len(in.walk), deferredBase: len(in.deferred)}
	in.tree.WalkExpanding(node, in.visitor)
	s = in.eval.s
	in.walk, in.deferred = in.walk[:in.eval.base], in.deferred[:in.eval.deferredBase]
	in.eval = saved
	return s
}

func (in *interpreter) visit(n syntax.Node) bool {
	e := &in.eval
	if n == nil {
		done := in.walk[len(in.walk)-1]
		in.walk = in.walk[:len(in.walk)-1]
		switch {
		case len(in.walk) > e.base && isDeclaration(in.walk[len(in.walk)-1]):
			in.deferred = append(in.deferred, done)
		case isDeclaration(done):
			for _, d := range in.deferred[e.deferredBase:] {
				in.applyWrites(d, e.s)
			}
			in.deferred = in.deferred[:e.deferredBase]
			in.applyWrites(done, e.s)
		default:
			in.applyWrites(done, e.s)
		}
		return true
	}
	switch n := n.(type) {
	case *syntax.CmdSubst:
		if n.TempFile || n.ReplyVar {
			e.s = in.stmts(n.Stmts, e.s)
			return false
		}
		kind := subshellSubstitution
		if n.Backquotes {
			kind = subshellBackticks
		}
		in.subshell(kind, func(sub *state) *state { return in.stmts(n.Stmts, sub) }, e.s)
		return false
	case *syntax.ProcSubst:
		in.subshell(subshellProcess, func(sub *state) *state { return in.stmts(n.Stmts, sub) }, e.s)
		return false
	case *syntax.Lit:
		in.recordUnparsedExpansion(n, e.s)
	case *syntax.ParamExp:
		in.recordExpansion(n, e.s)
		in.recordStatusRead(n, e.s)
		if n.Param != nil {
			in.recordRead(n.Param.Value, n, e.s)
		}
	case *syntax.Word:
		if len(in.walk) > e.base {
			if name, ok := parser.ArithmeticRead(in.walk[len(in.walk)-1], n); ok {
				in.recordRead(name, n, e.s)
			}
		}
	}
	in.walk = append(in.walk, n)
	return true
}

func isDeclaration(n syntax.Node) bool {
	_, ok := n.(*syntax.DeclClause)
	return ok
}

func (in *interpreter) recordExpansion(pe *syntax.ParamExp, s *state) {
	if !in.record || s.symbolic {
		return
	}
	got := in.readSpace(pe, s)
	if prev, ok := in.result.expansions[pe]; ok {
		got |= prev
	}
	in.result.expansions[pe] = got
	in.recordIntegerRead(pe, s)
	in.recordReadonlyRead(pe, s)
}

func (in *interpreter) recordUnparsedExpansion(lit *syntax.Lit, s *state) {
	if !in.record || s.symbolic {
		return
	}
	e, ok := unparsedExpansionOf(in.tree, lit)
	if !ok {
		return
	}
	in.result.unparsed[lit] |= in.variable(e.name, s)
}

func (in *interpreter) recordRead(name string, read syntax.Node, s *state) {
	if !in.record || s.symbolic {
		return
	}
	w, ok := s.lost.Get(name)
	if !ok {
		return
	}
	if prev, seen := in.result.lostReads[read]; seen {
		w = prev.later(w)
	}
	in.result.lostReads[read] = w
}

type nodeWrites struct {
	starts []uint64
	defs   map[syntax.Node][]*parser.Definition
}

func indexWrites(tree *parser.Tree) nodeWrites {
	w := nodeWrites{starts: make([]uint64, len(tree.Text())/64+1), defs: make(map[syntax.Node][]*parser.Definition, len(tree.Definitions))}
	for i := range tree.Definitions {
		def := &tree.Definitions[i]
		if def.Node == nil {
			continue
		}
		off := def.Node.Pos().Offset()
		w.starts[off/64] |= 1 << (off % 64)
		w.defs[def.Node] = append(w.defs[def.Node], def)
	}
	return w
}

func (w nodeWrites) of(n syntax.Node) []*parser.Definition {
	off := n.Pos().Offset()
	if w.starts[off/64]&(1<<(off%64)) == 0 {
		return nil
	}
	return w.defs[n]
}

func (in *interpreter) applyWrites(n syntax.Node, s *state) {
	for _, def := range in.writes.of(n) {
		in.write(def, s)
	}
}

func (in *interpreter) write(def *parser.Definition, s *state) {
	switch def.Kind {
	case parser.DefCommandEnv, parser.DefLoop:
		return
	case parser.DefDeclare:
		if hasValue(def.Node) {
			in.noteWrite(def.Name, writeSite(def))
		}
	default:
		in.noteWrite(def.Name, writeSite(def))
	}
	switch def.Kind {
	case parser.DefArithmetic, parser.DefDescriptor:
		if def.AssignsElement() {
			in.assignVar(def, s, value{space: spaceDirty, integer: s.get(def.Name).integer})
			return
		}
		in.assignVar(def, s, value{space: spaceClean, integer: s.get(def.Name).integer, holdsInteger: integerYes})
		return
	case parser.DefBuiltin:
		in.assignVar(def, s, value{space: builtinSpace(def), integer: s.get(def.Name).integer})
		return
	default:
	}
	prev := s.get(def.Name)
	v := value{space: prev.space, integer: prev.integer}
	switch node := def.Node.(type) {
	case *syntax.Assign:
		v.space = in.assignSpace(node, prev, s)
		v.holdsInteger = in.assignedInteger(node, prev, s)
	case *syntax.Word:
		v.space = in.declarationWordSpace(node, s)
	}
	if def.Kind == parser.DefDeclare {
		v.integer = declaredInteger(def, prev.integer)
		if def.Local && !hasValue(def.Node) {
			v.space = spaceEmpty
		}
	}
	in.assignVar(def, s, v)
}

func hasValue(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.Assign:
		return !n.Naked
	case *syntax.Word:
		lit, _ := parser.Literal(n)
		return strings.Contains(lit, "=")
	}
	return true
}

func declaredInteger(def *parser.Definition, prev integerAttr) integerAttr {
	switch {
	case def.Attrs.Has(parser.AttrInteger):
		return integerYes
	case def.Cleared.Has(parser.AttrInteger), def.Local:
		return integerNo
	}
	return prev
}

func builtinSpace(def *parser.Definition) space {
	if call, ok := def.Node.(*syntax.CallExpr); ok {
		switch name, _ := parser.CallName(call); name {
		case "getopts", "wait":
			return spaceClean
		}
	}
	return spaceDirty
}

func (in *interpreter) assignVar(def *parser.Definition, s *state, v value) {
	v.readonly = def.Attrs.Has(parser.AttrReadonly)
	if def.Local {
		in.declareLocal(def.Name, s)
		s.set(def.Name, v)
		s.forget(def.Name)
		return
	}
	in.assign(s, def.Name, v)
}

func (in *interpreter) declareLocal(name string, s *state) {
	if len(in.frames) == 0 {
		return
	}
	frame := in.frames[len(in.frames)-1]
	if _, seen := frame.locals[name]; seen {
		return
	}
	if prev, ok := s.lookup(name); ok {
		frame.locals[name] = &prev
		return
	}
	frame.locals[name] = nil
}

func (in *interpreter) assignSpace(a *syntax.Assign, prev value, s *state) space {
	var assigned space
	switch {
	case a.Array != nil || a.Index != nil:
		return spaceDirty
	case a.Naked:
		return prev.space
	case a.Value == nil:
		assigned = spaceEmpty
	default:
		assigned = in.wordSpace(a.Value, s)
	}
	if a.Append {
		return appendSpace(prev.expands(), assigned)
	}
	return assigned
}

func (in *interpreter) declarationWordSpace(w *syntax.Word, s *state) space {
	for i, part := range w.Parts {
		lit, ok := part.(*syntax.Lit)
		if !ok {
			continue
		}
		_, after, found := strings.Cut(lit.Value, "=")
		if !found {
			continue
		}
		rest := &syntax.Word{Parts: append([]syntax.WordPart{&syntax.Lit{Value: after}}, w.Parts[i+1:]...)}
		return in.wordSpace(rest, s)
	}
	return spaceEmpty
}

func (in *interpreter) wordSpace(w *syntax.Word, s *state) space {
	var out space
	for _, part := range w.Parts {
		out = appendSpace(out, in.partSpace(part, s))
	}
	if out == 0 {
		return spaceEmpty
	}
	return out
}

func (in *interpreter) partSpace(part syntax.WordPart, s *state) space {
	switch p := part.(type) {
	case *syntax.Lit:
		if in.tree.Unexpandable(p) {
			return spaceDirty
		}
		return literalSpace(p.Value)
	case *syntax.SglQuoted:
		return literalSpace(p.Value)
	case *syntax.DblQuoted:
		var out space
		for _, inner := range p.Parts {
			out = appendSpace(out, in.partSpace(inner, s))
		}
		if out == 0 {
			return spaceEmpty
		}
		return out
	case *syntax.ParamExp:
		if in.tree.StandIn(parser.Offset(p.Pos())) {
			return spaceDirty
		}
		return in.expansionSpace(p, s)
	case *syntax.ArithmExp:
		return spaceClean
	case *syntax.ProcSubst:
		return spaceClean
	}
	return spaceDirty
}

func (in *interpreter) readSpace(pe *syntax.ParamExp, s *state) space {
	if pe.Param == nil {
		return spaceDirty
	}
	return in.variable(pe.Param.Value, s)
}

func (in *interpreter) expansionSpace(pe *syntax.ParamExp, s *state) space {
	switch {
	case pe.Length:
		return spaceClean
	case pe.Excl, pe.Names != 0, pe.Param == nil:
		return spaceDirty
	}
	if pe.Index != nil || pe.Repl != nil || pe.Slice != nil || len(pe.Modifiers()) > 0 {
		return spaceDirty
	}
	base := in.variable(pe.Param.Value, s)
	if pe.Exp == nil {
		return base
	}
	alternative := spaceEmpty
	if pe.Exp.Word != nil {
		alternative = in.wordSpace(pe.Exp.Word, s)
	}
	switch pe.Exp.Op {
	case syntax.DefaultUnset, syntax.DefaultUnsetOrNull, syntax.AssignUnset, syntax.AssignUnsetOrNull:
		return (base | alternative).normalize()
	case syntax.AlternateUnset, syntax.AlternateUnsetOrNull, syntax.AssignAlways:
		return alternative
	case syntax.ErrorUnset, syntax.ErrorUnsetOrNull:
		return base
	}
	return spaceDirty
}

func (in *interpreter) variable(name string, s *state) space {
	kind, _ := parser.ParamKindOf(name)
	switch {
	case kind == parser.ParamZero || kind == parser.ParamPositional || kind == parser.ParamAll:
		return spaceDirty
	case in.bats && name == batsStatus:
		return spaceClean
	}
	return s.get(name).expands()
}

func (in *interpreter) call(stmt *syntax.Stmt, call *syntax.CallExpr, s *state) *state {
	s = in.evaluate(stmt, s)
	name, ok := parser.CallName(call)
	if !ok {
		return s
	}
	in.callBeforeDefinition(call, name, s)
	if parser.IsSourceName(name) {
		for _, imported := range slices.Sorted(maps.Keys(in.imported)) {
			in.assign(s, imported, in.imported[imported])
		}
	}
	switch name {
	case "exit":
		in.escape(s)
		return deadState(s.symbolic)
	case "return":
		switch {
		case len(in.frames) > 0:
			frame := in.frames[len(in.frames)-1]
			frame.returns = join(frame.returns, s)
		case in.subshellDepth > 0:
			in.escape(s)
		default:
			in.sourceReturns = join(in.sourceReturns, s)
		}
		return deadState(s.symbolic)
	case "break", "continue":
		return in.jump(name, call, s)
	case "unset":
		for _, arg := range call.Args[1:] {
			if v, ok := parser.Literal(arg); ok && !strings.HasPrefix(v, "-") {
				in.assign(s, v, value{space: spaceEmpty, integer: integerNo})
			}
		}
	case "trap":
		in.trapped(call.Args[1:], s)
	}
	return in.invoke(name, s)
}

func (in *interpreter) trapped(args []*syntax.Word, s *state) {
	if len(args) > 0 && parser.LiteralIs(args[0], "--") {
		args = args[1:]
	}
	if len(args) < 2 {
		return
	}
	handler, ok := parser.Literal(args[0])
	if !ok {
		return
	}
	for _, c := range parser.Parse(handler, in.dialect).Commands {
		if ref, ok := s.funcs.Get(c.Name); ok {
			in.result.called[ref.decl] = true
			continue
		}
		if decl, ok := in.staticFunc[c.Name]; ok {
			in.result.called[decl] = true
		}
	}
}

func (in *interpreter) jump(name string, call *syntax.CallExpr, s *state) *state {
	if len(in.loops) == 0 {
		return deadState(s.symbolic)
	}
	depth := 1
	if len(call.Args) > 1 {
		if lit, ok := parser.Literal(call.Args[1]); ok && len(lit) == 1 && char.NonZeroDigit(lit[0]) {
			depth = int(lit[0] - char.DigitZero)
		}
	}
	frame := in.loops[max(len(in.loops)-depth, 0)]
	if name == "break" {
		frame.breaks = join(frame.breaks, s)
	} else {
		frame.continues = join(frame.continues, s)
	}
	return s
}

func (in *interpreter) invoke(name string, s *state) *state {
	ref, ok := s.funcs.Get(name)
	if !ok {
		decl, static := in.staticFunc[name]
		if !static {
			return s
		}
		ref = funcRef{decl: decl, maybe: s.symbolic}
	}
	if ok || s.symbolic {
		in.result.called[ref.decl] = true
	}
	in.noteReadonlyEntry(ref.decl, s, true)
	after := in.apply(in.summary(ref.decl), s)
	if ref.maybe {
		return join(after, s)
	}
	return after
}

func (in *interpreter) apply(sum *summary, s *state) *state {
	if !sum.exit.live {
		in.escape(s)
		return deadState(s.symbolic)
	}
	out := s.clone()
	sum.exit.vars.Each(func(name string, v value) {
		_, v.readonly = sum.exit.readonly.Get(name)
		in.assign(out, name, v.substitute(s.get(name)))
	})
	sum.exit.funcs.Each(func(name string, ref funcRef) { out.funcs = out.funcs.Set(name, ref) })
	sum.exit.lost.Each(func(name string, w lostWrite) { out.lost = out.lost.Set(name, w) })
	return out
}

func (in *interpreter) summary(decl *syntax.FuncDecl) *summary {
	if sum, ok := in.summaries[decl]; ok {
		return sum
	}
	if in.computing[decl] || decl.Body == nil {
		return &summary{exit: newState(true)}
	}
	in.computing[decl] = true
	saved := in.record
	in.record = false
	exit := in.runBody(decl, newState(true))
	in.record = saved
	delete(in.computing, decl)
	in.functionsExit = in.functionsExit || !exit.live
	sum := &summary{exit: exit}
	in.summaries[decl] = sum
	return sum
}

func (in *interpreter) runBody(decl *syntax.FuncDecl, entry *state) *state {
	frame := &funcFrame{locals: map[string]*value{}, returns: deadState(entry.symbolic)}
	in.frames = append(in.frames, frame)
	savedLoops, savedSubshells := in.loops, in.subshells
	in.loops, in.subshells = nil, nil
	exit := in.stmt(decl.Body, entry)
	in.loops, in.subshells = savedLoops, savedSubshells
	in.frames = in.frames[:len(in.frames)-1]
	exit = join(exit, frame.returns)
	if !exit.live {
		return exit
	}
	for name, prev := range frame.locals {
		exit.forget(name)
		if prev == nil {
			exit.remove(name)
			continue
		}
		exit.set(name, *prev)
	}
	return exit
}

func (in *interpreter) define(decl *syntax.FuncDecl, s *state) *state {
	for _, name := range decl.Names {
		s = in.evaluate(name, s)
	}
	for _, name := range parser.FunctionNames(decl) {
		s.funcs = s.funcs.Set(name, funcRef{decl: decl})
		s.pending = s.pending.Remove(name)
	}
	if in.record && !s.symbolic && !in.unreachable {
		in.definitions[decl] = true
	}
	in.noteReadonlyEntry(decl, s, false)
	return s
}

func (in *interpreter) anonymousFunction(stmt *syntax.Stmt, decl *syntax.FuncDecl, s *state) *state {
	for _, arg := range decl.Args {
		s = in.evaluate(arg, s)
	}
	s = in.runBody(decl, s)
	return in.redirects(stmt, s)
}

func (in *interpreter) binary(cmd *syntax.BinaryCmd, s *state) *state {
	switch cmd.Op {
	case syntax.AndStmt, syntax.OrStmt:
		in.markConditional(cmd.X, cmd.Y.Pos(), cmd.Y.End())
		left := in.stmt(cmd.X, s)
		right := in.stmt(cmd.Y, left.clone())
		return joinLater(left, right)
	}
	in.subshell(subshellPipeline, func(sub *state) *state { return in.stmt(cmd.X, sub) }, s)
	if runsLastPipeInShell(in.tree.Shell, in.options.At(parser.Offset(cmd.Pos()))) {
		return in.stmt(cmd.Y, s)
	}
	if end := in.subshell(subshellPipeline, func(sub *state) *state { return in.stmt(cmd.Y, sub) }, s); end.live {
		s.status = end.status
	}
	return s
}

func (in *interpreter) ifClause(cmd *syntax.IfClause, s *state) *state {
	var exits []*state
	for {
		in.markConditionList(cmd.Cond, cmd.End())
		cond := in.stmts(cmd.Cond, s)
		exits = append(exits, in.stmts(cmd.Then, cond.clone()))
		switch {
		case cmd.Else == nil:
			return joinAll(append(exits, cond))
		case len(cmd.Else.Cond) == 0:
			return joinAll(append(exits, in.stmts(cmd.Else.Then, cond.clone())))
		}
		cmd, s = cmd.Else, cond.clone()
	}
}

// loopSteps are the parts of a loop: test, if what it does counts, runs before
// each round and last, and body after a test which holds.
type loopSteps struct {
	test func(head *state) *state
	body func(head *state) *state
}

// maxReworkedNesting is how deep loops nest before it pays to ask whether another
// round may bring out anything new, rather than to work it out.
const maxReworkedNesting = 2

func (in *interpreter) loop(node syntax.Node, s *state, steps loopSteps) *state {
	in.loopNesting++
	defer func() { in.loopNesting-- }()
	if in.loopNesting <= maxReworkedNesting {
		return in.loopRounds(s, steps, func(_, _ *state) bool { return false })
	}
	if exit, known := in.recall(node, s); known {
		return exit
	}
	before := in.subshellWrites()
	exit := in.loopRounds(s.clone(), steps, func(head, next *state) bool { return in.settles(node, head, next) })
	in.remember(node, s, exit, before)
	return exit
}

func (in *interpreter) loopRounds(s *state, steps loopSteps, settles func(head, next *state) bool) *state {
	frame := &loopFrame{breaks: deadState(s.symbolic), continues: deadState(s.symbolic)}
	in.loops = append(in.loops, frame)
	head := s
	var exit *state
	for range maxLoopRounds {
		tested := head
		if steps.test != nil {
			tested = steps.test(head.clone())
		}
		next := joinLater(head, join(steps.body(tested.clone()), frame.continues))
		if next.equal(head) {
			exit = tested
			break
		}
		settled := settles(head, next)
		head = next
		if settled {
			break
		}
	}
	switch {
	case exit != nil:
	case steps.test == nil:
		exit = head
	default:
		exit = steps.test(head.clone())
	}
	in.loops = in.loops[:len(in.loops)-1]
	return join(exit, frame.breaks)
}

func (in *interpreter) whileClause(cmd *syntax.WhileClause, s *state) *state {
	in.markConditionList(cmd.Cond, cmd.End())
	return in.loop(cmd, s, loopSteps{
		test: func(head *state) *state { return in.stmts(cmd.Cond, head) },
		body: func(head *state) *state { return in.stmts(cmd.Do, head) },
	})
}

func (in *interpreter) forClause(cmd *syntax.ForClause, s *state) *state {
	switch loop := cmd.Loop.(type) {
	case *syntax.WordIter:
		items := spaceDirty
		var holdsInteger integerAttr
		if parser.ListsWords(loop) {
			items = 0
			for _, w := range loop.Items {
				s = in.evaluate(w, s)
				items |= literalWordSpace(w)
				if holdsNumber(w, s) {
					holdsInteger = integerYes
				}
			}
		}
		site, located := in.tree.NodeSpan(cmd)
		assign := func(head *state) *state {
			if items == 0 {
				return head
			}
			for _, name := range parser.LoopNames(loop) {
				if name == nil {
					continue
				}
				in.assign(head, name.Value, value{space: items.normalize(), integer: integerNo, holdsInteger: holdsInteger})
				if located {
					in.noteWrite(name.Value, site)
				}
			}
			return head
		}
		return in.loop(cmd, s, loopSteps{
			body: func(head *state) *state { return in.stmts(cmd.Do, assign(head)) },
		})
	case *syntax.CStyleLoop:
		for _, expr := range []syntax.ArithmExpr{loop.Init} {
			if expr != nil {
				s = in.evaluate(expr, s)
			}
		}
		steps := loopSteps{body: func(head *state) *state {
			head = in.stmts(cmd.Do, head)
			if loop.Post != nil && head.live {
				head = in.evaluate(loop.Post, head)
			}
			return head
		}}
		if loop.Cond != nil {
			steps.test = func(head *state) *state { return in.evaluate(loop.Cond, head) }
		}
		return in.loop(cmd, s, steps)
	}
	return s
}

func (in *interpreter) repeatClause(cmd *syntax.RepeatClause, s *state) *state {
	s = in.evaluate(cmd.Count, s)
	return in.loop(cmd, s, loopSteps{
		body: func(head *state) *state { return in.stmts(cmd.Do, head) },
	})
}

func (in *interpreter) tryClause(cmd *syntax.TryClause, s *state) *state {
	entry := s.clone()
	tried := in.stmts(cmd.Try.Stmts, s)
	finished := in.stmts(cmd.Always.Stmts, join(tried, entry))
	if !tried.live {
		return deadState(finished.symbolic)
	}
	return finished
}

func (in *interpreter) caseClause(cmd *syntax.CaseClause, s *state) *state {
	s = in.evaluate(cmd.Word, s)
	exits := []*state{deadState(s.symbolic)}
	carry := deadState(s.symbolic)
	catchAll := false
	for _, item := range cmd.Items {
		entry := s.clone()
		for _, pattern := range item.Patterns {
			entry = in.evaluate(pattern, entry)
			if lit, ok := parser.Literal(pattern); ok && lit == "*" {
				catchAll = true
			}
		}
		body := in.stmts(item.Stmts, join(entry, carry))
		switch item.Op {
		case syntax.Fallthrough, syntax.Resume, syntax.ResumeKorn:
			carry = body
		default:
			carry = deadState(s.symbolic)
			exits = append(exits, body)
		}
	}
	exits = append(exits, carry)
	if !catchAll {
		exits = append(exits, s)
	}
	return joinAll(exits)
}
