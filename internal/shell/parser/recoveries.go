package parser

import (
	"fmt"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

type recoveries struct {
	text  string
	stack []syntax.Node
	errs  []Error
}

func recoveryErrors(file *syntax.File, text string) []Error {
	r := &recoveries{text: text}
	Walk(file, r.visit)
	return r.errs
}

func (r *recoveries) visit(node syntax.Node) bool {
	if node == nil {
		r.stack = r.stack[:len(r.stack)-1]
		return true
	}
	if !withinText(node, r.text) {
		return false
	}
	r.recoveredClosers(node)
	switch n := node.(type) {
	case *syntax.Stmt:
		r.recoveredStmt(n)
	case *syntax.Lit:
		r.recoveredLit(n)
	case *syntax.BinaryCmd:
		if n.Y != nil && n.Y.Position.IsRecovered() {
			r.errorAt(n.OpPos, fmt.Sprintf("expected a command after %#q", n.Op.String()))
		}
	}
	r.stack = append(r.stack, node)
	return true
}

func (r *recoveries) parent() syntax.Node { return lastNode(r.stack, 0) }

func (r *recoveries) elseBranch(n *syntax.IfClause) bool {
	return IsElse(n) && isElseClause(lastNode(r.stack, 1), n)
}

func isElseClause(parent syntax.Node, n *syntax.IfClause) bool {
	outer, ok := parent.(*syntax.IfClause)
	return ok && outer.Else == n
}

func lastNode(stack []syntax.Node, above int) syntax.Node {
	if len(stack) <= above {
		return nil
	}
	return stack[len(stack)-1-above]
}

func (r *recoveries) recoveredStmt(n *syntax.Stmt) {
	if !n.Position.IsRecovered() {
		return
	}
	switch p := r.parent().(type) {
	case *syntax.BinaryCmd:
		return
	case *syntax.IfClause:
		keyword, name := p.ThenPos, "then"
		switch {
		case r.elseBranch(p):
			keyword, name = p.Position, "else"
		case p.Braces:
			name = "{"
		}
		r.emptyBody(keyword, p.Position, name)
		return
	case *syntax.WhileClause:
		open, _ := loopDelimiters(p.Braces)
		r.emptyBody(p.DoPos, p.WhilePos, open)
		return
	case *syntax.ForClause:
		open, _ := loopDelimiters(p.Braces)
		r.emptyBody(p.DoPos, p.ForPos, open)
		return
	case *syntax.RepeatClause:
		open, _ := loopDelimiters(p.Braces)
		r.emptyBody(p.DoPos, p.RepeatPos, open)
		return
	case *syntax.Block:
		r.emptyBody(p.Lbrace, p.Lbrace, "{")
		return
	case *syntax.Subshell:
		r.emptyBody(p.Lparen, p.Lparen, "(")
		return
	}
	r.errorAt(r.anchor(), "expected a command")
}

func (r *recoveries) emptyBody(keyword, fallback syntax.Pos, name string) {
	if keyword.IsValid() {
		r.errorAt(keyword, fmt.Sprintf("expected a command after %#q", name))
		return
	}
	r.errorAt(fallback, "expected a command")
}

func (r *recoveries) recoveredLit(n *syntax.Lit) {
	if !n.ValuePos.IsRecovered() {
		return
	}
	for _, node := range slices.Backward(r.stack) {
		switch p := node.(type) {
		case *syntax.Redirect:
			r.errorAt(p.OpPos, fmt.Sprintf("expected a word after %#q", p.Op.String()))
			return
		case *syntax.BinaryTest:
			r.errorAt(p.OpPos, fmt.Sprintf("expected a word after %#q", p.Op.String()))
			return
		case *syntax.UnaryTest:
			r.errorAt(p.OpPos, fmt.Sprintf("expected a word after %#q", p.Op.String()))
			return
		}
	}
	r.errorAt(r.anchor(), "expected a word")
}

func (r *recoveries) anchor() syntax.Pos {
	for _, node := range slices.Backward(r.stack) {
		if pos := node.Pos(); pos.IsValid() {
			return pos
		}
	}
	return syntax.Pos{}
}

func (r *recoveries) recoveredClosers(node syntax.Node) {
	switch n := node.(type) {
	case *syntax.IfClause:
		opener, isElse := "if", isElseClause(r.parent(), n)
		if isElse {
			opener = "elif"
		}
		r.missing(n.Position, n.ThenPos, opener, "then")
		if n.Braces {
			r.missing(n.Position, n.Rbrace, opener, "}")
		}
		if !isElse {
			r.missing(n.Position, n.FiPos, opener, "fi")
		}
	case *syntax.WhileClause:
		opener := "while"
		if n.Until {
			opener = "until"
		}
		open, closer := loopDelimiters(n.Braces)
		r.missing(n.WhilePos, n.DoPos, opener, open)
		r.missing(n.WhilePos, n.DonePos, opener, closer)
	case *syntax.RepeatClause:
		open, closer := loopDelimiters(n.Braces)
		r.missing(n.RepeatPos, n.DoPos, "repeat", open)
		r.missing(n.RepeatPos, n.DonePos, "repeat", closer)
	case *syntax.ForClause:
		opener := "for"
		switch {
		case n.Select:
			opener = "select"
		case n.Foreach:
			r.missing(n.ForPos, n.DonePos, "foreach", "end")
			return
		}
		open, closer := loopDelimiters(n.Braces)
		if stray := listedDo(n); stray != nil && n.DoPos.IsRecovered() {
			r.errorAt(stray.Pos(), listedDoMessage)
		} else {
			r.missing(n.ForPos, n.DoPos, opener, open)
		}
		r.missing(n.ForPos, n.DonePos, opener, closer)
	case *syntax.CaseClause:
		open, closer := "in", "esac"
		if n.Braces {
			open, closer = "{", "}"
		}
		r.missing(n.Case, n.In, "case", open)
		r.missing(n.Case, n.Esac, "case", closer)
	case *syntax.Block:
		r.missing(n.Lbrace, n.Rbrace, "{", "}")
	case *syntax.Subshell:
		r.missing(n.Lparen, n.Rparen, "(", ")")
	case *syntax.CmdSubst:
		opener, closer := "$(", ")"
		switch {
		case n.Backquotes:
			opener, closer = "`", "`"
		case n.TempFile, n.ReplyVar:
			opener, closer = "${", "}"
		}
		r.missing(n.Left, n.Right, opener, closer)
	case *syntax.ArithmExp:
		opener, closer := "$((", "))"
		if n.Bracket {
			opener, closer = "$[", "]"
		}
		r.missing(n.Left, n.Right, opener, closer)
	case *syntax.ArithmCmd:
		r.missing(n.Left, n.Right, "((", "))")
	case *syntax.ParamExp:
		if !n.Short {
			r.missing(n.Dollar, n.Rbrace, "${", "}")
		}
	case *syntax.DblQuoted:
		r.missing(n.Left, n.Right, `"`, `"`)
	case *syntax.SglQuoted:
		r.missing(n.Left, n.Right, "'", "'")
	case *syntax.TestClause:
		r.missing(n.Left, n.Right, "[[", "]]")
	case *syntax.ProcSubst:
		r.missing(n.OpPos, n.Rparen, n.Op.String(), ")")
	case *syntax.ArrayExpr:
		r.missing(n.Lparen, n.Rparen, "(", ")")
	case *syntax.ParenTest:
		r.missing(n.Lparen, n.Rparen, "(", ")")
	case *syntax.ParenArithm:
		r.missing(n.Lparen, n.Rparen, "(", ")")
	}
}

const listedDoMessage = "`do` needs a `;` or line break before it; here it is read as one more word of the list"

func listedDo(n *syntax.ForClause) *syntax.Word {
	iter, ok := n.Loop.(*syntax.WordIter)
	if !ok {
		return nil
	}
	for _, item := range slices.Backward(iter.Items) {
		if item.Lit() == "do" {
			return item
		}
	}
	return nil
}

func (r *recoveries) missing(anchor, closer syntax.Pos, opener, token string) {
	if closer.IsRecovered() {
		r.errorAt(anchor, fmt.Sprintf("missing %#q to match %#q", token, opener))
	}
}

func (r *recoveries) errorAt(pos syntax.Pos, message string) {
	if !pos.IsValid() {
		return
	}
	r.errs = append(r.errs, Error{Span: tokenSpan(r.text, offset(pos)), Kind: ErrSyntax, Message: message})
}
