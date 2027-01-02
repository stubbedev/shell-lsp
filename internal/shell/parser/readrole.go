package parser

import (
	"slices"
	"sort"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

type ReadRole uint8

const (
	ValueRead ReadRole = iota
	ExistenceTest
	SelfDefault
	DefaultAssign
)

func ParamReadRole(pe *syntax.ParamExp, ancestors []syntax.Node) ReadRole {
	word, sole, at := enclosingWord(ancestors)
	if pe.Param == nil || word == nil || at < 0 {
		return ValueRead
	}
	switch holder := ancestors[at].(type) {
	case *syntax.UnaryTest:
		if sole && (holder.Op == syntax.TsEmpStr || holder.Op == syntax.TsNempStr) {
			return ExistenceTest
		}
	case *syntax.CallExpr:
		return commandArgumentRole(pe, word, sole, holder)
	case *syntax.Assign:
		if sole && defaultsOwnValue(holder, pe) {
			return SelfDefault
		}
	}
	return ValueRead
}

func enclosingWord(ancestors []syntax.Node) (word *syntax.Word, sole bool, at int) {
	sole = true
	for i, n := range slices.Backward(ancestors) {
		switch n := n.(type) {
		case *syntax.Word:
			word, sole = n, sole && len(n.Parts) == 1
		case *syntax.DblQuoted:
			sole = sole && len(n.Parts) == 1
		default:
			return word, sole, i
		}
	}
	return word, sole, -1
}

func commandArgumentRole(pe *syntax.ParamExp, word *syntax.Word, sole bool, call *syntax.CallExpr) ReadRole {
	if len(call.Args) < 2 || call.Args[0] == word {
		return ValueRead
	}
	switch name, _ := Literal(call.Args[0]); name {
	case "test", "[":
		if !sole {
			return ValueRead
		}
		at := argumentIndex(call.Args, word)
		if at < 2 {
			return ValueRead
		}
		if operator, _ := Literal(call.Args[at-1]); operator == "-z" || operator == "-n" {
			return ExistenceTest
		}
	case ":", "true":
		if namesOnly(pe, syntax.AssignUnset, syntax.AssignUnsetOrNull) && argumentIndex(call.Args, word) > 0 {
			return DefaultAssign
		}
	}
	return ValueRead
}

func argumentIndex(args []*syntax.Word, word *syntax.Word) int {
	start := offset(word.Pos())
	at := sort.Search(len(args), func(i int) bool { return offset(args[i].Pos()) >= start })
	if at < len(args) && args[at] == word {
		return at
	}
	return slices.Index(args, word)
}

func defaultsOwnValue(a *syntax.Assign, pe *syntax.ParamExp) bool {
	if a.Name == nil || a.Append || a.Name.Value != pe.Param.Value {
		return false
	}
	return namesOnly(pe, syntax.DefaultUnset, syntax.DefaultUnsetOrNull, syntax.AssignUnset, syntax.AssignUnsetOrNull)
}

func namesOnly(pe *syntax.ParamExp, ops ...syntax.ParExpOperator) bool {
	if pe.Exp == nil || !slices.Contains(ops, pe.Exp.Op) {
		return false
	}
	bare := *pe
	bare.Exp = nil
	return IsPlainParam(&bare)
}
