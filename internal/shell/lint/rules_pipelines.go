package lint

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

var pipelinesFamily = family{
	codes: map[finding.Code]rule.Spec{
		2000: {Severity: finding.SeverityStyle, Summary: "echo piped to wc counts a string's length that ${#var} gives directly."},
		2002: {Severity: finding.SeverityStyle, Optional: rule.OptionalUselessCat, Summary: "cat only feeds a file to the next command, which could read it directly."},
		2009: {Severity: finding.SeverityInfo, Bug: true, Summary: "Grepping ps output also matches the grep itself."},
		2010: {Severity: finding.SeverityWarning, Summary: "Filtering ls output with grep breaks on unusual file names."},
		2011: {Severity: finding.SeverityWarning, Summary: "Piping ls output to xargs breaks on file names with spaces."},
		2012: {Severity: finding.SeverityInfo, Bug: true, Summary: "Parsing ls output breaks on unusual file names."},
		2015: {Severity: finding.SeverityInfo, Bug: true, Summary: "A && B || C is not if-then-else: C also runs when A succeeds and B fails."},
		2036: {Severity: finding.SeverityWarning, Summary: "A pipeline stage that only assigns a variable pipes nothing."},
		2038: {Severity: finding.SeverityWarning, Summary: "Piping find output to xargs breaks on file names with spaces or newlines."},
		2126: {Severity: finding.SeverityStyle, Summary: "grep piped to wc -l counts matching lines that grep -c counts directly."},
	},
	nodes: []nodeRule{onNode(checkPipeline), onNode(checkAndOrFallback)},
}

type stage struct {
	stmt *syntax.Stmt
	call *syntax.CallExpr
	name string
}

func stagesOf(stmts []*syntax.Stmt) []stage {
	out := make([]stage, len(stmts))
	for i, stmt := range stmts {
		out[i].stmt = stmt
		if call, ok := stmt.Cmd.(*syntax.CallExpr); ok {
			out[i].call = call
			out[i].name, _ = parser.CallName(call)
		}
	}
	return out
}

func (s stage) args() []*syntax.Word { return s.call.Args[1:] }

func (sc *script) topsPipeline() bool {
	bin, ok := sc.parent().(*syntax.BinaryCmd)
	return !ok || !pipes(bin.Op)
}

func isPipe(stmt *syntax.Stmt) bool {
	bin, ok := stmt.Cmd.(*syntax.BinaryCmd)
	return ok && pipes(bin.Op)
}

func checkPipeline(p *pass, top *syntax.Stmt) {
	if !p.topsPipeline() || !isPipe(top) {
		return
	}
	stmts := pipelineStages(top, nil)
	if len(stmts) < 2 || slices.ContainsFunc(stmts, func(s *syntax.Stmt) bool { return s.Cmd == nil }) {
		return
	}
	stages := stagesOf(stmts)
	p.checkStringLength(top, stages)
	p.checkUselessCat(stages)
	p.checkAssignmentStage(stages[0])
	listingReported := false
	for i := range len(stages) - 1 {
		listingReported = p.checkStagePair(stages[i], stages[i+1]) || listingReported
	}
	if listingReported {
		return
	}
	for _, s := range stages[:len(stages)-1] {
		if s.name == "ls" && !hasDashWordWith(s.args(), "N") {
			p.reportStage(2012, s, "Parsing ls output breaks on unusual file names; use a glob, find, or stat instead.")
		}
	}
}

func (p *pass) reportStage(code finding.Code, s stage, message string) {
	if span, ok := p.span(s.stmt); ok {
		p.report(code, span, message)
	}
}

func (p *pass) checkStagePair(left, right stage) bool {
	if left.call == nil || right.call == nil {
		return false
	}
	switch left.name + " " + right.name {
	case "find xargs":
		if !nullSeparated(left.call.Args, right.call.Args) {
			p.reportStage(2038, left, "find output piped to xargs breaks on file names with spaces or newlines; use find -print0 | xargs -0, or find -exec.")
		}
	case "ps grep":
		if !parseOptions(left.name, left.args()).Has("-p", "--pid", "-q", "--quick-pid") {
			p.reportStage(2009, left, "Instead of grepping ps output, consider pgrep, which does not match itself.")
		}
	case "grep wc":
		if countsMatchingLines(left, right) {
			p.reportStage(2126, left, "grep -c counts matching lines without a wc -l pipeline.")
		}
	case "ls grep":
		p.reportNode(2010, left.call.Args[0], "Filtering ls output with grep breaks on unusual file names; use a glob or a for loop with a condition instead.")
		return true
	case "ls xargs":
		p.reportNode(2011, left.call.Args[0], "ls output piped to xargs breaks on file names with spaces; use find -print0 | xargs -0, or a glob.")
		return true
	}
	return false
}

func nullSeparated(lists ...[]*syntax.Word) bool {
	for _, words := range lists {
		for _, w := range words {
			text := roughText(w)
			if strings.HasPrefix(text, "-") && strings.Contains(text, "0") {
				return true
			}
			option := strings.TrimLeft(text, "-")
			if strings.HasPrefix(option, "null") || strings.HasPrefix(option, "print0") || strings.HasPrefix(option, "printf") {
				return true
			}
		}
	}
	return false
}

func countsMatchingLines(grep, wc stage) bool {
	if len(wc.args()) == 0 {
		return false
	}
	if parseOptions(grep.name, grep.args()).Has("-l", "--files-with-matches", "-L", "--files-without-matches", "-o", "--only-matching",
		"-r", "--recursive", "-R", "-A", "--after-context", "-B", "--before-context") {
		return false
	}
	return !parseOptions(wc.name, wc.args()).Has("-m", "--chars", "-w", "--words", "-c", "--bytes", "-L", "--max-line-length")
}

func hasDashWordWith(words []*syntax.Word, letters string) bool {
	for _, w := range words {
		text := roughText(w)
		if strings.HasPrefix(text, "-") && strings.ContainsAny(text, letters) {
			return true
		}
	}
	return false
}

func (p *pass) checkStringLength(top *syntax.Stmt, stages []stage) {
	if len(stages) != 2 || stages[0].call == nil || stages[1].call == nil {
		return
	}
	echo, wc := stages[0], stages[1]
	if echo.name != "echo" || len(echo.args()) != 1 || wc.name != "wc" || len(wc.args()) != 1 {
		return
	}
	if flag, _ := parser.Literal(wc.args()[0]); flag != "-c" && flag != "-m" {
		return
	}
	switch parser.SolePart(echo.args()[0]).(type) {
	case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
		if span, ok := p.span(top); ok {
			p.report(2000, span, "Use the ${#var} expansion to get a string's length instead of echo | wc.")
		}
	}
}

func (p *pass) checkUselessCat(stages []stage) {
	first := stages[0]
	if first.call == nil || len(first.call.Args) != 2 || path.Base(first.name) != "cat" {
		return
	}
	file := first.call.Args[1]
	if p.mayExpandToSeveralWords(file) || strings.HasPrefix(roughText(file), "-") {
		return
	}
	p.reportNode(2002, file, "Useless cat: pass the file to the next command directly, or redirect it with < file.", p.redirectInsteadOfCat(first, stages[1], file)...)
}

func (sc *script) redirectInsteadOfCat(cat, next stage, file *syntax.Word) []finding.Fix {
	catSpan, ok := sc.span(cat.stmt)
	fileSpan, fileOK := sc.span(file)
	nextStart := parser.Offset(next.stmt.Pos())
	if !ok || !fileOK || len(cat.stmt.Redirs) > 0 || len(cat.call.Assigns) > 0 || strings.TrimSpace(sc.text[catSpan.End:nextStart]) != "|" {
		return nil
	}
	if next.stmt.Negated || next.stmt.Background || slices.ContainsFunc(next.stmt.Redirs, readsInput) {
		return nil
	}
	end := commandEnd(next.stmt)
	return []finding.Fix{finding.ReviewFix("Redirect the file instead of using cat",
		textedit.Edit{Start: catSpan.Start, End: nextStart},
		textedit.Edit{Start: end, End: end, NewText: " < " + sc.spanText(fileSpan)})}
}

func readsInput(r *syntax.Redirect) bool {
	switch r.Op {
	case syntax.RdrIn, syntax.RdrInOut, syntax.DplIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
		return r.N == nil || r.N.Value == "0"
	}
	return false
}

func (p *pass) checkAssignmentStage(first stage) {
	if first.call == nil || len(first.call.Assigns) == 0 || len(first.call.Args) > 0 {
		return
	}
	if span, ok := p.span(first.call); ok {
		p.report(2036, span, "This pipeline stage only assigns a variable, so nothing is piped; use var=$(command | filter) to capture output.")
	}
}

func checkAndOrFallback(p *pass, or *syntax.BinaryCmd) {
	if or.Op != syntax.OrStmt {
		return
	}
	and, ok := or.X.Cmd.(*syntax.BinaryCmd)
	if !ok || and.Op != syntax.AndStmt || isTestCommand(and.Y) || isSafeFallback(or.Y) {
		return
	}
	if stmt, ok := p.parent().(*syntax.Stmt); !ok || p.inCondition(stmt) {
		return
	}
	p.report(2015, opAt(and.OpPos, "&&").span, "A && B || C is not if-then-else: C also runs when A succeeds and B fails. Use an if statement if that is not intended.")
}

var safeFallbacks = setOf("echo", "exit", "return", "printf", "true", ":")

func isSafeFallback(stmt *syntax.Stmt) bool {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok {
		return false
	}
	if len(call.Args) == 0 {
		return len(call.Assigns) > 0
	}
	name, ok := parser.Literal(call.Args[0])
	return ok && safeFallbacks[path.Base(name)]
}
