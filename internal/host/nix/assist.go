package nix

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/nix/scope"
	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/similar"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

func (c *checker) undefinedFixes(u scope.Use) []finding.Fix {
	var out []finding.Fix
	span := u.Node.Span()
	if closest, found := c.namesNear(span.Start).Closest(u.Name); found {
		out = append(out, c.offer("Change to `"+closest+"`", finding.Review, textedit.Edit{Start: span.Start, End: span.End, NewText: closest})...)
	}
	if edit, found := c.addedFormal(u.Name, span.Start); found {
		out = append(out, c.offer("Add `"+u.Name+"` to the arguments of this function", finding.Review, edit)...)
	}
	return out
}

func (c *checker) addedFormal(name string, at int) (textedit.Edit, bool) {
	if !c.patterns.read {
		c.patterns = patternsOf(c.tree)
	}
	pattern, found := c.patterns.around(at)
	if !found {
		return textedit.Edit{}, false
	}
	return formalInsertion(c.tree.Text, pattern, name), true
}

func (c *checker) namesNear(offset int) similar.Index {
	at := c.table.ScopeAt(offset)
	if names, known := c.nearby[at]; known {
		return names
	}
	names := similar.NewIndex(func(yield func(string) bool) {
		for _, name := range c.table.NamesAt(offset).Visible {
			if !yield(name.Name) {
				return
			}
		}
	})
	if c.nearby == nil {
		c.nearby = map[*scope.Scope]similar.Index{}
	}
	c.nearby[at] = names
	return names
}

type patternBody struct {
	pattern *syntax.PatternParam
	span    syntax.Span
}

type openPatterns struct {
	read  bool
	ahead []patternBody
	open  []patternBody
}

func patternsOf(tree *syntax.File) openPatterns {
	out := openPatterns{read: true}
	visit := func(n syntax.Node) bool {
		if lambda, isLambda := n.(*syntax.Lambda); isLambda {
			if p, patterned := lambda.Param.(*syntax.PatternParam); patterned && p.Closed {
				out.ahead = append(out.ahead, patternBody{pattern: p, span: syntax.Span{Start: lambda.Body.Span().Start, End: lambda.Span().End}})
			}
		}
		return true
	}
	syntax.Inspect(tree.Root, visit)
	for _, stray := range tree.Stray {
		syntax.Inspect(stray, visit)
	}
	slices.SortStableFunc(out.ahead, func(a, b patternBody) int { return cmp.Compare(a.span.Start, b.span.Start) })
	return out
}

// around is asked for offsets that never go back.
func (o *openPatterns) around(at int) (*syntax.PatternParam, bool) {
	for len(o.ahead) > 0 && o.ahead[0].span.Start <= at {
		o.open, o.ahead = append(o.open, o.ahead[0]), o.ahead[1:]
	}
	for len(o.open) > 0 && o.open[len(o.open)-1].span.End <= at {
		o.open = o.open[:len(o.open)-1]
	}
	if len(o.open) == 0 {
		return nil, false
	}
	return o.open[len(o.open)-1].pattern, true
}

func formalInsertion(text string, pattern *syntax.PatternParam, name string) textedit.Edit {
	if len(pattern.Formals) == 0 {
		open := pattern.Span().Start
		if pattern.Alias != nil && pattern.AliasFirst {
			open = pattern.Alias.Span().End
		}
		brace := open + strings.IndexByte(text[open:], char.LeftBrace) + 1
		at := skipBlank(text, brace)
		if pattern.Ellipsis {
			return textedit.Edit{Start: at, End: at, NewText: name + ", "}
		}
		return textedit.Edit{Start: brace, End: brace, NewText: " " + name}
	}
	last := pattern.Formals[len(pattern.Formals)-1].Span()
	start := textline.Start(text, last.Start)
	if strings.TrimLeft(text[start:last.Start], " \t") == "" && strings.IndexByte(text[pattern.Span().Start:last.Start], char.Newline) >= 0 {
		return textedit.Edit{Start: last.End, End: last.End, NewText: ",\n" + text[start:last.Start] + name}
	}
	return textedit.Edit{Start: last.End, End: last.End, NewText: ", " + name}
}

func (d *Document) stringAt(selection model.Span) (*syntax.String, bool) {
	var found *syntax.String
	d.inspect(func(n syntax.Node) bool {
		s := n.Span()
		if s.Start > selection.Start || selection.End > s.End {
			return false
		}
		if str, isString := n.(*syntax.String); isString {
			found = str
		}
		return true
	})
	return found, found != nil && found.Closed
}

func (d *Document) rewriteString(selection model.Span) (Refactoring, bool) {
	str, ok := d.stringAt(selection)
	if !ok {
		return Refactoring{}, false
	}
	f := &file{src: d.tree.Text, tree: d.tree, table: d.table}
	var rewritten, title string
	switch str.Kind {
	case syntax.Quoted:
		rewritten, ok = f.asIndented(str)
		title = "Rewrite as an indented string"
	case syntax.Indented:
		rewritten, ok = f.asQuoted(str)
		title = "Rewrite as a quoted string"
	}
	if !ok || !f.sameValue(str, rewritten) {
		return Refactoring{}, false
	}
	span := str.Span()
	return d.guarded(title, RefactorRewrite, textedit.Edit{Start: span.Start, End: span.End, NewText: rewritten})
}

func (f *file) sameValue(str *syntax.String, rewritten string) bool {
	tree := syntax.Parse(rewritten)
	parsed, isString := tree.Root.(*syntax.String)
	if !isString || !parsed.Closed || len(tree.Errors) > 0 || len(tree.Stray) > 0 {
		return false
	}
	other := &file{src: rewritten, tree: tree, table: scope.Resolve(tree)}
	return f.standInBody(str).Text() == other.standInBody(parsed).Text()
}

const indentedStep = "  "

func (f *file) asIndented(str *syntax.String) (string, bool) {
	var body strings.Builder
	for _, part := range str.Parts {
		s := part.Span()
		switch part := part.(type) {
		case *syntax.Literal:
			if strings.IndexByte(part.Text, char.Newline) >= 0 {
				return "", false
			}
			body.WriteString(strings.ReplaceAll(part.Text, "''", "'''"))
		case *syntax.Escape:
			switch part.Text {
			case "\n":
				body.WriteByte(char.Newline)
			case "\t":
				body.WriteString("''\\t")
			case "\r":
				body.WriteString("''\\r")
			case "$":
				body.WriteString("''$")
			case "${":
				body.WriteString("''${")
			default:
				body.WriteString(strings.ReplaceAll(part.Text, "''", "'''"))
			}
		case *syntax.Interpolation:
			body.WriteString(f.src[s.Start:s.End])
		}
	}
	text := body.String()
	if strings.IndexByte(text, char.Newline) < 0 {
		return "''" + text + "''", true
	}
	line := f.src[textline.Start(f.src, str.Span().Start):str.Span().Start]
	base := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	var out strings.Builder
	out.WriteString("''\n")
	ended := strings.HasSuffix(text, "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, l := range lines {
		if l != "" {
			out.WriteString(base + indentedStep + l)
		}
		if i < len(lines)-1 {
			out.WriteByte(char.Newline)
		}
	}
	if ended {
		out.WriteString("\n" + base)
	}
	out.WriteString("''")
	return out.String(), true
}

var quotedText = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "${", `\${`, "\n", `\n`, "\t", `\t`, "\r", `\r`)

func (f *file) asQuoted(str *syntax.String) (string, bool) {
	var holes []string
	for _, part := range str.Parts {
		if _, isHole := part.(*syntax.Interpolation); isHole {
			s := part.Span()
			holes = append(holes, f.src[s.Start:s.End])
		}
	}
	decoded := f.standInBody(str).Text()
	pieces := strings.Split(decoded, holeStandIn)
	if len(pieces) != len(holes)+1 {
		return "", false
	}
	var out strings.Builder
	out.WriteByte(char.DoubleQuote)
	for i, piece := range pieces {
		out.WriteString(quotedText.Replace(piece))
		if i < len(holes) {
			out.WriteString(holes[i])
		}
	}
	out.WriteByte(char.DoubleQuote)
	return out.String(), true
}

func (d *Document) inheritAt(selection model.Span) (*syntax.Inherit, bool) {
	var found *syntax.Inherit
	d.inspect(func(n syntax.Node) bool {
		s := n.Span()
		if s.Start > selection.Start || selection.End > s.End {
			return false
		}
		if stmt, isInherit := n.(*syntax.Inherit); isInherit {
			found = stmt
		}
		return true
	})
	return found, found != nil
}

func (d *Document) toBindings(selection model.Span) (Refactoring, bool) {
	stmt, ok := d.inheritAt(selection)
	if !ok || len(stmt.Attrs) == 0 {
		return Refactoring{}, false
	}
	from := ""
	if stmt.From != nil {
		from = d.text(syntax.Unparenthesized(stmt.From.Inner).Span()) + "."
		if !selectable(stmt.From.Inner) {
			from = d.text(stmt.From.Span()) + "."
		}
	}
	bindings := make([]string, 0, len(stmt.Attrs))
	for _, attr := range stmt.Attrs {
		id, plain := attr.(*syntax.IdentAttr)
		if !plain {
			return Refactoring{}, false
		}
		bindings = append(bindings, id.Name+" = "+from+id.Name+";")
	}
	span := stmt.Span()
	line := d.tree.Text[textline.Start(d.tree.Text, span.Start):span.Start]
	separator := " "
	if strings.TrimLeft(line, " \t") == "" {
		separator = "\n" + line
	}
	title := "Convert to `" + bindings[0] + "`"
	if len(bindings) > 1 {
		title = "Convert this inherit to bindings"
	}
	r, offered := d.guarded(title, RefactorRewrite, textedit.Edit{Start: span.Start, End: span.End, NewText: strings.Join(bindings, separator)})
	r.repeats = true
	return r, offered
}

func selectable(e syntax.Expr) bool {
	switch syntax.Unparenthesized(e).(type) {
	case *syntax.Ident, *syntax.Select, *syntax.AttrSet:
		return true
	}
	return false
}

func (d *Document) toggledAttr(selection model.Span) (Refactoring, bool) {
	site, ok := d.bindingAt(selection)
	if !ok {
		return Refactoring{}, false
	}
	i := slices.IndexFunc(site.assign.Path, func(a syntax.Attr) bool {
		s := a.Span()
		return s.Start <= selection.Start && selection.End <= s.End
	})
	if i < 0 {
		return Refactoring{}, false
	}
	attr := site.assign.Path[i]
	span := attr.Span()
	switch attr := attr.(type) {
	case *syntax.IdentAttr:
		return d.guarded("Quote `"+attr.Name+"`", RefactorRewrite, textedit.Edit{Start: span.Start, End: span.End, NewText: `"` + attr.Name + `"`})
	case *syntax.StringAttr:
		name, static := syntax.AttrName(attr)
		if !static || !ValidName(model.KindAttribute, name) {
			return Refactoring{}, false
		}
		return d.guarded("Remove the quotes from `"+name+"`", RefactorRewrite, textedit.Edit{Start: span.Start, End: span.End, NewText: name})
	}
	return Refactoring{}, false
}
