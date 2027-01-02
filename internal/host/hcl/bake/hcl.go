package bake

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/host/hcl/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const (
	targetBlock   = "target"
	variableBlock = "variable"
	attrDefault   = "default"
)

type syntaxError struct {
	line, column int
	message      string
}

func (e *syntaxError) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.line, e.column, e.message)
}

func failAt(src string, e syntax.Error) error {
	before := src[:min(e.Span.Start, len(src))]
	line := strings.Count(before, "\n") + 1
	column := utf8.RuneCountInString(before[strings.LastIndexByte(before, char.Newline)+1:]) + 1
	return &syntaxError{line: line, column: column, message: e.Message}
}

func parseHCL(src string) (file, error) {
	parsed := syntax.Parse(src)
	if len(parsed.Errors) > 0 {
		return file{}, failAt(src, parsed.Errors[0])
	}
	out := file{Variables: variables{}}
	for _, b := range parsed.Body.Blocks() {
		if len(b.Labels) != 1 {
			continue
		}
		name := b.Labels[0].Name
		switch b.Type.Name {
		case targetBlock:
			out.Targets = append(out.Targets, targetOf(name, b.Body))
		case variableBlock:
			if a, ok := b.Body.Attribute(attrDefault); ok {
				out.Variables[name] = templateOf(a.Value)
			}
		}
	}
	return out, nil
}

func targetOf(name string, body *syntax.Body) target {
	t := target{Name: name}
	for _, a := range body.Attributes() {
		switch a.Name.Name {
		case attrContext:
			v := templateOf(a.Value)
			t.Context = &v
		case attrDockerfile:
			v := templateOf(a.Value)
			t.Dockerfile = &v
		case attrContexts:
			t.Contexts = object(a.Value)
		case attrInherits:
			t.Inherits = names(a.Value)
		}
	}
	return t
}

func templateOf(e syntax.Expr) template {
	t, ok := e.(*syntax.Template)
	if !ok || t.Heredoc != nil {
		return unknown
	}
	var b templateBuilder
	for _, p := range t.Parts {
		switch x := p.(type) {
		case *syntax.Text:
			b.text(x.Text)
		case *syntax.Interp:
			if v, plain := x.Expr.(*syntax.Variable); plain {
				b.reference(v.Name.Name)
				continue
			}
			b.reference("")
		default:
			b.reference("")
		}
	}
	return b.build()
}

func keyName(item syntax.ObjectItem) (string, bool) {
	if w, bare := item.Key.(*syntax.Word); bare {
		return w.Name.Name, true
	}
	return templateOf(item.Key).plain()
}

func object(e syntax.Expr) map[string]template {
	o, ok := e.(*syntax.Object)
	if !ok {
		return nil
	}
	out := map[string]template{}
	for _, item := range o.Items {
		if key, plain := keyName(item); plain {
			out[key] = templateOf(item.Value)
		}
	}
	return out
}

func names(e syntax.Expr) []string {
	t, ok := e.(*syntax.Tuple)
	if !ok {
		return nil
	}
	var out []string
	for _, item := range t.Items {
		if name, plain := templateOf(item).plain(); plain {
			out = append(out, name)
		}
	}
	return out
}
