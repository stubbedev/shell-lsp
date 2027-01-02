package lint

import (
	"iter"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

const (
	codeLeakedTempFile = finding.NativeBase + 2006
	tempFileCommand    = "mktemp"
)

var tempFileFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeLeakedTempFile: {Severity: finding.SeverityInfo, Bug: true},
	},
	commands: []commandRule{
		{match: matchExact, names: []string{tempFileCommand}, check: checkLeakedTempFile},
	},
}

var (
	disposingCommands = setOf("rm", "rmdir", "unlink", "shred", "mv", "srm", "trash", "trash-put")
	handOffCommands   = setOf("echo", "printf", "exec", "export", "readonly", "trap")
	exitSignals       = setOf("exit", "sigexit", "0")
	tempDirectories   = []string{"/tmp/", "/var/tmp/", "/dev/shm/"}
)

type tempRequest struct {
	directory bool
	tracked   bool
}

func checkLeakedTempFile(p *pass, c command) {
	request := tempRequestOf(c.args)
	if !request.tracked {
		return
	}
	name, stmt, depth, ok := p.tempFileVariable()
	if !ok || !p.executedScript() || p.disposesOf(name, c.call) {
		return
	}
	kind, remove := "file", "rm -f"
	if request.directory {
		kind, remove = "directory", "rm -rf"
	}
	p.reportNode(codeLeakedTempFile, c.word, "The temporary "+kind+" in $"+name+" is never removed: nothing runs rm on it or cleans it up from a trap, so every run leaves it behind.", p.cleanupTrapFix(stmt, depth, name, remove)...)
}

func tempRequestOf(args []*syntax.Word) tempRequest {
	request := tempRequest{tracked: true}
	inTempDir, template := false, ""
	for i := 0; i < len(args); i++ {
		lit, ok := parser.Literal(args[i])
		switch {
		case ok && lit == "--suffix":
			i++
		case !ok:
			request.tracked = false
		case lit == "--dry-run" || strings.HasPrefix(lit, "--tmpdir="):
			request.tracked = false
		case lit == "--directory":
			request.directory = true
		case lit == "--tmpdir":
			inTempDir = true
		case strings.HasPrefix(lit, "--"):
		case strings.HasPrefix(lit, "-") && len(lit) > 1:
			if strings.ContainsAny(lit, "up") {
				request.tracked = false
			}
			request.directory = request.directory || strings.ContainsRune(lit, 'd')
			inTempDir = inTempDir || strings.ContainsRune(lit, 't')
		default:
			template = lit
		}
	}
	if template != "" && !inTempDir && !hasAnyPrefix(template, tempDirectories) {
		request.tracked = false
	}
	return request
}

func (sc *script) tempFileVariable() (string, *syntax.Stmt, int, bool) {
	cs, ok := sc.ancestor(1).(*syntax.CmdSubst)
	if !ok || len(cs.Stmts) != 1 {
		return "", nil, 0, false
	}
	name := ""
	for depth := 2; sc.ancestor(depth) != nil; depth++ {
		switch n := sc.ancestor(depth).(type) {
		case *syntax.Word, *syntax.DblQuoted:
		case *syntax.Assign:
			if n.Name == nil || n.Index != nil || n.Append {
				return "", nil, 0, false
			}
			name = n.Name.Value
		case *syntax.CallExpr, *syntax.DeclClause:
			if name == "" {
				return "", nil, 0, false
			}
		case *syntax.Stmt:
			return name, n, depth, name != ""
		default:
			return "", nil, 0, false
		}
	}
	return "", nil, 0, false
}

// variableDisposals holds the variables whose value is removed, handed on or
// replaced somewhere, which ends the watch over a temporary file they name.
type variableDisposals struct {
	certain map[string]bool
	// unlessCreating lists the nodes which dispose of a variable, unless they
	// are what creates the temporary file in question.
	unlessCreating map[string][]syntax.Node
	exitTrapped    bool
}

func (p *pass) variableDisposals() *variableDisposals {
	if p.disposals == nil {
		p.disposals = p.findDisposals()
	}
	return p.disposals
}

func (p *pass) disposesOf(name string, creator *syntax.CallExpr) bool {
	d := p.variableDisposals()
	return d.certain[name] || slices.ContainsFunc(d.unlessCreating[name], func(n syntax.Node) bool {
		return n != creator && !p.assigning(n)
	})
}

// assigning tells whether n is an assignment whose value holds the walk, with
// no expansion between them that the parser read from literal text.
func (sc *script) assigning(n syntax.Node) bool {
	a, ok := n.(*syntax.Assign)
	if !ok || a.Value == nil {
		return false
	}
	value := textspan.Span{Start: parser.Offset(a.Value.Pos()), End: parser.Offset(a.Value.End())}
	if !value.HasByteAt(parser.Offset(sc.parent().Pos())) {
		return false
	}
	expanded := sc.enclosing[*syntax.Lit]()
	return expanded == nil || !value.HasByteAt(parser.Offset(expanded.Pos()))
}

func (sc *script) findDisposals() *variableDisposals {
	d := &variableDisposals{certain: map[string]bool{}, unlessCreating: map[string][]syntax.Node{}}
	handedOn := map[syntax.Node]bool{}
	handOn := func(words []*syntax.Word) {
		for _, w := range words {
			parser.Walk(w, func(n syntax.Node) bool {
				switch n := n.(type) {
				case *syntax.CallExpr, *syntax.WordIter:
					handedOn[n] = true
				case *syntax.ParamExp:
					if n.Param != nil {
						d.certain[n.Param.Value] = true
					}
				}
				return true
			})
		}
	}
	sc.tree.WalkExpanding(sc.tree.File, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CallExpr:
			command, ok := sc.runs(n.Args)
			switch {
			case !ok:
			case command.name == "trap":
				d.exitTrapped = d.exitTrapped || trapsExit(command.args)
				for name := range mentionedVariables(sc.wordsText(command.args)) {
					d.certain[name] = true
				}
			case handedOn[n] || !sc.disposesOfArguments(command.name):
			case createsTempFile(n):
				for _, arg := range command.args {
					d.disposeUnlessCreating(n, arg, true)
				}
			default:
				handOn(command.args)
			}
		case *syntax.Assign:
			if n.Name != nil && !n.Naked {
				d.unlessCreating[n.Name.Value] = append(d.unlessCreating[n.Name.Value], n)
			}
			if n.Value != nil {
				d.disposeUnlessCreating(n, n.Value, false)
			}
			if n.Array != nil {
				for _, elem := range n.Array.Elems {
					if elem.Value != nil {
						eachVariable(elem.Value, false, func(name string) { d.certain[name] = true })
					}
				}
			}
		case *syntax.WordIter:
			if !handedOn[n] {
				handOn(n.Items)
			}
		}
		return true
	})
	return d
}

func (d *variableDisposals) disposeUnlessCreating(by syntax.Node, w *syntax.Word, inCommands bool) {
	eachVariable(w, inCommands, func(name string) { d.unlessCreating[name] = append(d.unlessCreating[name], by) })
}

func (sc *script) disposesOfArguments(command string) bool {
	if disposingCommands[command] || handOffCommands[command] {
		return true
	}
	_, defined := sc.tree.FunctionNamed(command)
	return defined
}

func createsTempFile(call *syntax.CallExpr) bool {
	c, ok := commandOf(call)
	return ok && c.name == tempFileCommand
}

func eachVariable(w *syntax.Word, inCommands bool, visit func(name string)) {
	parser.Walk(w, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			return inCommands
		case *syntax.ParamExp:
			if n.Param != nil {
				visit(n.Param.Value)
			}
		}
		return true
	})
}

func (sc *script) wordsText(words []*syntax.Word) string {
	var sb strings.Builder
	for _, w := range words {
		if span, ok := sc.span(w); ok {
			sb.WriteString(sc.spanText(span))
			sb.WriteByte(char.Space)
		}
	}
	return sb.String()
}

func mentionedVariables(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for {
			_, after, found := strings.Cut(text, "$")
			if !found {
				return
			}
			text = after
			name := strings.TrimPrefix(text, "{")
			for end := 0; end < len(name); end++ {
				for end < len(name) && char.NameChar(name[end]) {
					end++
				}
				if end > 0 && !yield(name[:end]) {
					return
				}
				if end == len(name) || name[end] != char.Dot {
					break
				}
			}
		}
	}
}

func (p *pass) cleanupTrapFix(stmt *syntax.Stmt, depth int, name, remove string) []finding.Fix {
	if _, top := p.ancestor(depth + 1).(*syntax.File); !top || p.variableDisposals().exitTrapped {
		return nil
	}
	span, ok := p.span(stmt)
	if !ok {
		return nil
	}
	return []finding.Fix{finding.ReviewFix("Remove it when the script exits", textedit.Edit{Start: span.End, End: span.End, NewText: "\ntrap '" + remove + " -- \"$" + name + "\"' EXIT"})}
}

func trapsExit(args []*syntax.Word) bool {
	_, signals, ok := trapOperands(args)
	return ok && slices.ContainsFunc(signals, func(signal *syntax.Word) bool {
		lit, literal := parser.Literal(signal)
		return literal && exitSignals[strings.ToLower(lit)]
	})
}
