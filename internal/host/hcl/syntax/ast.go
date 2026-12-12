package syntax

import "strings"

type File struct {
	Text   string
	Tokens []Token
	Body   *Body
	Errors []Error
}

type Body struct {
	Span  Span
	Items []Item
}

type Item interface {
	ItemSpan() Span
	item()
}

type Ident struct {
	Name string
	Span Span
}

type Attribute struct {
	Name  Ident
	Value Expr
	Span  Span
}

type Label struct {
	Name   string
	Span   Span
	Quoted bool
}

type Block struct {
	Type   Ident
	Labels []Label
	Open   Span
	Close  Span
	Body   *Body
	Span   Span
}

func (a *Attribute) ItemSpan() Span { return a.Span }
func (*Attribute) item()            {}
func (b *Block) ItemSpan() Span     { return b.Span }
func (*Block) item()                {}

func (b *Body) Attributes() []*Attribute {
	var out []*Attribute
	for _, it := range b.Items {
		if a, ok := it.(*Attribute); ok {
			out = append(out, a)
		}
	}
	return out
}

func (b *Body) Blocks() []*Block {
	var out []*Block
	for _, it := range b.Items {
		if bl, ok := it.(*Block); ok {
			out = append(out, bl)
		}
	}
	return out
}

func (b *Body) Attribute(name string) (*Attribute, bool) {
	for _, a := range b.Attributes() {
		if a.Name.Name == name {
			return a, true
		}
	}
	return nil, false
}

type Expr interface {
	Span() Span
	expr()
}

type LiteralKind uint8

const (
	LiteralNumber LiteralKind = iota
	LiteralTrue
	LiteralFalse
	LiteralNull
)

type Literal struct {
	At   Span
	Kind LiteralKind
}

type Variable struct {
	Name Ident
}

type GetAttr struct {
	Target Expr
	Name   Ident
}

type Index struct {
	Target Expr
	Key    Expr
	End    int
}

type Splat struct {
	Target Expr
	Full   bool
	End    int
}

type Call struct {
	Name   Ident
	Args   []Expr
	Expand bool
	End    int
}

type Tuple struct {
	At    Span
	Items []Expr
}

type ObjectItem struct {
	Key   Expr
	Value Expr
}

type Word struct {
	Name Ident
}

type Object struct {
	At    Span
	Items []ObjectItem
}

type For struct {
	At        Span
	Key       *Ident
	Value     Ident
	Coll      Expr
	KeyExpr   Expr
	ValueExpr Expr
	Cond      Expr
	Group     bool
}

type Unary struct {
	Op      Token
	Operand Expr
}

type Binary struct {
	Op    Token
	Left  Expr
	Right Expr
}

type Conditional struct {
	Cond  Expr
	True  Expr
	False Expr
}

type Paren struct {
	At    Span
	Inner Expr
}

type Heredoc struct {
	Marker string
	Flush  bool
	Body   Span
}

type Template struct {
	At      Span
	Parts   []Part
	Heredoc *Heredoc
}

type Invalid struct {
	At Span
}

func (e *Literal) Span() Span     { return e.At }
func (e *Variable) Span() Span    { return e.Name.Span }
func (e *Word) Span() Span        { return e.Name.Span }
func (e *GetAttr) Span() Span     { return Span{Start: e.Target.Span().Start, End: e.Name.Span.End} }
func (e *Index) Span() Span       { return Span{Start: e.Target.Span().Start, End: e.End} }
func (e *Splat) Span() Span       { return Span{Start: e.Target.Span().Start, End: e.End} }
func (e *Call) Span() Span        { return Span{Start: e.Name.Span.Start, End: e.End} }
func (e *Tuple) Span() Span       { return e.At }
func (e *Object) Span() Span      { return e.At }
func (e *For) Span() Span         { return e.At }
func (e *Unary) Span() Span       { return Span{Start: e.Op.Span.Start, End: e.Operand.Span().End} }
func (e *Binary) Span() Span      { return Span{Start: e.Left.Span().Start, End: e.Right.Span().End} }
func (e *Conditional) Span() Span { return Span{Start: e.Cond.Span().Start, End: e.False.Span().End} }
func (e *Paren) Span() Span       { return e.At }
func (e *Template) Span() Span    { return e.At }
func (e *Invalid) Span() Span     { return e.At }

func (*Literal) expr()     {}
func (*Variable) expr()    {}
func (*Word) expr()        {}
func (*GetAttr) expr()     {}
func (*Index) expr()       {}
func (*Splat) expr()       {}
func (*Call) expr()        {}
func (*Tuple) expr()       {}
func (*Object) expr()      {}
func (*For) expr()         {}
func (*Unary) expr()       {}
func (*Binary) expr()      {}
func (*Conditional) expr() {}
func (*Paren) expr()       {}
func (*Template) expr()    {}
func (*Invalid) expr()     {}

type Part interface {
	PartSpan() Span
	part()
}

type Text struct {
	At   Span
	Text string
}

type Interp struct {
	At   Span
	Expr Expr
}

type IfPart struct {
	At   Span
	Cond Expr
	Then []Part
	Else []Part
}

type ForPart struct {
	At    Span
	Key   *Ident
	Value Ident
	Coll  Expr
	Body  []Part
}

func (p *Text) PartSpan() Span    { return p.At }
func (p *Interp) PartSpan() Span  { return p.At }
func (p *IfPart) PartSpan() Span  { return p.At }
func (p *ForPart) PartSpan() Span { return p.At }
func (*Text) part()               {}
func (*Interp) part()             {}
func (*IfPart) part()             {}
func (*ForPart) part()            {}

func (t *Template) Plain() (string, bool) {
	if t.Heredoc != nil {
		return "", false
	}
	var sb strings.Builder
	for _, p := range t.Parts {
		lit, ok := p.(*Text)
		if !ok {
			return "", false
		}
		sb.WriteString(lit.Text)
	}
	return sb.String(), true
}

func Children(e Expr) []Expr {
	switch x := e.(type) {
	case *GetAttr:
		return []Expr{x.Target}
	case *Index:
		return []Expr{x.Target, x.Key}
	case *Splat:
		return []Expr{x.Target}
	case *Call:
		return x.Args
	case *Tuple:
		return x.Items
	case *Object:
		out := make([]Expr, 0, 2*len(x.Items))
		for _, it := range x.Items {
			out = append(out, it.Key, it.Value)
		}
		return out
	case *For:
		return present(x.Coll, x.KeyExpr, x.ValueExpr, x.Cond)
	case *Unary:
		return []Expr{x.Operand}
	case *Binary:
		return []Expr{x.Left, x.Right}
	case *Conditional:
		return []Expr{x.Cond, x.True, x.False}
	case *Paren:
		return []Expr{x.Inner}
	case *Template:
		return partExprs(x.Parts)
	}
	return nil
}

func present(exprs ...Expr) []Expr {
	out := exprs[:0]
	for _, e := range exprs {
		if e != nil {
			out = append(out, e)
		}
	}
	return out
}

func partExprs(parts []Part) []Expr {
	var out []Expr
	for _, p := range parts {
		switch x := p.(type) {
		case *Interp:
			out = append(out, x.Expr)
		case *IfPart:
			out = append(out, x.Cond)
			out = append(out, partExprs(x.Then)...)
			out = append(out, partExprs(x.Else)...)
		case *ForPart:
			out = append(out, x.Coll)
			out = append(out, partExprs(x.Body)...)
		}
	}
	return out
}

func Inspect(e Expr, visit func(Expr) bool) {
	if e == nil || !visit(e) {
		return
	}
	for _, c := range Children(e) {
		Inspect(c, visit)
	}
}
