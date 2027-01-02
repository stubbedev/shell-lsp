package lint

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

var builtinFamily = family{
	codes: map[finding.Code]rule.Spec{
		2064: {Severity: finding.SeverityWarning, Summary: "An expansion in a trap handler is expanded when the trap is set, not when it fires."},
		2121: {Severity: finding.SeverityWarning, Summary: "set does not assign variables."},
		2139: {Severity: finding.SeverityWarning, Summary: "An expansion in an alias body is expanded when the alias is defined, not when it is used."},
		2142: {Severity: finding.SeverityError, Summary: "Aliases cannot take positional parameters."},
		2151: {Severity: finding.SeverityError, Summary: "return is given more than one status."},
		2152: {Severity: finding.SeverityError, Summary: "return is given a status that is not an integer."},
		2172: {Severity: finding.SeverityWarning, Summary: "Signal numbers differ between systems."},
		2173: {Severity: finding.SeverityError, Summary: "SIGKILL and SIGSTOP cannot be trapped."},
		2184: {Severity: finding.SeverityWarning, Summary: "An unquoted argument to unset may have its index brackets expanded as a glob."},
		2229: {Severity: finding.SeverityWarning, Summary: "read $name reads into the variable named by the value, not the variable itself."},
		2240: {Severity: finding.SeverityWarning, Summary: "Arguments after the file given to . are not passed to it in sh."},
		2241: {Severity: finding.SeverityError, Summary: "exit is given more than one status."},
		2242: {Severity: finding.SeverityError, Summary: "exit is given a status that is not an integer."},
		2293: {Severity: finding.SeverityStyle, Summary: "eval is given ${array[@]@Q}, although it joins its arguments with spaces anyway."},
		2294: {Severity: finding.SeverityWarning, Summary: "eval joins array elements into one string and re-splits it, losing their boundaries."},
		2313: {Severity: finding.SeverityWarning, Summary: "An unquoted array index in a read target may be expanded as a glob."},
		2339: {Severity: finding.SeverityError, Summary: "dash and busybox sh reject a negative status for return or exit."},
		2340: {Severity: finding.SeverityWarning, Summary: "An exit status outside 0 to 255 wraps around to another status."},
		2341: {Severity: finding.SeverityWarning, Summary: "A return status outside 0 to 255 wraps around to another status."},
		3426: {Shells: posixOnly, Summary: "A return or exit status outside 0 to 255 is undefined in POSIX sh."},
	},
	commands: []commandRule{
		{match: matchExact, names: []string{"trap"}, check: checkTrapHandler},
		{match: matchExact, names: []string{"trap"}, check: checkTrapSignalNumbers},
		{match: matchExact, names: []string{"return"}, check: checkStatusArgument(statusBuiltin{tooMany: 2151, notInteger: 2152})},
		{match: matchExact, names: []string{"exit"}, check: checkStatusArgument(statusBuiltin{tooMany: 2241, notInteger: 2242, exits: true})},
		{match: matchExact, names: []string{"set"}, check: checkSetAssignment},
		{match: matchExact, names: []string{"alias"}, check: checkAliasBody},
		{match: matchExact, names: []string{"eval"}, check: checkEvalArrays},
		{match: matchExact, names: []string{"unset"}, check: checkUnsetIndex},
		{match: matchExact, names: []string{"read"}, check: checkReadTargets},
		{match: matchExact, names: []string{"."}, check: checkDotArguments},
	},
}

func checkTrapHandler(p *pass, c command) {
	if len(c.args) == 0 || len(c.args[0].Parts) != 1 {
		return
	}
	dq, ok := c.args[0].Parts[0].(*syntax.DblQuoted)
	if !ok {
		return
	}
	fixes := p.singleQuoteFix(dq)
	report := func(part syntax.WordPart) {
		p.reportNode(2064, part, "This expands when the trap is set, not when it fires; single-quote the handler to expand it later.", fixes...)
	}
	for _, part := range dq.Parts {
		switch part := part.(type) {
		case *syntax.CmdSubst, *syntax.ArithmExp:
			report(part)
		case *syntax.ParamExp:
			if !parser.IsPlainParam(part) || !parser.IsName(part.Param.Value) {
				report(part)
				continue
			}
			p.withFlow(func(flow *flowResult) {
				if !flow.mustBeReadonly(part) {
					report(part)
				}
			})
		}
	}
}

func (sc *script) singleQuoteFix(dq *syntax.DblQuoted) []finding.Fix {
	span, ok := sc.span(dq)
	if !ok || dq.Dollar || !dq.Right.IsValid() {
		return nil
	}
	raw := sc.text[span.Start+1 : span.End-1]
	var sb strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == char.Backslash && i+1 < len(raw) && strings.IndexByte("\\\"$`\n", raw[i+1]) >= 0 {
			i++
			if raw[i] == char.Newline {
				continue
			}
		}
		sb.WriteByte(raw[i])
	}
	value := sb.String()
	if strings.Contains(value, "'") {
		return nil
	}
	return []finding.Fix{finding.ReviewFix("Single-quote the handler", textedit.Edit{Start: span.Start, End: span.End, NewText: "'" + value + "'"})}
}

var (
	untrappableSignals = setOf("kill", "sigkill", "stop", "sigstop", "9")
	portableSignals    = setOf("0", "1", "2", "3", "6", "9", "14", "15")
)

func checkTrapSignalNumbers(p *pass, c command) {
	if len(c.args) == 0 {
		return
	}
	if lead, ok := c.args[0].Parts[0].(*syntax.Lit); ok && strings.HasPrefix(lead.Value, "-") {
		return
	}
	for _, arg := range c.args[1:] {
		signal, ok := parser.Literal(arg)
		switch {
		case !ok:
		case untrappableSignals[strings.ToLower(signal)]:
			p.reportNode(2173, arg, "SIGKILL and SIGSTOP cannot be trapped; this handler never runs for "+signal+".")
		case parser.IsDigits(signal) && !portableSignals[signal]:
			p.reportNode(2172, arg, "Signal number "+signal+" differs between systems; use its name instead.")
		}
	}
}

const statusModulus = 256

type statusBuiltin struct {
	tooMany, notInteger finding.Code
	exits               bool
}

type statusValue struct {
	integer, negative, outOfRange bool
	wrapped                       string
}

func checkStatusArgument(b statusBuiltin) func(p *pass, c command) {
	return func(p *pass, c command) {
		switch len(c.args) {
		case 0:
			return
		case 1:
		default:
			p.reportNode(b.tooMany, c.args[0], c.name+" takes at most one status; use echo or printf to output other values.")
			return
		}
		arg := c.args[0]
		v, arithmetic := p.status(arg)
		features := p.tree.Features()
		switch {
		case arithmetic:
		case !v.integer:
			p.reportNode(b.notInteger, arg, c.name+" only takes an integer status; use echo or printf to output other values.")
		case !v.outOfRange:
		case p.dialect == dialect.Posix:
			p.nonPortableNode(portabilityIssue{code: 3426, feature: "A status outside 0 to 255", alternative: "a status from 0 to 255"}, arg)
		case v.negative && !features.NegativeStatus:
			p.reportNode(2339, arg, shellLabel(p.dialect)+" rejects a negative status for "+c.name+" with an error; use a status from 0 to 255.")
		case b.exits:
			p.reportNode(2340, arg, "An exit status wraps around to 0 to 255, so this exits with "+v.wrapped+"; use a status from 0 to 255.")
		case features.WrapsReturnStatus:
			p.reportNode(2341, arg, "This shell wraps a return status around to 0 to 255, so this returns "+v.wrapped+"; use a status from 0 to 255.")
		}
	}
}

func (sc *script) status(w *syntax.Word) (statusValue, bool) {
	text, _ := parser.Text(w, "0")
	digits, negative := strings.CutPrefix(text, "-")
	if !parser.IsDigits(digits) {
		_, arithmetic := parser.LiteralArithmeticReads(w)
		return statusValue{}, arithmetic && sc.tree.Features().ArithmeticStatus
	}
	v := statusValue{integer: true, negative: negative}
	n, ok := new(big.Int).SetString(text, 10)
	if !ok {
		panic(fmt.Sprintf("lint: %q is an optionally signed run of digits but not an integer", text))
	}
	v.outOfRange = negative || n.Cmp(big.NewInt(statusModulus)) >= 0
	v.wrapped = new(big.Int).Mod(n, big.NewInt(statusModulus)).String()
	return v, false
}

func checkSetAssignment(p *pass, c command) {
	if len(c.args) == 0 {
		return
	}
	var sb strings.Builder
	for _, part := range c.args[0].Parts {
		if lit, ok := part.(*syntax.Lit); ok {
			sb.WriteString(lit.Value)
			continue
		}
		sb.WriteByte(char.Asterisk)
	}
	first := sb.String()
	if (len(c.args) > 1 && parser.IsName(first)) || strings.Contains(first, "=") {
		p.reportNode(2121, c.args[0], "set does not assign variables; use "+strings.TrimSuffix(first, "=")+"=value without set.")
	}
}

func checkAliasBody(p *pass, c command) {
	for _, arg := range c.args {
		text, _ := parser.Text(arg, "_")
		_, body, ok := strings.Cut(text, "=")
		if !ok {
			continue
		}
		if part := p.firstExpandingPart(arg); part != nil {
			p.reportNode(2139, part, "This expands when the alias is defined, not when it is used; single-quote the alias body to expand it later.")
		}
		if p.aliasReadsPositionals(body) {
			p.reportNode(2142, arg, "Aliases cannot take positional parameters; define a function instead.")
		}
	}
}

func (sc *script) aliasReadsPositionals(body string) bool {
	if !strings.Contains(body, "$") {
		return false
	}
	file, err := parser.ParseSnippet(body, sc.tree.Lang())
	if err != nil {
		return false
	}
	found := false
	parser.Walk(file, func(n syntax.Node) bool {
		if _, function := n.(*syntax.FuncDecl); function || found {
			return false
		}
		found = namesPositionals(n)
		return !found
	})
	return found
}

func namesPositionals(n syntax.Node) bool {
	pe, ok := n.(*syntax.ParamExp)
	if !ok || pe.Param == nil {
		return false
	}
	kind, _ := parser.ParamKindOf(pe.Param.Value)
	return kind == parser.ParamPositional || kind == parser.ParamAll
}

func (sc *script) firstExpandingPart(w *syntax.Word) syntax.Node {
	for _, part := range w.Parts {
		if dq, ok := part.(*syntax.DblQuoted); ok {
			if i := slices.IndexFunc(dq.Parts, sc.expands); i >= 0 {
				return dq.Parts[i]
			}
			continue
		}
		if sc.isExpandingPart(part) {
			return part
		}
	}
	return nil
}

func (sc *script) isExpandingPart(part syntax.WordPart) bool {
	if lit, ok := part.(*syntax.Lit); ok && !sc.tree.Unexpandable(lit) {
		w := &syntax.Word{Parts: []syntax.WordPart{lit}}
		return sc.isGlob(w) || hasBraceExpansion(w)
	}
	return sc.expands(part)
}

func (sc *script) expands(part syntax.WordPart) bool {
	return isExpansion(part) || sc.unexpandable(part)
}

func isExpansion(part syntax.WordPart) bool {
	switch part.(type) {
	case *syntax.Lit, *syntax.SglQuoted:
		return false
	}
	return true
}

func checkEvalArrays(p *pass, c command) {
	for _, arg := range c.args {
		for _, part := range arg.Parts {
			if dq, ok := part.(*syntax.DblQuoted); ok {
				for _, inner := range dq.Parts {
					checkEvalArray(p, inner)
				}
				continue
			}
			checkEvalArray(p, part)
		}
	}
}

func checkEvalArray(p *pass, part syntax.WordPart) {
	pe, ok := part.(*syntax.ParamExp)
	if !ok || kindOf(pe) != expandsElements {
		return
	}
	if pe.Exp != nil && pe.Exp.Op == syntax.OtherParamOps && strings.Contains(pe.Exp.Word.Lit(), "Q") {
		p.reportNode(2293, pe, "eval joins its arguments with spaces anyway; use * instead of @ with the @Q operator to make that explicit.")
		return
	}
	p.reportNode(2294, pe, "eval joins the array elements into one string and re-splits it, losing their boundaries; run the command directly as \"${array[@]}\" instead.")
}

func checkUnsetIndex(p *pass, c command) {
	for _, arg := range c.args {
		if p.isGlob(arg) {
			p.reportNode(2184, arg, "Quote this argument to unset so the shell does not expand the index brackets as a glob.")
		}
	}
}

func checkReadTargets(p *pass, c command) {
	for _, arg := range c.args {
		if p.hasBracketGlob(arg) {
			p.reportNode(2313, arg, "Quote the array index in this read target so the shell does not expand the brackets as a glob.")
		}
	}
	parsed := c.options()
	if !parsed.Complete {
		return
	}
	targets := parsed.Operands
	for _, opt := range parsed.Options {
		if opt.Name == "-a" && opt.Argument != nil && opt.Argument.Word != opt.Word {
			targets = append(targets, opt.Argument.Word)
		}
	}
	for _, target := range targets {
		if pe, ok := soleBareExpansion(target); ok && parser.IsName(pe.Param.Value) {
			name := pe.Param.Value
			p.reportNode(2229, target, "This reads into the variable named by the value of "+name+"; to read into "+name+" itself, drop the $. Write ${"+name+"?} if the indirection is intended.")
		}
	}
}

func checkDotArguments(p *pass, c command) {
	if !posixOrDash.Has(p.dialect) || len(c.args) < 2 {
		return
	}
	p.reportNode(2240, c.args[1], "Arguments after the script name of . are not passed to it in sh; set them with set -- first.")
}
