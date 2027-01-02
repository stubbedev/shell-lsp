package actions

import (
	"slices"
	"sort"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckrc"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func statementIgnorer(tree *parser.Tree, diags []Diagnostic) func(Diagnostic) (textedit.Edit, bool) {
	offsets := make([]int, 0, len(diags))
	for _, d := range diags {
		if d.Code != finding.ParseFailure {
			offsets = append(offsets, d.Span.Start)
		}
	}
	slices.Sort(offsets)
	offsets = slices.Compact(offsets)
	lines := ignoredLines(tree, offsets)
	above := map[int]func(finding.Code) (textedit.Edit, bool){}
	return func(d Diagnostic) (textedit.Edit, bool) {
		i, _ := slices.BinarySearch(offsets, d.Span.Start)
		line := lines[i]
		if line == noLine {
			return textedit.Edit{}, false
		}
		disable, known := above[line]
		if !known {
			disable = finding.PerCode(func(code finding.Code) (textedit.Edit, bool) {
				return shellcheckrc.StatementDisableEdit(tree.Text(), line, leadingSpace(tree.Text(), line), code)
			})
			above[line] = disable
		}
		return disable(d.Code)
	}
}

const noLine = -1

// ignoredLines gives for each of the sorted offsets the start of the line above
// which a directive covers it: its own line if a statement around it starts
// there, or else the line of the innermost statement around it.
func ignoredLines(tree *parser.Tree, offsets []int) []int {
	if len(offsets) == 0 {
		return nil
	}
	lines := make([]int, len(offsets))
	for i, offset := range offsets {
		lines[i] = tree.LineStart(offset)
	}
	var starts []int
	var around, onLine []textspan.Span
	enclosing := []textspan.Span{{Start: 0, End: len(offsets)}}
	tree.WalkExpanding(tree.File, func(node syntax.Node) bool {
		if node == nil {
			enclosing = enclosing[:len(enclosing)-1]
			return true
		}
		slots := enclosing[len(enclosing)-1]
		if _, isFile := node.(*syntax.File); !isFile {
			span, ok := tree.NodeSpan(node)
			if !ok {
				return false
			}
			touched := span.Among(offsets[slots.Start:slots.End])
			if touched.Start >= touched.End {
				return false
			}
			slots = textspan.Span{Start: slots.Start + touched.Start, End: slots.Start + touched.End}
			if _, ok := node.(*syntax.Stmt); ok {
				sameLine := slots.Start + sort.SearchInts(lines[slots.Start:slots.End], span.Start+1)
				starts = append(starts, span.Start)
				around = append(around, slots)
				onLine = append(onLine, textspan.Span{Start: slots.Start, End: sameLine})
			}
		}
		enclosing = append(enclosing, slots)
		return true
	})
	outermost := textspan.FirstCovering(len(offsets), slices.All(onLine))
	innermost := textspan.FirstCovering(len(offsets), slices.Backward(around))
	for i := range lines {
		switch {
		case outermost[i] != textspan.Uncovered:
		case innermost[i] != textspan.Uncovered:
			lines[i] = tree.LineStart(starts[innermost[i]])
		default:
			lines[i] = noLine
		}
	}
	return lines
}
