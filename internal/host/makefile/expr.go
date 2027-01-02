package makefile

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type NodeKind uint8

const (
	NodeText NodeKind = iota
	NodeReference
	NodeCall
	NodeSubstitution
)

type Node struct {
	Kind         NodeKind
	Span         Span
	Name         Expr
	Args         []Expr
	Braced       bool
	Unbalanced   bool
	Unterminated bool
}

type Expr struct {
	Span  Span
	Nodes []Node
}

func (e Expr) Literal(text string) (string, bool) {
	var sb strings.Builder
	for _, n := range e.Nodes {
		if n.Kind != NodeText {
			return "", false
		}
		sb.WriteString(text[n.Span.Start:n.Span.End])
	}
	return sb.String(), true
}

func (e Expr) Dynamic() bool {
	for _, n := range e.Nodes {
		if n.Kind != NodeText {
			return true
		}
	}
	return false
}

func (n Node) open() bool { return n.Unbalanced || n.Unterminated }

func (n Node) unexpanded() Span {
	if n.Kind == NodeSubstitution {
		return Span{Start: n.Name.Span.End, End: n.Span.End}
	}
	return n.Span
}

func plain(s Span) Expr { return Expr{Span: s, Nodes: []Node{{Kind: NodeText, Span: s}}} }

func Walk(e Expr, visit func(Node) bool) {
	for _, n := range e.Nodes {
		if !visit(n) {
			continue
		}
		Walk(n.Name, visit)
		for _, a := range n.Args {
			Walk(a, visit)
		}
	}
}

// deepNesting is the level of references below which their ends are looked up
// in closings: every level above it reads the whole of what it holds.
const deepNesting = 8

type closing struct{ first, balanced int }

// closings holds the ends of the brackets of a range by their start. Without
// any, the end of a bracket is found by reading on from it.
type closings map[int]closing

func closingsOf(text string, start, end int) closings {
	out := closings{}
	for _, open := range []byte{char.LeftParen, char.LeftBrace} {
		var nested, unclosed []int
		for i := start; i < end; i++ {
			switch text[i] {
			case open:
				out[i] = closing{first: -1, balanced: -1}
				nested, unclosed = append(nested, i), append(unclosed, i)
			case closer(open):
				for _, at := range unclosed {
					out[at] = closing{first: i, balanced: -1}
				}
				unclosed = unclosed[:0]
				if n := len(nested); n > 0 {
					out[nested[n-1]] = closing{first: out[nested[n-1]].first, balanced: i}
					nested = nested[:n-1]
				}
			}
		}
	}
	return out
}

func within(at, end int) int {
	if at >= end {
		return -1
	}
	return at
}

func (c closings) first(text string, open, end int) int {
	if known, ok := c[open]; ok {
		return within(known.first, end)
	}
	return firstClosing(text, open, end)
}

func (c closings) balanced(text string, open, end int) int {
	if known, ok := c[open]; ok {
		return within(known.balanced, end)
	}
	return balanced(text, open, end)
}

type exprParser struct {
	text     string
	errors   *[]Error
	depth    int
	closings closings
}

func (p exprParser) parse(start, end int) Expr {
	e := Expr{Span: Span{Start: start, End: end}}
	text := start
	flush := func(at int) {
		if at > text {
			e.Nodes = append(e.Nodes, Node{Kind: NodeText, Span: Span{Start: text, End: at}})
		}
	}
	for i := start; i < end; i++ {
		if p.text[i] != char.Dollar {
			continue
		}
		if i+1 >= end {
			break
		}
		switch next := p.text[i+1]; next {
		case char.Dollar:
			i++
		case char.LeftParen, char.LeftBrace:
			flush(i)
			n, after := p.reference(i, end)
			e.Nodes = append(e.Nodes, n)
			text = after
			i = after - 1
		default:
			flush(i)
			after := p.closings.referenceEnd(p.text, i, end)
			n := Node{Kind: NodeReference, Span: Span{Start: i, End: after}}
			n.Name = plain(Span{Start: after - 1, End: after})
			e.Nodes = append(e.Nodes, n)
			text = after
			i = after - 1
		}
	}
	flush(end)
	return e
}

func (c closings) closing(text string, open, end int) (int, bool) {
	if _, ok := functionName(text, open+1, end); ok {
		return c.balanced(text, open, end), false
	}
	first := c.first(text, open, end)
	if first < 0 || strings.IndexByte(text[open+1:first], char.Dollar) < 0 {
		return first, false
	}
	if closing := c.balanced(text, open, end); closing >= 0 {
		return closing, false
	}
	return end, true
}

func closer(open byte) byte {
	if open == char.LeftBrace {
		return char.RightBrace
	}
	return char.RightParen
}

func firstClosing(text string, open, end int) int {
	at := strings.IndexByte(text[open+1:end], closer(text[open]))
	if at < 0 {
		return -1
	}
	return open + 1 + at
}

func balanced(text string, open, end int) int {
	closeByte := closer(text[open])
	depth := 1
	for j := open + 1; j < end; j++ {
		switch text[j] {
		case text[open]:
			depth++
		case closeByte:
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func functionName(text string, start, end int) (int, bool) {
	nameEnd := start
	for nameEnd < end && (char.Lower(text[nameEnd]) || text[nameEnd] == char.Minus) {
		nameEnd++
	}
	if nameEnd == start || nameEnd >= end || text[nameEnd] != char.Space && text[nameEnd] != char.Tab || !builtinFunction(text[start:nameEnd]) {
		return 0, false
	}
	return nameEnd, true
}

func (c closings) referenceEnd(text string, dollar, end int) int {
	if dollar+1 >= end {
		return end
	}
	if strings.HasPrefix(text[dollar+1:end], `\#`) {
		return dollar + 3
	}
	if next := text[dollar+1]; next != char.LeftParen && next != char.LeftBrace {
		return dollar + 2
	}
	if closing, unbalanced := c.closing(text, dollar+1, end); closing >= 0 && !unbalanced {
		return closing + 1
	}
	return end
}

func (p exprParser) reference(dollar, end int) (Node, int) {
	if p.depth++; p.depth == deepNesting {
		p.closings = closingsOf(p.text, dollar, end)
	}
	closing, unbalanced := p.closings.closing(p.text, dollar+1, end)
	inner := dollar + 2
	n := Node{Kind: NodeReference, Braced: true}
	if closing < 0 {
		*p.errors = append(*p.errors, Error{Span: Span{Start: dollar, End: min(dollar+2, end)}, Message: "this variable reference is not closed on the same logical line", Kind: ErrUnterminated})
		n.Span, n.Unterminated = Span{Start: dollar, End: end}, true
		n.Name = p.parse(inner, end)
		return n, end
	}
	if unbalanced {
		n.Span, n.Unbalanced = Span{Start: dollar, End: end}, true
		n.Name = plain(Span{Start: inner, End: end})
		first := p.closings.first(p.text, dollar+1, end)
		if name, pattern, ok := strings.Cut(p.text[inner:first], ":"); ok {
			if from, _, ok := strings.Cut(pattern, "="); ok {
				colon := inner + len(name)
				equals := colon + 1 + len(from)
				n.Kind, n.Name = NodeSubstitution, plain(Span{Start: inner, End: colon})
				n.Args = []Expr{plain(Span{Start: colon + 1, End: equals}), plain(Span{Start: equals + 1, End: first})}
			}
		}
		return n, end
	}
	n.Span = Span{Start: dollar, End: closing + 1}
	open := p.text[dollar+1]
	if name, args, ok := p.call(inner, closing, open); ok {
		n.Kind, n.Name, n.Args = NodeCall, name, args
		return n, closing + 1
	}
	if colon := p.outsideReferences(inner, closing, char.Colon); colon >= 0 {
		if equals := p.outsideReferences(colon+1, closing, char.Equals); equals >= 0 {
			n.Kind = NodeSubstitution
			n.Name = p.parse(inner, colon)
			n.Args = []Expr{p.parse(colon+1, equals), p.parse(equals+1, closing)}
			return n, closing + 1
		}
	}
	n.Name = p.parse(inner, closing)
	return n, closing + 1
}

func (p exprParser) call(start, end int, open byte) (Expr, []Expr, bool) {
	nameEnd, ok := functionName(p.text, start, end)
	if !ok {
		return Expr{}, nil, false
	}
	name := plain(Span{Start: start, End: nameEnd})
	from := nameEnd
	for from < end && (p.text[from] == char.Space || p.text[from] == char.Tab) {
		from++
	}
	var args []Expr
	for {
		comma := p.separator(from, end, open)
		if comma < 0 {
			return name, append(args, p.parse(from, end)), true
		}
		args = append(args, p.parse(from, comma))
		from = comma + 1
	}
}

func (p exprParser) outsideReferences(start, end int, stop byte) int {
	for i := start; i < end; i++ {
		switch p.text[i] {
		case char.Dollar:
			i = p.closings.referenceEnd(p.text, i, end) - 1
		case stop:
			return i
		}
	}
	return -1
}

func (p exprParser) separator(start, end int, open byte) int {
	closeByte := closer(open)
	depth := 0
	for i := start; i < end; i++ {
		switch c := p.text[i]; {
		case c == open:
			if known, ok := p.closings[i]; ok {
				if known.balanced < 0 || known.balanced >= end {
					return -1
				}
				i = known.balanced
				continue
			}
			depth++
		case c == closeByte:
			depth--
		case c == char.Comma && depth == 0:
			return i
		}
	}
	return -1
}
