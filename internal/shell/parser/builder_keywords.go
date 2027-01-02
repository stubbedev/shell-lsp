package parser

import (
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func (b *builder) keywords(node syntax.Node) {
	switch n := node.(type) {
	case *syntax.IfClause:
		switch isElse := isElseClause(b.parent(), n); {
		case isElse && IsElse(n):
			b.keyword("else", n.Position)
		case isElse:
			b.keyword("elif", n.Position)
		default:
			b.keyword("if", n.Position)
			b.keyword("fi", n.FiPos)
		}
		if !n.Braces {
			b.keyword("then", n.ThenPos)
		}
	case *syntax.WhileClause:
		name := "while"
		if n.Until {
			name = "until"
		}
		b.keyword(name, n.WhilePos)
		b.loopKeywords(n.Braces, n.DoPos, n.DonePos)
	case *syntax.TryClause:
		b.keyword("always", n.AlwaysPos)
	case *syntax.NamespaceClause:
		b.keyword("namespace", n.Namespace)
	case *syntax.RepeatClause:
		b.keyword("repeat", n.RepeatPos)
		b.loopKeywords(n.Braces, n.DoPos, n.DonePos)
	case *syntax.ForClause:
		name := "for"
		switch {
		case n.Select:
			name = "select"
		case n.Foreach:
			name = "foreach"
		}
		b.keyword(name, n.ForPos)
		if iter, ok := n.Loop.(*syntax.WordIter); ok {
			b.keyword("in", iter.InPos)
		}
		if n.Foreach {
			b.keyword("end", n.DonePos)
		} else {
			b.loopKeywords(n.Braces, n.DoPos, n.DonePos)
		}
	case *syntax.CaseClause:
		b.keyword("case", n.Case)
		if !n.Braces {
			b.keyword("in", n.In)
			b.keyword("esac", n.Esac)
		}
	case *syntax.FuncDecl:
		if n.RsrvWord {
			b.keyword("function", n.Position)
		}
	case *syntax.TestClause:
		b.keyword("[[", n.Left)
		b.keyword("]]", n.Right)
	case *syntax.TimeClause:
		b.keyword("time", n.Time)
	case *syntax.CoprocClause:
		b.keyword("coproc", n.Coproc)
	case *syntax.Stmt:
		if (n.Negated || n.CancelledBangs > 0) && n.Position.IsValid() {
			b.keyword("!", n.Position)
		}
	}
}

func (b *builder) loopKeywords(braces bool, doPos, donePos syntax.Pos) {
	if braces {
		return
	}
	b.keyword("do", doPos)
	b.keyword("done", donePos)
}

func (b *builder) keyword(name string, pos syntax.Pos) {
	if !pos.IsValid() {
		return
	}
	start := offset(pos)
	b.index.Keywords = append(b.index.Keywords, Keyword{Name: name, Span: textspan.Span{Start: start, End: start + len(name)}})
}
