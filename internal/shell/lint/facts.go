package lint

import (
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/namemap"
)

// pathFacts holds what the rules know about the nodes above the walk.
type pathFacts struct {
	arithmetic       pathMemo[bool]
	functionBodies   pathMemo[bool]
	expansionIndexes pathMemo[bool]
	bracedOperands   pathMemo[bool]
	evaluators       pathMemo[bool]
	assignments      pathMemo[bool]
	conditions       pathMemo[bool]
	captures         pathMemo[bool]
	redirected       pathMemo[bool]
	returnedStatuses pathMemo[bool]
	scopingFunctions pathMemo[bool]
	shields          pathMemo[shield]
	jumps            pathMemo[jumpScope]
	followers        pathMemo[follower]
	enclosures       pathMemo[enclosure]
	exitLosses       pathMemo[exitLoss]
	errexitLosses    pathMemo[errexitLoss]
	lists            pathMemo[joinedList]
	pipelines        pathMemo[joinedList]
	whiles           pathMemo[*syntax.WhileClause]
	redirecting      pathMemo[*syntax.Stmt]
	prefixes         pathMemo[map[string]*prefixAssignment]
	loopVariables    pathMemo[namemap.Map[*syntax.ForClause]]
	valueLoops       pathMemo[namemap.Map[valueLoop]]
	restricted       pathMemo[namemap.Map[bool]]
}

// subtreeFacts holds what the rules know about the nodes below others.
type subtreeFacts struct {
	commandHolders      subtreeMemo
	errexitSetters      subtreeMemo
	emptyGuards         subtreeMemo
	defaults            subtreeMemo
	consumers           subtreeMemo
	outputSubstitutions subtreeMemo
	sideEffects         subtreeMemo
	statusReads         subtreeMemo
	testGroups          map[*syntax.Subshell]bool
	firstCommands       map[*syntax.FuncDecl]syntax.Command
}

// treeFacts holds what the rules gather from the whole file when one of them
// first asks.
type treeFacts struct {
	commandNames     map[string]bool
	definedAt        map[string][]int
	localsAt         map[string][]int
	valueReads       *valueReads
	declarationWords map[*syntax.Word]bool
	directoryStack   *directoryStack
}
