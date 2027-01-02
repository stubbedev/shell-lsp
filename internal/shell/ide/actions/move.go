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

// move is what the offers to move one function to each sourced file share.
type move struct {
	movable
	destinations []string
	sources      map[string]Source
	runsIn       map[dialect.Dialect]bool
}

func moveAt(s *site) (move, bool) {
	found, ok := movableFunction(s)
	if !ok {
		return move{}, false
	}
	m := move{movable: found, sources: map[string]Source{}, runsIn: map[dialect.Dialect]bool{}}
	always := unconditionalCommands(s.Tree, found.stmt.Start)
	listed := map[string]bool{}
	for _, src := range s.sources() {
		if !listed[src.URI] {
			listed[src.URI] = true
			m.destinations = append(m.destinations, src.URI)
		}
		_, defined := src.Tree.FunctionNamed(m.name)
		if _, chosen := m.sources[src.URI]; !chosen && !defined && always[src.Command.Span] {
			m.sources[src.URI] = src
		}
	}
	return m, true
}

func moveTargets(s *site) []string {
	m, _ := s.move()
	return m.destinations
}

func moveFunction(s *site) (Change, bool) {
	m, ok := s.move()
	if !ok {
		return Change{}, false
	}
	src, ok := m.sources[s.target]
	if !ok {
		return Change{}, false
	}
	text := s.Tree.Text()
	start := textline.CommentBlockStart(text, textline.Start(text, m.stmt.Start))
	end := textline.End(text, m.stmt.End)
	runs, known := m.runsIn[src.Tree.Dialect]
	if !known {
		runs = runsIn(src.Tree.Dialect, s.Tree.Dialect, text[start:end])
		m.runsIn[src.Tree.Dialect] = runs
	}
	if !runs {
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

func unconditionalCommands(tree *parser.Tree, before int) map[textspan.Span]bool {
	commands := map[textspan.Span]bool{}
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
		if span, ok := tree.NodeSpan(call); ok && span.End <= before {
			commands[span] = true
		}
	}
	return commands
}
