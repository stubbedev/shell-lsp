package parser

import (
	"slices"

	"github.com/stubbedev/shell-lsp/third_party/mvdan-sh/syntax"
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
	at := slices.Index(call.Args, word)
	if at < 1 {
		return ValueRead
	}
	switch name, _ := Literal(call.Args[0]); name {
	case "test", "[":
		if operator, _ := Literal(call.Args[at-1]); sole && at >= 2 && (operator == "-z" || operator == "-n") {
			return ExistenceTest
		}
	case ":", "true":
		if namesOnly(pe, syntax.AssignUnset, syntax.AssignUnsetOrNull) {
			return DefaultAssign
		}
	}
	return ValueRead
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
