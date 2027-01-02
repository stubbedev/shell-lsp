package lint

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

var flowFamily = family{
	codes: map[finding.Code]rule.Spec{
		2218: {Severity: finding.SeverityError, Summary: "A function is called before the line that defines it runs."},
		2317: {Severity: finding.SeverityInfo, Summary: "A command can never run, because every path to it exits, returns or loops forever first."},
		2319: {Severity: finding.SeverityWarning, Summary: "$? after a test is the status of that test, not of the command it checked."},
		2320: {Severity: finding.SeverityWarning, Summary: "$? after echo or printf is the status of that command, not of the command before it."},
		2324: {Severity: finding.SeverityWarning, Summary: "+= on a plain variable appends text instead of adding a number."},
		2329: {Severity: finding.SeverityInfo, Summary: "A function is never invoked, and the script always exits before it could be sourced and called."},
	},
	nodes: []nodeRule{
		onNode(checkUnreachable),
		onNode(checkUninvokedFunction),
		onNode(checkCallBeforeDefinition),
		onNode(checkStatusSource),
		onNode(checkNumericAppend),
	},
}

func checkUnreachable(p *pass, stmt *syntax.Stmt) {
	if !p.settings.extended {
		return
	}
	switch p.parent().(type) {
	case *syntax.FuncDecl, *syntax.ArrayExpr:
		return
	}
	if p.statements == nil {
		p.statements = make([]nestedStmt, 0, p.tree.Statements)
		p.withFlow(p.reportUnreachable)
	}
	p.statements = append(p.statements, nestedStmt{stmt: stmt, outer: p.enclosing[*syntax.Stmt]()})
}

type nestedStmt struct {
	stmt  *syntax.Stmt
	outer *syntax.Stmt
}

func (p *pass) reportUnreachable(flow *flowResult) {
	for _, s := range p.statements {
		if flow.reached[s.stmt] || s.outer != nil && !flow.reached[s.outer] {
			continue
		}
		p.reportNode(2317, s.stmt, "This command can never run, because every path to it exits, returns or loops forever first.")
	}
}

func checkUninvokedFunction(p *pass, decl *syntax.FuncDecl) {
	if !p.settings.extended {
		return
	}
	outer := p.enclosing[*syntax.FuncDecl]()
	p.withFlow(func(flow *flowResult) {
		if outer != nil && (p.coveredFunctions[outer] || flow.deadFunctions[outer] || parser.ComputedName(outer)) {
			if p.coveredFunctions == nil {
				p.coveredFunctions = map[*syntax.FuncDecl]bool{}
			}
			p.coveredFunctions[decl] = true
			return
		}
		if flow.deadFunctions[decl] {
			p.reportNode(2329, decl, "This function is never invoked, and the script cannot be sourced to call it later because it always exits first.")
		}
	})
}

func checkCallBeforeDefinition(p *pass, call *syntax.CallExpr) {
	if !p.settings.extended {
		return
	}
	name, ok := parser.CallName(call)
	if !ok {
		return
	}
	if _, defined := p.tree.FunctionNamed(name); !defined {
		return
	}
	p.withFlow(func(flow *flowResult) {
		if flow.forwardCall(call) {
			p.reportNode(2218, call, "This function is only defined further down, so it does not exist yet when this line runs; move the definition up.")
		}
	})
}

func checkStatusSource(p *pass, pe *syntax.ParamExp) {
	if !isStatusParam(pe) || !p.settings.extended {
		return
	}
	saved := p.assignments.along(p.stack, p.inAssignment)
	p.withFlow(func(flow *flowResult) {
		setters := flow.statusReads[pe]
		switch {
		case len(setters) == 0:
		case saved && !slices.ContainsFunc(setters, func(s *syntax.Stmt) bool { return p.readsOtherStatus(s, pe) }):
		case !slices.ContainsFunc(setters, func(s *syntax.Stmt) bool { return !isUnredirectedPrint(s) }):
			p.reportNode(2320, pe, "This $? is the status of echo or printf, not of the command before it; save $? in a variable first.")
		case !slices.ContainsFunc(setters, func(s *syntax.Stmt) bool { return !isTestCommand(s) }) &&
			slices.ContainsFunc(setters, func(s *syntax.Stmt) bool { return flow.controls(s, pe) }):
			p.reportNode(2319, pe, "This $? is the status of the preceding test, not of the command it checked; save $? in a variable first.")
		}
	})
}

func (r *flowResult) controls(setter *syntax.Stmt, pe *syntax.ParamExp) bool {
	region, ok := r.conditional[setter]
	return ok && region.Touches(parser.Offset(pe.Pos()))
}

func isStatusParam(pe *syntax.ParamExp) bool { return pe.Param != nil && pe.Param.Value == "?" }

func (sc *script) inAssignment(outer bool, path []syntax.Node) bool {
	switch n := above(path, 0).(type) {
	case *syntax.Assign:
		return true
	case *syntax.Word:
		if _, isCall := above(path, 1).(*syntax.CallExpr); isCall && sc.declarationWord(n) {
			return true
		}
	}
	return outer
}

func (sc *script) declarationWord(w *syntax.Word) bool {
	lead, ok := w.Parts[0].(*syntax.Lit)
	if !ok || !strings.Contains(lead.Value, "=") {
		return false
	}
	if sc.declarationWords == nil {
		sc.declarationWords = map[*syntax.Word]bool{}
		for i := range sc.tree.Definitions {
			if def := &sc.tree.Definitions[i]; def.Kind == parser.DefDeclare {
				if word, ok := def.Node.(*syntax.Word); ok {
					sc.declarationWords[word] = true
				}
			}
		}
	}
	return sc.declarationWords[w]
}

func (p *pass) readsOtherStatus(setter *syntax.Stmt, pe *syntax.ParamExp) bool {
	reads, known := p.setterReads[setter]
	if !known {
		reads = firstStatusReads(setter)
		if p.setterReads == nil {
			p.setterReads = map[*syntax.Stmt][2]*syntax.ParamExp{}
		}
		p.setterReads[setter] = reads
	}
	return slices.ContainsFunc(reads[:], func(read *syntax.ParamExp) bool { return read != nil && read != pe })
}

func firstStatusReads(stmt *syntax.Stmt) [2]*syntax.ParamExp {
	var reads [2]*syntax.ParamExp
	parser.Walk(stmt, func(n syntax.Node) bool {
		if pe, ok := n.(*syntax.ParamExp); ok && isStatusParam(pe) {
			if reads[0] == nil {
				reads[0] = pe
			} else {
				reads[1] = pe
			}
		}
		return reads[1] == nil
	})
	return reads
}

func isUnredirectedPrint(stmt *syntax.Stmt) bool {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(stmt.Redirs) > 0 {
		return false
	}
	c, ok := commandOf(call)
	if !ok {
		return false
	}
	switch path.Base(c.name) {
	case "echo", "printf":
		return true
	}
	return false
}

func checkNumericAppend(p *pass, a *syntax.Assign) {
	if !a.Append || !p.settings.extended {
		return
	}
	p.withFlow(func(flow *flowResult) {
		if fact := flow.appends[a]; fact.numeric && !fact.integer {
			p.reportNode(2324, a, "+= on a variable appends text, so this produces a longer string rather than a sum; use (( var += n )) to add.")
		}
	})
}
