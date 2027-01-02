package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var negationFamily = family{
	codes: map[finding.Code]rule.Spec{
		2325: {Severity: finding.SeverityError, Summary: "sh allows only one ! before a pipeline."},
		2326: {Severity: finding.SeverityError, Summary: "! cannot negate a single stage after a |."},
	},
	nodes:  []nodeRule{onNode(checkRepeatedNegation)},
	finish: []func(*pass){checkNegatedStages},
}

var negatedStageShells = dialect.SetOf(dialect.Bash, dialect.Posix, dialect.Dash, dialect.Busybox)

func checkRepeatedNegation(p *pass, stmt *syntax.Stmt) {
	if stmt.CancelledBangs == 0 || !strictShells.Has(p.dialect) {
		return
	}
	if span, ok := p.span(stmt); ok {
		p.report(2325, textspan.Span{Start: span.Start, End: span.Start + 1}, "Only one ! may precede a pipeline in sh; stacking them is a bash/ksh extension. Drop both, or keep one.")
	}
}

func checkNegatedStages(p *pass) {
	if !negatedStageShells.Has(p.dialect) {
		return
	}
	for _, e := range p.tree.Errors {
		at := e.Span.Start
		if at >= len(p.text) || p.text[at] != char.Bang {
			continue
		}
		if strings.HasSuffix(strings.TrimRight(p.text[:at], " \t"), "|") {
			p.report(2326, textspan.Span{Start: at, End: at + 1}, "! cannot negate a single stage after |; wrap that command in a group, like | { ! cmd; }, or negate the whole pipeline.")
		}
	}
}
