package lint

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var portableExpansionsFamily = family{
	codes: map[finding.Code]rule.Spec{
		3002: {Shells: strictShells, Summary: "Extended globs are undefined in POSIX sh."},
		3004: {Shells: strictShells, Summary: "Locale-translated $\"...\" strings are undefined in POSIX sh."},
		3007: {Shells: strictShells, Summary: "$[...] arithmetic is undefined in POSIX sh."},
		3018: {Shells: posixOrDash, Summary: "The ++ and -- operators are undefined in POSIX sh and dash."},
		3019: {Shells: posixOrDash, Summary: "Exponentiation with ** is undefined in POSIX sh and dash."},
		3026: {Shells: posixOrDash, Summary: "Negating a bracket expression with ^ is undefined in POSIX sh and dash before 0.5.13."},
		3028: {Shells: strictShells, Summary: "A bash-specific variable is undefined in POSIX sh."},
		3052: {Shells: posixOrDash, Summary: "Arithmetic base prefixes like 16# are undefined in POSIX sh and dash."},
		3053: {Shells: strictShells, Summary: "Indirect expansion with ${!name} is undefined in POSIX sh."},
		3054: {Shells: strictShells, Summary: "Array subscripts are undefined in POSIX sh."},
		3055: {Shells: strictShells, Summary: "Listing array keys with ${!array[@]} is undefined in POSIX sh."},
		3056: {Shells: strictShells, Summary: "Listing variable names by prefix with ${!prefix*} is undefined in POSIX sh."},
		3057: {Shells: posixOrDash, Summary: "Substring expansion ${var:offset} is undefined in POSIX sh and dash."},
		3058: {Shells: strictShells, Summary: "Applying a length or trim operator to $@ or $* is undefined in POSIX sh."},
		3059: {Shells: strictShells, Summary: "Case modification in parameter expansion is undefined in POSIX sh."},
		3060: {Shells: posixOrDash, Summary: "Pattern substitution ${var/pattern/replacement} is undefined in POSIX sh and dash."},
	},
	nodes: []nodeRule{onNodes(checkPortableExpansions, &syntax.ExtGlob{}, &syntax.DblQuoted{}, &syntax.ArithmExp{}, &syntax.UnaryArithm{}, &syntax.BinaryArithm{}, &syntax.Word{}, &syntax.ParamExp{})},
}

var (
	dynamicBashVariables = setOf("BASH_MONOSECONDS", "EPOCHREALTIME", "EPOCHSECONDS", "RANDOM", "SECONDS", "SRANDOM")
	busyboxBashVariables = setOf("RANDOM", "HOSTNAME", "SHLVL", "EPOCHREALTIME", "EPOCHSECONDS", "FUNCNAME")
	staticBashVariables  = setOf(
		"OSTYPE", "MACHTYPE", "HOSTTYPE", "HOSTNAME", "DIRSTACK", "EUID", "UID", "SHLVL", "PIPESTATUS", "SHELLOPTS", "_", "BASH",
		"BASHOPTS", "BASHPID", "BASH_ALIASES", "BASH_ARGC", "BASH_ARGV", "BASH_ARGV0", "BASH_CMDS", "BASH_COMMAND",
		"BASH_EXECUTION_STRING", "BASH_LINENO", "BASH_LOADABLES_PATH", "BASH_REMATCH", "BASH_SOURCE", "BASH_SUBSHELL",
		"BASH_VERSINFO", "COMP_CWORD", "COMP_KEY", "COMP_LINE", "COMP_POINT", "COMP_TYPE", "COMP_WORDBREAKS", "COMP_WORDS",
		"COPROC", "FUNCNAME", "GROUPS", "HISTCMD", "MAPFILE",
	)
)

func checkPortableExpansions(p *pass, n syntax.Node) {
	if !strictShells.Has(p.dialect) {
		return
	}
	switch n := n.(type) {
	case *syntax.ExtGlob:
		p.nonPortableNode(portabilityIssue{code: 3002, feature: "The extended glob " + n.Op.String() + "...)"}, n)
	case *syntax.DblQuoted:
		if n.Dollar {
			p.nonPortableNode(portabilityIssue{code: 3004, feature: `The locale-translated string $"..."`, alternative: `a plain "..." string`}, n)
		}
	case *syntax.ArithmExp:
		if n.Bracket {
			p.nonPortableNode(portabilityIssue{code: 3007, feature: "The obsolete $[...] arithmetic", alternative: "$((...))"}, n)
		}
	case *syntax.UnaryArithm:
		if n.Op == syntax.Inc || n.Op == syntax.Dec {
			p.nonPortable(portabilityIssue{code: 3018, feature: "The " + n.Op.String() + " operator", alternative: "an assignment such as i=$((i + 1))"}, posSpan(n.OpPos, len(n.Op.String())))
		}
	case *syntax.BinaryArithm:
		if n.Op == syntax.Pow {
			p.nonPortable(portabilityIssue{code: 3019, feature: "Exponentiation with **"}, posSpan(n.OpPos, len("**")))
		}
	case *syntax.Word:
		if p.parsesGlobs(n) {
			checkCaretBracket(p, n)
		}
		if p.isArithmeticOperand(n) {
			checkArithmeticOperand(p, n)
		}
	case *syntax.ParamExp:
		checkBashParamExp(p, n)
	}
}

func checkCaretBracket(p *pass, w *syntax.Word) {
	for _, part := range w.Parts {
		lit, ok := part.(*syntax.Lit)
		if !ok {
			continue
		}
		start, end, found := caretBracket(lit.Value)
		if !found {
			continue
		}
		offset := parser.Offset(lit.ValuePos)
		caret := offset + start + 1
		var fixes []finding.Fix
		if caret < len(p.text) && p.text[caret] == char.Caret {
			fixes = append(fixes, finding.SafeFix("Replace [^ with [!", textedit.Edit{Start: caret, End: caret + 1, NewText: "!"}))
		}
		p.nonPortable(portabilityIssue{code: 3026, feature: "Negating a bracket expression with ^", alternative: "[!...]", dashSince: dashRelease0513}, textspan.Span{Start: offset + start, End: offset + end}, fixes...)
	}
}

func caretBracket(s string) (int, int, bool) {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == char.Backslash:
			i++
		case s[i] == char.LeftBracket && i+2 < len(s) && s[i+1] == char.Caret:
			if closing := strings.IndexByte(s[i+3:], char.RightBracket); closing >= 0 {
				return i, i + 3 + closing + 1, true
			}
		}
	}
	return 0, 0, false
}

func checkArithmeticOperand(p *pass, w *syntax.Word) {
	lit, ok := w.Parts[0].(*syntax.Lit)
	if !ok {
		return
	}
	if len(w.Parts) == 1 && parser.IsName(lit.Value) {
		if span, ok := p.span(lit); ok && !p.bracedOperands.along(p.stack, isBracedOperand) {
			p.checkBashVariable(lit.Value, span)
		}
		return
	}
	digits := strings.TrimLeft(lit.Value, "0123456789")
	if digits != lit.Value && strings.HasPrefix(digits, "#") {
		p.nonPortableNode(portabilityIssue{code: 3052, feature: "The base prefix " + lit.Value[:len(lit.Value)-len(digits)+1], alternative: "plain decimal numbers or printf conversion"}, lit)
	}
}

func isBracedOperand(outer bool, path []syntax.Node) bool {
	switch n := above(path, 0).(type) {
	case *syntax.BinaryArithm, *syntax.UnaryArithm, *syntax.ParenArithm:
		return outer
	case *syntax.ParamExp:
		return !n.Short
	}
	return false
}

func (p *pass) checkBashVariable(name string, span textspan.Span) {
	switch {
	case p.busyboxProvides(busyboxBashVariables, name):
		return
	case dynamicBashVariables[name]:
	case !staticBashVariables[name], p.tree.Defines(name), p.implicitlyAssigned(name):
		return
	case name == "_" && p.dialect != dialect.Posix:
		return
	}
	p.nonPortable(portabilityIssue{code: 3028, feature: "The bash variable " + name}, span)
}

func (sc *script) implicitlyAssigned(name string) bool {
	if sc.implicitAssignments == nil {
		sc.implicitAssignments = map[string]bool{}
		sc.tree.WalkExpanding(sc.tree.File, func(n syntax.Node) bool {
			switch n := n.(type) {
			case *syntax.ParamExp:
				if n.Param != nil && assignsParameter(n) {
					sc.implicitAssignments[n.Param.Value] = true
				}
			case syntax.Command:
				sc.conditionAssignments(n)
			}
			return true
		})
	}
	return sc.implicitAssignments[name]
}

func (sc *script) conditionAssignments(cmd syntax.Command) {
	t, ok := testCommandOf(cmd)
	if !ok || t.style == testBuiltin || !t.complete {
		return
	}
	sc.testOperands(t, func(o testOperand) {
		switch {
		case o.checksEmptiness():
			sc.checkedNames(o.word, func(name string) { sc.implicitAssignments[name] = true })
		case o.shape == shapeUnary && o.op == "-v":
			if name := leadingName(leadingLiteral(o.word)); name != "" {
				sc.implicitAssignments[name] = true
			}
		}
	})
}

func checkBashParamExp(p *pass, pe *syntax.ParamExp) {
	if pe.Param == nil {
		return
	}
	span, ok := p.span(pe)
	if !ok {
		return
	}
	text := p.spanText(span)
	name := pe.Param.Value
	p.checkBashVariable(name, span)
	kind, _ := parser.ParamKindOf(name)
	listOrName := kind == parser.ParamAll || isNameChars(name)
	switch {
	case pe.Excl:
		checkIndirectExpansion(p, pe, span, text)
	case pe.Length:
		if kind == parser.ParamAll {
			p.nonPortable(portabilityIssue{code: 3058, feature: "Taking the length of " + text + " (a positional parameter list)", alternative: "$#"}, span)
		}
	case pe.Slice != nil:
		if pe.Index == nil && listOrName && !isEmptyQuotes(pe.Slice.Offset) {
			p.nonPortable(portabilityIssue{code: 3057, feature: "The substring expansion " + text}, span)
		}
	case pe.Repl != nil:
		if listOrName {
			p.nonPortable(portabilityIssue{code: 3060, feature: "The pattern substitution " + text, alternative: "sed or a case loop"}, span)
		}
	case pe.Exp != nil:
		checkExpansionOperator(p, pe, span, text)
	case pe.Index != nil:
		p.nonPortable(portabilityIssue{code: 3054, feature: "The array subscript " + text}, span)
	}
}

func checkIndirectExpansion(p *pass, pe *syntax.ParamExp, span textspan.Span, text string) {
	if !char.NameChar(pe.Param.Value[0]) {
		return
	}
	p.nonPortable(portabilityIssue{code: 3053, feature: "The indirect expansion " + text, alternative: "eval"}, span)
	switch {
	case pe.Names != 0:
		p.nonPortable(portabilityIssue{code: 3056, feature: "Listing variable names by prefix with " + text}, span)
	case isAllSubscript(pe):
		p.nonPortable(portabilityIssue{code: 3055, feature: "Listing array keys with " + text}, span)
	}
}

func isEmptyQuotes(offset syntax.ArithmExpr) bool {
	w, ok := offset.(*syntax.Word)
	return ok && parser.LiteralChars(w) == "" && !slices.ContainsFunc(w.Parts, func(part syntax.WordPart) bool {
		switch part := part.(type) {
		case *syntax.SglQuoted:
			return false
		case *syntax.DblQuoted:
			return len(part.Parts) > 0
		}
		return true
	})
}

func isAllSubscript(pe *syntax.ParamExp) bool {
	return pe.Exp == nil && pe.Slice == nil && pe.Repl == nil && parser.IsAllIndex(pe.Index)
}

func checkExpansionOperator(p *pass, pe *syntax.ParamExp, span textspan.Span, text string) {
	switch pe.Exp.Op {
	case syntax.RemSmallSuffix, syntax.RemLargeSuffix, syntax.RemSmallPrefix, syntax.RemLargePrefix:
		if kind, _ := parser.ParamKindOf(pe.Param.Value); pe.Index == nil && kind == parser.ParamAll {
			p.nonPortable(portabilityIssue{code: 3058, feature: "Trimming every positional parameter with " + text, alternative: "a loop over \"$@\""}, span)
		}
	case syntax.UpperFirst, syntax.UpperAll, syntax.LowerFirst, syntax.LowerAll:
		p.nonPortable(portabilityIssue{code: 3059, feature: "The case modification " + text, alternative: "tr"}, span)
	}
}

func isNameChars(s string) bool {
	for i := range len(s) {
		if !char.NameChar(s[i]) {
			return false
		}
	}
	return true
}

func (sc *script) isArithmeticOperand(w *syntax.Word) bool {
	return isArithmeticOperandOf(sc.parent(), w)
}

func isArithmeticOperandOf(owner syntax.Node, w *syntax.Word) bool {
	if len(w.Parts) == 0 {
		return false
	}
	switch owner := owner.(type) {
	case *syntax.Assign:
		return isSubscript(owner.Index, owner.Elems, w)
	case *syntax.ArrayElem:
		return isSubscript(owner.Index, owner.Elems, w)
	case *syntax.ParamExp:
		return owner.Short && owner.Index == syntax.ArithmExpr(w)
	}
	return parser.IsArithmetic(owner)
}

func isSubscript(index syntax.ArithmExpr, elems []syntax.RefElem, w *syntax.Word) bool {
	return index == syntax.ArithmExpr(w) || slices.ContainsFunc(elems, func(e syntax.RefElem) bool { return e.Index == syntax.ArithmExpr(w) })
}
