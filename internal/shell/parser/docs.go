package parser

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

func docComment(text string, lineStart int) string {
	return strings.Join(docLinesAbove(text, lineStart), "\n")
}

func docLinesAbove(text string, lineStart int) []string {
	var lines []string
	for line := range strings.Lines(text[textline.CommentBlockStart(text, lineStart):lineStart]) {
		if body, ok := docLine(line); ok {
			lines = append(lines, body)
		}
	}
	return lines
}

func docLine(comment string) (string, bool) {
	body := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(comment), "#"), " ")
	return body, !strings.HasPrefix(body, "shellcheck ")
}
