package textline

import (
	"sort"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// Table numbers the lines of a text. It is built by the first question, since
// most texts are never asked about.
type Table struct {
	text   string
	once   sync.Once
	starts []int
}

func NewTable(text string) *Table { return &Table{text: text} }

func (t *Table) Line(offset int) int {
	t.once.Do(t.build)
	return sort.SearchInts(t.starts, offset+1)
}

func (t *Table) Start(offset int) int {
	line := t.Line(offset)
	return t.starts[line-1]
}

func (t *Table) build() {
	t.starts = make([]int, 1, strings.Count(t.text, "\n")+1)
	for at := range len(t.text) {
		if t.text[at] == char.Newline {
			t.starts = append(t.starts, at+1)
		}
	}
}
