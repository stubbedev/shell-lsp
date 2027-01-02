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

func (sc *script) outputCaptured(stmt *syntax.Stmt) bool {
	var child syntax.Node = stmt
	for depth := 0; ; depth++ {
		switch a := sc.ancestor(depth).(type) {
		case nil:
			return false
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return true
		case *syntax.BinaryCmd:
			if pipes(a.Op) && a.X == child {
				return true
			}
		}
		child = sc.ancestor(depth)
	}
}

type fileReference struct {
	word     *syntax.Word
	text     string
	redirect *syntax.Redirect
	command  syntax.Node
	ofStage  bool
	target   bool
}

func readsOrWritesFile(r *syntax.Redirect) bool {
	return r.Op == syntax.RdrIn || r.Op == syntax.RdrOut || r.Op == syntax.AppOut
}

func checkSameFileInPipeline(p *pass, top *syntax.Stmt) {
	if !p.topsPipeline() || (!isPipe(top) && !slices.ContainsFunc(top.Redirs, readsOrWritesFile)) {
		return
	}
	stages := pipelineStages(top, nil)
	hasTarget := false
	for _, s := range stages {
		for _, r := range s.Redirs {
			hasTarget = hasTarget || readsOrWritesFile(r)
		}
	}
	if !hasTarget {
		return
	}
	var refs []fileReference
	for _, s := range stages {
		refs = p.collectFileReferences(s, refs)
	}
	files := map[string]sharedFile{}
	for i := range refs {
		ref := &refs[i]
		ref.target = ref.ofStage && !strings.HasPrefix(roughText(ref.word), "/dev/") && !isHarmlessCommand(ref.command)
		if ref.target {
			file := files[ref.text]
			file.redirected |= ref.use()
			files[ref.text] = file
		}
	}
	if len(files) == 0 {
		return
	}
	for _, ref := range refs {
		file, redirected := files[ref.text]
		if !redirected || isHarmlessCommand(ref.command) || isAssignmentOnly(ref.command) {
			continue
		}
		file.used |= ref.use()
		files[ref.text] = file
		if ref.use().conflicts(file.redirected) {
			p.reportSameFile(ref.word)
		}
	}
	for _, ref := range refs {
		if ref.target && ref.use().conflicts(files[ref.text].used) {
			p.reportSameFile(ref.word)
		}
	}
}

// sharedFile collects the uses of a file by the redirections of the stages of a
// pipeline, and by any word in it.
type sharedFile struct{ redirected, used fileUses }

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

// conflicts reports whether one of others is another use than these.
func (u fileUses) conflicts(others fileUses) bool { return others&^u != 0 }

func (ref fileReference) use() fileUses {
	switch {
	case ref.redirect == nil || !readsOrWritesFile(ref.redirect):
		return fileNamed
	case ref.redirect.Op == syntax.RdrIn:
		return fileRead
	}
	return fileWritten
}

func (sc *script) collectFileReferences(stage *syntax.Stmt, refs []fileReference) []fileReference {
	var stack []syntax.Node
	parser.Walk(stage, func(n syntax.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if w, ok := n.(*syntax.Word); ok {
			if span, ok := sc.span(w); ok {
				ref := fileReference{word: w, text: sc.spanText(span), command: nearestCommand(stack)}
				if r, ok := stack[len(stack)-1].(*syntax.Redirect); ok && r.Word == w {
					ref.redirect = r
					ref.ofStage = len(stack) == 2 && readsOrWritesFile(r)
				}
				refs = append(refs, ref)
			}
		}
		stack = append(stack, n)
		return true
	})
	return refs
}

func nearestCommand(stack []syntax.Node) syntax.Node {
	for _, n := range slices.Backward(stack) {
		switch n := n.(type) {
		case *syntax.CallExpr, *syntax.DeclClause:
			return n
		case *syntax.Stmt:
			return n.Cmd
		}
	}
	return nil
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
