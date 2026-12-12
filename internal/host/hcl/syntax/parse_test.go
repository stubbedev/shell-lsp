package syntax

import (
	"strings"
	"testing"
)

func render(src string, e Expr) string {
	switch x := e.(type) {
	case *Literal:
		return src[x.At.Start:x.At.End]
	case *Variable:
		return x.Name.Name
	case *Word:
		return x.Name.Name
	case *GetAttr:
		return render(src, x.Target) + "." + x.Name.Name
	case *Index:
		return render(src, x.Target) + "[" + render(src, x.Key) + "]"
	case *Splat:
		if x.Full {
			return render(src, x.Target) + "[*]"
		}
		return render(src, x.Target) + ".*"
	case *Call:
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			args[i] = render(src, a)
		}
		out := x.Name.Name + "(" + strings.Join(args, ", ")
		if x.Expand {
			out += "..."
		}
		return out + ")"
	case *Tuple:
		items := make([]string, len(x.Items))
		for i, a := range x.Items {
			items[i] = render(src, a)
		}
		return "[" + strings.Join(items, ", ") + "]"
	case *Object:
		items := make([]string, len(x.Items))
		for i, it := range x.Items {
			items[i] = render(src, it.Key) + "=" + render(src, it.Value)
		}
		return "{" + strings.Join(items, ", ") + "}"
	case *For:
		out := "for "
		if x.Key != nil {
			out += x.Key.Name + ","
		}
		out += x.Value.Name + " in " + render(src, x.Coll) + ": "
		if x.KeyExpr != nil {
			out += render(src, x.KeyExpr) + " => "
		}
		out += render(src, x.ValueExpr)
		if x.Group {
			out += "..."
		}
		if x.Cond != nil {
			out += " if " + render(src, x.Cond)
		}
		return "<" + out + ">"
	case *Unary:
		return "(" + x.Op.Text(src) + render(src, x.Operand) + ")"
	case *Binary:
		return "(" + render(src, x.Left) + " " + x.Op.Text(src) + " " + render(src, x.Right) + ")"
	case *Conditional:
		return "(" + render(src, x.Cond) + " ? " + render(src, x.True) + " : " + render(src, x.False) + ")"
	case *Paren:
		return render(src, x.Inner)
	case *Template:
		return "`" + renderParts(src, x.Parts) + "`"
	case *Invalid:
		return "!"
	}
	return "?"
}

func renderParts(src string, parts []Part) string {
	var sb strings.Builder
	for _, p := range parts {
		switch x := p.(type) {
		case *Text:
			sb.WriteString(x.Text)
		case *Interp:
			sb.WriteString("${" + render(src, x.Expr) + "}")
		case *IfPart:
			sb.WriteString("%{if " + render(src, x.Cond) + "}" + renderParts(src, x.Then) + "%{else}" + renderParts(src, x.Else) + "%{endif}")
		case *ForPart:
			sb.WriteString("%{for " + x.Value.Name + " in " + render(src, x.Coll) + "}" + renderParts(src, x.Body) + "%{endfor}")
		}
	}
	return sb.String()
}

func TestParseExpressions(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]string{
		`1 + 2 * 3`:                              "(1 + (2 * 3))",
		`a || b && !c`:                           "(a || (b && (!c)))",
		`a == b ? -1 : x.y[0].z`:                 "((a == b) ? (-1) : x.y[0].z)",
		`f(a, b...)`:                             "f(a, b...)",
		`provider::ns::fn(1)`:                    "provider::ns::fn(1)",
		`[for k, v in m : upper(v) if v]`:        "<for k,v in m: upper(v) if v>",
		`{for k, v in m : k => v...}`:            "<for k,v in m: k => v...>",
		"{\n  a = 1\n  \"b\" : 2, c = 3\n}":      "{a=1, `b`=2, c=3}",
		`list[*].id`:                             "list[*].id",
		`list.*.id`:                              "list.*.id",
		`list.0`:                                 "list[0]",
		`"a${b}c%{ if d }e%{ else }f%{ endif }"`: "`a${b}c%{if d}e%{else}f%{endif}`",
		`"x%{ for i in l }${i}%{ endfor }"`:      "`x%{for i in l}${i}%{endfor}`",
		`"$${a} %%{b} é\""`:                      "`${a} %{b} é\"`",
		"(\n  1 +\n  2\n)":                       "(1 + 2)",
		`{ for = 1 }`:                            "{for=1}",
	} {
		f := Parse("x = " + src + "\n")
		if len(f.Errors) > 0 {
			t.Errorf("%s: %v", src, f.Errors)
			continue
		}
		a := f.Body.Items[0].(*Attribute)
		if got := render(f.Text, a.Value); got != want {
			t.Errorf("%s = %s, want %s", src, got, want)
		}
	}
}

func TestParseBlocksAndPositions(t *testing.T) {
	t.Parallel()

	src := "# c\ntarget \"app\" lbl {\n  a = 1\n  inner {}\n  one { x = \"y\" }\n}\nb = <<-EOT\n  hi ${n}\n  EOT\n"
	f := Parse(src)
	if len(f.Errors) > 0 {
		t.Fatal(f.Errors)
	}
	if len(f.Body.Items) != 2 {
		t.Fatalf("items = %d", len(f.Body.Items))
	}
	b := f.Body.Items[0].(*Block)
	if b.Type.Name != "target" || len(b.Labels) != 2 || b.Labels[0].Name != "app" || !b.Labels[0].Quoted || b.Labels[1].Name != "lbl" {
		t.Errorf("block = %+v", b)
	}
	if got := src[b.Span.Start:b.Span.End]; !strings.HasPrefix(got, "target") || !strings.HasSuffix(got, "}") {
		t.Errorf("block span %q", got)
	}
	if len(b.Body.Items) != 3 {
		t.Errorf("body items = %d", len(b.Body.Items))
	}
	h := f.Body.Items[1].(*Attribute).Value.(*Template)
	if h.Heredoc == nil || !h.Heredoc.Flush || h.Heredoc.Marker != "EOT" || src[h.Heredoc.Body.Start:h.Heredoc.Body.End] != "  hi ${n}\n" {
		t.Errorf("heredoc = %+v", h.Heredoc)
	}
	if got := render(src, h); got != "`  hi ${n}\n`" {
		t.Errorf("heredoc parts = %s", got)
	}
}

func TestParseReportsErrors(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]string{
		"a = \n":                    "expected an expression",
		"a = 1 2\n":                 "expected a newline after the attribute",
		"b {\n":                     "`{` is never closed",
		"b { x = 1\n y = 2 }\n":     "a single-line block holds at most one attribute",
		"a = [1, 2\n":               "`[` is never closed",
		"a = f(1\nb = 2\n":          "expected `)` to close the `(` at line 1, column 6",
		"a = \"${x\"\n":             "the string is never closed",
		"a = \"%{ if x }y\"\n":      "is never closed by `%{ endif }`",
		"a = \"%{ endif }\"\n":      "has no directive to end",
		"b \"${x}\" {}\n":           "a block label cannot hold template sequences",
		"a = {\n  x = 1 y = 2\n}\n": "expected a newline or `,` after the object item",
		"a = @\n":                   "`@` cannot start an expression",
		"a = { ] }\n":               "expected",
		") = 1\nb = 2\n":            "expected an attribute name or a block type",
	} {
		f := Parse(src)
		if len(f.Errors) == 0 || !strings.Contains(f.Errors[0].Message, want) {
			t.Errorf("Parse(%q) errors = %v, want %q", src, f.Errors, want)
		}
	}
}

func TestParseRecoversAfterAnError(t *testing.T) {
	t.Parallel()

	f := Parse("a = 1 2\nb = 3\nc {\n  ) bad\n  d = 4\n}\n")
	if len(f.Errors) != 2 {
		t.Fatalf("errors = %v", f.Errors)
	}
	if len(f.Body.Items) != 3 || len(f.Body.Items[2].(*Block).Body.Items) != 1 {
		t.Errorf("items = %+v", f.Body.Items)
	}
}
