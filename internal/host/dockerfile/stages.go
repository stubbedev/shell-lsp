package dockerfile

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/host/model"
)

const preamble model.Scope = 1

type Stage struct {
	From         *Instruction
	Index        int
	Name         *Word
	Image        *Word
	Scope        model.Scope
	Span         Span
	Parent       int
	Instructions []*Instruction
}

func (s Stage) Key() string {
	if s.Name == nil {
		return ""
	}
	return strings.ToLower(s.Name.Text)
}

func stageScope(index int) model.Scope { return model.Scope(model.Narrow(index + 2)) }

func (f *File) Preamble() []*Instruction { return f.preamble }

func (f *File) Stages() []Stage { return f.stages }

func (f *File) arrangeStages() {
	f.stageNamed = map[string]stageRange{}
	f.preamble = f.Instructions
	for i, in := range f.Instructions {
		n := len(f.stages)
		if in.Name != "FROM" {
			if n > 0 {
				f.stages[n-1].Instructions = append(f.stages[n-1].Instructions, in)
			}
			continue
		}
		if n == 0 {
			f.preamble = f.Instructions[:i]
		} else {
			f.stages[n-1].Span.End = in.Span.Start
		}
		f.stages = append(f.stages, f.stageFrom(in, n))
		key := f.stages[n].Key()
		named, seen := f.stageNamed[key]
		if !seen {
			named.first = n
		}
		named.last = n
		f.stageNamed[key] = named
	}
}

func (f *File) stageFrom(in *Instruction, index int) Stage {
	s := Stage{From: in, Index: index, Scope: stageScope(index), Span: Span{Start: in.Span.Start, End: len(f.Text)}, Parent: -1}
	if len(in.Args) == 3 && strings.EqualFold(in.Args[1].Text, "AS") {
		s.Name = &in.Args[2]
	}
	if len(in.Args) == 0 {
		return s
	}
	s.Image = &in.Args[0]
	if parent, named := f.stageNamed[strings.ToLower(s.Image.Text)]; named && s.Image.Text != "" {
		s.Parent = parent.last
	}
	return s
}

type stageRange struct{ first, last int }

func (f *File) HasStage(name string, before int) bool {
	named, found := f.stageNamed[strings.ToLower(name)]
	return found && named.first < before
}

func (f *File) lastStage(key string) int {
	if named, found := f.stageNamed[key]; found {
		return named.last
	}
	return -1
}
