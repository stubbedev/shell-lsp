package parser

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type builder struct {
	parsed      *Parsed
	text        string
	index       Index
	stack       []syntax.Node
	scopes      []ScopeID
	shells      []shellOpening
	closedAtEnd map[*syntax.Redirect]bool
	keys        []subscriptKey
	compounds   int
	namespaces  []string
	lang        dialect.Language
	dialect     dialect.Dialect
	features    dialect.Features
	expansions  *syntax.Parser
}

func buildIndex(parsed *Parsed, closedAtEnd map[*syntax.Redirect]bool, previous *Tree) Index {
	shell, text := parsed.Shell, parsed.text
	b := &builder{
		parsed:      parsed,
		lang:        shell.Lang(),
		dialect:     shell.Dialect,
		features:    shell.Features(),
		text:        text,
		closedAtEnd: closedAtEnd,
		index:       presized(previous, len(text)),
		scopes:      []ScopeID{FileScope},
	}
	b.index.Scopes = append(b.index.Scopes, Scope{Span: textspan.Span{Start: 0, End: len(text)}, Parent: FileScope})
	b.index.Shells = append(b.index.Shells, Shell{Span: textspan.Span{Start: 0, End: len(text)}, Parent: FileShell})
	b.shells = []shellOpening{{id: FileShell}}
	walkExpanding(parsed.File, b.visit, b.expansionWord)
	slices.SortStableFunc(b.index.Keywords, func(x, y Keyword) int { return x.Span.Start - y.Span.Start })
	slices.SortStableFunc(b.index.Comments, func(x, y Comment) int { return x.Span.Start - y.Span.Start })
	b.index.buildLookups()
	b.index.dropAssociativeKeys(b.keys, shell.Dialect)
	b.index.tighten()
	return b.index
}

func presized(previous *Tree, size int) Index {
	if previous == nil {
		kb := size/1024 + 1
		return Index{
			Definitions: make([]Definition, 0, 11*kb),
			References:  make([]Reference, 0, 18*kb),
			Commands:    make([]Command, 0, 24*kb),
			Keywords:    make([]Keyword, 0, 16*kb),
		}
	}
	p := previous.Index
	return Index{
		Scopes:      withRoomFor(p.Scopes),
		Shells:      withRoomFor(p.Shells),
		Functions:   withRoomFor(p.Functions),
		Definitions: withRoomFor(p.Definitions),
		References:  withRoomFor(p.References),
		Commands:    withRoomFor(p.Commands),
		Redirects:   withRoomFor(p.Redirects),
		Heredocs:    withRoomFor(p.Heredocs),
		Comments:    withRoomFor(p.Comments),
		Keywords:    withRoomFor(p.Keywords),
		Tests:       withRoomFor(p.Tests),
	}
}

func withRoomFor[T any](like []T) []T {
	if len(like) == 0 {
		return nil
	}
	return make([]T, 0, len(like)+len(like)/8+8)
}

func (b *builder) visit(node syntax.Node) bool {
	if node == nil {
		top := b.stack[len(b.stack)-1]
		b.stack = b.stack[:len(b.stack)-1]
		if decl, ok := b.parent().(*syntax.FuncDecl); ok && decl.Body == top {
			b.scopes = b.scopes[:len(b.scopes)-1]
		}
		if b.shells[len(b.shells)-1].node == top {
			b.shells = b.shells[:len(b.shells)-1]
		}
		switch {
		case compound(top):
			b.compounds--
		case isNamespace(top):
			b.namespaces = b.namespaces[:len(b.namespaces)-1]
		}
		return true
	}
	if !withinText(node, b.text) {
		return false
	}
	b.enter(node)
	b.openShell(node)
	switch n := node.(type) {
	case *syntax.ArrayExpr:
		if compound(n) {
			b.compounds++
		}
	case *syntax.NamespaceClause:
		b.namespaces = append(b.namespaces, n.Name.Value)
	}
	b.stack = append(b.stack, node)
	return true
}

func (b *builder) expansionWord(lit *syntax.Lit) *syntax.Word {
	if !unexpandable(b.text, lit) {
		return nil
	}
	if b.expansions == nil {
		b.expansions = syntax.NewParser(syntax.Variant(b.lang))
	}
	syntax.StartAt(uint(Offset(lit.ValuePos))+uint(len("${")), lit.ValuePos.Line(), lit.ValuePos.Col()+uint(len("${")))(b.expansions)
	inner := lit.Value[len("${") : len(lit.Value)-len("}")]
	word, err := b.expansions.ExpansionWord(strings.NewReader(inner))
	if err != nil || word == nil {
		return nil
	}
	if b.index.expansionWords == nil {
		b.index.expansionWords = map[*syntax.Lit]*syntax.Word{}
	}
	b.index.expansionWords[lit] = word
	return word
}

func withinText(node syntax.Node, text string) bool {
	switch n := node.(type) {
	case *syntax.BinaryArithm:
		if offset(n.OpPos) < len(text) {
			return true // without walking down a chain of operators for its start
		}
	case *syntax.BinaryTest:
		if offset(n.OpPos) < len(text) {
			return true
		}
	}
	pos := node.Pos()
	return !pos.IsValid() || offset(pos) < len(text)
}

func compound(node syntax.Node) bool {
	array, ok := node.(*syntax.ArrayExpr)
	return ok && len(array.Stmts) > 0
}

func isNamespace(node syntax.Node) bool {
	_, ok := node.(*syntax.NamespaceClause)
	return ok
}

func (b *builder) scope() ScopeID { return b.scopes[len(b.scopes)-1] }

type shellOpening struct {
	node syntax.Node
	id   ShellID
}

func (b *builder) openShell(node syntax.Node) {
	separate, bracketed := b.separateShell(node)
	if !separate || !node.Pos().IsValid() {
		return
	}
	span := b.span(node)
	if bracketed {
		span.Start = min(span.Start+1, span.End)
	}
	id := ShellID(len(b.index.Shells))
	b.index.Shells = append(b.index.Shells, Shell{Span: span, Parent: b.shells[len(b.shells)-1].id})
	b.shells = append(b.shells, shellOpening{node: node, id: id})
}

func (b *builder) separateShell(node syntax.Node) (separate, bracketed bool) {
	switch n := node.(type) {
	case *syntax.Subshell, *syntax.ProcSubst:
		return true, true
	case *syntax.CmdSubst:
		return !n.TempFile && !n.ReplyVar, true
	case *syntax.TestDecl:
		return true, false
	case *syntax.Stmt:
		if n.Background || n.Coprocess || n.Disown {
			return true, false
		}
		switch p := b.parent().(type) {
		case *syntax.CoprocClause:
			return true, false
		case *syntax.BinaryCmd:
			return (p.Op == syntax.Pipe || p.Op == syntax.PipeAll) && (n == p.X || !b.features.LastPipeInShell), false
		}
	}
	return false, false
}

func (b *builder) parent() syntax.Node {
	return lastNode(b.stack, 0)
}

func (b *builder) enter(node syntax.Node) {
	b.keywords(node)
	switch n := node.(type) {
	case *syntax.FuncDecl:
		b.function(n)
	case *syntax.TestDecl:
		b.test(n)
	case *syntax.CallExpr:
		b.call(n)
	case *syntax.DeclClause:
		b.declaration(n)
	case *syntax.ForClause:
		b.forClause(n)
	case *syntax.CoprocClause:
		b.coproc(n)
	case *syntax.ParamExp:
		b.paramExp(n)
		b.namesRead(ZshReads(n))
	case *syntax.FlagsArithm:
		b.namesRead(ZshReads(n))
	case *syntax.RepeatClause:
		b.literalArithmetic(n.Count)
	case *syntax.LetClause:
		b.quotedLet(n)
	case *syntax.Word:
		b.arithmeticWord(n)
	case *syntax.BinaryArithm:
		b.arithmeticAssign(n)
	case *syntax.UnaryArithm:
		if n.Op == syntax.Inc || n.Op == syntax.Dec {
			b.arithmeticDefinition(n.X, n)
		}
	case *syntax.Redirect:
		b.redirect(n)
	case *syntax.Comment:
		b.index.Comments = append(b.index.Comments, Comment{Span: b.span(n), Text: n.Text})
	case *syntax.Stmt:
		b.index.Statements++
	}
}

func (b *builder) span(n syntax.Node) textspan.Span {
	return spanWithin(offset(n.Pos()), n.End(), b.text)
}

func spanWithin(start int, end syntax.Pos, text string) textspan.Span {
	if !end.IsValid() {
		return textspan.Span{Start: start, End: len(text)}
	}
	return textspan.Span{Start: start, End: min(max(start, offset(end)), len(text))}
}
