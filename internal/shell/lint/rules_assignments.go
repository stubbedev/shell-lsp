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

const (
	codeSubscriptInPairList = finding.NativeBase + 2023
	codeOddPairList         = finding.NativeBase + 2024
)

var assignmentsFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeSubscriptInPairList: {Severity: finding.SeverityWarning},
		codeOddPairList:         {Severity: finding.SeverityWarning},
		2097:                    {Severity: finding.SeverityWarning, Summary: "A prefix assignment only affects the command's environment, not expansions on the same line."},
		2098:                    {Severity: finding.SeverityWarning, Summary: "An expansion runs before a prefix assignment on the same line takes effect."},
		2123:                    {Severity: finding.SeverityWarning, Summary: "PATH is replaced with something that is not a list of directories."},
		2141:                    {Severity: finding.SeverityWarning, Summary: "An escape like \\n inside a quoted IFS value is a literal backslash and letter, not a control character."},
		2147:                    {Severity: finding.SeverityWarning, Summary: "A quoted ~ in PATH is not expanded."},
		2190:                    {Severity: finding.SeverityWarning, Summary: "An element of an associative array has no key."},
		2191:                    {Severity: finding.SeverityWarning, Summary: "An = in an array element is literal text rather than part of [index]=value."},
		2192:                    {Severity: finding.SeverityWarning, Summary: "An array element has an index but no value."},
	},
	nodes: []nodeRule{
		onNode(checkPrefixAssignmentUse),
		onNode(checkSpecialAssignment),
		onNode(checkArrayLiteral),
	},
}

func checkPrefixAssignmentUse(p *pass, pe *syntax.ParamExp) {
	if pe.Param == nil || pe.Names != 0 {
		return
	}
	prefix, ok := p.prefixes.along(p.stack, p.prefixAssignments)[pe.Param.Value]
	if !ok {
		return
	}
	span, ok := p.span(pe)
	if !ok || len(prefix.spans) == 1 && prefix.spans[0].Encloses(span) {
		return
	}
	name := pe.Param.Value
	p.report(2098, span, "This expansion runs before the prefix assignment of "+name+" takes effect, so it sees the old value; assign it on its own line first.")
	prefix.unreported = slices.DeleteFunc(prefix.unreported, func(assigned textspan.Span) bool {
		if assigned.Encloses(span) {
			return false
		}
		p.report(2097, assigned, "This "+name+"= only applies to the command's environment; the expansion of $"+name+" on the same line still sees the old value.")
		return true
	})
}

// prefixAssignment holds where the assignments before a command set one name,
// and which of them no finding is about yet.
type prefixAssignment struct {
	spans      []textspan.Span
	unreported []textspan.Span
}

func (sc *script) prefixAssignments(outer map[string]*prefixAssignment, path []syntax.Node) map[string]*prefixAssignment {
	var assigns []*syntax.Assign
	switch n := above(path, 0).(type) {
	case *syntax.CallExpr:
		if len(n.Args) == 0 {
			return outer
		}
		assigns = n.Assigns
	case *syntax.DeclClause:
		assigns = n.Assigns
	default:
		return outer
	}
	if len(assigns) == 0 {
		return nil
	}
	prefixes := make(map[string]*prefixAssignment, len(assigns))
	for _, a := range assigns {
		span, ok := sc.span(a)
		if !ok || a.Name == nil || a.Index != nil {
			continue
		}
		prefix := prefixes[a.Name.Value]
		if prefix == nil {
			prefix = &prefixAssignment{}
			prefixes[a.Name.Value] = prefix
		}
		prefix.spans = append(prefix.spans, span)
		prefix.unreported = append(prefix.unreported, span)
	}
	return prefixes
}

func checkSpecialAssignment(p *pass, a *syntax.Assign) {
	if a.Name == nil || a.Index != nil || a.Append || a.Naked {
		return
	}
	switch a.Name.Value {
	case "PATH":
		p.checkPathAssignment(a)
	case "IFS":
		p.checkFieldSeparator(a)
	}
}

func (p *pass) checkPathAssignment(a *syntax.Assign) {
	span, ok := p.span(a)
	if !ok {
		return
	}
	if quotedTilde(a.Value) {
		p.report(2147, span, "A quoted ~ is not expanded in PATH; use $HOME instead.")
	}
	call, ok := p.parent().(*syntax.CallExpr)
	if !ok || len(call.Args) > 0 {
		return
	}
	text, literal := pathText(a.Value)
	if strings.Contains(text, "/bin") || strings.Contains(text, "/sbin") || strings.Contains(text, ":") {
		return
	}
	if strings.Contains(text, "/") || literal {
		p.report(2123, span, "PATH is the command search path; this replaces it with something that is not a list of bin directories. Use another variable name, or append with PATH=$PATH:dir.")
	}
}

func quotedTilde(w *syntax.Word) bool {
	if w == nil {
		return false
	}
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.SglQuoted:
			if strings.Contains(part.Value, "~") {
				return true
			}
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); ok && strings.Contains(lit.Value, "~") {
					return true
				}
			}
		}
	}
	return false
}

func pathText(w *syntax.Word) (string, bool) {
	if w == nil {
		return "", true
	}
	var sb strings.Builder
	literal := true
	var add func(parts []syntax.WordPart)
	add = func(parts []syntax.WordPart) {
		for _, part := range parts {
			switch part := part.(type) {
			case *syntax.Lit:
				sb.WriteString(part.Value)
			case *syntax.SglQuoted:
				sb.WriteString(part.Value)
			case *syntax.DblQuoted:
				add(part.Parts)
			default:
				literal = false
				sb.WriteByte('x')
			}
		}
	}
	add(w.Parts)
	return sb.String(), literal
}

func (p *pass) checkFieldSeparator(a *syntax.Assign) {
	if a.Value == nil {
		return
	}
	value, ok := parser.Text(a.Value, "")
	if !ok {
		return
	}
	span, ok := p.span(a.Value)
	if !ok {
		return
	}
	newline, tab := "a literal newline in quotes, or IFS=$(printf '\\n.') followed by IFS=${IFS%.}", "a literal tab in quotes"
	if p.dialect == dialect.Bash || p.dialect == dialect.Ksh {
		newline, tab = "IFS=$'\\n'", "IFS=$'\\t'"
	}
	switch {
	case value == `\n`:
		p.report(2141, span, `IFS="\n" splits on backslash and the letter n, not on newlines; use `+newline+".")
	case value == `\t`:
		p.report(2141, span, `IFS="\t" splits on backslash and the letter t, not on tabs; use `+tab+".")
	case strings.Contains(value, `\`):
		p.report(2141, span, "This IFS contains a literal backslash; escapes like \\n are not interpreted inside quotes.")
	case strings.Contains(value, "n"):
		p.report(2141, span, "This IFS contains the letter n; did you mean a newline?")
	case strings.Contains(value, "t"):
		p.report(2141, span, "This IFS contains the letter t; did you mean a tab?")
	}
}

func checkArrayLiteral(p *pass, a *syntax.Assign) {
	if a.Array == nil || a.Index != nil || a.Name == nil {
		return
	}
	associative := p.associativeArray(a.Name.Value)
	pairs := associative && p.tree.PairList(a.Array)
	if pairs {
		p.checkPairCount(a.Array)
	}
	for _, elem := range a.Array.Elems {
		switch {
		case elem.Index != nil && pairs:
			p.reportSubscriptInPairList(elem)
		case elem.Index != nil:
			p.checkIndexedElement(elem)
		case elem.Value == nil:
		case p.numberedElement(elem.Value):
		case pairs && p.dialect == dialect.Bash:
			if span, ok := p.span(elem.Value); ok {
				p.report(2190, span, "bash before 5.1 rejects an associative array element without a key; write [key]=value, which every bash reads the same way.")
			}
		case associative && !pairs:
			if span, ok := p.span(elem.Value); ok {
				p.report(2190, span, "Elements of an associative array need a key: write [key]=value.")
			}
		}
	}
}

func (p *pass) reportSubscriptInPairList(elem *syntax.ArrayElem) {
	start := parser.Offset(elem.Index.Pos()) - len("[")
	span := textspan.Span{Start: start, End: parser.Offset(elem.End())}
	text := p.text[span.Start:span.End]
	if p.dialect == dialect.Zsh {
		p.report(codeSubscriptInPairList, span, "zsh rejects "+text+" here: the list starts without [key]=, so it is read as key value pairs, which cannot mix with [key]=value; write every element one way.")
		return
	}
	p.report(codeSubscriptInPairList, span, "The list starts without [key]=, so bash reads it as key value pairs and "+text+" is the literal text of a key or value, not a subscript assignment; write every element one way.")
}

func (p *pass) checkPairCount(arr *syntax.ArrayExpr) {
	if len(arr.Elems)%2 == 0 || slices.ContainsFunc(arr.Elems, p.uncountedPairElement) {
		return
	}
	last := arr.Elems[len(arr.Elems)-1]
	span, ok := p.span(last.Value)
	if !ok {
		return
	}
	if p.dialect == dialect.Zsh {
		p.report(codeOddPairList, span, "zsh rejects this key value list: it has an odd number of elements, so this last key has no value.")
		return
	}
	p.report(codeOddPairList, span, "This key value list has an odd number of elements, so bash gives this last key an empty value; add its value, or write '' if empty is intended.")
}

func (sc *script) uncountedPairElement(elem *syntax.ArrayElem) bool {
	return elem.Index != nil || elem.Value == nil || sc.canWordSplit(elem.Value)
}

func (p *pass) checkIndexedElement(elem *syntax.ArrayElem) {
	closing := parser.Offset(elem.Index.End())
	if closing >= len(p.text) || p.text[closing] != char.RightBracket {
		return
	}
	equals := closing + 1 + len(p.text[closing+1:]) - len(strings.TrimLeft(p.text[closing+1:], " \t"))
	if equals >= len(p.text) || p.text[equals] != char.Equals {
		return
	}
	at := textspan.Span{Start: equals, End: equals + 1}
	if equals > closing+1 {
		edits := []textedit.Edit{{Start: closing + 1, End: equals}}
		value := equals + 1 + len(p.text[equals+1:]) - len(strings.TrimLeft(p.text[equals+1:], " \t"))
		if value > equals+1 && value < len(p.text) && !strings.ContainsRune(")\n#", rune(p.text[value])) {
			edits = append(edits, textedit.Edit{Start: equals + 1, End: value})
		}
		p.report(2191, at, "This = stands alone, so it is literal text rather than part of [index]=value; remove the spaces around it.", finding.ReviewFix("Remove the spaces around =", edits...))
		return
	}
	if start, ok := elementValueStart(elem); !ok || start != equals+1 {
		empty := textspan.Span{Start: equals + 1, End: equals + 1}
		p.report(2192, empty, "This array element has an index but no value; remove the space after = or quote an empty value.")
	}
}

func elementValueStart(elem *syntax.ArrayElem) (int, bool) {
	switch {
	case elem.Value != nil:
		return parser.Offset(elem.Value.Pos()), true
	case elem.Array != nil:
		return parser.Offset(elem.Array.Pos()), true
	}
	return 0, false
}

func (p *pass) numberedElement(w *syntax.Word) bool {
	found := false
	for _, part := range w.Parts {
		lit, ok := part.(*syntax.Lit)
		if !ok {
			continue
		}
		prefix, _, hasEquals := strings.Cut(lit.Value, "=")
		if !hasEquals || strings.Trim(prefix, "0123456789") != "" {
			continue
		}
		found = true
		span, ok := p.span(lit)
		if !ok {
			continue
		}
		p.report(2191, span, "This = is literal text in an array element; to set an index write [index]=value, otherwise quote it.", p.quoteFix(span, finding.Safe))
	}
	return found
}
