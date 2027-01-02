package lint

import (
	"strconv"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

const codeReassignedGlobal = finding.NativeBase + 2015

var globalReassignmentFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeReassignedGlobal: {Severity: finding.SeverityStyle, Optional: rule.OptionalGlobalReassignment},
	},
	nodes:  []nodeRule{onNode(recordAssignmentBranches)},
	finish: []func(*pass){checkGlobalReassignments},
}

func recordAssignmentBranches(p *pass, a *syntax.Assign) {
	if !p.active(codeReassignedGlobal) {
		return
	}
	innermost := p.branches.along(p.stack, enterBranch)
	if innermost == nil {
		return
	}
	if p.assignmentBranches == nil {
		p.assignmentBranches = map[*syntax.Assign]*branch{}
	}
	p.assignmentBranches[a] = innermost
}

func (p *pass) branchOf(def *parser.Definition) *branch {
	a, ok := def.Node.(*syntax.Assign)
	if !ok {
		return nil
	}
	return p.assignmentBranches[a]
}

func overwritesGlobal(def *parser.Definition) bool {
	switch def.Kind {
	case parser.DefAssign, parser.DefArithmetic:
		return true
	case parser.DefDeclare:
		a, ok := def.Node.(*syntax.Assign)
		return ok && !a.Naked
	case parser.DefCommandEnv, parser.DefLoop, parser.DefBuiltin, parser.DefDescriptor:
	}
	return false
}

func updatesItself(def *parser.Definition) bool {
	if def.AssignsElement() {
		return true
	}
	switch n := def.Node.(type) {
	case *syntax.Assign:
		return n.Append || n.Value != nil && readsVariable(n.Value, def.Name) || n.Array != nil && readsVariable(n.Array, def.Name)
	case *syntax.UnaryArithm:
		return true
	case *syntax.BinaryArithm:
		return n.Op != syntax.Assgn || readsVariable(n.Y, def.Name)
	}
	return false
}

func readsVariable(root syntax.Node, name string) bool {
	return parser.Any(root, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.ParamExp:
			return n.Param != nil && n.Param.Value == name
		case *syntax.Word:
			found, ok := parser.ArithmeticName(n)
			return ok && found == name
		}
		return false
	})
}

type topLevelWrites struct {
	first      *parser.Definition
	frozen     *parser.Definition
	overwrites branchedWrites
}

func (p *pass) topLevelWrites() map[string]*topLevelWrites {
	topLevel := map[string]*topLevelWrites{}
	for i := range p.tree.Definitions {
		def := &p.tree.Definitions[i]
		if def.Within != parser.FileScope || def.Kind == parser.DefCommandEnv || p.parameters.Has(def.Name) {
			continue
		}
		writes, known := topLevel[def.Name]
		if !known {
			writes = &topLevelWrites{first: def, overwrites: newBranchedWrites()}
			topLevel[def.Name] = writes
		}
		if writes.frozen == nil && def.Kind == parser.DefDeclare && def.Attrs.Has(parser.AttrReadonly) {
			writes.frozen = def
		}
	}
	return topLevel
}

func checkGlobalReassignments(p *pass) {
	if !p.active(codeReassignedGlobal) {
		return
	}
	topLevel := p.topLevelWrites()
	reported := map[string]map[parser.ScopeID]bool{}
	for i := range p.tree.Definitions {
		def := &p.tree.Definitions[i]
		writes, known := topLevel[def.Name]
		if !known {
			continue
		}
		if def.Within == parser.FileScope {
			p.checkTopLevelReassignment(i, writes)
			continue
		}
		if writes.frozen != nil || def.Local || !writesVariable(def.Kind) && !overwritesGlobal(def) || reported[def.Name][def.Within] || p.localBefore(*def) {
			continue
		}
		addScope(reported, def.Name, def.Within)
		fn, _ := p.tree.EnclosingFunction(def.Within)
		p.report(codeReassignedGlobal, def.NameSpan, fn.Name+" changes the global "+def.Name+", which the top level sets on line "+strconv.Itoa(p.tree.SourceLine(writes.first.Span.Start))+"; pass values in as arguments and out on standard output, or keep the global constant.")
	}
}

func (p *pass) checkTopLevelReassignment(write int, writes *topLevelWrites) {
	def := &p.tree.Definitions[write]
	if !overwritesGlobal(def) {
		return
	}
	earlier := writes.overwrites.add(write, p.branchOf(def))
	if earlier == noWrite || writes.frozen != nil && writes.frozen.Span.Start > def.Span.Start || updatesItself(def) {
		return
	}
	p.report(codeReassignedGlobal, def.NameSpan, def.Name+" is set again after line "+strconv.Itoa(p.tree.SourceLine(p.tree.Definitions[earlier].Span.Start))+"; a global that keeps one value can be made readonly, so give the new value its own name.")
}
