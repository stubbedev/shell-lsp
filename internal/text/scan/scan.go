package scan

import (
	"fmt"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func Forward(start, end int, step func(at int) int) {
	for at := start; at < end; {
		next := step(at)
		if next <= at {
			panic(fmt.Sprintf("scan: the step at offset %d went to %d instead of forward", at, next))
		}
		at = next
	}
}

func Continued(line string) bool {
	return (len(line)-len(strings.TrimRight(line, `\`)))%2 == 1
}

func While(s string, in func(byte) bool) int {
	for i := range len(s) {
		if !in(s[i]) {
			return i
		}
	}
	return len(s)
}

func All(s string, in func(byte) bool) bool { return While(s, in) == len(s) }

func TrimBlanks(s string) string { return s[While(s, char.Blank):] }
