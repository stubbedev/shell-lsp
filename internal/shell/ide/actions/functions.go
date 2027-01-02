package actions

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func functionHeaderAt(s *site) (*syntax.FuncDecl, bool) {
	for _, located := range slices.Backward(s.pathAt()) {
		fn, ok := located.Node.(*syntax.FuncDecl)
		if !ok {
			continue
		}
		if fn.Name == nil || fn.Body == nil || s.sel.Start >= parser.Offset(fn.Body.Pos()) {
			return nil, false
		}
		return fn, true
	}
	return nil, false
}

func toggleFunctionKeyword(s *site) (Change, bool) {
	d := s.Tree.Dialect
	fn, ok := functionHeaderAt(s)
	if !ok || d == dialect.Ksh {
		return Change{}, false
	}
	text := s.Tree.Text()
	name := litSpan(fn.Name)
	parens, hasParens := emptyParens(text, name.End)
	header := textspan.Span{Start: parser.Offset(fn.Position), End: name.End}
	if hasParens && fn.Parens {
		header.End = parens
	}
	if s.sel.Start < header.Start || s.sel.End > header.End {
		return Change{}, false
	}
	if fn.RsrvWord && fn.Body.Cmd != nil {
		return Change{Title: "Declare " + fn.Name.Value + "() without the function keyword", Edits: lint.FunctionKeywordRemoval(fn)}, true
	}
	keyword, known := shelldocs.Keyword("function")
	if _, block := fn.Body.Cmd.(*syntax.Block); !block || !known || !keyword.In(s.Tree.Shell) {
		return Change{}, false
	}
	if !hasParens {
		return Change{}, false
	}
	removal := textedit.Edit{Start: name.End, End: parens}
	if parens < len(text) && !strings.ContainsRune(" \t\n", rune(text[parens])) {
		removal.NewText = " "
	}
	return Change{Title: "Declare " + fn.Name.Value + " with the function keyword", Edits: []textedit.Edit{
		{Start: name.Start, End: name.Start, NewText: "function "},
		removal,
	}}, true
}

func emptyParens(text string, at int) (int, bool) {
	at += len(leadingSpace(text, at))
	if at >= len(text) || text[at] != char.LeftParen {
		return 0, false
	}
	at++
	at += len(leadingSpace(text, at))
	if at >= len(text) || text[at] != char.RightParen {
		return 0, false
	}
	return at + 1, true
}
