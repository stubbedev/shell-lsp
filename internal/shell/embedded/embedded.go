package embedded

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/embedded/lang"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Program struct {
	Language Language
	Text     string
	Result   lang.Result
	Bindings []Binding
	extended bool
	pieces   []piece
	holes    []hole
}

type hole struct {
	start, end int
}

type piece struct {
	at, source, length int
	joined             bool
}

func Find(tree *parser.Tree) []Program {
	wrappers := tree.Runners()
	if !slices.ContainsFunc(tree.Commands, func(c parser.Command) bool { return mayEmbed(wrappers, c.Name) }) {
		return nil
	}
	var programs []Program
	parser.Walk(tree.File, func(node syntax.Node) bool {
		if stmt, ok := node.(*syntax.Stmt); ok {
			programs = appendPrograms(programs, tree, stmt)
		}
		return true
	})
	return programs
}

func In(tree *parser.Tree, stmt *syntax.Stmt) []Program {
	return appendPrograms(nil, tree, stmt)
}

func appendPrograms(programs []Program, tree *parser.Tree, stmt *syntax.Stmt) []Program {
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok {
		return programs
	}
	wrappers := tree.Runners()
	if name, ok := parser.CallName(call); !ok || !mayEmbed(wrappers, name) {
		return programs
	}
	for run := range wrappers.Invocations(call.Args) {
		if program, ok := embeddedIn(tree, stmt, run); ok {
			programs = append(programs, program)
		}
	}
	return programs
}

func mayEmbed(wrappers parser.Wrappers, name string) bool {
	if wrappers.Runs(name) {
		return true
	}
	_, ok := languageOf(name)
	return ok
}

func embeddedIn(tree *parser.Tree, stmt *syntax.Stmt, run parser.Invocation) (Program, bool) {
	name, ok := parser.Literal(run.Args[0])
	if !ok {
		return Program{}, false
	}
	language, ok := languageOf(name)
	if !ok {
		return Program{}, false
	}
	inv, ok := languages[language].cli.scan(run.Args[1:])
	if !ok {
		return Program{}, false
	}
	program := Program{Language: language, extended: inv.extended}
	switch source := inv.program.(type) {
	case inline:
		program.Text, program.pieces, program.holes, ok = decode(source, languages[language].standIn)
	case fromStdin:
		if !run.InheritsStdin {
			return Program{}, false
		}
		program.Text, program.pieces, program.holes, ok = heredocProgram(tree, stmt, languages[language].standIn)
	default:
		panic(fmt.Sprintf("embedded: %s was scanned into an invocation with no program source", name))
	}
	if !ok || len(program.pieces) == 0 || (run.Placeholder != "" && strings.Contains(program.Text, run.Placeholder)) {
		return Program{}, false
	}
	program.Result = languages[language].parse(program.Text, inv)
	program.Result.Errors = slices.DeleteFunc(program.Result.Errors, program.touchesHole)
	program.Bindings = bindingsOf(tree, inv.bindings)
	return program, true
}

func (p *Program) touchesHole(e lang.Error) bool {
	return slices.ContainsFunc(p.holes, func(h hole) bool { return e.Start <= h.end && h.start <= e.End })
}

func heredocProgram(tree *parser.Tree, stmt *syntax.Stmt, standIn string) (string, []piece, []hole, bool) {
	var input *syntax.Redirect
	for _, r := range stmt.Redirs {
		if r.N == nil || r.N.Value == "0" {
			input = r
		}
	}
	if input == nil || (input.Op != syntax.Hdoc && input.Op != syntax.DashHdoc) {
		return "", nil, nil, false
	}
	if _, quoted := parser.HeredocDelimiter(input.Word); !quoted {
		return "", nil, nil, false
	}
	at := parser.Offset(input.OpPos)
	i := slices.IndexFunc(tree.Heredocs, func(h parser.Heredoc) bool { return h.Span.Start == at })
	if i < 0 {
		return "", nil, nil, false
	}
	body := tree.Heredocs[i].Body
	text := tree.Text()[body.Start:body.End]
	strip := tree.Heredocs[i].Strip == parser.StripTabs
	if !strip && !strings.Contains(text, dynamicText) {
		return text, []piece{{source: body.Start, length: len(text)}}, nil, true
	}
	d := decoder{standIn: standIn}
	d.text.Grow(len(text))
	lineStart := true
	for i := 0; i < len(text); i++ {
		if strip && lineStart && text[i] == char.Tab {
			continue
		}
		lineStart = text[i] == char.Newline
		if strings.HasPrefix(text[i:], dynamicText) && !nameByteAt(text, i+len(dynamicText)) && tree.StandIn(body.Start+i) {
			d.hole()
			i++
			continue
		}
		d.emit(text[i], body.Start+i)
	}
	return d.text.String(), d.pieces, d.holes, true
}

func decode(scripts []script, standIn string) (string, []piece, []hole, bool) {
	if len(scripts) == 1 && scripts[0].skip == 0 && len(scripts[0].word.Parts) == 1 {
		if q, ok := scripts[0].word.Parts[0].(*syntax.SglQuoted); ok && !q.Dollar && parser.Closed(q.Right) && q.Value != "" {
			return q.Value, []piece{{source: parser.Offset(q.Left) + 1, length: len(q.Value)}}, nil, true
		}
	}
	d := decoder{standIn: standIn}
	d.text.Grow(decodedSize(scripts))
	for i, s := range scripts {
		if i > 0 {
			d.text.WriteByte(char.Newline)
		}
		d.drop = s.skip
		if !d.word(s.word) {
			return "", nil, nil, false
		}
	}
	return d.text.String(), d.pieces, d.holes, true
}

func decodedSize(scripts []script) int {
	size := len(scripts)
	for _, s := range scripts {
		for _, part := range s.word.Parts {
			switch p := part.(type) {
			case *syntax.SglQuoted:
				size += len(p.Value)
			case *syntax.Lit:
				size += len(p.Value)
			case *syntax.DblQuoted:
				for _, inner := range p.Parts {
					if lit, ok := inner.(*syntax.Lit); ok {
						size += len(lit.Value)
					}
				}
			}
		}
	}
	return size
}

type decoder struct {
	text    strings.Builder
	pieces  []piece
	holes   []hole
	standIn string
	drop    int
	partial bool
}

func (d *decoder) hole() {
	at := d.text.Len()
	d.text.WriteString(d.standIn)
	d.holes = append(d.holes, hole{start: at, end: d.text.Len()})
	d.partial = false
}

const dynamicText = "$$"

func nameByteAt(text string, i int) bool {
	return i < len(text) && parser.IsName("_"+text[i:i+1])
}

func DynamicValue(part syntax.WordPart) bool {
	p, ok := part.(*syntax.ParamExp)
	return ok && p.Short && p.Param != nil && p.Param.Value == "$"
}

func (d *decoder) emit(c byte, source int) {
	if d.drop > 0 {
		d.drop--
		return
	}
	at := d.text.Len()
	d.text.WriteByte(c)
	if n := len(d.pieces); n > 0 {
		last := &d.pieces[n-1]
		if last.at+last.length == at && last.source+last.length == source {
			last.length++
			return
		}
	}
	d.pieces = append(d.pieces, piece{at: at, source: source, length: 1, joined: d.partial})
	d.partial = true
}

func (d *decoder) word(w *syntax.Word) bool {
	for i, part := range w.Parts {
		d.partial = false
		switch p := part.(type) {
		case *syntax.SglQuoted:
			if p.Dollar || !parser.Closed(p.Right) {
				return false
			}
			start := parser.Offset(p.Left) + 1
			for j := range len(p.Value) {
				d.emit(p.Value[j], start+j)
			}
		case *syntax.DblQuoted:
			if p.Dollar || !parser.Closed(p.Right) {
				return false
			}
			for _, inner := range p.Parts {
				if DynamicValue(inner) {
					d.hole()
					continue
				}
				lit, ok := inner.(*syntax.Lit)
				if !ok {
					return false
				}
				d.unescape(lit.Value, parser.Offset(lit.ValuePos), parser.IsDoubleQuoteEscapable)
			}
		case *syntax.ParamExp:
			if !DynamicValue(p) {
				return false
			}
			d.hole()
		case *syntax.Lit:
			if expands(p.Value, i == 0) {
				return false
			}
			d.unescape(p.Value, parser.Offset(p.ValuePos), func(byte) bool { return true })
		default:
			return false
		}
	}
	return true
}

func (d *decoder) unescape(value string, source int, escapable func(byte) bool) {
	for i := 0; i < len(value); i++ {
		if value[i] == char.Backslash && i+1 < len(value) && escapable(value[i+1]) {
			i++
			if value[i] == char.Newline {
				continue
			}
		}
		d.emit(value[i], source+i)
	}
}

func expands(lit string, leading bool) bool {
	if leading && strings.HasPrefix(lit, "~") {
		return true
	}
	for i := 0; i < len(lit); i++ {
		switch lit[i] {
		case char.Backslash:
			i++
		case char.Asterisk, char.Question, char.LeftBracket, char.LeftBrace:
			return true
		}
	}
	return false
}

func (p *Program) pieceAfter(offset int) int {
	return sort.Search(len(p.pieces), func(i int) bool { return p.pieces[i].at+p.pieces[i].length > offset })
}

func (p *Program) Spans(start, end int, yield func(textspan.Span)) {
	var run textspan.Span
	open := false
	for i := p.pieceAfter(start); i < len(p.pieces) && p.pieces[i].at < end; i++ {
		pc := p.pieces[i]
		from, to := max(start, pc.at), min(end, pc.at+pc.length)
		span := textspan.Span{Start: pc.source + from - pc.at, End: pc.source + to - pc.at}
		if open && pc.joined && from == pc.at {
			run.End = span.End
			continue
		}
		if open {
			yield(run)
		}
		if pc.joined && from == pc.at && p.escaped(i) {
			span.Start--
		}
		run, open = span, true
	}
	if open {
		yield(run)
	}
}

func (p *Program) escaped(i int) bool {
	previous := p.pieces[i-1]
	return previous.source+previous.length == p.pieces[i].source-1
}

func (p *Program) Span(start, end int) textspan.Span {
	found := textspan.Span{Start: -1}
	p.Spans(start, max(end, start+1), func(s textspan.Span) {
		if found.Start < 0 {
			found = s
		}
	})
	if found.Start >= 0 {
		return found
	}
	last := p.pieces[max(p.pieceAfter(start)-1, 0)]
	end = last.source + last.length
	return textspan.Span{Start: end, End: end}
}

func (p *Program) Regions(yield func(textspan.Span)) {
	var run textspan.Span
	for i, pc := range p.pieces {
		if i > 0 && !pc.joined {
			yield(run)
		}
		if i == 0 || !pc.joined {
			run.Start = pc.source
		}
		run.End = pc.source + pc.length
	}
	if len(p.pieces) > 0 {
		yield(run)
	}
}

func (p *Program) cursor(source int) (int, bool) {
	if at, ok := p.offset(max(source-1, 0)); ok {
		return at + 1, true
	}
	return p.offset(source)
}

func (p *Program) offset(source int) (int, bool) {
	for _, pc := range p.pieces {
		if pc.source <= source && source < pc.source+pc.length {
			return pc.at + source - pc.source, true
		}
	}
	return 0, false
}

type Hover struct {
	Markdown string
	Span     textspan.Span
}

func HoverAt(programs []Program, source int) (Hover, bool) {
	for i := range programs {
		p := &programs[i]
		at, ok := p.offset(source)
		if !ok {
			continue
		}
		tok, ok := p.Result.TokenAt(at)
		if !ok {
			return Hover{}, false
		}
		if tok.Modifiers&lang.Builtin == 0 {
			return p.boundHover(tok)
		}
		doc, ok := languages[p.Language].doc(p.Text[tok.Start:tok.End], tok)
		if !ok {
			return Hover{}, false
		}
		return Hover{Markdown: doc.Markdown(p.Language.String()), Span: p.Span(tok.Start, tok.End)}, true
	}
	return Hover{}, false
}
