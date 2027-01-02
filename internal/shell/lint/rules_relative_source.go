package lint

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/directive"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

const codeRelativeSource = finding.NativeBase + 2013

var relativeSourceFamily = family{
	codes: map[finding.Code]rule.Spec{
		codeRelativeSource: {Severity: finding.SeverityWarning, Optional: rule.OptionalRelativeSources},
	},
	finish: []func(*pass){checkRelativeSources},
}

var (
	scriptPathEnv       = parser.PathEnv{ScriptPath: directive.ScriptDir + "/script"}
	defaultingOperators = []syntax.ParExpOperator{syntax.DefaultUnset, syntax.DefaultUnsetOrNull}
)

func checkRelativeSources(p *pass) {
	if p.sourcedByConvention || p.bats {
		return
	}
	changesDirectory := p.firstDirectoryChange()
	for _, cmd := range p.tree.Commands {
		word, ok := cmd.SourcedFile()
		if !ok || cmd.Span.Start > changesDirectory {
			continue
		}
		if _, named := p.sourceDirective(cmd.Span.Start); named {
			continue
		}
		target, ok := p.tree.PathValue(word, cmd.Span.Start, scriptPathEnv)
		if !ok || !relativePath(target) || hasBuildPlaceholder(target) || hasDefault(word) {
			continue
		}
		span, ok := p.span(word)
		if !ok {
			continue
		}
		anchored := p.anchoredSource(strings.TrimPrefix(target, "./"))
		var fixes []finding.Fix
		if lit, ok := parser.Literal(word); ok && !strings.ContainsAny(lit, "\"$`\\") {
			fixes = append(fixes, finding.ReviewFix("Load "+lit+" from the script's directory", textedit.Edit{Start: span.Start, End: span.End, NewText: anchored}))
		}
		p.report(codeRelativeSource, span, target+" "+p.sourceLookup(cmd.Name, target)+"; write "+anchored+" to load the file next to the script.", fixes...)
	}
}

func hasDefault(w *syntax.Word) bool {
	return parser.Any(w, func(n syntax.Node) bool {
		pe, ok := n.(*syntax.ParamExp)
		return ok && pe.Exp != nil && slices.Contains(defaultingOperators, pe.Exp.Op)
	})
}

func hasBuildPlaceholder(path string) bool {
	for rest := path; ; {
		_, after, opened := strings.Cut(rest, "@")
		name, _, closed := strings.Cut(after, "@")
		if !opened || !closed {
			return false
		}
		if name != "" && !strings.ContainsAny(name, "/ \t\n\f\r") {
			return true
		}
		rest = after
	}
}

func relativePath(target string) bool {
	return target != "" && !strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "~") && !strings.HasPrefix(target, directive.ScriptDir)
}

func (sc *script) sourceLookup(name, target string) string {
	switch {
	case strings.Contains(target, "/"):
		return "is resolved against the directory the script is run from, so running it from anywhere else loads another file or none"
	case sc.dialect == dialect.Bash || name == "source" && sc.dialect == dialect.Zsh:
		return "is looked up in PATH and then in the directory the script is run from, so running it from anywhere else loads another file or none"
	}
	return "is looked up only in PATH, so it is not found next to the script unless that directory is in PATH"
}

func (sc *script) anchoredSource(rest string) string {
	if sc.dialect == dialect.Bash {
		return `"$(dirname "${BASH_SOURCE[0]}")/` + rest + `"`
	}
	return `"$(dirname "$0")/` + rest + `"`
}

func (sc *script) firstDirectoryChange() int {
	first := len(sc.text)
	for _, cmd := range sc.tree.Commands {
		if (cmd.Name == "cd" || cmd.Name == "pushd") && cmd.Span.Start < first {
			first = cmd.Span.Start
		}
	}
	return first
}
