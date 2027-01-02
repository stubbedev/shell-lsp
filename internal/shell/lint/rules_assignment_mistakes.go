package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var assignmentMistakesFamily = family{
	codes: map[finding.Code]rule.Spec{
		2037: {Severity: finding.SeverityError, Summary: "A command's output is meant to be assigned, but the value is a prefix assignment for the next word."},
		2099: {Severity: finding.SeverityWarning, Summary: "Arithmetic written as separate words in an assignment is not evaluated."},
		2100: {Severity: finding.SeverityWarning, Summary: "An arithmetic-looking value is assigned as a literal string."},
		2124: {Severity: finding.SeverityWarning, Summary: "Assigning an array to a string joins its elements."},
		2125: {Severity: finding.SeverityWarning, Summary: "Globs and brace expansions are not expanded in assignments."},
		2145: {Severity: finding.SeverityError, Summary: "Joining text with an array attaches the text only to its first and last elements."},
		2209: {Severity: finding.SeverityWarning, Summary: "A command name is assigned as a string instead of its output."},
	},
	nodes: []nodeRule{
		onNode(checkAssignmentCommand),
		onNode(checkDeclarationPrefix),
		onNode(checkAssignedValue),
		onNode(checkMixedArrayArgument),
	},
}

var arithmeticWords = setOf("+", "-", "*", "/")

func checkAssignmentCommand(p *pass, call *syntax.CallExpr) {
	if len(call.Assigns) != 1 {
		return
	}
	span, ok := p.span(call)
	if !ok {
		return
	}
	assign := call.Assigns[0]
	if len(call.Args) > 0 {
		first := call.Args[0]
		if op, ok := parser.Literal(first); ok && arithmeticWords[op] {
			p.reportNode(2099, first, "Arithmetic needs $(( )): write "+assign.Name.Value+"=$(( ... "+op+" ... )) instead of separate words.")
		}
		if p.isGlob(first) || startsWithUnquotedDash(first) {
			p.report(2037, span, "To assign a command's output, use "+assign.Name.Value+"=$(command ...); as written the value is a prefix assignment for the next word.")
			return
		}
	}
	p.checkUtilityValue(assign, span)
	if len(call.Args) == 0 {
		p.checkStringArithmetic(assign)
	}
}

func checkDeclarationPrefix(p *pass, decl *syntax.DeclClause) {
	if len(decl.Assigns) != 1 {
		return
	}
	if span, ok := p.span(decl); ok {
		p.checkUtilityValue(decl.Assigns[0], span)
	}
}

func (r *reporter) checkUtilityValue(assign *syntax.Assign, span textspan.Span) {
	if assign.Value == nil || len(assign.Value.Parts) != 1 {
		return
	}
	if lit, ok := assign.Value.Parts[0].(*syntax.Lit); ok && namesUtility(lit.Value) {
		r.report(2209, span, "To assign the output of "+lit.Value+", use "+assign.Name.Value+"=$("+lit.Value+"); quote it if the string itself is intended.")
	}
}

func startsWithUnquotedDash(w *syntax.Word) bool {
	lit, ok := w.Parts[0].(*syntax.Lit)
	return ok && strings.HasPrefix(lit.Value, "-")
}

func (p *pass) checkStringArithmetic(assign *syntax.Assign) {
	if assign.Value == nil || len(assign.Value.Parts) != 1 {
		return
	}
	lit, ok := assign.Value.Parts[0].(*syntax.Lit)
	if !ok {
		return
	}
	end := 0
	for end < len(lit.Value) && char.NameChar(lit.Value[end]) {
		end++
	}
	name := lit.Value[:end]
	if !parser.IsName(name) || end+1 >= len(lit.Value) || !strings.ContainsRune("+-*", rune(lit.Value[end])) {
		return
	}
	span, ok := p.span(assign.Value)
	if !ok || p.tree.Visible(name, p.tree.ScopeAt(span.Start)).Len() == 0 {
		return
	}
	p.report(2100, span, "This assigns the literal string "+lit.Value+"; use $(( "+lit.Value+" )) to compute it.")
}

func checkAssignedValue(p *pass, assign *syntax.Assign) {
	if assign.Naked || assign.Value == nil || assign.Array != nil {
		return
	}
	span, ok := p.span(assign.Value)
	if !ok {
		return
	}
	for part := range unquotedParts(assign.Value) {
		if pe, ok := part.(*syntax.ParamExp); ok && !pe.Length && kindOf(pe) == expandsElements {
			p.report(2124, span, "Assigning an array to a string joins its elements; assign it as an array with ( ), or use * to join deliberately.")
			return
		}
	}
	if value := p.expandableWord(assign.Value); len(value.Parts) > 0 && (isLiteralGlob(value) || hasBraceExpansion(value)) {
		p.report(2125, span, "Globs and brace expansions are not expanded in assignments; use an array ( ) to collect the matches, or quote the value.")
	}
}

func checkMixedArrayArgument(p *pass, w *syntax.Word) {
	if !p.isArgumentWord(w) {
		return
	}
	parts := 0
	for range unquotedParts(w) {
		parts++
	}
	if parts < 2 {
		return
	}
	for part := range unquotedParts(w) {
		if p.arrayPart(part) {
			if span, ok := p.span(part); ok {
				p.report(2145, span, "This argument joins text with an array, which attaches the text to the first and last element only; use $* to join, or pass the array as separate arguments.")
			}
			return
		}
	}
}

func (sc *script) isArgumentWord(w *syntax.Word) bool {
	switch parent := sc.parent().(type) {
	case *syntax.CallExpr:
		return true
	case *syntax.Redirect:
		return parent.Word == w
	}
	return false
}
