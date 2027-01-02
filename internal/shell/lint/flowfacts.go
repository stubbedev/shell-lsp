package lint

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/namemap"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type statusSet []*syntax.Stmt

func compareStmts(a, b *syntax.Stmt) int {
	return cmp.Or(cmp.Compare(a.Pos().Offset(), b.Pos().Offset()), cmp.Compare(a.End().Offset(), b.End().Offset()))
}

func (s statusSet) union(o statusSet) statusSet {
	switch {
	case len(o) == 0 || slices.Equal(s, o):
		return s
	case len(s) == 0:
		return o
	}
	out := make(statusSet, 0, len(s)+len(o))
	i, j := 0, 0
	for i < len(s) || j < len(o) {
		switch {
		case j == len(o):
			out = append(out, s[i])
			i++
		case i == len(s):
			out = append(out, o[j])
			j++
		case s[i] == o[j]:
			out = append(out, s[i])
			i++
			j++
		case compareStmts(s[i], o[j]) <= 0:
			out = append(out, s[i])
			i++
		default:
			out = append(out, o[j])
			j++
		}
	}
	return out
}

// callSet holds calls by where they start.
type callSet = namemap.Map[*syntax.CallExpr]

func callKey(call *syntax.CallExpr) string { return strconv.Itoa(parser.Offset(call.Pos())) }

func unionPending(a, b namemap.Map[callSet]) namemap.Map[callSet] {
	out := a
	a.Diff(b, func(name string) {
		if theirs, ok := b.Get(name); ok {
			mine, _ := a.Get(name)
			out = out.Set(name, mine.Union(theirs))
		}
	})
	return out
}

func samePending(a, b namemap.Map[callSet]) bool {
	same := true
	a.Diff(b, func(name string) {
		mine, _ := a.Get(name)
		theirs, _ := b.Get(name)
		same = same && mine.Equal(theirs)
	})
	return same
}

type appendFact struct {
	numeric bool
	integer bool
}

type flowFacts struct {
	statusReads   map[*syntax.ParamExp]statusSet
	conditional   map[*syntax.Stmt]textspan.Span
	forwardCalls  map[*syntax.CallExpr]bool
	escaped       map[*syntax.CallExpr]bool
	appends       map[*syntax.Assign]appendFact
	deadFunctions map[*syntax.FuncDecl]bool
	integerReads  map[*syntax.ParamExp]bool
	readonlyReads map[*syntax.ParamExp]bool
}

func newFlowFacts() flowFacts {
	return flowFacts{
		statusReads:   map[*syntax.ParamExp]statusSet{},
		conditional:   map[*syntax.Stmt]textspan.Span{},
		forwardCalls:  map[*syntax.CallExpr]bool{},
		escaped:       map[*syntax.CallExpr]bool{},
		appends:       map[*syntax.Assign]appendFact{},
		deadFunctions: map[*syntax.FuncDecl]bool{},
		integerReads:  map[*syntax.ParamExp]bool{},
		readonlyReads: map[*syntax.ParamExp]bool{},
	}
}

func readsStatus(text string) bool {
	return strings.Contains(text, "$?") || strings.Contains(text, "${?")
}

func (in *interpreter) setStatus(s *state, stmt *syntax.Stmt) {
	if !in.trackStatus || !s.live {
		return
	}
	s.status = statusSet{stmt}
}

func (in *interpreter) markConditional(stmt *syntax.Stmt, from, to syntax.Pos) {
	if !in.trackStatus || !in.record {
		return
	}
	setter := rightmost(stmt)
	region := textspan.Span{Start: parser.Offset(from), End: parser.Offset(to)}
	if prev, ok := in.result.conditional[setter]; ok {
		region = textspan.Span{Start: min(prev.Start, region.Start), End: max(prev.End, region.End)}
	}
	in.result.conditional[setter] = region
}

func (in *interpreter) markConditionList(list []*syntax.Stmt, to syntax.Pos) {
	if len(list) > 0 {
		last := list[len(list)-1]
		in.markConditional(last, last.End(), to)
	}
}

func (in *interpreter) recordStatusRead(pe *syntax.ParamExp, s *state) {
	if !in.trackStatus || !in.record || s.symbolic || pe.Param == nil || pe.Param.Value != "?" {
		return
	}
	in.result.statusReads[pe] = in.result.statusReads[pe].union(s.status)
}

func (in *interpreter) callBeforeDefinition(call *syntax.CallExpr, name string, s *state) {
	if !in.trackCalls || !in.record || s.symbolic || len(in.frames) > 0 {
		return
	}
	if _, static := in.staticFunc[name]; !static {
		return
	}
	if ref, ok := s.funcs.Get(name); ok && !ref.maybe {
		return
	}
	in.result.forwardCalls[call] = true
	pending, _ := s.pending.Get(name)
	s.pending = s.pending.Set(name, pending.Set(callKey(call), call))
}

func (in *interpreter) escape(s *state) {
	if !in.trackCalls || s.pending.Empty() {
		return
	}
	if n := len(in.subshellExits); n > 0 {
		in.subshellExits[n-1] = unionPending(in.subshellExits[n-1], s.pending)
		return
	}
	s.pending.Each(func(_ string, calls callSet) {
		calls.Each(func(_ string, call *syntax.CallExpr) { in.result.escaped[call] = true })
	})
}

func holdsNumber(w *syntax.Word, s *state) bool {
	switch part := parser.SolePart(w).(type) {
	case *syntax.Lit:
		return parser.IsDigits(part.Value)
	case *syntax.ArithmExp:
		return true
	case *syntax.ParamExp:
		return parser.IsPlainParam(part) && s.get(part.Param.Value).holdsInteger&integerYes != 0
	}
	return false
}

func (in *interpreter) assignedInteger(a *syntax.Assign, prev value, s *state) integerAttr {
	if a.Append {
		in.recordAppend(a, prev, s)
	}
	switch {
	case a.Naked:
		return prev.holdsInteger
	case a.Array != nil || a.Index != nil:
		return 0
	case a.Append:
		if prev.holdsInteger&integerYes != 0 && holdsNumber(a.Value, s) {
			return integerYes
		}
		return 0
	case holdsNumber(a.Value, s):
		return integerYes
	}
	return 0
}

func (in *interpreter) recordAppend(a *syntax.Assign, target value, s *state) {
	if !in.record || s.symbolic || a.Value == nil || len(a.Value.Parts) != 1 {
		return
	}
	var numeric bool
	switch part := a.Value.Parts[0].(type) {
	case *syntax.Lit:
		numeric = parser.IsDigits(part.Value) || (parser.IsName(part.Value) && s.get(part.Value).holdsInteger&integerYes != 0)
	case *syntax.ParamExp:
		numeric = parser.IsPlainParam(part) && s.get(part.Param.Value).holdsInteger&integerYes != 0
	}
	prev := in.result.appends[a]
	in.result.appends[a] = appendFact{numeric: prev.numeric || numeric, integer: prev.integer || target.integer&integerYes != 0}
}

func (r *flowResult) forwardCall(call *syntax.CallExpr) bool {
	return r != nil && r.forwardCalls[call] && !r.escaped[call]
}

func (in *interpreter) recordIntegerRead(pe *syntax.ParamExp, s *state) {
	if pe.Param != nil && s.get(pe.Param.Value).holdsInteger&integerYes != 0 {
		in.result.integerReads[pe] = true
	}
}

func (r *flowResult) mayHoldInteger(pe *syntax.ParamExp) bool {
	return r != nil && r.integerReads[pe]
}

func (in *interpreter) recordReadonlyRead(pe *syntax.ParamExp, s *state) {
	if !in.trackReadonly || pe.Param == nil {
		return
	}
	readonly := s.get(pe.Param.Value).readonly
	if prev, seen := in.result.readonlyReads[pe]; seen {
		readonly = readonly && prev
	}
	in.result.readonlyReads[pe] = readonly
}

func (r *flowResult) mustBeReadonly(pe *syntax.ParamExp) bool {
	return r != nil && r.readonlyReads[pe]
}

// readonlyEntry says which variables are readonly whenever a function is
// entered: those which are in the latest state it was seen in, apart from those
// which were not in an earlier one.
type readonlyEntry struct {
	latest   namemap.Map[bool]
	excluded map[string]bool
	fromCall bool
}

func (e *readonlyEntry) names() namemap.Map[bool] {
	names := e.latest
	for name := range e.excluded {
		names = names.Remove(name)
	}
	return names
}

func (in *interpreter) noteReadonlyEntry(decl *syntax.FuncDecl, s *state, fromCall bool) {
	if !in.trackReadonly || !in.record || s.symbolic {
		return
	}
	entry, seen := in.readonlyEntry[decl]
	switch {
	case !seen || fromCall && !entry.fromCall:
		in.readonlyEntry[decl] = &readonlyEntry{latest: s.readonly, excluded: map[string]bool{}, fromCall: fromCall}
	case fromCall == entry.fromCall:
		entry.latest.Diff(s.readonly, func(name string) {
			if _, now := s.readonly.Get(name); now {
				entry.excluded[name] = true
			}
		})
		entry.latest = s.readonly
	}
}
