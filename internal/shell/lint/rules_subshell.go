package lint

import (
	"strconv"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
)

var subshellFamily = family{
	codes: map[finding.Code]rule.Spec{
		2030: {Severity: finding.SeverityInfo, Bug: true, Summary: "A variable changed in a subshell loses the change when the subshell exits."},
		2031: {Severity: finding.SeverityInfo, Bug: true, Summary: "A variable read here still has its value from before a change made in a subshell."},
	},
	nodes: []nodeRule{onNodes(checkLostModification, &syntax.ParamExp{}, &syntax.Word{})},
}

func checkLostModification(p *pass, n syntax.Node) {
	var name string
	switch n := n.(type) {
	case *syntax.ParamExp:
		if n.Param == nil {
			return
		}
		name = n.Param.Value
	case *syntax.Word:
		read, ok := parser.ArithmeticRead(p.parent(), n)
		if !ok {
			return
		}
		name = read
	default:
		return
	}
	if !p.settings.extended || !p.tree.Defines(name) {
		return
	}
	p.withFlow(func(flow *flowResult) {
		lost, ok := flow.lostRead(n)
		if !ok {
			return
		}
		span, ok := p.span(n)
		if !ok {
			return
		}
		line := strconv.Itoa(p.tree.SourceLine(lost.site.Start))
		if lost.kind == subshellScript {
			p.report(2030, lost.site, "This change to "+name+" is made in a line or script that runs in a shell of its own, so nothing after it sees the change.")
			p.report(2031, span, name+" was changed on line "+line+", which runs in a shell of its own, so this still sees the value from before that change.")
			return
		}
		cause := "a " + lost.kind.label()
		p.report(2030, lost.site, "This change to "+name+" happens in a subshell caused by "+cause+", so it is gone once that subshell exits.")
		p.report(2031, span, name+" was changed in a subshell ("+cause+" on line "+line+"), so this still sees the value from before that change.")
	})
}
