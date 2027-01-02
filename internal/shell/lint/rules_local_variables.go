package lint

import (
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
)

const codeImplicitGlobal = finding.NativeBase + 2014

var localVariablesFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeImplicitGlobal: {Severity: finding.SeverityStyle, Optional: rule.OptionalLocalVariables},
	},
	finish: []func(*pass){checkImplicitGlobals},
}

type variableScopes struct {
	assigned map[string]map[parser.ScopeID]bool
	declared map[string]bool
	// shared holds the names which a sourced file uses, or which a scope reads
	// without assigning them.
	shared map[string]bool
}

func (sc *script) variableScopes() variableScopes {
	v := variableScopes{assigned: map[string]map[parser.ScopeID]bool{}, declared: map[string]bool{}, shared: map[string]bool{}}
	for _, def := range sc.tree.Definitions {
		switch {
		case def.Kind == parser.DefCommandEnv || def.Local:
		case def.Kind == parser.DefDeclare:
			v.declared[def.Name] = true
		default:
			addScope(v.assigned, def.Name, def.Within)
		}
	}
	for _, ref := range sc.tree.References {
		if !v.assigned[ref.Name][ref.Within] {
			v.shared[ref.Name] = true
		}
	}
	for _, imp := range sc.imports {
		for _, def := range imp.Tree.Definitions {
			v.shared[def.Name] = true
		}
		for _, ref := range imp.Tree.References {
			v.shared[ref.Name] = true
		}
	}
	return v
}

func addScope(table map[string]map[parser.ScopeID]bool, name string, scope parser.ScopeID) {
	if table[name] == nil {
		table[name] = map[parser.ScopeID]bool{}
	}
	table[name][scope] = true
}

func writesVariable(kind parser.DefinitionKind) bool {
	switch kind {
	case parser.DefAssign, parser.DefLoop, parser.DefArithmetic, parser.DefBuiltin:
		return true
	case parser.DefCommandEnv, parser.DefDeclare, parser.DefDescriptor:
	}
	return false
}

func checkImplicitGlobals(p *pass) {
	hasLocal := p.tree.Features().Local
	if !p.active(codeImplicitGlobal) || !hasLocal && p.dialect != dialect.Ksh {
		return
	}
	scopes := p.variableScopes()
	reported := map[string]map[parser.ScopeID]bool{}
	for _, def := range p.tree.Definitions {
		if def.Within == parser.FileScope || def.Local || !writesVariable(def.Kind) || p.parameters.Has(def.Name) ||
			scopes.declared[def.Name] || scopes.assigned[def.Name][parser.FileScope] || reported[def.Name][def.Within] ||
			scopes.shared[def.Name] || p.localBefore(def) {
			continue
		}
		fn, _ := p.tree.EnclosingFunction(def.Within)
		keyword := "local"
		if !hasLocal {
			if fn.Decl == nil || !fn.Decl.RsrvWord {
				continue
			}
			keyword = "typeset"
		}
		addScope(reported, def.Name, def.Within)
		p.report(codeImplicitGlobal, def.NameSpan, def.Name+" is assigned in "+fn.Name+" without being declared "+keyword+", so it changes or creates a global variable; add "+keyword+" "+def.Name+" at the start of the function.")
	}
}

func (p *pass) localBefore(def parser.Definition) bool {
	starts := p.localDeclarations()[def.Name]
	if len(starts) == 0 {
		return false
	}
	for scope := def.Within; ; scope = p.tree.Scopes[scope].Parent {
		if start, ok := starts[scope]; ok && (scope != def.Within || start <= def.Span.Start) {
			return true
		}
		if scope == parser.FileScope {
			return false
		}
	}
}

func (p *pass) localDeclarations() map[string]map[parser.ScopeID]int {
	if p.localStarts != nil {
		return p.localStarts
	}
	p.localStarts = map[string]map[parser.ScopeID]int{}
	for i := range p.tree.Definitions {
		def := &p.tree.Definitions[i]
		if !def.Local {
			continue
		}
		starts := p.localStarts[def.Name]
		if starts == nil {
			starts = map[parser.ScopeID]int{}
			p.localStarts[def.Name] = starts
		}
		if start, known := starts[def.Within]; !known || def.Span.Start < start {
			starts[def.Within] = def.Span.Start
		}
	}
	return p.localStarts
}
