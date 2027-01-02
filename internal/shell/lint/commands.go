package lint

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/builtin/getopt"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type command struct {
	call    *syntax.CallExpr
	decl    *syntax.DeclClause
	name    string
	word    *syntax.Word
	args    []*syntax.Word
	builtin bool
}

type matching uint8

const (
	matchExact matching = iota
	matchBase
)

type commandRule struct {
	match matching
	names []string
	check func(p *pass, c command)
}

type commandDispatch struct {
	exact map[string][]func(*pass, command)
	base  map[string][]func(*pass, command)
}

func newCommandDispatch(rules []commandRule) commandDispatch {
	d := commandDispatch{exact: map[string][]func(*pass, command){}, base: map[string][]func(*pass, command){}}
	for _, r := range rules {
		table := d.exact
		if r.match == matchBase {
			table = d.base
		}
		for _, name := range r.names {
			table[name] = append(table[name], r.check)
		}
	}
	return d
}

func (d commandDispatch) visit(p *pass, n syntax.Node) {
	var c command
	switch n := n.(type) {
	case *syntax.CallExpr:
		found, ok := commandOf(n)
		if !ok {
			return
		}
		c = found
	case *syntax.DeclClause:
		c = declarationOf(n)
	default:
		return
	}
	if !c.builtin {
		for _, check := range d.base[path.Base(c.name)] {
			check(p, c)
		}
	}
	if strings.Contains(c.name, "/") {
		return
	}
	for _, check := range d.exact[c.name] {
		check(p, c)
	}
}

func declarationOf(decl *syntax.DeclClause) command {
	c := command{decl: decl, name: decl.Variant.Value}
	for _, a := range decl.Args {
		if a.Naked && a.Name == nil {
			c.args = append(c.args, a.Value)
		}
	}
	return c
}

func (c command) nameNode() syntax.Node {
	if c.decl != nil {
		return c.decl.Variant
	}
	return c.word
}

func commandOf(call *syntax.CallExpr) (command, bool) {
	name, ok := parser.CallName(call)
	if !ok {
		return command{}, false
	}
	c := command{call: call, name: name, word: call.Args[0], args: call.Args[1:]}
	if name == "builtin" && len(call.Args) > 1 {
		if inner, ok := parser.Literal(call.Args[1]); ok {
			c.name, c.word, c.args, c.builtin = inner, call.Args[1], call.Args[2:], true
		}
	}
	return c, true
}

func (c command) is(names ...string) bool {
	return !strings.Contains(c.name, "/") && slices.Contains(names, c.name)
}

func (c command) isBase(names ...string) bool {
	return !c.builtin && slices.Contains(names, path.Base(c.name))
}

func (c command) literalArgs() ([]string, bool) {
	out := make([]string, len(c.args))
	for i, a := range c.args {
		lit, ok := parser.Literal(a)
		if !ok {
			return nil, false
		}
		out[i] = lit
	}
	return out, true
}

func literalIn(w *syntax.Word, set map[string]bool) bool {
	lit, ok := parser.Literal(w)
	return ok && set[lit]
}

type options = getopt.Parsed[*syntax.Word]

func parseOptions(name string, args []*syntax.Word) options {
	return getopt.Commands[path.Base(name)].Parse(args, parser.Literal)
}

func (c command) options() options { return parseOptions(c.name, c.args) }

func argumentIs(opt getopt.Option[*syntax.Word], values ...string) bool {
	value, ok := opt.Argument.Text(parser.Literal)
	return ok && slices.Contains(values, value)
}

func (sc *script) mayExpandToSeveralWords(w *syntax.Word) bool {
	if sc.isGlob(w) || qualifiedGlob(w, true) || hasBraceExpansion(w) {
		return true
	}
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.ParamExp:
			return true
		case *syntax.Lit:
			if sc.tree.Unexpandable(part) {
				return true
			}
		case *syntax.DblQuoted:
			if slices.ContainsFunc(part.Parts, sc.isSeveralWordsInQuotes) {
				return true
			}
		}
	}
	return false
}

func (sc *script) isSeveralWordsInQuotes(part syntax.WordPart) bool {
	switch part := part.(type) {
	case *syntax.ParamExp:
		return kindOf(part) == expandsElements || part.Excl || keepsElementsApart(part)
	case *syntax.Lit:
		e, ok := unparsedExpansionOf(sc.tree, part)
		return ok && e.kind() == expandsElements
	}
	return false
}

func keepsElementsApart(pe *syntax.ParamExp) bool {
	return pe.Flags() != nil && strings.IndexByte(pe.Flags().Value, char.At) >= 0
}

func soleBareExpansion(w *syntax.Word) (*syntax.ParamExp, bool) {
	pe, ok := parser.SoleParam(w)
	if !ok || !parser.IsPlainParam(pe) {
		return nil, false
	}
	return pe, true
}

func soleCommandOutput(w *syntax.Word) bool {
	cs, ok := parser.SolePart(w).(*syntax.CmdSubst)
	return ok && !cs.TempFile && !cs.ReplyVar && len(cs.Stmts) == 1 && cs.Stmts[0].Cmd != nil
}

func hasBraceExpansion(w *syntax.Word) bool {
	split := &syntax.Word{Parts: w.Parts}
	if !syntax.SplitBraces(split) {
		return false
	}
	return slices.ContainsFunc(split.Parts, func(part syntax.WordPart) bool {
		brace, ok := part.(*syntax.BraceExp)
		return ok && (brace.Sequence || len(brace.Elems) > 1)
	})
}

type resolvedCommand struct {
	word    *syntax.Word
	name    string
	literal bool
	args    []*syntax.Word
}

func resolveAt(words []*syntax.Word, i int) resolvedCommand {
	name, literal := parser.Literal(words[i])
	return resolvedCommand{word: words[i], name: name, literal: literal, args: words[i+1:]}
}

func resolveThrough(wrappers parser.Wrappers, words []*syntax.Word) (resolvedCommand, bool) {
	i := wrappers.Start(words)
	if i < 0 {
		return resolvedCommand{}, false
	}
	return resolveAt(words, i), true
}

type resolvedCall struct {
	call     *syntax.CallExpr
	command  resolvedCommand
	resolved bool
}

func (sc *script) resolved(call *syntax.CallExpr) (resolvedCommand, bool) {
	if sc.lastResolved.call != call {
		command, ok := resolveThrough(parser.Wrappers{Bats: sc.bats}, call.Args)
		sc.lastResolved = resolvedCall{call: call, command: command, resolved: ok}
	}
	return sc.lastResolved.command, sc.lastResolved.resolved
}

func (sc *script) runs(words []*syntax.Word) (resolvedCommand, bool) {
	command, ok := resolveThrough(sc.tree.Runners(), words)
	return command, ok && command.literal
}

func (sc *script) isGlob(w *syntax.Word) bool { return scanGlob(sc.expandableWord(w), true) }

func (sc *script) hasBracketGlob(w *syntax.Word) bool { return scanGlob(sc.expandableWord(w), false) }

func isLiteralGlob(w *syntax.Word) bool {
	return parser.HasLiteralGlob(w.Parts[:parser.GlobQualifiers(w, true)])
}

func qualifiedGlob(w *syntax.Word, bare bool) bool {
	return parser.GlobQualifiers(w, bare) < len(w.Parts)
}

func scanGlob(w *syntax.Word, wildcards bool) bool {
	return parser.HasGlob(w.Parts[:parser.GlobQualifiers(w, true)], wildcards)
}

func pipelineStages(stmt *syntax.Stmt, into []*syntax.Stmt) []*syntax.Stmt {
	if bin, ok := stmt.Cmd.(*syntax.BinaryCmd); ok && pipes(bin.Op) {
		return pipelineStages(bin.Y, pipelineStages(bin.X, into))
	}
	return append(into, stmt)
}

func pipes(op syntax.BinCmdOperator) bool { return op == syntax.Pipe || op == syntax.PipeAll }

// precedingStage gives the stage which feeds the innermost open statement, or
// nil if that starts a pipeline or is in none.
func (sc *script) precedingStage() *syntax.Stmt {
	stmt, ok := sc.parent().(*syntax.Stmt)
	for depth := 1; ok; depth += 2 {
		bin, joined := sc.ancestor(depth).(*syntax.BinaryCmd)
		if !joined || !pipes(bin.Op) {
			return nil
		}
		if bin.Y == stmt {
			return lastStage(bin.X)
		}
		stmt, ok = sc.ancestor(depth + 1).(*syntax.Stmt)
	}
	return nil
}

func lastStage(stmt *syntax.Stmt) *syntax.Stmt {
	for {
		bin, ok := stmt.Cmd.(*syntax.BinaryCmd)
		if !ok || !pipes(bin.Op) {
			return stmt
		}
		stmt = bin.Y
	}
}

// joinedList is a list of commands joined by operators: the statement at its
// top and the node which holds that.
type joinedList struct {
	top   *syntax.Stmt
	owner syntax.Node
}

func outermostList(outer joinedList, path []syntax.Node) joinedList {
	return outermostJoined(outer, path, func(syntax.BinCmdOperator) bool { return true })
}

func outermostPipeline(outer joinedList, path []syntax.Node) joinedList {
	return outermostJoined(outer, path, pipes)
}

func outermostJoined(outer joinedList, path []syntax.Node, joins func(syntax.BinCmdOperator) bool) joinedList {
	switch n := above(path, 0).(type) {
	case *syntax.BinaryCmd:
		if joins(n.Op) {
			return outer
		}
	case *syntax.Stmt:
		if outer.top != nil {
			return outer
		}
		return joinedList{top: n, owner: above(path, 1)}
	}
	return joinedList{}
}
