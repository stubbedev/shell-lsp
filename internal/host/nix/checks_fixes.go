package nix

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/host/nix/scope"
	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

func (c *checker) offer(title string, safety finding.Safety, edits ...textedit.Edit) []finding.Fix {
	for _, e := range edits {
		if c.commented(e.Start, e.End) {
			return nil
		}
	}
	return []finding.Fix{{Title: title, Safety: safety, Edits: edits}}
}

func (c *checker) commented(start, end int) bool {
	comments := c.tree.Comments
	i, _ := slices.BinarySearchFunc(comments, start, func(comment syntax.Comment, at int) int {
		return cmp.Compare(comment.Span.End, at+1)
	})
	return i < len(comments) && comments[i].Span.Start < end
}

func (c *checker) textOf(span syntax.Span) string { return c.tree.Text[span.Start:span.End] }

func (c *checker) skipBlank(at int) int {
	return skipBlank(c.tree.Text, at)
}

func skipBlank(text string, at int) int {
	return len(text) - len(strings.TrimLeft(text[at:], " \t\r\n"))
}

func (c *checker) separated(span syntax.Span, prefixed bool) bool {
	text := c.tree.Text
	before := prefixed || span.Start == 0 || strings.IndexByte(" \t\r\n([{=;", text[span.Start-1]) >= 0
	after := span.End == len(text) || strings.IndexByte(" \t\r\n)]},;.?", text[span.End]) >= 0
	return before && after
}

func (c *checker) withoutParens(p *syntax.Paren) []textedit.Edit {
	span, inner := p.Span(), p.Inner.Span()
	openEnd, closeStart := span.Start+1, span.End-1
	if strings.TrimSpace(c.textOf(syntax.Span{Start: openEnd, End: inner.Start})) == "" {
		openEnd = inner.Start
	}
	if strings.TrimSpace(c.textOf(syntax.Span{Start: inner.End, End: closeStart})) == "" {
		closeStart = inner.End
	}
	return []textedit.Edit{{Start: span.Start, End: openEnd}, {Start: closeStart, End: span.End}}
}

func (c *checker) removal(d *scope.Def) []finding.Fix {
	edits := make([]textedit.Edit, 0, len(d.Bindings))
	for _, b := range d.Bindings {
		switch b := b.(type) {
		case *syntax.Assign:
			edits = append(edits, c.statementRemoval(b.Span()))
		case *syntax.Inherit:
			edits = append(edits, c.inheritedRemoval(b, d))
		}
	}
	return c.offer("Remove `"+d.Name+"`", finding.Safe, edits...)
}

func (c *checker) statementRemoval(span syntax.Span) textedit.Edit {
	text := c.tree.Text
	if aloneOnItsLines(text, span) {
		return textedit.Edit{Start: textline.Start(text, span.Start), End: textline.Next(text, span.End)}
	}
	return textedit.Edit{Start: span.Start, End: span.End + len(text[span.End:]) - len(strings.TrimLeft(text[span.End:], " \t"))}
}

func aloneOnItsLines(text string, span syntax.Span) bool {
	const blanks = " \t\r\v\f"
	before := strings.TrimRight(text[:span.Start], blanks)
	after := strings.TrimLeft(text[span.End:], blanks)
	return (before == "" || before[len(before)-1] == char.Newline) && (after == "" || after[0] == char.Newline)
}

func startsAt[N syntax.Node](node N, offset int) int {
	return cmp.Compare(node.Span().Start, offset)
}

func (c *checker) inheritedRemoval(stmt *syntax.Inherit, d *scope.Def) textedit.Edit {
	if len(stmt.Attrs) == 1 {
		return c.statementRemoval(stmt.Span())
	}
	binder, _ := slices.BinarySearchFunc(d.Binders, stmt.Span().Start, startsAt)
	i, _ := slices.BinarySearchFunc(stmt.Attrs, d.Binders[binder].Span().Start, startsAt)
	if i == len(stmt.Attrs)-1 {
		return textedit.Edit{Start: stmt.Attrs[i-1].Span().End, End: stmt.Attrs[i].Span().End}
	}
	return textedit.Edit{Start: stmt.Attrs[i].Span().Start, End: stmt.Attrs[i+1].Span().Start}
}

func (c *checker) formalRemoval(p *syntax.PatternParam, i int) textedit.Edit {
	text := c.tree.Text
	span := p.Formals[i].Span()
	if comma := c.skipBlank(span.End); comma < len(text) && text[comma] == char.Comma {
		return textedit.Edit{Start: span.Start, End: c.skipBlank(comma + 1)}
	}
	if i > 0 {
		return textedit.Edit{Start: p.Formals[i-1].Span().End, End: span.End}
	}
	return textedit.Edit{Start: span.Start, End: c.skipBlank(span.End)}
}

func (c *checker) aliasRemoval(p *syntax.PatternParam) textedit.Edit {
	alias := p.Alias.Span()
	tokens := c.tree.TokensIn(p.Span())
	if p.AliasFirst {
		i := slices.IndexFunc(tokens, func(t syntax.Token) bool { return t.Kind == syntax.TokLBrace })
		return textedit.Edit{Start: alias.Start, End: tokens[i].Span().Start}
	}
	end := p.Span().Start
	for _, t := range tokens {
		if t.Kind == syntax.TokRBrace && t.Span().End <= alias.Start {
			end = t.Span().End
		}
	}
	return textedit.Edit{Start: end, End: alias.End}
}
