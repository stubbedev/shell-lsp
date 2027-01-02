package actions

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type movable struct {
	name string
	stmt textspan.Span
}

func movableFunction(s *site) (movable, bool) {
	decl, ok := functionHeaderAt(s)
	if !ok {
		return movable{}, false
	}
	path := s.pathAt()
	i := slices.IndexFunc(path, func(located parser.Located) bool { return located.Node == decl })
	if i < 2 {
		return movable{}, false
	}
	if _, top := path[i-2].Node.(*syntax.File); !top {
		return movable{}, false
	}
	defined := 0
	for _, fn := range s.Tree.Functions {
		if fn.Name == decl.Name.Value {
			defined++
		}
	}
	stmt := path[i-1].Span
	text := s.Tree.Text()
	if defined != 1 || !textline.Owns(text, stmt.Start, stmt.End) {
		return movable{}, false
	}
	return movable{name: decl.Name.Value, stmt: stmt}, true
}

func moveTargets(s *site) []string {
	if _, ok := movableFunction(s); !ok {
		return nil
	}
	var uris []string
	for _, src := range s.sources() {
		if !slices.Contains(uris, src.URI) {
			uris = append(uris, src.URI)
		}
	}
	return uris
}

func moveFunction(s *site) (Change, bool) {
	m, ok := movableFunction(s)
	if !ok {
		return Change{}, false
	}
	i := slices.IndexFunc(s.sources(), func(src Source) bool {
		_, defined := src.Tree.FunctionNamed(m.name)
		return src.URI == s.target && !defined && sourcedBefore(s.Tree, src.Command, m.stmt.Start)
	})
	if i < 0 {
		return Change{}, false
	}
	src := s.sources()[i]
	text := s.Tree.Text()
	start := textline.CommentBlockStart(text, textline.Start(text, m.stmt.Start))
	end := textline.End(text, m.stmt.End)
	if !runsIn(src.Tree.Dialect, s.Tree.Dialect, text[start:end]) {
		return Change{}, false
	}
	removeEnd := textline.Next(text, end)
	if blankLineAt(text, removeEnd) && (start == 0 || blankLineAt(text, textline.Start(text, start-1))) {
		removeEnd = textline.Next(text, removeEnd)
	}
	target := src.Tree.Text()
	insert := text[start:end] + "\n"
	if target != "" && !strings.HasSuffix(target, "\n\n") {
		insert = "\n" + insert
		if !strings.HasSuffix(target, "\n") {
			insert = "\n" + insert
		}
	}
	return Change{
		Title:  "Move " + m.name + " to " + src.Name,
		Edits:  []textedit.Edit{{Start: start, End: removeEnd}},
		Others: []FileEdits{{URI: src.URI, Edits: []textedit.Edit{{Start: len(target), End: len(target), NewText: insert}}}},
	}, true
}

func runsIn(target, from dialect.Dialect, code string) bool {
	if target == from {
		return true
	}
	tree := parser.Parse(code, target)
	if len(tree.Errors) > 0 {
		return false
	}
	return !slices.ContainsFunc(lint.Check(tree, nil, lint.Options{DialectSource: lint.DialectForced}), func(f finding.Finding) bool { return f.Code.Portability() })
}

func blankLineAt(text string, at int) bool {
	return at < len(text) && textline.BlankAfter(text, at)
}

func sourcedBefore(tree *parser.Tree, cmd parser.Command, at int) bool {
	if cmd.Span.End > at {
		return false
	}
	for _, stmt := range tree.File.Stmts {
		first := stmt
		for {
			bin, ok := first.Cmd.(*syntax.BinaryCmd)
			if !ok || (bin.Op != syntax.AndStmt && bin.Op != syntax.OrStmt) {
				break
			}
			first = bin.X
		}
		call, ok := first.Cmd.(*syntax.CallExpr)
		if !ok || stmt.Background || stmt.Coprocess || first.Background {
			continue
		}
		if span, ok := tree.NodeSpan(call); ok && span == cmd.Span {
			return true
		}
	}
	return false
}
