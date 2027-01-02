package hcl

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/document/projection"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/syntax"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const (
	blockProvisioner = "provisioner"
	attrInline       = "inline"
	attrCommand      = "command"
	attrInterpreter  = "interpreter"
	attrShebang      = "inline_shebang"
	shebangMark      = "#!"
)

var inlineProvisioners = []string{"shell", "remote-exec"}

type script struct {
	templates []*syntax.Template
	shell     runShell
}

type runShell struct {
	detection dialect.Detection
	options   string
}

func invoked(found shelloptions.Invocation, ok bool, evidence string) (runShell, bool) {
	if !ok {
		return runShell{}, false
	}
	d, ok := found.Dialect()
	if !ok {
		return runShell{}, false
	}
	return runShell{detection: dialect.Detection{Dialect: d, Source: dialect.SourceHostSetting, Evidence: evidence}, options: found.Flags.SetCommand()}, true
}

func (d *Document) project() (*projection.Map, dialect.Detection, []model.Shell) {
	b := projection.NewBuilder(d.File.Text)
	b.Shell(defaultDetection)
	scripts := d.scripts()
	shells := make([]model.Shell, 0, len(scripts))
	detections := make([]dialect.Detection, 0, len(scripts))
	for _, s := range scripts {
		first, last := s.templates[0], s.templates[len(s.templates)-1]
		b.Shell(s.shell.detection)
		b.UnitScript(b.NewUnit())
		b.Opaque(first.At.Start, first.At.Start, s.shell.options)
		for i, t := range s.templates {
			if i > 0 {
				b.Opaque(t.At.Start, t.At.Start, "\n")
			}
			project(b, d.File.Text, t)
		}
		if last.Heredoc == nil {
			b.Opaque(last.At.End, last.At.End, "\n")
		}
		shells = append(shells, model.Shell{Span: Span{Start: first.At.Start, End: last.At.End}, Scope: model.Global})
		detections = append(detections, s.shell.detection)
	}
	detection, _ := dialect.Choose(detections, func(d dialect.Detection) dialect.Detection { return d }, tool)
	return b.Map(), detection, shells
}

func (d *Document) scripts() []script {
	var out []script
	claimed := map[*syntax.Template]bool{}
	var visit func(body *syntax.Body, block *syntax.Block)
	visit = func(body *syntax.Body, block *syntax.Block) {
		if s, ok := d.provisioner(block); ok {
			for _, t := range s.templates {
				claimed[t] = true
			}
			out = append(out, s)
		}
		for _, it := range body.Items {
			switch x := it.(type) {
			case *syntax.Attribute:
				syntax.Inspect(x.Value, func(e syntax.Expr) bool {
					t, ok := e.(*syntax.Template)
					if !ok || claimed[t] {
						return true
					}
					if shell, ok := shebangShell(t); ok {
						out = append(out, script{templates: []*syntax.Template{t}, shell: shell})
						return false
					}
					return true
				})
			case *syntax.Block:
				visit(x.Body, x)
			}
		}
	}
	visit(d.File.Body, nil)
	slices.SortFunc(out, func(a, b script) int { return a.templates[0].At.Start - b.templates[0].At.Start })
	return out
}

func firstLine(t *syntax.Template) string {
	if len(t.Parts) == 0 {
		return ""
	}
	text, ok := t.Parts[0].(*syntax.Text)
	if !ok {
		return ""
	}
	line, _, _ := strings.Cut(text.Text, "\n")
	return line
}

func shebangShell(t *syntax.Template) (runShell, bool) {
	line := firstLine(t)
	if t.Heredoc != nil && t.Heredoc.Flush {
		line = strings.TrimLeft(line, " \t")
	}
	if !strings.HasPrefix(line, shebangMark) {
		return runShell{}, false
	}
	found, ok := shelloptions.InvokeShebang(line + "\n")
	return invoked(found, ok, line)
}

func plainWords(e syntax.Expr) ([]string, bool) {
	t, ok := e.(*syntax.Tuple)
	if !ok {
		return nil, false
	}
	words := make([]string, 0, len(t.Items))
	for _, item := range t.Items {
		tmpl, isTemplate := item.(*syntax.Template)
		if !isTemplate {
			return nil, false
		}
		w, plain := tmpl.Plain()
		if !plain {
			return nil, false
		}
		words = append(words, w)
	}
	return words, true
}

func (d *Document) provisioner(block *syntax.Block) (script, bool) {
	if d.Flavour != Generic || block == nil || block.Type.Name != blockProvisioner || len(block.Labels) != 1 {
		return script{}, false
	}
	shell := runShell{detection: defaultDetection}
	body := block.Body
	switch label := block.Labels[0].Name; {
	case slices.Contains(inlineProvisioners, label):
		if a, ok := body.Attribute(attrShebang); ok {
			if t, isTemplate := a.Value.(*syntax.Template); isTemplate {
				if line, plain := t.Plain(); plain {
					line = shebangMark + strings.TrimPrefix(line, shebangMark)
					found, ok := shelloptions.InvokeShebang(line + "\n")
					if run, known := invoked(found, ok, line); known {
						shell = run
					}
				}
			}
		}
		a, ok := body.Attribute(attrInline)
		if !ok {
			return script{}, false
		}
		tuple, ok := a.Value.(*syntax.Tuple)
		if !ok {
			return script{}, false
		}
		var templates []*syntax.Template
		for _, item := range tuple.Items {
			if t, isTemplate := item.(*syntax.Template); isTemplate {
				templates = append(templates, t)
			}
		}
		if len(templates) == 0 {
			return script{}, false
		}
		return script{templates: templates, shell: shell}, true
	case label == "local-exec":
		a, ok := body.Attribute(attrCommand)
		if !ok {
			return script{}, false
		}
		t, ok := a.Value.(*syntax.Template)
		if !ok {
			return script{}, false
		}
		if i, ok := body.Attribute(attrInterpreter); ok {
			words, plain := plainWords(i.Value)
			if !plain {
				return script{}, false
			}
			found, ok := shelloptions.Invoke(words)
			run, known := invoked(found, ok, strings.Join(words, " "))
			if !known {
				return script{}, false
			}
			shell = run
		}
		return script{templates: []*syntax.Template{t}, shell: shell}, true
	}
	return script{}, false
}

func project(b *projection.Builder, src string, t *syntax.Template) {
	if t.Heredoc == nil {
		b.Enter(projection.NewRegion(quotedEncoder, nil))
		decode(b, src, t.Parts, t.At.Start+1, t.At.End-1, true)
		return
	}
	body := t.Heredoc.Body
	lines := lineStarts(src, body)
	indent := 0
	if t.Heredoc.Flush {
		indent = minIndent(src, lines, body.End)
	}
	b.Enter(projection.NewRegion(heredocEncoder(strings.Repeat(" ", indent), t.Heredoc.Marker), nil))
	for i, at := range lines {
		stop := body.End
		if i+1 < len(lines) {
			stop = lines[i+1]
		}
		stripped := at + min(leadingSpaces(src[at:stop]), indent)
		b.Indent(at, stripped)
		decode(b, src, t.Parts, stripped, stop, false)
	}
}

func lineStarts(src string, body Span) []int {
	out := []int{body.Start}
	for at := body.Start; at < body.End; {
		nl := strings.IndexByte(src[at:body.End], char.Newline)
		if nl < 0 || at+nl+1 >= body.End {
			break
		}
		at += nl + 1
		out = append(out, at)
	}
	return out
}

func leadingSpaces(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

func minIndent(src string, lines []int, end int) int {
	best := -1
	for i, at := range lines {
		stop := end
		if i+1 < len(lines) {
			stop = lines[i+1]
		}
		line := strings.TrimRight(src[at:stop], "\r\n")
		if n := leadingSpaces(line); n < len(line) && (best < 0 || n < best) {
			best = n
		}
	}
	return max(best, 0)
}

func decode(b *projection.Builder, src string, parts []syntax.Part, from, to int, quoted bool) {
	for _, p := range parts {
		s := p.PartSpan()
		lo, hi := max(s.Start, from), min(s.End, to)
		if lo >= hi {
			continue
		}
		if _, text := p.(*syntax.Text); !text {
			b.Placeholder(s.Start, s.End)
			continue
		}
		literal(b, src, lo, hi, quoted)
	}
}

func literal(b *projection.Builder, src string, from, to int, quoted bool) {
	run := from
	for i := from; i < to; {
		n, decoded := escapeAt(src[i:to], quoted)
		if n == 0 {
			i++
			continue
		}
		b.Verbatim(run, i)
		b.Escape(i, i+n, decoded)
		i += n
		run = i
	}
	b.Verbatim(run, to)
}

func escapeAt(rest string, quoted bool) (int, string) {
	if strings.HasPrefix(rest, "$${") || strings.HasPrefix(rest, "%%{") {
		return 3, rest[1:3]
	}
	if !quoted {
		return 0, ""
	}
	if decoded, n, ok := syntax.Escape(rest); ok {
		return n, decoded
	}
	return 0, ""
}

var quotedEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`, "${", "$${", "%{", "%%{")

func joinsSequence(host string, start, end int, text string) bool {
	return (strings.HasSuffix(text, "$") || strings.HasSuffix(text, "%")) && strings.HasPrefix(host[end:], "{") ||
		strings.HasPrefix(text, "{") && (strings.HasSuffix(host[:start], "$") || strings.HasSuffix(host[:start], "%"))
}

func quotedEncoder(host string, start, end int, text string) (string, bool) {
	if joinsSequence(host, start, end, text) {
		return "", false
	}
	return quotedEscapes.Replace(text), true
}

var heredocEscapes = strings.NewReplacer("${", "$${", "%{", "%%{")

func heredocEncoder(indent, marker string) projection.Encoder {
	return func(host string, start, end int, text string) (string, bool) {
		if joinsSequence(host, start, end, text) {
			return "", false
		}
		for line := range strings.SplitSeq(text, "\n") {
			if strings.TrimSpace(line) == marker {
				return "", false
			}
		}
		return strings.ReplaceAll(heredocEscapes.Replace(text), "\n", "\n"+indent), true
	}
}
