package lint

import (
	"fmt"
	"runtime/debug"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

// pass runs the rules over one file. Rules ask the script and tell the
// reporter; the remaining fields hold what some of them gather while the tree
// is walked, to judge it once the walk is over.
type pass struct {
	script
	reporter

	flowChecks         []func(flow *flowResult)
	statements         []nestedStmt
	variables          variableUsage
	quoteTaint         map[string]textspan.Span
	emptinessTests     map[int]bool
	branches           pathMemo[*branch]
	assignmentBranches map[*syntax.Assign]*branch
	maskGuards         pathMemo[maskGuard]
	maskWalked         map[syntax.Node]bool
	lastSplit          testSplit
	disposals          *variableDisposals
	localStarts        map[string]map[parser.ScopeID]int
	stdinConsumers     map[*syntax.Stmt]string
	coveredFunctions   map[*syntax.FuncDecl]bool
	fileWords          map[*syntax.Stmt]*fileWords
	setterReads        map[*syntax.Stmt][2]*syntax.ParamExp
}

func newPass(tree *parser.Tree, imports []parser.Import, opts Options) *pass {
	directives := parseDirectives(tree)
	firstCommand := firstCommandStart(tree)
	settings := fileWideSettings(directives, firstCommand, opts)
	return &pass{
		openNodes: newOpenNodes(),

		tree: tree, imports: imports, sources: opts.Sources, sourcedByConvention: opts.SourcedByConvention, text: tree.Text(), dialect: tree.Dialect, bats: tree.Bats(),
		firstCommand: firstCommand, directives: directives,
		shellChosen:    shellChosen(opts.DialectSource, settings.shell),
		dialectGuessed: opts.DialectSource == DialectGuessed && !settings.shell,
		stmts:          make([]textspan.Span, 0, tree.Statements),
		parameters:     shelldocs.KnownParameters(tree.Shell),

		normalized:     opts.Normalized,
		sourced:        opts.Sourced,
		readByHost:     opts.ReadByHost,
		environment:    opts.Environment,
		sourcedOptions: sourcedOptions(opts.Sources),

		settings:  settings,
		variables: variableUsage{reads: make([]variableRead, 0, len(tree.References))},
	}
}

func (p *pass) run() {
	flow := p.startFlow()
	p.tree.WalkExpanding(p.tree.File, func(n syntax.Node) bool {
		if n == nil {
			p.leave()
			return true
		}
		if stmt, ok := n.(*syntax.Stmt); ok {
			if span, ok := p.tree.NodeSpan(stmt); ok {
				p.stmts = append(p.stmts, span)
			}
		}
		kind := nodeKindOf(n)
		for _, check := range nodeChecks[kind] {
			check(p, n)
		}
		commandChecks.visit(p, n)
		p.enter(n, kind)
		return true
	})
	result := flow()
	for _, check := range p.flowChecks {
		check(result)
	}
	for _, finish := range finishers {
		finish(p)
	}
}

type flowOutcome struct {
	result  *flowResult
	failure string
}

func (p *pass) startFlow() func() *flowResult {
	if !p.settings.extended {
		return func() *flowResult { return nil }
	}
	done := make(chan flowOutcome, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- flowOutcome{failure: fmt.Sprintf("%v\n%s", r, debug.Stack())}
			}
		}()
		done <- flowOutcome{result: analyzeFlow(p.tree, p.imports, p.bats, p.sourcedOptions)}
	}()
	return func() *flowResult {
		outcome := <-done
		if outcome.failure != "" {
			panic("lint: flow analysis failed: " + outcome.failure)
		}
		return outcome.result
	}
}

func (p *pass) withFlow(check func(flow *flowResult)) {
	if !p.settings.extended {
		check(nil)
		return
	}
	p.flowChecks = append(p.flowChecks, check)
}

func (p *pass) reportNode(code finding.Code, n syntax.Node, message string, fixes ...finding.Fix) {
	if span, ok := p.span(n); ok {
		p.report(code, span, message, fixes...)
	}
}
