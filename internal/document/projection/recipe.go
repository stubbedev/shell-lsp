package projection

import "slices"

const (
	subshellOpen  = "(\n"
	subshellClose = ")\n"
)

type RecipeLine struct {
	Start, Command, End int
	Comment             bool
}

func (l RecipeLine) Empty() bool { return l.Command == l.End }

type LineShells struct {
	unit      int
	b         *Builder
	prelude   Prelude
	commented bool
}

func (b *Builder) LineShells(options string, inherited *Inherited) *LineShells {
	return &LineShells{b: b, prelude: Prelude{Options: options, Inherited: inherited, Value: UnknownValue}, unit: b.NewUnit()}
}

func (s *LineShells) Add(l RecipeLine, body func(RecipeLine)) {
	if l.Empty() {
		return
	}
	if !s.commented {
		s.b.UnitScript(s.unit)
	}
	s.commented = l.Comment
	s.b.Opaque(l.Start, l.Command, "")
	if l.Comment {
		body(l)
		s.b.Opaque(l.End, l.End, "\n")
		return
	}
	s.b.OpenSubshell(l.Command, s.prelude, s.b.host[l.Command:l.End])
	body(l)
	s.b.Opaque(l.End, l.End, "\n"+subshellClose)
}

func (b *Builder) OneShell(options string, inherited *Inherited, lines []RecipeLine, body func(RecipeLine)) {
	b.UnitScript(b.NewUnit())
	wrapped := slices.ContainsFunc(lines, func(l RecipeLine) bool { return !l.Empty() && !l.Comment })
	for i, l := range lines {
		b.Opaque(l.Start, l.Command, "")
		if wrapped && i == 0 {
			b.OpenSubshell(l.Command, Prelude{Options: options, Inherited: inherited, Value: UnknownValue}, b.host[l.Command:lines[len(lines)-1].End])
		}
		body(l)
		b.Opaque(l.End, l.End, "\n")
	}
	if wrapped {
		last := lines[len(lines)-1].End
		b.Opaque(last, last, subshellClose)
	}
}
