package makefile

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type frame struct {
	name   string
	closer byte
	active int
	depth  int
}

func (f *File) logicalStart(offset int) int {
	start := offset
	for start > 0 {
		i := start - 1
		for i >= 0 && f.Text[i] != char.Newline {
			i--
		}
		if i <= 0 || f.Text[i-1] != char.Backslash {
			return i + 1
		}
		start = i
	}
	return 0
}

func (f *File) Invocation(offset int) (model.Invocation, bool) {
	offset = min(offset, len(f.Text))
	if slices.ContainsFunc(f.Comments, func(c Span) bool { return c.Start < offset && offset <= c.End }) {
		return model.Invocation{}, false
	}
	var stack []*frame
	text := f.Text
	for i := f.logicalStart(offset); i < offset; i++ {
		c := text[i]
		top := func() *frame {
			if len(stack) == 0 {
				return nil
			}
			return stack[len(stack)-1]
		}
		switch {
		case c == char.Dollar && i+1 < offset && (text[i+1] == char.LeftParen || text[i+1] == char.LeftBrace):
			fr := &frame{closer: char.RightParen}
			if text[i+1] == char.LeftBrace {
				fr.closer = char.RightBrace
			}
			if end, ok := functionName(text, i+2, offset); ok {
				fr.name = text[i+2 : end]
			}
			stack = append(stack, fr)
			i++
		case c == char.Dollar:
			i++
		case top() != nil && (c == char.LeftParen || c == char.LeftBrace):
			top().depth++
		case top() != nil && c == top().closer && top().depth > 0:
			top().depth--
		case top() != nil && c == top().closer:
			stack = stack[:len(stack)-1]
		case top() != nil && c == char.Comma && top().depth == 0:
			top().active++
		}
	}
	for _, fr := range slices.Backward(stack) {
		if fr.name != "" {
			return model.Invocation{Name: fr.name, Kind: model.KindFunction, Active: fr.active}, true
		}
	}
	return model.Invocation{}, false
}
