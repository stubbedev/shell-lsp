package lint

import (
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/shell/analysis/glob"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

// script answers questions about the file being checked and about where in it
// the walk is. It cannot report, so a method on it is free of findings.
type script struct {
	tree                *parser.Tree
	imports             []parser.Import
	sources             []Source
	text                string
	dialect             dialect.Dialect
	bats                bool
	firstCommand        int
	directives          []directiveComment
	shellChosen         bool
	dialectGuessed      bool
	sourcedByConvention bool
	parameters          shelldocs.ParameterTable
	normalized          Normalized
	sourced             func(offset int) bool
	readByHost          func(offset int, name string) bool
	environment         []string
	sourcedOptions      map[textspan.Span]shelloptions.Effect

	openNodes
	stmts []textspan.Span

	pathFacts
	subtreeFacts
	treeFacts

	untrustedValues     *untrustedValues
	nameReads           *nameReads
	aliases             map[string]aliasDefinition
	perShell            *shelloptions.PerShell
	sites               *[]glob.Site
	extGlobEnablers     *shelloptions.Enablers
	topLevel            *[]topLevelStatement
	implicitAssignments map[string]bool
	braceScan           *braceScanner
	executed            *bool
	lastResolved        resolvedCall
	interpreterOptions  interpreterOptions
	column              columnCursor
	sedScript           sedScript
	testChain           testChain
	qualified           qualifiedWord
	quotedHeredocs      map[int]bool
	namedSources        map[int]string
}

const maxExcerpt = 120

func (sc *script) parent() syntax.Node { return sc.ancestor(0) }

func (sc *script) ancestor(depth int) syntax.Node {
	return above(sc.stack, depth)
}

func (sc *script) span(n syntax.Node) (textspan.Span, bool) { return sc.tree.NodeSpan(n) }

func (sc *script) inSourcedFragment(n syntax.Node) bool {
	if sc.sourced == nil {
		return false
	}
	span, ok := sc.span(n)
	return ok && sc.sourced(span.Start)
}

func (sc *script) excerpt(span textspan.Span) string {
	text := sc.spanText(span)
	if len(text) <= maxExcerpt {
		return text
	}
	cut := maxExcerpt
	for !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

func (sc *script) rootParseError() (parser.Error, bool) {
	if len(sc.tree.Errors) == 0 {
		return parser.Error{}, false
	}
	return sc.tree.Errors[0], true
}
