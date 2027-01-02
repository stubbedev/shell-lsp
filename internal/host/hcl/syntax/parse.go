package syntax

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const (
	keywordFor    = "for"
	keywordIn     = "in"
	keywordIf     = "if"
	keywordElse   = "else"
	keywordEndif  = "endif"
	keywordEndfor = "endfor"
	hexQuad       = 4
	hexOctet      = 8
)

type reader struct {
	src    string
	toks   []Token
	pos    int
	errs   []Error
	ignore bool
}

func Parse(src string) *File {
	all, lexErrs := Lex(src)
	toks := make([]Token, 0, len(all))
	for _, t := range all {
		switch {
		case t.Kind != TokComment:
			toks = append(toks, t)
		case strings.HasSuffix(t.Text(src), "\n"):
			toks = append(toks, Token{Kind: TokNewline, Span: Span{Start: t.Span.End - 1, End: t.Span.End}})
		}
	}
	p := &reader{src: src, toks: toks}
	body := p.body(TokEOF)
	body.Span = Span{Start: 0, End: len(src)}
	errs := lexErrs
	for _, e := range p.errs {
		if len(lexErrs) == 0 || e.Span.Start < lexErrs[0].Span.Start {
			errs = append(errs, e)
		}
	}
	return &File{Text: src, Tokens: all, Body: body, Errors: errs}
}

func ParseTemplate(src string) (*Template, []Error) {
	toks, errs := lexTemplate(src)
	p := &reader{src: src, toks: toks}
	parts, _ := p.parts(TokEOF, false)
	if p.raw().Kind != TokEOF {
		p.fail(p.raw().Span, "unexpected text after the template")
	}
	return &Template{At: Span{Start: 0, End: len(src)}, Parts: parts}, append(errs, p.errs...)
}

func (p *reader) fail(span Span, format string, args ...any) {
	p.errs = append(p.errs, Error{Span: span, Message: fmt.Sprintf(format, args...)})
}

func (p *reader) raw() Token { return p.toks[p.pos] }

func (p *reader) rawAt(n int) Token { return p.toks[min(p.pos+n, len(p.toks)-1)] }

func (p *reader) peek() Token {
	if p.ignore {
		for p.toks[p.pos].Kind == TokNewline {
			p.pos++
		}
	}
	return p.toks[p.pos]
}

func (p *reader) advance() Token {
	t := p.peek()
	if t.Kind != TokEOF {
		p.pos++
	}
	return t
}

func (p *reader) text(t Token) string { return t.Text(p.src) }

func (p *reader) keyword(t Token, word string) bool { return t.Kind == TokIdent && p.text(t) == word }

func (p *reader) with(ignore bool) func() {
	saved := p.ignore
	p.ignore = ignore
	return func() { p.ignore = saved }
}

var closerText = map[Kind]string{TokCBrace: "}", TokCBrack: "]", TokCParen: ")"}

func (p *reader) closing(open Token, kind Kind) int {
	t := p.peek()
	if t.Kind == kind {
		p.pos++
		return t.Span.End
	}
	if t.Kind == TokEOF {
		p.fail(open.Span, "`%s` is never closed", p.text(open))
	} else {
		p.fail(t.Span, "expected `%s` to close the `%s` at %s", closerText[kind], p.text(open), p.where(open.Span.Start))
	}
	return t.Span.Start
}

func (p *reader) where(offset int) string {
	before := p.src[:offset]
	line := strings.Count(before, "\n") + 1
	column := utf8.RuneCountInString(before[strings.LastIndexByte(before, char.Newline)+1:]) + 1
	return fmt.Sprintf("line %d, column %d", line, column)
}

func opens(k Kind) bool {
	switch k {
	case TokOBrace, TokOBrack, TokOParen, TokOQuote, TokOHeredoc, TokTemplateInterp, TokTemplateControl:
		return true
	default:
		return false
	}
}

func closes(k Kind) bool {
	switch k {
	case TokCBrace, TokCBrack, TokCParen, TokCQuote, TokCHeredoc, TokTemplateSeqEnd:
		return true
	default:
		return false
	}
}

func (p *reader) progress(skip func()) {
	start := p.pos
	skip()
	if p.pos == start && p.raw().Kind != TokEOF {
		p.pos++
	}
}

func (p *reader) skipLine() {
	depth := 0
	for {
		t := p.raw()
		switch {
		case t.Kind == TokEOF:
			return
		case t.Kind == TokNewline && depth == 0:
			p.pos++
			return
		case opens(t.Kind):
			depth++
		case closes(t.Kind):
			if depth == 0 && t.Kind == TokCBrace {
				return
			}
			depth = max(depth-1, 0)
		}
		p.pos++
	}
}

func (p *reader) body(closer Kind) *Body {
	defer p.with(false)()
	b := &Body{}
	for {
		t := p.raw()
		switch {
		case t.Kind == TokNewline:
			p.pos++
			continue
		case t.Kind == TokEOF || t.Kind == closer:
			return b
		case t.Kind == TokCBrace:
			p.fail(t.Span, "`}` closes nothing")
			p.pos++
			continue
		case t.Kind != TokIdent:
			p.fail(t.Span, "expected an attribute name or a block type")
			p.progress(p.skipLine)
			continue
		}
		if it := p.item(); it != nil {
			b.Items = append(b.Items, it)
		}
	}
}

func (p *reader) ident(t Token) Ident { return Ident{Name: p.text(t), Span: t.Span} }

func (p *reader) item() Item {
	head := p.raw()
	p.pos++
	if p.raw().Kind == TokEqual {
		a := p.attribute(head)
		p.endOfItem("attribute")
		return a
	}
	labels, ok := p.labels()
	if !ok {
		p.skipLine()
		return nil
	}
	open := p.raw()
	if open.Kind != TokOBrace {
		p.fail(head.Span, "`%s` is neither an attribute nor a block", p.text(head))
		p.skipLine()
		return nil
	}
	p.pos++
	b := &Block{Type: p.ident(head), Labels: labels, Open: open.Span}
	if p.raw().Kind == TokNewline {
		b.Body = p.body(TokCBrace)
	} else {
		b.Body = p.oneLine()
	}
	b.Body.Span = Span{Start: open.Span.End, End: p.raw().Span.Start}
	end := p.raw()
	if end.Kind != TokCBrace {
		p.fail(open.Span, "`{` is never closed")
		b.Close = Span{Start: end.Span.Start, End: end.Span.Start}
		b.Span = Span{Start: head.Span.Start, End: end.Span.Start}
		return b
	}
	p.pos++
	b.Close = end.Span
	b.Span = Span{Start: head.Span.Start, End: end.Span.End}
	p.endOfItem("block")
	return b
}

func (p *reader) attribute(head Token) *Attribute {
	p.pos++
	value := p.expression()
	return &Attribute{Name: p.ident(head), Value: value, Span: Span{Start: head.Span.Start, End: value.Span().End}}
}

func (p *reader) labels() ([]Label, bool) {
	var out []Label
	for {
		t := p.raw()
		switch t.Kind {
		case TokIdent:
			p.pos++
			out = append(out, Label{Name: p.text(t), Span: t.Span})
		case TokOQuote:
			tmpl := p.quoted()
			name, plain := tmpl.Plain()
			if !plain {
				p.fail(tmpl.At, "a block label cannot hold template sequences")
				return nil, false
			}
			out = append(out, Label{Name: name, Span: tmpl.At, Quoted: true})
		default:
			return out, true
		}
	}
}

func (p *reader) endOfItem(what string) {
	t := p.raw()
	switch t.Kind {
	case TokNewline:
		p.pos++
	case TokEOF:
	default:
		p.fail(t.Span, "expected a newline after the %s", what)
		p.skipLine()
	}
}

func (p *reader) oneLine() *Body {
	defer p.with(false)()
	b := &Body{}
	t := p.raw()
	if t.Kind == TokCBrace {
		return b
	}
	if t.Kind == TokIdent && p.rawAt(1).Kind == TokEqual {
		p.pos++
		b.Items = append(b.Items, p.attribute(t))
		if p.raw().Kind == TokCBrace {
			return b
		}
	}
	p.fail(p.raw().Span, "a single-line block holds at most one attribute")
	for k := p.raw().Kind; k != TokCBrace && k != TokNewline && k != TokEOF; k = p.raw().Kind {
		p.pos++
	}
	return b
}

func (p *reader) expression() Expr {
	cond := p.binary(1)
	if p.peek().Kind != TokQuestion {
		return cond
	}
	p.pos++
	yes := p.expression()
	if colon := p.peek(); colon.Kind != TokColon {
		p.fail(colon.Span, "expected `:` after the true result of the condition")
		return conditional(cond, yes, &Invalid{At: Span{Start: colon.Span.Start, End: colon.Span.Start}})
	}
	p.pos++
	return conditional(cond, yes, p.expression())
}

func conditional(cond, yes, no Expr) *Conditional {
	return &Conditional{At: Span{Start: cond.Span().Start, End: no.Span().End}, Cond: cond, True: yes, False: no}
}

func precedence(k Kind) int {
	switch k {
	case TokOr:
		return 1
	case TokAnd:
		return 2
	case TokEqualOp, TokNotEqual:
		return 3
	case TokLess, TokLessEq, TokGreater, TokGreaterEq:
		return 4
	case TokPlus, TokMinus:
		return 5
	case TokStar, TokSlash, TokPercent:
		return 6
	default:
		return 0
	}
}

func (p *reader) binary(minimum int) Expr {
	left := p.unary()
	for {
		op := p.peek()
		prec := precedence(op.Kind)
		if prec == 0 || prec < minimum {
			return left
		}
		p.pos++
		right := p.binary(prec + 1)
		left = &Binary{At: Span{Start: left.Span().Start, End: right.Span().End}, Op: op, Left: left, Right: right}
	}
}

func (p *reader) unary() Expr {
	t := p.peek()
	if t.Kind == TokBang || t.Kind == TokMinus {
		p.pos++
		operand := p.unary()
		return &Unary{Op: t, Operand: operand, End: operand.Span().End}
	}
	return p.postfix(p.primary())
}

func (p *reader) primary() Expr {
	t := p.peek()
	switch t.Kind {
	case TokNumber:
		p.pos++
		return &Literal{At: t.Span, Kind: LiteralNumber}
	case TokIdent:
		p.pos++
		switch p.text(t) {
		case "true":
			return &Literal{At: t.Span, Kind: LiteralTrue}
		case "false":
			return &Literal{At: t.Span, Kind: LiteralFalse}
		case "null":
			return &Literal{At: t.Span, Kind: LiteralNull}
		}
		if k := p.raw().Kind; k == TokOParen || k == TokDoubleColon {
			return p.call(t)
		}
		return &Variable{Name: p.ident(t)}
	case TokOQuote:
		return p.quoted()
	case TokOHeredoc:
		return p.heredoc()
	case TokOParen:
		p.pos++
		restore := p.with(true)
		inner := p.expression()
		end := p.closing(t, TokCParen)
		restore()
		return &Paren{At: Span{Start: t.Span.Start, End: end}, Inner: inner}
	case TokOBrack:
		return p.tuple()
	case TokOBrace:
		return p.object()
	default:
		p.fail(t.Span, "expected an expression")
		if !closes(t.Kind) && t.Kind != TokNewline && t.Kind != TokEOF && t.Kind != TokComma {
			p.pos++
		}
		return &Invalid{At: Span{Start: t.Span.Start, End: t.Span.Start}}
	}
}

func (p *reader) call(head Token) Expr {
	name := Ident{Name: p.text(head), Span: head.Span}
	for p.raw().Kind == TokDoubleColon {
		p.pos++
		part := p.raw()
		if part.Kind != TokIdent {
			p.fail(part.Span, "expected a function name after `::`")
			return &Invalid{At: Span{Start: head.Span.Start, End: part.Span.Start}}
		}
		p.pos++
		name.Span.End = part.Span.End
		name.Name = p.src[name.Span.Start:name.Span.End]
	}
	open := p.raw()
	if open.Kind != TokOParen {
		p.fail(open.Span, "expected `(` after the function name `%s`", name.Name)
		return &Invalid{At: name.Span}
	}
	p.pos++
	defer p.with(true)()
	c := &Call{Name: name}
	for p.peek().Kind != TokCParen && p.peek().Kind != TokEOF {
		c.Args = append(c.Args, p.expression())
		t := p.peek()
		if t.Kind == TokEllipsis {
			p.pos++
			c.Expand = true
			if p.peek().Kind == TokComma {
				p.pos++
			}
			break
		}
		if t.Kind != TokComma {
			break
		}
		p.pos++
	}
	c.End = p.closing(open, TokCParen)
	return c
}

func (p *reader) tuple() Expr {
	open := p.advance()
	defer p.with(true)()
	if p.keyword(p.peek(), keywordFor) {
		return p.forExpr(open, TokCBrack)
	}
	t := &Tuple{}
	for p.peek().Kind != TokCBrack && p.peek().Kind != TokEOF {
		t.Items = append(t.Items, p.expression())
		if p.peek().Kind != TokComma {
			break
		}
		p.pos++
	}
	t.At = Span{Start: open.Span.Start, End: p.closing(open, TokCBrack)}
	return t
}

func (p *reader) forAhead() bool {
	at := p.pos
	for p.toks[at].Kind == TokNewline {
		at++
	}
	next := p.toks[min(at+1, len(p.toks)-1)].Kind
	return p.keyword(p.toks[at], keywordFor) && next != TokEqual && next != TokColon
}

func (p *reader) object() Expr {
	open := p.advance()
	if p.forAhead() {
		defer p.with(true)()
		return p.forExpr(open, TokCBrace)
	}
	defer p.with(false)()
	o := &Object{}
	for {
		for p.raw().Kind == TokNewline {
			p.pos++
		}
		if k := p.raw().Kind; k == TokCBrace || k == TokEOF {
			break
		}
		item, ok := p.objectItem()
		if !ok {
			p.progress(p.skipItem)
			continue
		}
		o.Items = append(o.Items, item)
		switch t := p.raw(); t.Kind {
		case TokComma, TokNewline:
			p.pos++
		case TokCBrace, TokEOF:
		default:
			p.fail(t.Span, "expected a newline or `,` after the object item")
			p.progress(p.skipItem)
		}
	}
	o.At = Span{Start: open.Span.Start, End: p.closing(open, TokCBrace)}
	return o
}

func (p *reader) skipItem() {
	depth := 0
	for {
		t := p.raw()
		switch {
		case t.Kind == TokEOF:
			return
		case depth == 0 && (t.Kind == TokNewline || t.Kind == TokComma):
			p.pos++
			return
		case opens(t.Kind):
			depth++
		case closes(t.Kind):
			if depth == 0 {
				return
			}
			depth--
		}
		p.pos++
	}
}

func (p *reader) objectItem() (ObjectItem, bool) {
	var item ObjectItem
	if t := p.raw(); t.Kind == TokIdent && (p.rawAt(1).Kind == TokEqual || p.rawAt(1).Kind == TokColon) {
		p.pos++
		item.Key = &Word{Name: p.ident(t)}
	} else {
		item.Key = p.expression()
	}
	sep := p.raw()
	if sep.Kind != TokEqual && sep.Kind != TokColon {
		p.fail(sep.Span, "expected `=` or `:` after the object key")
		return item, false
	}
	p.pos++
	item.Value = p.expression()
	return item, true
}

func (p *reader) expectIdent(what string) (Ident, bool) {
	t := p.peek()
	if t.Kind != TokIdent {
		p.fail(t.Span, "expected %s", what)
		return Ident{}, false
	}
	p.pos++
	return p.ident(t), true
}

func (p *reader) expectKeyword(word string) bool {
	t := p.peek()
	if !p.keyword(t, word) {
		p.fail(t.Span, "expected `%s`", word)
		return false
	}
	p.pos++
	return true
}

func (p *reader) iterator() (*Ident, Ident, bool) {
	first, ok := p.expectIdent("the name of the iteration variable")
	if !ok {
		return nil, Ident{}, false
	}
	if p.peek().Kind != TokComma {
		return nil, first, true
	}
	p.pos++
	second, ok := p.expectIdent("the name of the value variable")
	return &first, second, ok
}

func (p *reader) skipTo(closer Kind) int {
	depth := 0
	for {
		t := p.raw()
		switch {
		case t.Kind == TokEOF:
			return t.Span.Start
		case t.Kind == closer && depth == 0:
			p.pos++
			return t.Span.End
		case opens(t.Kind):
			depth++
		case closes(t.Kind):
			if depth == 0 {
				return t.Span.Start
			}
			depth--
		}
		p.pos++
	}
}

func (p *reader) forExpr(open Token, closer Kind) Expr {
	p.advance()
	f := &For{}
	broken := func() Expr {
		return &Invalid{At: Span{Start: open.Span.Start, End: p.skipTo(closer)}}
	}
	key, value, ok := p.iterator()
	if !ok || !p.expectKeyword(keywordIn) {
		return broken()
	}
	f.Key, f.Value = key, value
	f.Coll = p.expression()
	if t := p.peek(); t.Kind != TokColon {
		p.fail(t.Span, "expected `:` after the collection of the `for`")
		return broken()
	}
	p.pos++
	first := p.expression()
	if closer == TokCBrace {
		f.KeyExpr = first
		if t := p.peek(); t.Kind != TokFatArrow {
			p.fail(t.Span, "expected `=>` between the key and the value of the `for`")
			return broken()
		}
		p.pos++
		f.ValueExpr = p.expression()
		if p.peek().Kind == TokEllipsis {
			p.pos++
			f.Group = true
		}
	} else {
		f.ValueExpr = first
	}
	if p.keyword(p.peek(), keywordIf) {
		p.pos++
		f.Cond = p.expression()
	}
	f.At = Span{Start: open.Span.Start, End: p.closing(open, closer)}
	return f
}

func (p *reader) postfix(e Expr) Expr {
	start := e.Span().Start
	for {
		t := p.peek()
		switch t.Kind {
		case TokDot:
			next := p.rawAt(1)
			switch next.Kind {
			case TokIdent:
				p.pos += 2
				e = &GetAttr{Start: start, Target: e, Name: p.ident(next)}
			case TokNumber:
				p.pos += 2
				e = &Index{Start: start, Target: e, Key: &Literal{At: next.Span, Kind: LiteralNumber}, End: next.Span.End}
			case TokStar:
				p.pos += 2
				e = &Splat{Start: start, Target: e, End: next.Span.End}
			default:
				p.fail(next.Span, "expected an attribute name after `.`")
				p.pos++
				return e
			}
		case TokOBrack:
			if p.rawAt(1).Kind == TokStar && p.rawAt(2).Kind == TokCBrack {
				end := p.rawAt(2).Span.End
				p.pos += 3
				e = &Splat{Start: start, Target: e, Full: true, End: end}
				continue
			}
			p.pos++
			restore := p.with(true)
			key := p.expression()
			end := p.closing(t, TokCBrack)
			restore()
			e = &Index{Start: start, Target: e, Key: key, End: end}
		default:
			return e
		}
	}
}

func (p *reader) quoted() *Template {
	open := p.raw()
	p.pos++
	parts, _ := p.parts(TokCQuote, true)
	end := p.raw()
	t := &Template{Parts: parts, At: Span{Start: open.Span.Start, End: end.Span.Start}}
	if end.Kind == TokCQuote {
		p.pos++
		t.At.End = end.Span.End
	}
	return t
}

func (p *reader) heredoc() *Template {
	open := p.raw()
	p.pos++
	header := p.text(open)
	flush := strings.HasPrefix(header, heredocOpen+"-")
	marker := strings.TrimRight(strings.TrimPrefix(strings.TrimPrefix(header, heredocOpen), "-"), "\r\n")
	parts, _ := p.parts(TokCHeredoc, false)
	end := p.raw()
	t := &Template{Parts: parts, At: Span{Start: open.Span.Start, End: end.Span.Start}, Heredoc: &Heredoc{Marker: marker, Flush: flush, Body: Span{Start: open.Span.End, End: end.Span.Start}}}
	if end.Kind == TokCHeredoc {
		p.pos++
		t.At.End = end.Span.End
	}
	return t
}

func (p *reader) sequenceEnd() int {
	restoreIgnore := p.with(true)
	defer restoreIgnore()
	t := p.peek()
	if t.Kind == TokTemplateSeqEnd {
		p.pos++
		return t.Span.End
	}
	p.fail(t.Span, "expected `}` to end the template sequence")
	return p.skipTo(TokTemplateSeqEnd)
}

var directiveStops = map[string]bool{keywordElse: true, keywordEndif: true, keywordEndfor: true}

func (p *reader) parts(closer Kind, quoted bool, stops ...string) ([]Part, string) {
	var out []Part
	for {
		t := p.raw()
		switch t.Kind {
		case TokQuotedLit, TokStringLit:
			p.pos++
			out = append(out, &Text{At: t.Span, Text: p.decode(t.Span, quoted)})
		case TokTemplateInterp:
			p.pos++
			restore := p.with(true)
			e := p.expression()
			restore()
			out = append(out, &Interp{At: Span{Start: t.Span.Start, End: p.sequenceEnd()}, Expr: e})
		case TokTemplateControl:
			word := p.rawAt(1)
			name := p.text(word)
			if word.Kind == TokIdent && directiveStops[name] {
				p.pos += 2
				p.sequenceEnd()
				if slices.Contains(stops, name) {
					return out, name
				}
				p.fail(word.Span, "`%%{ %s }` has no directive to end", name)
				continue
			}
			if part := p.directive(t, closer, quoted); part != nil {
				out = append(out, part)
			}
		default:
			return out, ""
		}
	}
}

func (p *reader) directive(open Token, closer Kind, quoted bool) Part {
	p.pos++
	restore := p.with(true)
	word := p.peek()
	switch {
	case p.keyword(word, keywordIf):
		p.pos++
		cond := p.expression()
		restore()
		p.sequenceEnd()
		part := &IfPart{Cond: cond}
		var stop string
		part.Then, stop = p.parts(closer, quoted, keywordElse, keywordEndif)
		if stop == keywordElse {
			part.Else, stop = p.parts(closer, quoted, keywordEndif)
		}
		if stop != keywordEndif {
			p.fail(open.Span, "`%%{ if }` is never closed by `%%{ endif }`")
		}
		part.At = Span{Start: open.Span.Start, End: p.toks[p.pos-1].Span.End}
		return part
	case p.keyword(word, keywordFor):
		p.pos++
		key, value, ok := p.iterator()
		if !ok || !p.expectKeyword(keywordIn) {
			restore()
			p.skipTo(TokTemplateSeqEnd)
			return nil
		}
		coll := p.expression()
		restore()
		p.sequenceEnd()
		part := &ForPart{Key: key, Value: value, Coll: coll}
		var stop string
		part.Body, stop = p.parts(closer, quoted, keywordEndfor)
		if stop != keywordEndfor {
			p.fail(open.Span, "`%%{ for }` is never closed by `%%{ endfor }`")
		}
		part.At = Span{Start: open.Span.Start, End: p.toks[p.pos-1].Span.End}
		return part
	}
	restore()
	p.fail(word.Span, "expected `if` or `for` after `%%{`")
	p.skipTo(TokTemplateSeqEnd)
	return nil
}

func (p *reader) decode(span Span, quoted bool) string {
	raw := p.src[span.Start:span.End]
	if !strings.ContainsAny(raw, "\\$%") {
		return raw
	}
	var sb strings.Builder
	for i := 0; i < len(raw); {
		rest := raw[i:]
		switch {
		case strings.HasPrefix(rest, "$${"), strings.HasPrefix(rest, "%%{"):
			sb.WriteString(rest[1:3])
			i += 3
		case quoted && rest[0] == char.Backslash:
			text, n := p.escape(span.Start+i, rest)
			sb.WriteString(text)
			i += n
		default:
			sb.WriteByte(rest[0])
			i++
		}
	}
	return sb.String()
}

func Escape(rest string) (string, int, bool) {
	if len(rest) < 2 || rest[0] != char.Backslash {
		return "", 0, false
	}
	switch c := rest[1]; c {
	case 'n':
		return "\n", 2, true
	case 'r':
		return "\r", 2, true
	case 't':
		return "\t", 2, true
	case char.DoubleQuote, char.Backslash:
		return string(c), 2, true
	case 'u':
		return codePoint(rest, hexQuad)
	case 'U':
		return codePoint(rest, hexOctet)
	}
	return "", 0, false
}

func codePoint(rest string, digits int) (string, int, bool) {
	if len(rest) < 2+digits {
		return "", 0, false
	}
	n, err := strconv.ParseUint(rest[2:2+digits], 16, 32)
	if err != nil || n > utf8.MaxRune || !utf8.ValidRune(rune(n)) {
		return "", 0, false
	}
	return string(rune(n)), 2 + digits, true
}

func (p *reader) escape(at int, rest string) (string, int) {
	if text, n, ok := Escape(rest); ok {
		return text, n
	}
	if len(rest) < 2 {
		p.fail(Span{Start: at, End: at + 1}, "the string ends inside an escape sequence")
		return "", 1
	}
	if rest[1] == 'u' || rest[1] == 'U' {
		digits := hexQuad
		if rest[1] == 'U' {
			digits = hexOctet
		}
		p.fail(Span{Start: at, End: at + 2}, "the escape sequence needs %d hexadecimal digits naming a character", digits)
		return "", 2
	}
	r, size := utf8.DecodeRuneInString(rest[1:])
	p.fail(Span{Start: at, End: at + 1 + size}, "\\%c is no escape sequence", r)
	return "", 1 + size
}
