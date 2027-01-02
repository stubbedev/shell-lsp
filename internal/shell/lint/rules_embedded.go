package lint

import (
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/embedded"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

var embeddedSyntaxCodes = [...]finding.Code{
	embedded.Awk: finding.NativeBase + 3001,
	embedded.Sed: finding.NativeBase + 3002,
	embedded.Jq:  finding.NativeBase + 3003,
}

var embeddedFamily = family{
	codes: func() map[finding.Code]rule.Spec {
		out := make(map[finding.Code]rule.Spec, len(embeddedSyntaxCodes))
		for _, code := range embeddedSyntaxCodes {
			out[code] = rule.Spec{Severity: finding.SeverityError}
		}
		return out
	}(),
	nodes: []nodeRule{onNode(checkEmbeddedPrograms)},
}

func checkEmbeddedPrograms(p *pass, stmt *syntax.Stmt) {
	for _, program := range embedded.In(p.tree, stmt) {
		for _, e := range program.Result.Errors {
			p.report(embeddedSyntaxCodes[program.Language], program.Span(e.Start, e.End), program.Language.String()+": "+e.Message)
		}
	}
}
