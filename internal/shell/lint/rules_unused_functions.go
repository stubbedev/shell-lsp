package lint

import (
	"maps"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

const codeUnusedFunction = finding.NativeBase + 2001

var unusedFunctionsFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeUnusedFunction: {Severity: finding.SeverityStyle, Tag: finding.TagUnnecessary},
	},
	finish: []func(*pass){checkUnusedFunctions},
}

const kshMathFunctions = ".sh.math."

var shellHooks = setOf(
	"command_not_found_handle", "command_not_found_handler",
	"precmd", "preexec", "chpwd", "periodic", "zshaddhistory", "zshexit",
)

var functionIntrospection = map[string][]string{
	"compgen": {"-A"},
	"declare": {"-f", "-F"},
	"typeset": {"-f", "-F"},
}

type usageRegion struct {
	words    map[string]bool
	prefixes []string
	dynamic  bool
}

func newRegion() *usageRegion { return &usageRegion{words: map[string]bool{}} }

type functionUsage struct {
	top    *usageRegion
	bodies map[*syntax.FuncDecl]*usageRegion
}

var interactiveCommands = setOf("bind", "bindkey", "compdef", "compinit", "complete", "promptinit", "add-zsh-hook")

func checkUnusedFunctions(p *pass) {
	if len(p.tree.Functions) == 0 || !p.executedScript() {
		return
	}
	usage := p.collectUsage(p.tree, true)
	for _, source := range p.sources {
		usage.top.merge(p.collectUsage(source.Tree, false).top)
	}
	used, complete := reachableFunctions(p.tree.Functions, usage)
	if !complete {
		return
	}
	for _, fn := range p.tree.Functions {
		if fn.Decl == nil || used[fn.Decl] || p.callableByAnyName(fn) || shellHooks[fn.Name] || strings.HasPrefix(fn.Name, "TRAP") || kshDiscipline(fn.Name) {
			continue
		}
		p.report(codeUnusedFunction, fn.NameSpan, fn.Name+" is never called: nothing in this script, or in the files it sources, runs it.")
	}
}

// callableByAnyName reports whether the name of fn says nothing about what
// calls it: an expansion computes another of its names, or zsh expands the
// name itself, as in `function {start,stop}_it { ...; }`.
func (sc *script) callableByAnyName(fn parser.Function) bool {
	return parser.ComputedName(fn.Decl) || sc.dialect == dialect.Zsh && strings.ContainsAny(fn.Name, "{*?[")
}

func (sc *script) executedScript() bool {
	if sc.executed == nil {
		executed := sc.runsAsScript()
		sc.executed = &executed
	}
	return *sc.executed
}

func (sc *script) runsAsScript() bool {
	if sc.bats || sc.sourcedByConvention || sc.sourceable() || sc.libraryShaped() || sc.configuresInteractiveShell() {
		return false
	}
	_, executable := dialect.Interpreter(sc.text)
	return executable
}

func kshDiscipline(name string) bool {
	return strings.Contains(name, ".") && !strings.HasPrefix(name, kshMathFunctions)
}

var sourcedMarkers = []string{"BASH_SOURCE", "ZSH_EVAL_CONTEXT", "zsh_eval_context", "(%):-%N", "(%):-%x"}

func (sc *script) sourceable() bool {
	if slices.ContainsFunc(sourcedMarkers, func(marker string) bool { return strings.Contains(sc.text, marker) }) {
		return true
	}
	for _, stmt := range sc.tree.File.Stmts {
		if call, ok := stmt.Cmd.(*syntax.CallExpr); ok {
			if name, _ := parser.CallName(call); name == "return" {
				return true
			}
		}
	}
	return mentionsScriptName(sc.text) && comparesScriptName(sc.tree.File)
}

var scriptNameSpellings = []string{"$0", "${0", "${!0", "${#0", "${("}

func mentionsScriptName(text string) bool {
	return slices.ContainsFunc(scriptNameSpellings, func(spelling string) bool { return strings.Contains(text, spelling) })
}

func (sc *script) configuresInteractiveShell() bool {
	return slices.ContainsFunc(sc.tree.Commands, func(c parser.Command) bool { return interactiveCommands[c.Name] })
}

func comparesScriptName(root syntax.Node) bool {
	return parser.Any(root, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CaseClause:
			return isScriptName(n.Word)
		case *syntax.BinaryTest:
			x, _ := n.X.(*syntax.Word)
			y, _ := n.Y.(*syntax.Word)
			return isScriptName(x) || isScriptName(y)
		case *syntax.CallExpr:
			name, _ := parser.CallName(n)
			return (name == "test" || name == "[") && slices.ContainsFunc(n.Args[1:], isScriptName)
		}
		return false
	})
}

func isScriptName(w *syntax.Word) bool {
	if w == nil {
		return false
	}
	pe, ok := parser.SoleParam(w)
	if !ok {
		return false
	}
	kind, _ := parser.ParamKindOf(pe.Param.Value)
	return kind == parser.ParamZero
}

var setupCommands = setOf(":", "true", "export", "readonly", "declare", "typeset", "local", "set", "shopt", "unset",
	"trap", "alias", "umask", "source", ".", "test", "[", "return", "hash", "builtin", "command", "setopt", "autoload", "zmodload")

func (sc *script) libraryShaped() bool {
	return !slices.ContainsFunc(sc.tree.File.Stmts, func(stmt *syntax.Stmt) bool { return !sc.setupStatement(stmt) })
}

func (sc *script) setupStatement(stmt *syntax.Stmt) bool {
	switch cmd := stmt.Cmd.(type) {
	case *syntax.FuncDecl, *syntax.DeclClause, *syntax.TestClause, *syntax.ArithmCmd:
		return true
	case *syntax.CallExpr:
		return sc.setupCall(cmd)
	case *syntax.BinaryCmd:
		return sc.setupStatement(cmd.X) && sc.setupStatement(cmd.Y)
	case *syntax.Block:
		return sc.setupStatements(cmd.Stmts)
	case *syntax.IfClause:
		for clause := cmd; clause != nil; clause = clause.Else {
			if !sc.setupStatements(clause.Cond) || !sc.setupStatements(clause.Then) {
				return false
			}
		}
		return true
	case *syntax.ForClause:
		return sc.setupStatements(cmd.Do)
	case *syntax.RepeatClause:
		return sc.setupStatements(cmd.Do)
	case *syntax.TryClause:
		return sc.setupStatements(cmd.Try.Stmts) && sc.setupStatements(cmd.Always.Stmts)
	case *syntax.CaseClause:
		return !slices.ContainsFunc(cmd.Items, func(item *syntax.CaseItem) bool { return !sc.setupStatements(item.Stmts) })
	}
	return false
}

func (sc *script) setupStatements(stmts []*syntax.Stmt) bool {
	return !slices.ContainsFunc(stmts, func(stmt *syntax.Stmt) bool { return !sc.setupStatement(stmt) })
}

func (sc *script) setupCall(call *syntax.CallExpr) bool {
	if len(call.Args) == 0 {
		return true
	}
	name, ok := parser.Literal(call.Args[0])
	if !ok {
		return false
	}
	if setupCommands[name] {
		return true
	}
	if _, own := sc.tree.FunctionNamed(name); !own {
		return false
	}
	return !slices.ContainsFunc(call.Args[1:], forwardsArguments)
}

func forwardsArguments(w *syntax.Word) bool {
	return parser.Any(w, func(n syntax.Node) bool {
		pe, ok := n.(*syntax.ParamExp)
		return ok && readsPositional(pe)
	})
}

func (r *usageRegion) merge(o *usageRegion) {
	for w := range o.words {
		r.words[w] = true
	}
	r.prefixes = append(r.prefixes, o.prefixes...)
	r.dynamic = r.dynamic || o.dynamic
}

func (sc *script) collectUsage(tree *parser.Tree, attributeBodies bool) functionUsage {
	usage := functionUsage{top: newRegion(), bodies: map[*syntax.FuncDecl]*usageRegion{}}
	var regions []*usageRegion
	current := func() *usageRegion {
		if len(regions) == 0 {
			return usage.top
		}
		return regions[len(regions)-1]
	}
	var stack []syntax.Node
	tree.WalkExpanding(tree.File, func(n syntax.Node) bool {
		if n == nil {
			if _, ok := stack[len(stack)-1].(*syntax.FuncDecl); ok && attributeBodies {
				regions = regions[:len(regions)-1]
			}
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch n := n.(type) {
		case *syntax.FuncDecl:
			if attributeBodies {
				region := newRegion()
				usage.bodies[n] = region
				regions = append(regions, region)
			}
		case *syntax.CallExpr:
			sc.noteCommand(current(), n)
		case *syntax.CallArithm:
			current().words[n.Name.Value] = true
			current().words[kshMathFunctions+n.Name.Value] = true
		case *syntax.Word:
			if text, ok := parser.Literal(n); ok {
				current().words[text] = true
			}
			for token := range literalTokens(n) {
				current().words[token] = true
			}
		}
		return true
	})
	return usage
}

func (sc *script) noteCommand(region *usageRegion, call *syntax.CallExpr) {
	if len(call.Args) == 0 {
		return
	}
	command, ok := sc.resolved(call)
	if !ok {
		return
	}
	name := command.name
	if !command.literal {
		if lit, ok := command.word.Parts[0].(*syntax.Lit); ok && lit.Value != "" {
			region.prefixes = append(region.prefixes, lit.Value)
			return
		}
		region.dynamic = true
		return
	}
	flags, introspects := functionIntrospection[name]
	if name == "eval" || introspects && introspectsFunctions(call, flags) {
		region.dynamic = true
	}
}

func introspectsFunctions(call *syntax.CallExpr, flags []string) bool {
	for _, arg := range call.Args[1:] {
		lit, ok := parser.Literal(arg)
		if !ok {
			return true
		}
		for _, flag := range flags {
			if lit == flag || strings.HasPrefix(lit, "-") && strings.Contains(lit, strings.TrimPrefix(flag, "-")) {
				return true
			}
		}
	}
	return false
}

func literalTokens(w *syntax.Word) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		var visit func(parts []syntax.WordPart) bool
		visit = func(parts []syntax.WordPart) bool {
			for _, part := range parts {
				var text string
				switch part := part.(type) {
				case *syntax.Lit:
					text = part.Value
				case *syntax.SglQuoted:
					text = part.Value
				case *syntax.DblQuoted:
					if !visit(part.Parts) {
						return false
					}
					continue
				default:
					continue
				}
				for _, token := range strings.FieldsFunc(text, isTokenBoundary) {
					if !yield(token) {
						return false
					}
				}
			}
			return true
		}
		visit(w.Parts)
	}
}

func isTokenBoundary(r rune) bool {
	return strings.ContainsRune(" \t\n;|&()<>`'\"${}=,!*?[]#\\", r)
}

func reachableFunctions(functions []parser.Function, usage functionUsage) (map[*syntax.FuncDecl]bool, bool) {
	byName := map[string][]*syntax.FuncDecl{}
	for _, fn := range functions {
		if fn.Decl == nil {
			continue
		}
		byName[fn.Name] = append(byName[fn.Name], fn.Decl)
		if fn.Namespace != "" {
			qualified := "." + fn.Namespace + "." + fn.Name
			byName[qualified] = append(byName[qualified], fn.Decl)
		}
	}
	used := map[*syntax.FuncDecl]bool{}
	pending := []*usageRegion{usage.top}
	use := func(name string) {
		for _, decl := range byName[name] {
			if used[decl] {
				continue
			}
			used[decl] = true
			if body, walked := usage.bodies[decl]; walked {
				pending = append(pending, body)
			}
		}
		delete(byName, name)
	}
	var names unusedNames
	for len(pending) > 0 {
		region := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if region.dynamic {
			return nil, false
		}
		for word := range region.words {
			use(word)
		}
		if len(region.prefixes) == 0 {
			continue
		}
		if names == nil {
			names = slices.Sorted(maps.Keys(byName))
		}
		for _, prefix := range region.prefixes {
			names.take(prefix, use)
		}
	}
	return used, true
}

// unusedNames holds in order the names which no prefix has matched yet.
type unusedNames []string

func (n *unusedNames) take(prefix string, use func(name string)) {
	from, _ := slices.BinarySearch(*n, prefix)
	to := from
	for to < len(*n) && strings.HasPrefix((*n)[to], prefix) {
		use((*n)[to])
		to++
	}
	if to > from {
		*n = slices.Delete(*n, from, to)
	}
}

func hasAnyPrefix(name string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
