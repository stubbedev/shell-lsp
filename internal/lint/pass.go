package lint

import (
	"fmt"
	"runtime/debug"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/dialect"
	"github.com/stubbedev/shell-lsp/internal/finding"
	"github.com/stubbedev/shell-lsp/internal/glob"
	"github.com/stubbedev/shell-lsp/internal/parser"
	"github.com/stubbedev/shell-lsp/internal/rule"
	"github.com/stubbedev/shell-lsp/internal/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/syntax"
)

type pass struct {
	tree            *parser.Tree
	imports         []parser.Import
	sources         []Source
	text            string
	dialect         dialect.Dialect
	bats            bool
	stack           []syntax.Node
	stmts           []parser.Span
	flowChecks      []func(flow *flowResult)
	statements      []nestedStmt
	untrustedValues *untrustedValues
	nameReads       *nameReads
	settings        fileWide
	findings        []finding.Finding
	aliases         map[string]aliasDefinition
	quoteTaint      map[string]parser.Span
	firstCommand    int
	directives      []directiveComment

	sourcedByConvention bool
	shellChosen         bool
	perShell            *shelloptions.PerShell
	sites               *[]glob.Site
	variables           variableUsage
	parameters          shelldocs.ParameterTable
	dialectGuessed      bool
	emptinessTests      map[int]bool
	implicitAssignments map[string]bool
	maskWalked          map[syntax.Node]bool
	braceScan           *braceScanner
	executed            *bool
	lastResolved        resolvedCall
	quotedHeredocs      map[int]bool
	assignmentArms      map[*syntax.Assign][]branchArm

	normalized     Normalized
	sourced        func(offset int) bool
	readByHost     func(offset int, name string) bool
	environment    []string
	sourcedOptions map[parser.Span]shelloptions.Effect
	probes         []finding.Finding
}

func newPass(tree *parser.Tree, imports []parser.Import, opts Options) *pass {
	directives := parseDirectives(tree)
	firstCommand := firstCommandStart(tree)
	settings := fileWideSettings(directives, firstCommand, opts)
	return &pass{
		tree: tree, imports: imports, sources: opts.Sources, sourcedByConvention: opts.SourcedByConvention, text: tree.Text(), dialect: tree.Dialect, bats: tree.Bats(),
		firstCommand: firstCommand, directives: directives,
		settings:       settings,
		shellChosen:    shellChosen(opts.DialectSource, settings.shell),
		dialectGuessed: opts.DialectSource == DialectGuessed && !settings.shell,
		stmts:          make([]parser.Span, 0, tree.Statements),
		variables:      variableUsage{reads: make([]variableRead, 0, len(tree.References))},
		parameters:     shelldocs.KnownParameters(tree.Shell),

		normalized:     opts.Normalized,
		sourced:        opts.Sourced,
		readByHost:     opts.ReadByHost,
		environment:    opts.Environment,
		sourcedOptions: sourcedOptions(opts.Sources),
	}
}

func (p *pass) run() {
	flow := p.startFlow()
	p.tree.WalkExpanding(p.tree.File, func(n syntax.Node) bool {
		if n == nil {
			p.stack = p.stack[:len(p.stack)-1]
			return true
		}
		if stmt, ok := n.(*syntax.Stmt); ok {
			if span, ok := p.tree.NodeSpan(stmt); ok {
				p.stmts = append(p.stmts, span)
			}
		}
		for _, check := range nodeChecks[nodeKindOf(n)] {
			check(p, n)
		}
		commandChecks.visit(p, n)
		p.stack = append(p.stack, n)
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

func (p *pass) parent() syntax.Node { return p.ancestor(0) }

func (p *pass) ancestor(depth int) syntax.Node {
	i := len(p.stack) - 1 - depth
	if i < 0 {
		return nil
	}
	return p.stack[i]
}

func (p *pass) span(n syntax.Node) (parser.Span, bool) { return p.tree.NodeSpan(n) }

func (p *pass) inSourcedFragment(n syntax.Node) bool {
	if p.sourced == nil {
		return false
	}
	span, ok := p.span(n)
	return ok && p.sourced(span.Start)
}

const maxExcerpt = 120

func (p *pass) excerpt(span parser.Span) string {
	text := p.spanText(span)
	if len(text) <= maxExcerpt {
		return text
	}
	cut := maxExcerpt
	for !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

func (p *pass) reportNode(code finding.Code, n syntax.Node, message string, fixes ...finding.Fix) {
	if span, ok := p.span(n); ok {
		p.report(code, span, message, fixes...)
	}
}

func (p *pass) report(code finding.Code, span parser.Span, message string, fixes ...finding.Fix) {
	p.reportWithSeverity(code, p.meta(code).Severity, span, message, fixes...)
}

func (p *pass) reportWithSeverity(code finding.Code, severity finding.Severity, span parser.Span, message string, fixes ...finding.Fix) {
	if !p.active(code) {
		return
	}
	p.findings = append(p.findings, finding.Finding{Code: code, Severity: severity, Tag: p.meta(code).Tag, Span: span, Message: message, Fixes: fixes})
}

func (p *pass) profileKeeps(f finding.Finding) bool {
	m := p.meta(f.Code)
	return p.settings.profile.Keeps(f, m, m.Optional != rule.NotOptional && p.settings.chosen(m.Optional))
}

func (p *pass) active(code finding.Code) bool {
	return p.settings.runs(p.meta(code).Optional)
}

func (p *pass) meta(code finding.Code) rule.Spec {
	m, ok := catalog[code]
	if !ok {
		panic(fmt.Sprintf("lint: %s is reported but missing from the catalog", code))
	}
	return m
}

func (p *pass) rootParseError() (parser.Error, bool) {
	if len(p.tree.Errors) == 0 {
		return parser.Error{}, false
	}
	return p.tree.Errors[0], true
}
