package textspan

type Span struct {
	Start, End int
}

func (s Span) Touches(offset int) bool {
	return s.Start <= offset && offset <= s.End
}

func (s Span) HasByteAt(offset int) bool {
	return s.Start <= offset && offset < s.End
}

func (s Span) HasByteBefore(offset int) bool {
	return s.Start < offset && offset <= s.End
}

func (s Span) Covers(offset int) bool {
	return s.HasByteAt(offset) || s.Start == s.End && offset == s.Start
}

func (s Span) Encloses(o Span) bool {
	return s.Start <= o.Start && o.End <= s.End
}
