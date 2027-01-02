package textline

import (
	"iter"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func Start(text string, offset int) int {
	return strings.LastIndexByte(text[:offset], char.Newline) + 1
}

func End(text string, offset int) int {
	if i := strings.IndexByte(text[offset:], char.Newline); i >= 0 {
		return offset + i
	}
	return len(text)
}

func Bounds(text string, offset int) (int, int) {
	return Start(text, offset), End(text, offset)
}

func Next(text string, offset int) int {
	return min(End(text, offset)+1, len(text))
}

func Indent(text string, offset int) string {
	line := text[Start(text, offset):]
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func BlankBefore(text string, offset int) bool {
	before := strings.TrimRight(text[:offset], " \t")
	return before == "" || before[len(before)-1] == char.Newline
}

func BlankAfter(text string, offset int) bool {
	return strings.TrimSpace(text[offset:End(text, offset)]) == ""
}

func Owns(text string, start, end int) bool {
	return BlankBefore(text, start) && BlankAfter(text, end)
}

func CommentsAbove(text string, lineStart int) iter.Seq2[int, int] {
	return func(yield func(start, end int) bool) {
		for lineStart > 0 {
			end := lineStart - 1
			start := Start(text, end)
			if !strings.HasPrefix(strings.TrimSpace(text[start:end]), "#") || !yield(start, end) {
				return
			}
			lineStart = start
		}
	}
}

func CommentBlockStart(text string, lineStart int) int {
	for start, end := range CommentsAbove(text, lineStart) {
		if strings.HasPrefix(strings.TrimSpace(text[start:end]), "#!") {
			break
		}
		lineStart = start
	}
	return lineStart
}
