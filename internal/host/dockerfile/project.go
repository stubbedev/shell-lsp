package dockerfile

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/document/projection"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const (
	tool          = "Dockerfile"
	subshellOpen  = "(\n"
	subshellClose = "\n)\n"
)

var (
	defaultDetection = dialect.Detection{Dialect: dialect.Posix, Source: dialect.SourceHostDefault, Evidence: tool}
	defaultRunShell  = runShell{detection: defaultDetection, analysed: true}
)

type runShell struct {
	detection dialect.Detection
	analysed  bool
	options   string
}

type Analysis struct {
	File      *File
	Map       *projection.Map
	Detection dialect.Detection
	Index     *model.Index
}

func Analyze(text string) Analysis {
	f := Parse(text)
	m, detection, shells := f.project()
	return Analysis{File: f, Map: m, Detection: detection, Index: f.Index(shells)}
}

func Project(text string) (*projection.Map, dialect.Detection) {
	m, detection, _ := Parse(text).project()
	return m, detection
}

type projector struct {
	f      *File
	b      *projection.Builder
	shells []model.Shell
}

func lineEncoder(_ string, _, _ int, text string) (string, bool) {
	return text, !strings.ContainsRune(text, char.Newline)
}

func bodyEncoder(_ string, _, _ int, text string) (string, bool) { return text, true }

func (f *File) project() (*projection.Map, dialect.Detection, []model.Shell) {
	p := &projector{f: f, b: projection.NewBuilder(f.Text)}
	p.b.Shell(defaultDetection)
	var detections []dialect.Detection
	stages := f.Stages()
	ends := make([]runShell, len(stages))
	pragmas := slices.DeleteFunc(f.Pragmas(), func(p Pragma) bool { return p.Kind != PragmaShell })
	for i, s := range stages {
		shell := defaultRunShell
		if s.Parent >= 0 {
			shell = ends[s.Parent]
		}
		for i > 0 && len(pragmas) > 0 && pragmas[0].Span.Start < s.From.Span.Start {
			pragmas = pragmas[1:]
		}
		declared := f.inheritedNames(s)
		for _, in := range s.Instructions {
			for len(pragmas) > 0 && pragmas[0].Span.Start < in.Span.Start {
				shell = pragmaShell(f, pragmas[0])
				pragmas = pragmas[1:]
			}
			if in.Name == "SHELL" && in.Form == FormJSON {
				shell = shellOf(f, in)
			}
			for _, target := range []*Instruction{in, in.Inner} {
				if target != nil && shell.analysed && p.script(target, shell, declared, s.Scope) {
					detections = append(detections, shell.detection)
				}
			}
			declared = append(declared, f.declares(in)...)
		}
		ends[i] = shell
	}
	detection, _ := dialect.Choose(detections, func(d dialect.Detection) dialect.Detection { return d }, tool)
	return p.b.Map(), detection, p.shells
}

func shellOf(f *File, in *Instruction) runShell {
	words := make([]string, len(in.JSON))
	for i, w := range in.JSON {
		words[i] = w.Text
	}
	found, ok := shelloptions.Invoke(words)
	return invoked(found, ok, f.Text[in.Line.Start:in.Line.End])
}

func pragmaShell(f *File, p Pragma) runShell {
	found, ok := shelloptions.Invoke([]string{p.Shell})
	return invoked(found, ok, f.Text[p.Span.Start:p.Span.End])
}

func invoked(found shelloptions.Invocation, ok bool, evidence string) runShell {
	if !ok {
		return runShell{}
	}
	d, ok := found.Dialect()
	if !ok {
		return runShell{}
	}
	return runShell{
		detection: dialect.Detection{Dialect: d, Source: dialect.SourceHostSetting, Evidence: evidence},
		analysed:  true,
		options:   found.Flags.SetCommand(),
	}
}

func (f *File) declares(in *Instruction) []string {
	if in.Name != "ARG" && in.Name != "ENV" {
		return nil
	}
	var out []string
	for _, p := range f.Pairs(in) {
		out = append(out, p.Key.Text)
	}
	return out
}

func (f *File) inheritedNames(s Stage) []string {
	var out []string
	stages := f.Stages()
	for parent := s.Parent; parent >= 0; parent = stages[parent].Parent {
		for _, in := range stages[parent].Instructions {
			if in.Name == "ENV" {
				out = append(out, f.declares(in)...)
			}
		}
	}
	return out
}

func prelude(names []string) string {
	var sb strings.Builder
	sorted := slices.Clone(names)
	slices.Sort(sorted)
	for _, name := range slices.Compact(sorted) {
		if nameEnd(name, 0) == len(name) && name != "" {
			sb.WriteString(name + "=" + projection.Dynamic + "\n")
		}
	}
	return sb.String()
}

func (p *projector) script(in *Instruction, shell runShell, declared []string, scope model.Scope) bool {
	if in.Form != FormShell {
		return false
	}
	command := strings.TrimSpace(in.Logical(p.f.Text, in.Command))
	if len(in.Heredocs) == 1 && bareHeredoc(command) {
		return p.heredocScript(in.Heredocs[0], shell, declared, scope)
	}
	p.b.Shell(shell.detection)
	p.b.Region(lineEncoder)
	p.b.Script()
	p.b.Opaque(in.Command.Start, in.Command.Start, subshellOpen+shell.options+prelude(declared))
	p.command(in)
	end := in.Command.End
	for _, h := range in.Heredocs {
		p.b.Opaque(end, end, "\n")
		p.b.Region(bodyEncoder)
		p.b.Verbatim(h.Body.Start, h.Span.End)
		end = h.Span.End
	}
	p.b.Opaque(end, end, subshellClose)
	p.shells = append(p.shells, model.Shell{Span: Span{Start: in.Command.Start, End: end}, Scope: scope})
	return true
}

func bareHeredoc(command string) bool {
	_, _, _, ok := heredocMarker(command)
	return ok
}

func (p *projector) command(in *Instruction) {
	at := in.Command.Start
	for _, piece := range in.Pieces {
		if piece.Comment {
			continue
		}
		from, to := max(piece.Span.Start, in.Command.Start), min(piece.Span.End, in.Command.End)
		if from >= to {
			continue
		}
		if at < from {
			p.b.Opaque(at, from, "\\\n")
		}
		p.b.Verbatim(from, to)
		at = to
	}
}

func (p *projector) heredocScript(h Heredoc, shell runShell, declared []string, scope model.Scope) bool {
	body := p.f.Text[h.Body.Start:h.Body.End]
	if first, _, _ := strings.Cut(body, "\n"); strings.HasPrefix(first, "#!") {
		found, ok := shelloptions.InvokeShebang(body)
		shell = invoked(found, ok, first)
		if !shell.analysed {
			return false
		}
	}
	p.b.Shell(shell.detection)
	p.b.Region(bodyEncoder)
	p.b.Script()
	p.b.Opaque(h.Body.Start, h.Body.Start, subshellOpen+shell.options+prelude(declared))
	p.b.Verbatim(h.Body.Start, h.Body.End)
	p.b.Opaque(h.Body.End, h.Body.End, subshellClose)
	p.shells = append(p.shells, model.Shell{Span: h.Body, Scope: scope})
	return true
}
