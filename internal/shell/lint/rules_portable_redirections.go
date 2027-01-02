package lint

import (
	"cmp"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var portableRedirectionsFamily = family{
	codes: map[finding.Code]rule.Spec{
		3011: {Shells: strictShells, Summary: "Here-strings with <<< are undefined in POSIX sh."},
		3020: {Shells: posixOrDash, Summary: "Redirecting both streams with &> is undefined in POSIX sh and dash."},
		3021: {Shells: posixOrDash, Summary: "Redirecting both streams to a file with >& is undefined in POSIX sh and dash."},
		3022: {Shells: strictShells, Summary: "Named file descriptors like {fd}> are undefined in POSIX sh."},
		3023: {Shells: posixOrDash, Summary: "File descriptor numbers above 9 are undefined in POSIX sh and dash."},
		3025: {Shells: strictShells, Summary: "Network pseudo-devices such as /dev/tcp are undefined in POSIX sh."},
		3031: {Shells: strictShells, Summary: "Redirecting to or from a glob is undefined in POSIX sh."},
	},
	nodes: []nodeRule{onNode(checkPortableRedirection)},
}

var networkDevices = []string{"/dev/tcp/", "/dev/udp/"}

func checkPortableRedirection(p *pass, r *syntax.Redirect) {
	if !strictShells.Has(p.dialect) {
		return
	}
	span, ok := p.span(r)
	if !ok {
		return
	}
	if r.N != nil {
		checkDescriptorPrefix(p, r.N, span)
	} else if n, ok := numberBefore(p.parent(), r); ok {
		p.reportLongDescriptor(n.Value, textspan.Span{Start: parser.Offset(n.Pos()), End: span.End})
	}
	switch r.Op {
	case syntax.WordHdoc:
		p.nonPortable(portabilityIssue{code: 3011, feature: "The here-string <<<", alternative: "a here-document or printf ... |"}, posSpan(r.OpPos, len("<<<")))
		return
	case syntax.RdrAll:
		op, end := parser.Offset(r.OpPos), parser.Offset(r.Word.End())
		p.nonPortable(portabilityIssue{code: 3020, feature: "Redirecting both streams with &>", alternative: ">file 2>&1"}, span,
			finding.SafeFix("Replace &> with > and 2>&1", textedit.Edit{Start: op, End: op + len("&>"), NewText: ">"}, textedit.Edit{Start: end, End: end, NewText: " 2>&1"}))
	case syntax.DplOut:
		if r.N == nil && !isDescriptorTarget(r.Word) {
			p.nonPortable(portabilityIssue{code: 3021, feature: "Redirecting both streams to a file with >&", alternative: ">file 2>&1"}, span)
		}
		return
	case syntax.RdrOut, syntax.AppOut, syntax.RdrIn, syntax.RdrInOut, syntax.RdrClob, syntax.AppAll:
	default:
		return
	}
	target := parser.LiteralChars(r.Word)
	if device, ok := networkDevice(target); ok {
		p.nonPortable(portabilityIssue{code: 3025, feature: "The network pseudo-device " + device}, span)
		return
	}
	if p.isGlob(r.Word) {
		p.nonPortable(portabilityIssue{code: 3031, feature: "Redirecting to or from a glob"}, span)
	}
}

func checkDescriptorPrefix(p *pass, n *syntax.Lit, span textspan.Span) {
	switch {
	case strings.HasPrefix(n.Value, "{"):
		p.nonPortable(portabilityIssue{code: 3022, feature: "The named descriptor " + n.Value}, span)
	case len(n.Value) > 1:
		p.reportLongDescriptor(n.Value, span)
	}
}

func (p *pass) reportLongDescriptor(number string, span textspan.Span) {
	p.nonPortable(portabilityIssue{code: 3023, feature: "The descriptor number " + number + " (above 9)"}, span)
}

// numberBefore returns the number which touches the operator of r, and which a
// shell without longer descriptors reads as an argument, as in `echo a 12>f`.
// No shell reads a descriptor before &>.
func numberBefore(parent syntax.Node, r *syntax.Redirect) (*syntax.Lit, bool) {
	stmt, ok := parent.(*syntax.Stmt)
	if !ok || strings.HasPrefix(r.Op.String(), "&") {
		return nil, false
	}
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok {
		return nil, false
	}
	i, found := slices.BinarySearchFunc(call.Args, r.OpPos, func(arg *syntax.Word, op syntax.Pos) int {
		return cmp.Compare(arg.End().Offset(), op.Offset())
	})
	if !found || len(call.Args[i].Parts) != 1 {
		return nil, false
	}
	lit, ok := call.Args[i].Parts[0].(*syntax.Lit)
	return lit, ok && parser.IsDigits(lit.Value)
}

func isDescriptorTarget(w *syntax.Word) bool {
	return strings.Trim(strings.TrimSuffix(parser.LiteralChars(w), "-"), "0123456789") == ""
}

func networkDevice(target string) (string, bool) {
	for _, prefix := range networkDevices {
		if strings.HasPrefix(target, prefix) {
			return strings.TrimSuffix(prefix, "/"), true
		}
	}
	return "", false
}
