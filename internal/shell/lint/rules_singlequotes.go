package lint

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/embedded/sed"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

var singleQuotesFamily = family{
	codes: map[finding.Code]rule.Spec{
		2016: {Severity: finding.SeverityInfo, Summary: "Single quotes keep $ and backticks literal, so nothing in them is expanded."},
	},
	nodes: []nodeRule{onNode(checkSingleQuotedExpansion)},
}

var (
	literalArguments = setOf(
		"trap", "sh", "bash", "ksh", "zsh", "ssh", "eval", "xprop", "alias", "sudo", "doas", "run0", "docker",
		"podman", "oc", "dpkg-query", "jq", "yq", "rename", "rg", "unset", "git filter-branch", "mumps -run %XCMD",
		"mumps -run LOOP%XCMD",
	)
	shellInterpreters       = setOf(dialect.Interpreters()...)
	shellOptionsWithName    = setOf("-o", "+o", "-O", "+O")
	dialectLiteralArguments = map[dialect.Dialect]map[string]bool{
		dialect.Zsh: setOf(
			"zstyle", "zmv", "zcp", "zln", "bindkey", "sched", "emulate",
			"_arguments", "_alternative", "_values", "_call_program",
		),
	}
)

const (
	evaluatingFlag          = 'e'
	sedExpansionPlaceholder = "1"
)

func checkSingleQuotedExpansion(p *pass, sq *syntax.SglQuoted) {
	if sq.Dollar || !strings.ContainsAny(sq.Value, "$`") || p.quotesPromptOrVariableName() || p.evaluatedByExpansion() || p.inGlobQualifier(sq) {
		return
	}
	name := p.quotingCommand()
	if literalArguments[name] || dialectLiteralArguments[p.dialect][name] || strings.HasSuffix(name, "awk") || strings.HasPrefix(name, "perl") || p.shellScriptArgument() {
		return
	}
	readByCommand := func(syntax.Node) bool { return false }
	if name == "sed" {
		readByCommand = p.sedLastLineAddress(sq)
	}
	if !p.expandsWhenDoubleQuoted(sq.Value, readByCommand) {
		return
	}
	if span, ok := p.span(sq); ok {
		p.report(2016, span, "Single quotes keep $ and backticks literal, so nothing is expanded here; use double quotes if expansion is intended.")
	}
}

// inGlobQualifier reports whether part belongs to a zsh glob qualifier, like the
// code in *(e:'[[ -s $REPLY ]]':), which zsh evaluates for each file.
func (sc *script) inGlobQualifier(part syntax.WordPart) bool {
	w, ok := sc.parent().(*syntax.Word)
	if !ok || sc.dialect != dialect.Zsh {
		return false
	}
	if sc.qualified.word != w {
		sc.qualified = qualifiedWord{word: w, parts: w.Parts[parser.GlobQualifiers(w, true):]}
	}
	qualifiers := sc.qualified.parts
	return len(qualifiers) > 0 && parser.Offset(part.Pos()) >= parser.Offset(qualifiers[0].Pos())
}

// qualifiedWord remembers the parts of a word which are its zsh glob qualifiers.
type qualifiedWord struct {
	word  *syntax.Word
	parts []syntax.WordPart
}

func (sc *script) shellScriptArgument() bool {
	call, ok := sc.nearestCommand().(*syntax.CallExpr)
	word, isWord := sc.parent().(*syntax.Word)
	if !ok || !isWord {
		return false
	}
	i, found := argumentIndex(call, word)
	if !found || i == 0 {
		return false
	}
	option, _ := parser.Literal(call.Args[i-1])
	return scriptFlag(option) && sc.interpreterOptionsOf(call)[i-1]
}

// interpreterOptions remembers, for the arguments of the last command asked
// about, which ones stand where a shell named before them reads an option.
type interpreterOptions struct {
	call *syntax.CallExpr
	at   []bool
}

func (sc *script) interpreterOptionsOf(call *syntax.CallExpr) []bool {
	if sc.interpreterOptions.call == call {
		return sc.interpreterOptions.at
	}
	at := make([]bool, len(call.Args)+2)
	for i, w := range call.Args {
		value, _ := parser.Literal(w)
		switch {
		case !at[i]:
		case shellOptionsWithName[value]:
			at[i+2] = true
		case strings.HasPrefix(value, "-"), strings.HasPrefix(value, "+"):
			at[i+1] = true
		}
		if shellInterpreters[path.Base(value)] {
			at[i+1] = true
		}
	}
	sc.interpreterOptions = interpreterOptions{call: call, at: at}
	return at
}

func scriptFlag(option string) bool {
	letters, ok := strings.CutPrefix(option, "-")
	return ok && strings.ContainsRune(letters, 'c') && !strings.ContainsFunc(letters, func(r rune) bool {
		return !char.Letter(r)
	})
}

func (sc *script) sedLastLineAddress(sq *syntax.SglQuoted) func(syntax.Node) bool {
	word, ok := sc.parent().(*syntax.Word)
	if !ok {
		panic(fmt.Sprintf("lint: the single-quoted text at offset %d sits in a %T, not a word", parser.Offset(sq.Pos()), sc.parent()))
	}
	sedScript := sc.sedScriptOf(word)
	start := sedScript.starts[partIndex(word.Parts, sq)]
	return func(n syntax.Node) bool {
		at := start
		switch n := n.(type) {
		case *syntax.ParamExp:
			at += parser.Offset(n.Dollar)
		case *syntax.CmdSubst:
			if !n.TempFile {
				return false
			}
			at += parser.Offset(n.Left)
		default:
			return false
		}
		_, addresses := slices.BinarySearch(sedScript.lastLines, at)
		return addresses
	}
}

// sedScript remembers where the parts of the last word asked about start in the
// sed script they make up, and where that addresses the last line.
type sedScript struct {
	word      *syntax.Word
	starts    []int
	lastLines []int
}

func (sc *script) sedScriptOf(word *syntax.Word) sedScript {
	if sc.sedScript.word == word {
		return sc.sedScript
	}
	var text strings.Builder
	starts, ends := make([]int, len(word.Parts)), make([]int, len(word.Parts))
	for i := range word.Parts {
		starts[i] = text.Len()
		part, _ := parser.Text(&syntax.Word{Parts: word.Parts[i : i+1]}, sedExpansionPlaceholder)
		text.WriteString(part)
		ends[i] = text.Len()
	}
	sc.sedScript = sedScript{word: word, starts: starts, lastLines: sed.LastLineAddresses(text.String(), ends)}
	return sc.sedScript
}

func (sc *script) expandsWhenDoubleQuoted(text string, readByCommand func(syntax.Node) bool) bool {
	word, err := parser.ParseDocument(text, sc.tree.Lang())
	if err != nil {
		return false
	}
	found := false
	parser.Walk(word, func(n syntax.Node) bool {
		if found {
			return false
		}
		expands, closed := doubleQuotedExpansion(n)
		found = expands && closed && !readByCommand(n)
		return closed
	})
	return found
}

func doubleQuotedExpansion(n syntax.Node) (expands, closed bool) {
	switch n := n.(type) {
	case *syntax.ParamExp:
		if n.Short {
			return namesParameterDirectly(n), true
		}
		return true, parser.Closed(n.Rbrace)
	case *syntax.CmdSubst:
		return !n.Backquotes || len(n.Stmts) > 0, parser.Closed(n.Right)
	case *syntax.ArithmExp:
		return !n.Bracket, parser.Closed(n.Right)
	}
	return false, true
}

func namesParameterDirectly(pe *syntax.ParamExp) bool {
	kind, _ := parser.ParamKindOf(pe.Param.Value)
	named := kind == parser.ParamName || kind == parser.ParamPositional || kind == parser.ParamZero
	return named && parser.Offset(pe.Param.Pos()) == parser.Offset(pe.Dollar)+len("$")
}

func (sc *script) evaluatedByExpansion() bool {
	return sc.inside(kindParamExp) && sc.evaluators.along(sc.stack, evaluates)
}

func evaluates(outer bool, path []syntax.Node) bool {
	pe, ok := above(path, 0).(*syntax.ParamExp)
	return outer || ok && hasParameterFlag(pe, evaluatingFlag)
}

func (sc *script) quotesPromptOrVariableName() bool {
	for depth := range 2 {
		switch a := sc.ancestor(depth).(type) {
		case *syntax.Assign:
			if a.Name != nil && sc.parameters.Is(a.Name.Value, shelldocs.PromptParameter) {
				return true
			}
		case *syntax.UnaryTest:
			if a.Op == syntax.TsVarSet {
				return true
			}
		case *syntax.CallExpr:
			word, ok := sc.ancestor(0).(*syntax.Word)
			return ok && sc.namesTestedVariable(a, word)
		}
	}
	return false
}

func (sc *script) quotingCommand() string {
	call, ok := sc.nearestCommand().(*syntax.CallExpr)
	if !ok {
		return ""
	}
	command, ok := sc.resolved(call)
	if !ok || !command.literal {
		return ""
	}
	name, rest := path.Base(command.name), command.args
	switch name {
	case "find":
		return execActionName(rest)
	case "git":
		if len(rest) > 0 && rest[0].Lit() == "filter-branch" {
			return "git filter-branch"
		}
	case "mumps":
		if len(rest) > 1 && rest[0].Lit() == "-run" {
			return "mumps -run " + rest[1].Lit()
		}
	}
	return name
}

func execActionName(args []*syntax.Word) string {
	for i, a := range args[:max(len(args)-1, 0)] {
		if !findExecActions[a.Lit()] {
			continue
		}
		if name, ok := parser.Literal(args[i+1]); ok {
			return path.Base(name)
		}
		break
	}
	return "find"
}
