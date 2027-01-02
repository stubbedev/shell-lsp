package lint

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/printf"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

var outputFamily = family{
	codes: map[finding.Code]rule.Spec{
		2005: {Severity: finding.SeverityStyle, Summary: "echo only repeats the output of a command substitution."},
		2028: {Severity: finding.SeverityInfo, Summary: "echo does not reliably interpret backslash escapes."},
		2059: {Severity: finding.SeverityInfo, Bug: true, Summary: "A printf format contains an expansion, so data can be read as format directives."},
		2182: {Severity: finding.SeverityError, Summary: "A printf format has no conversion specifiers, so its arguments are ignored."},
		2183: {Severity: finding.SeverityWarning, Summary: "A printf format expects a different number of arguments than it is given."},
		2291: {Severity: finding.SeverityInfo, Bug: true, Summary: "Unquoted runs of spaces between echo arguments collapse to a single space."},
	},
	commands: []commandRule{
		{match: matchExact, names: []string{"echo"}, check: checkUselessEcho},
		{match: matchBase, names: []string{"echo"}, check: checkEchoEscapes},
		{match: matchBase, names: []string{"echo"}, check: checkEchoSpacing},
		{match: matchExact, names: []string{"printf"}, check: checkPrintfArguments},
	},
}

func (sc *script) unwrapEchoFix(c command) []finding.Fix {
	cs, csOK := parser.SolePart(c.args[0]).(*syntax.CmdSubst)
	if !csOK {
		return nil
	}
	call, ok := cs.Stmts[0].Cmd.(*syntax.CallExpr)
	start, startOK := sc.span(c.word)
	end, endOK := sc.span(c.args[0])
	if !ok || !startOK || !endOK || cs.Backquotes || c.word.Lit() != "echo" || len(cs.Stmts[0].Redirs) > 0 || cs.Stmts[0].Negated || cs.Stmts[0].Background {
		return nil
	}
	inner, ok := sc.span(call)
	if !ok {
		return nil
	}
	return []finding.Fix{finding.ReviewFix("Run the command directly", textedit.Edit{Start: start.Start, End: end.End, NewText: sc.spanText(inner)})}
}

func checkUselessEcho(p *pass, c command) {
	if len(c.args) != 1 {
		return
	}
	if !soleCommandOutput(c.args[0]) {
		return
	}
	p.reportNode(2005, c.args[0], "This echo only repeats the output of the command substitution; run the command directly instead.", p.unwrapEchoFix(c)...)
}

var echoEscapeShells = dialect.SetOf(dialect.Bash, dialect.Posix, dialect.Ksh)

const echoLetterEscapes = `rntabefv\'`

func hasEchoEscape(text string) bool {
	for i := 0; i+1 < len(text); i++ {
		if text[i] != char.Backslash {
			continue
		}
		switch c := text[i+1]; {
		case strings.IndexByte(echoLetterEscapes, c) >= 0, char.OctalDigit(c):
			return true
		case c == 'x' && i+2 < len(text) && char.HexDigit(text[i+2]):
			return true
		}
	}
	return false
}

func checkEchoEscapes(p *pass, c command) {
	if !echoEscapeShells.Has(p.dialect) {
		return
	}
	if c.options().Has("-e") {
		return
	}
	for _, arg := range c.args {
		if text, _ := parser.Text(arg, ""); hasEchoEscape(text) {
			p.reportNode(2028, arg, "echo does not reliably interpret backslash escapes like the one in this argument; use printf instead.")
		}
	}
}

const collapsedGap = 4

func checkEchoSpacing(p *pass, c command) {
	stmt, _ := p.parent().(*syntax.Stmt)
	for i := 1; i < len(c.args); i++ {
		end, start := parser.Offset(c.args[i-1].End()), parser.Offset(c.args[i].Pos())
		if c.args[i-1].End().Line() != c.args[i].Pos().Line() || p.visualWidth(end, start) < collapsedGap {
			continue
		}
		if stmt != nil && redirectsBetween(stmt, end, start) {
			continue
		}
		p.reportNode(2291, c.call, "Unquoted runs of spaces between echo arguments collapse to a single space; quote the text to keep the spacing.")
		return
	}
}

func (sc *script) visualWidth(from, to int) int {
	gap := sc.text[from:to]
	if strings.IndexByte(gap, char.Tab) < 0 {
		return to - from
	}
	column := sc.columnAt(from)
	return columnAfter(column, gap) - column
}

// columnCursor remembers the last column asked for, where counting goes on for
// a later offset in the same line.
type columnCursor struct{ offset, column int }

func (sc *script) columnAt(offset int) int {
	if start := sc.tree.LineStart(offset); sc.column.offset < start || sc.column.offset > offset {
		sc.column = columnCursor{offset: start}
	}
	sc.column = columnCursor{offset: offset, column: columnAfter(sc.column.column, sc.text[sc.column.offset:offset])}
	return sc.column.column
}

const tabStop = 8

func columnAfter(col int, text string) int {
	for _, r := range text {
		if r == char.Tab {
			col += tabStop - col%tabStop
			continue
		}
		col++
	}
	return col
}

func redirectsBetween(stmt *syntax.Stmt, from, to int) bool {
	i := sort.Search(len(stmt.Redirs), func(i int) bool { return parser.Offset(stmt.Redirs[i].Pos()) >= from })
	return i < len(stmt.Redirs) && parser.Offset(stmt.Redirs[i].Pos()) < to
}

type printfCall struct {
	format *syntax.Word
	data   []*syntax.Word
}

func printfArguments(args []*syntax.Word) (printfCall, bool) {
	for i := 0; i < len(args); i++ {
		lit, ok := parser.Literal(args[i])
		switch {
		case ok && lit == "--":
		case ok && lit == "-v":
			i++
		case ok && strings.HasPrefix(lit, "-v"):
		default:
			return printfCall{format: args[i], data: args[i+1:]}, true
		}
	}
	return printfCall{}, false
}

func checkPrintfArguments(p *pass, c command) {
	call, ok := printfArguments(c.args)
	if !ok {
		return
	}
	text, literal := parser.Text(call.format, "_")
	if !literal || p.holdsUnexpandable(call.format.Parts) {
		if !strings.Contains(text, "%") && !p.constantWord(call.format) {
			var fixes []finding.Fix
			if span, ok := p.span(call.format); ok && len(call.data) == 0 {
				fixes = append(fixes, finding.ReviewFix("Print it with the format '%s'", textedit.Edit{Start: span.Start, End: span.Start, NewText: "'%s' "}))
			}
			p.reportNode(2059, call.format, "This printf format contains an expansion; pass the data as an argument to a fixed format such as '%s'.", fixes...)
		}
		return
	}
	conversions := printf.Conversions(text)
	if len(conversions) == 0 {
		if len(call.data) > 0 {
			p.reportNode(2182, call.format, "This printf format has no conversion specifiers, so its arguments are ignored.")
		}
		return
	}
	if slices.ContainsFunc(call.data, p.mayExpandToSeveralWords) || argumentsFit(conversions, len(call.data)) {
		return
	}
	p.reportNode(2183, call.format, fmt.Sprintf("This printf format expects %s but is given %s.",
		plural(len(conversions), "argument"), plural(len(call.data), "argument")))
}

func (sc *script) constantWord(w *syntax.Word) bool {
	span, ok := sc.span(w)
	return ok && sc.constantParts(w.Parts, sc.tree.ScopeAt(span.Start), map[string]bool{})
}

func (sc *script) constantParts(parts []syntax.WordPart, scope parser.ScopeID, seen map[string]bool) bool {
	for _, part := range parts {
		switch part := part.(type) {
		case *syntax.Lit:
			if sc.tree.Unexpandable(part) {
				return false
			}
		case *syntax.SglQuoted:
		case *syntax.DblQuoted:
			if !sc.constantParts(part.Parts, scope, seen) {
				return false
			}
		case *syntax.ParamExp:
			if !parser.IsPlainParam(part) || !sc.constantVariable(part.Param.Value, scope, seen) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (sc *script) constantVariable(name string, scope parser.ScopeID, seen map[string]bool) bool {
	if seen[name] {
		return false
	}
	seen[name] = true
	defer delete(seen, name)
	defs := sc.tree.Visible(name, scope)
	if defs.Len() == 0 {
		return false
	}
	for def := range defs.All() {
		assign, ok := def.Node.(*syntax.Assign)
		if !ok || assign.Array != nil || assign.Append || def.Kind != parser.DefAssign && def.Kind != parser.DefDeclare {
			return false
		}
		if assign.Value != nil && !sc.constantParts(assign.Value.Parts, def.Within, seen) {
			return false
		}
	}
	return true
}

func argumentsFit(conversions []byte, given int) bool {
	if given > 0 && given%len(conversions) == 0 {
		return true
	}
	return given < len(conversions) && strings.Trim(string(conversions[given:]), "T") == ""
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

const printfNumericConversion = "diouxXfFeEgGaA*"

func printsOnlyNumbers(args []*syntax.Word) bool {
	call, ok := printfArguments(args)
	if !ok {
		return false
	}
	format, ok := parser.Literal(call.format)
	return ok && strings.Trim(string(printf.Conversions(format)), printfNumericConversion) == ""
}
