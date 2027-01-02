package lint

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/directive"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

const nullDevice = "/dev/null"

var sourcesFamily = family{
	codes: map[finding.Code]rule.Spec{
		1090: {Severity: finding.SeverityWarning, Summary: "A sourced file is only known at run time, so it cannot be followed."},
		1091: {Severity: finding.SeverityInfo, Summary: "A sourced file was not found, so it is not followed."},
		1094: {Severity: finding.SeverityWarning, Summary: "A sourced file has syntax errors, so what it defines may be missing."},
	},
	finish: []func(*pass){checkSources},
}

func checkSources(p *pass) {
	for _, cmd := range p.tree.Commands {
		if cmd.IsSourceBuiltin() {
			p.checkSource(cmd)
		}
	}
}

func (p *pass) checkSource(cmd parser.Command) {
	word, hasFile := cmd.SourcedFile()
	if !hasFile {
		p.report(1090, cmd.NameSpan, cmd.Name+" has no file argument, so there is nothing to follow.")
		return
	}
	span, ok := p.span(word)
	if !ok {
		return
	}
	if i := slices.IndexFunc(p.sources, func(s Source) bool { return s.Command == cmd.Span }); i >= 0 {
		if slices.ContainsFunc(p.sources[i].Tree.Errors, func(e parser.Error) bool { return e.Kind == parser.ErrSyntax }) {
			p.report(1094, span, "The sourced file has syntax errors, so what it defines may be missing here; fix the errors reported in that file.")
		}
		return
	}
	name, ok := p.sourceDirective(cmd.Span.Start)
	if !ok {
		name, ok = p.staticSourceName(word)
	}
	switch {
	case !ok:
		p.report(1090, span, fmt.Sprintf("The file %s is only known at run time, so it can't be followed; name it with a `# shellcheck source=path` directive, or use source=/dev/null to skip it.", p.spanText(span)))
	case name == nullDevice:
	case strings.HasPrefix(name, "~/"):
		p.report(1090, span, name+" depends on the home directory of whoever runs the script, so it can't be followed; name the file with a `# shellcheck source=path` directive.")
	default:
		p.report(1091, span, fmt.Sprintf("Not following %s: the file was not found next to the script or in the workspace; point a `# shellcheck source=path` directive at it, or use source=/dev/null to skip it.", name))
	}
}

func (sc *script) sourceDirective(at int) (string, bool) {
	name, found := "", false
	for _, d := range sc.directives {
		value, ok := d.parsed.Value(directive.Source)
		if !ok {
			continue
		}
		if scope, ok := sc.directiveScope(d); ok && scope.Touches(at) {
			name, found = value, true
		}
	}
	return name, found
}

func (sc *script) staticSourceName(word *syntax.Word) (string, bool) {
	if name, ok := parser.Literal(word); ok && !sc.holdsUnexpandable(word.Parts) {
		return name, true
	}
	parts := slices.Collect(unquotedParts(word))
	if len(parts) < 2 || !sc.expands(parts[0]) {
		return "", false
	}
	var rest strings.Builder
	for _, part := range parts[1:] {
		lit, ok := part.(*syntax.Lit)
		if !ok || sc.unexpandable(lit) {
			return "", false
		}
		rest.WriteString(lit.Value)
	}
	if !strings.HasPrefix(rest.String(), "/") {
		return "", false
	}
	return "." + rest.String(), true
}
