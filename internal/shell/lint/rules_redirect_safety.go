package lint

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var redirectSafetyFamily = family{
	codes: map[finding.Code]rule.Spec{
		2069: {Severity: finding.SeverityWarning, Summary: "2>&1 placed before a file redirection still points stderr at the old target."},
		2094: {Severity: finding.SeverityInfo, Bug: true, Summary: "A pipeline reads and writes the same file, which the output redirection truncates first."},
	},
	nodes: []nodeRule{
		onNode(checkRedirectOrder),
		onNode(checkSameFileInPipeline),
	},
}

func checkRedirectOrder(p *pass, stmt *syntax.Stmt) {
	if len(stmt.Redirs) != 2 {
		return
	}
	dup, file := stmt.Redirs[0], stmt.Redirs[1]
	if dup.Op != syntax.DplOut || dup.N == nil || dup.N.Value != "2" || dup.Word.Lit() != "1" {
		return
	}
	if (file.Op != syntax.RdrOut && file.Op != syntax.AppOut) || p.outputCaptured(stmt) {
		return
	}
	span, ok := p.span(dup)
	target, targetOK := p.span(file)
	if !ok || !targetOK {
		return
	}
	p.report(2069, span, "Redirections apply left to right, so 2>&1 here still points stderr at the terminal; put it after the file redirection: > file 2>&1.",
		finding.ReviewFix("Move 2>&1 after the file redirection",
			textedit.Edit{Start: span.Start, End: span.End, NewText: p.spanText(target)},
			textedit.Edit{Start: target.Start, End: target.End, NewText: p.spanText(span)}))
}

func isCaptured(outer bool, path []syntax.Node) bool {
	n := above(path, 0)
	switch n.(type) {
	case *syntax.CmdSubst, *syntax.ProcSubst:
		return true
	}
	pipe, ok := above(path, 1).(*syntax.BinaryCmd)
	return outer || ok && pipes(pipe.Op) && pipe.X == n
}

// outputCaptured tells whether the output of a statement right below the
// innermost open node goes to a pipe or a substitution.
func (sc *script) outputCaptured(stmt *syntax.Stmt) bool {
	pipe, ok := sc.parent().(*syntax.BinaryCmd)
	return ok && pipes(pipe.Op) && pipe.X == stmt || sc.captures.along(sc.stack, isCaptured)
}

func readsOrWritesFile(r *syntax.Redirect) bool {
	return r.Op == syntax.RdrIn || r.Op == syntax.RdrOut || r.Op == syntax.AppOut
}

func redirectsFile(stmt *syntax.Stmt) bool {
	return slices.ContainsFunc(stmt.Redirs, readsOrWritesFile)
}

func checkSameFileInPipeline(p *pass, top *syntax.Stmt) {
	if !p.topsPipeline() || (!isPipe(top) && !redirectsFile(top)) {
		return
	}
	stages := pipelineStages(top, nil)
	if !slices.ContainsFunc(stages, redirectsFile) {
		return
	}
	var targets []redirectedFile
	redirected := map[string]fileUses{}
	for _, stage := range stages {
		if isHarmlessCommand(stage.Cmd) {
			continue
		}
		for _, r := range stage.Redirs {
			span, ok := p.span(r.Word)
			if !ok || !readsOrWritesFile(r) || strings.HasPrefix(roughText(r.Word), "/dev/") {
				continue
			}
			target := redirectedFile{word: r.Word, name: p.spanText(span), use: redirectUse(r)}
			targets = append(targets, target)
			redirected[target.name] |= target.use
		}
	}
	if len(targets) == 0 {
		return
	}
	words := p.fileWordsIn(top)
	used := make(map[string]fileUses, len(redirected))
	for _, target := range targets {
		if _, known := used[target.name]; !known {
			used[target.name] = words.uses(target.name)
			words.eachConflicting(target.name, redirected[target.name], p.reportSameFile)
		}
	}
	for _, target := range targets {
		if target.use.conflicts(used[target.name]) {
			p.reportSameFile(target.word)
		}
	}
}

type redirectedFile struct {
	word *syntax.Word
	name string
	use  fileUses
}

func (p *pass) reportSameFile(w *syntax.Word) {
	p.reportNode(2094, w, "This pipeline reads and writes the same file; the output redirection truncates it before it is read. Write to a temporary file and move it into place.")
}

// fileUses says how commands use a file: redirected into them, redirected to
// from them, or named in any other way.
type fileUses uint8

const (
	fileRead fileUses = 1 << iota
	fileWritten
	fileNamed
)

var eachFileUse = [...]fileUses{fileRead, fileWritten, fileNamed}

// conflicts reports whether one of others is another use than these.
func (u fileUses) conflicts(others fileUses) bool { return others&^u != 0 }

func redirectUse(r *syntax.Redirect) fileUses {
	switch {
	case !readsOrWritesFile(r):
		return fileNamed
	case r.Op == syntax.RdrIn:
		return fileRead
	}
	return fileWritten
}

// fileWords lists the words of a pipeline and of those nested in it which may
// name a file that one of them redirects, in the order of the text.
type fileWords struct {
	words   []fileWord
	byUse   map[fileUse][]int
	visited map[fileUse]int
	extents map[*syntax.Stmt]textspan.Span
}

type fileWord struct {
	word *syntax.Word
	fileUse
}

type fileUse struct {
	name string
	use  fileUses
}

// pipelineWords is the part of fileWords which belongs to one pipeline.
type pipelineWords struct {
	*fileWords
	extent textspan.Span
}

func (p *pass) fileWordsIn(top *syntax.Stmt) pipelineWords {
	words, known := p.fileWords[top]
	if !known {
		words = p.collectFileWords(top)
		if p.fileWords == nil {
			p.fileWords = map[*syntax.Stmt]*fileWords{}
		}
		for nested := range words.extents {
			p.fileWords[nested] = words
		}
	}
	return pipelineWords{fileWords: words, extent: words.extents[top]}
}

func (w *fileWords) within(key fileUse, extent textspan.Span) []int {
	all := w.byUse[key]
	from, _ := slices.BinarySearch(all, extent.Start)
	to, _ := slices.BinarySearch(all, extent.End)
	return all[from:max(from, to)]
}

func (w pipelineWords) uses(name string) fileUses {
	var uses fileUses
	for _, use := range eachFileUse {
		if len(w.within(fileUse{name: name, use: use}, w.extent)) > 0 {
			uses |= use
		}
	}
	return uses
}

// eachConflicting visits the words which use a file in another way than the
// redirections of the pipeline do. A word which was visited for a pipeline
// around this one is left out.
func (w pipelineWords) eachConflicting(name string, redirected fileUses, visit func(*syntax.Word)) {
	for _, use := range eachFileUse {
		if !use.conflicts(redirected) {
			continue
		}
		key := fileUse{name: name, use: use}
		unvisited := textspan.Span{Start: max(w.extent.Start, w.visited[key]), End: w.extent.End}
		for _, i := range w.within(key, unvisited) {
			visit(w.words[i].word)
		}
		w.visited[key] = max(w.visited[key], w.extent.End)
	}
}

func (sc *script) collectFileWords(top *syntax.Stmt) *fileWords {
	out := &fileWords{byUse: map[fileUse][]int{}, visited: map[fileUse]int{}, extents: map[*syntax.Stmt]textspan.Span{}}
	type openNode struct{ node, command syntax.Node }
	var path []openNode
	redirected := map[string]bool{}
	parser.Walk(top, func(n syntax.Node) bool {
		if n == nil {
			left := path[len(path)-1].node
			path = path[:len(path)-1]
			if stmt, ok := left.(*syntax.Stmt); ok {
				if extent, pipeline := out.extents[stmt]; pipeline {
					out.extents[stmt] = textspan.Span{Start: extent.Start, End: len(out.words)}
				}
			}
			return true
		}
		open := openNode{node: n}
		if len(path) > 0 {
			open.command = path[len(path)-1].command
		}
		switch n := n.(type) {
		case *syntax.CallExpr, *syntax.DeclClause:
			open.command = n
		case *syntax.Stmt:
			open.command = n.Cmd
			if isPipe(n) || redirectsFile(n) {
				out.extents[n] = textspan.Span{Start: len(out.words)}
			}
		case *syntax.Word:
			span, ok := sc.span(n)
			if !ok {
				break
			}
			use := fileNamed
			if r, ok := path[len(path)-1].node.(*syntax.Redirect); ok && r.Word == n {
				use = redirectUse(r)
				redirected[sc.spanText(span)] = redirected[sc.spanText(span)] || use != fileNamed
			}
			if !isHarmlessCommand(open.command) && !isAssignmentOnly(open.command) {
				out.words = append(out.words, fileWord{word: n, name: sc.spanText(span), use: use})
			}
		}
		path = append(path, open)
		return true
	})
	for i, w := range out.words {
		if redirected[w.name] {
			out.byUse[w.fileUse] = append(out.byUse[w.fileUse], i)
		}
	}
	return out
}

var harmlessReaders = setOf("echo", "mapfile", "printf", "sponge")

func isHarmlessCommand(n syntax.Node) bool {
	call, ok := n.(*syntax.CallExpr)
	if !ok {
		return false
	}
	name, ok := parser.CallName(call)
	return ok && harmlessReaders[path.Base(name)]
}

func isAssignmentOnly(n syntax.Node) bool {
	call, ok := n.(*syntax.CallExpr)
	return ok && len(call.Args) == 0
}
