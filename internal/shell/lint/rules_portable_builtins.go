package lint

import (
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/prose"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

var portableBuiltinsFamily = family{
	codes: map[finding.Code]rule.Spec{
		3036: {Shells: ashShells, Summary: "echo in dash and busybox sh does not support this flag."},
		3037: {Shells: posixOnly, Summary: "echo flags are undefined in POSIX sh."},
		3038: {Shells: strictShells, Summary: "exec options are undefined in POSIX sh."},
		3039: {Shells: posixOrDash, Summary: "let is undefined in POSIX sh and dash."},
		3040: {Shells: strictShells, Summary: "This set -o option is undefined in POSIX sh."},
		3041: {Shells: strictShells, Summary: "This set flag is undefined in POSIX sh."},
		3042: {Shells: strictShells, Summary: "This set option is undefined in POSIX sh."},
		3043: {Shells: posixOnly, Summary: "local is undefined in POSIX sh."},
		3044: {Shells: strictShells, Summary: "A bash builtin is used that is undefined in POSIX sh."},
		3045: {Shells: strictShells, Summary: "A builtin option is used that is undefined in POSIX sh."},
		3046: {Shells: posixOrDash, Summary: "source is undefined in POSIX sh and dash."},
		3047: {Shells: strictShells, Summary: "Trapping this signal or condition is undefined in POSIX sh."},
		3048: {Shells: posixOrDash, Summary: "The SIG prefix on a signal name is undefined in POSIX sh and dash."},
		3049: {Shells: posixOnly, Summary: "Lowercase signal names are undefined in POSIX sh."},
		3050: {Shells: strictShells, Summary: "printf %q is undefined in POSIX sh."},
		3051: {Shells: posixOrDash, Summary: "source is undefined in POSIX sh and dash, also when the file it loads is followed."},
		3061: {Shells: posixOrDash, Summary: "read without a variable name is undefined in POSIX sh and dash."},
	},
	nodes: []nodeRule{onNodes(checkPortableBuiltin, &syntax.CallExpr{}, &syntax.DeclClause{}, &syntax.LetClause{})},
}

var (
	bashOnlyBuiltins    = setOf("caller", "builtin", "complete", "compgen", "declare", "dirs", "disown", "enable", "mapfile", "readarray", "pushd", "popd", "shopt", "suspend", "typeset")
	flagCheckedBuiltins = setOf("cd", "export", "hash", "jobs", "printf", "read", "readonly", "trap", "type", "ulimit", "umask", "unset", "wait")
	bashTrapSignals     = setOf("ERR", "DEBUG", "RETURN")
	busyboxTrapSignals  = setOf("ERR")
	echoFlagLetters     = "eEsn"
)

func builtinTakes(name string, letter rune, s dialect.Shell) bool {
	_, ok := shelldocs.BuiltinFlag(name, "-"+string(letter), s)
	return ok
}

func echoAccepts(flag string, s dialect.Shell) bool {
	if s.Dialect == dialect.Dash {
		_, ok := shelldocs.BuiltinFlag("echo", flag, s)
		return ok
	}
	return !slices.ContainsFunc([]rune(flag[1:]), func(letter rune) bool { return !builtinTakes("echo", letter, s) })
}

func echoFlagsIn(s dialect.Shell) string {
	var names []string
	if flags, ok := shelldocs.BuiltinFlags("echo", s); ok {
		for flag := range flags {
			names = append(names, flag.Name)
		}
	}
	if len(names) == 1 {
		return "only " + names[0] + " is"
	}
	return "only " + prose.List(names, "and") + " are"
}

func setOptionIn(name string, s dialect.Shell) bool {
	option, ok := shelldocs.Term(shelldocs.SetOptions, name, s)
	return ok && option.In(s)
}

func checkPortableBuiltin(p *pass, n syntax.Node) {
	if !strictShells.Has(p.dialect) {
		return
	}
	switch n := n.(type) {
	case *syntax.CallExpr:
		checkPortableCall(p, n)
	case *syntax.DeclClause:
		checkPortableDeclaration(p, n)
	case *syntax.LetClause:
		p.nonPortableNode(portabilityIssue{code: 3039, feature: "let", alternative: "$((...))"}, n)
	}
}

func checkPortableDeclaration(p *pass, decl *syntax.DeclClause) {
	name := decl.Variant.Value
	switch {
	case name == "local":
		p.nonPortableNode(portabilityIssue{code: 3043, feature: "local"}, decl)
	case bashOnlyBuiltins[name]:
		p.nonPortableNode(portabilityIssue{code: 3044, feature: "The builtin " + name}, decl)
	}
	var flags []*syntax.Word
	for _, a := range decl.Args {
		if !a.Naked || a.Name != nil || a.Value == nil {
			break
		}
		flags = append(flags, a.Value)
	}
	checkPortableFlags(p, name, flags)
}

func checkPortableCall(p *pass, call *syntax.CallExpr) {
	literal, ok := parser.CallName(call)
	if !ok {
		return
	}
	if literal == "exec" && checkExecFlags(p, call) {
		return
	}
	checkResolvedBuiltin(p, call)
	name, args := path.Base(literal), call.Args[1:]
	switch name {
	case "echo":
		checkEchoFlags(p, call.Args[0], args)
	case "set":
		checkSetOptions(p, args)
	case "trap":
		checkTrapSignals(p, args)
	case "printf":
		checkPrintfFormat(p, args)
	case "read":
		checkReadOperands(p, call)
	}
	checkPortableFlags(p, name, args)
}

func checkExecFlags(p *pass, call *syntax.CallExpr) bool {
	if len(call.Args) < 2 {
		return false
	}
	flag, ok := parser.Literal(call.Args[1])
	if !ok || flag == "--" || !strings.HasPrefix(flag, "-") {
		return false
	}
	if _, takes := shelldocs.BuiltinFlag("exec", flag, p.tree.Shell); takes {
		return true
	}
	p.nonPortableNode(portabilityIssue{code: 3038, feature: "exec " + flag, alternative: "exec without options (env -i for a clean environment)"}, call.Args[1])
	return true
}

func checkResolvedBuiltin(p *pass, call *syntax.CallExpr) {
	command, ok := p.resolved(call)
	if !ok {
		command = resolveAt(call.Args, 0)
	}
	if !command.literal {
		return
	}
	word := command.word
	switch name := path.Base(command.name); {
	case name == "let":
		p.nonPortableNode(portabilityIssue{code: 3039, feature: "let", alternative: "$((...))"}, call)
	case name == "local":
		p.nonPortableNode(portabilityIssue{code: 3043, feature: "local"}, call)
	case name == "source":
		issue := portabilityIssue{code: 3046, feature: "source", alternative: "."}
		var fixes []finding.Fix
		if span, ok := p.span(word); ok && word.Lit() == name {
			fixes = append(fixes, finding.SafeFix("Replace source with .", textedit.Edit{Start: span.Start, End: span.End, NewText: "."}))
		}
		p.nonPortableNode(issue, call, fixes...)
		if p.followsSource(call, word) {
			issue.code = 3051
			p.nonPortableNode(issue, call)
		}
	case bashOnlyBuiltins[name]:
		p.nonPortableNode(portabilityIssue{code: 3044, feature: "The builtin " + name}, call)
	}
}

func (sc *script) followsSource(call *syntax.CallExpr, word *syntax.Word) bool {
	i, found := argumentIndex(call, word)
	if !found || i+1 >= len(call.Args) {
		return false
	}
	target, ok := parser.Literal(call.Args[i+1])
	if !ok {
		return false
	}
	return target == "/dev/null" || slices.ContainsFunc(sc.imports, func(imp parser.Import) bool {
		return path.Clean(imp.Name) == path.Clean(target)
	})
}

func checkEchoFlags(p *pass, word *syntax.Word, args []*syntax.Word) {
	if len(args) == 0 {
		return
	}
	flag, ok := parser.Literal(args[0])
	if !ok || len(flag) < 2 || flag[0] != char.Minus || strings.Trim(flag[1:], echoFlagLetters) != "" {
		return
	}
	if p.dialect == dialect.Posix {
		var fixes []finding.Fix
		start, ok := p.span(word)
		end, endOK := p.span(args[0])
		if ok && endOK && flag == "-n" && len(args) == 2 && word.Lit() == "echo" {
			fixes = append(fixes, finding.ReviewFix("Print with printf '%s'", textedit.Edit{Start: start.Start, End: end.End, NewText: "printf '%s'"}))
		}
		p.nonPortableNode(portabilityIssue{code: 3037, feature: "echo " + flag, alternative: "printf"}, args[0], fixes...)
		return
	}
	if !ashShells.Has(p.dialect) || echoAccepts(flag, p.tree.Shell) {
		return
	}
	p.nonPortableNode(portabilityIssue{code: 3036, feature: "echo " + flag + " (" + echoFlagsIn(p.tree.Shell) + ")", alternative: "printf"}, args[0])
}

func checkSetOptions(p *pass, args []*syntax.Word) {
	for i := 0; i < len(args); i++ {
		word, ok := parser.Literal(args[i])
		switch {
		case !ok, word == "--":
			return
		case strings.HasPrefix(word, "--"):
			p.nonPortableNode(portabilityIssue{code: 3042, feature: "set " + word}, args[i])
			continue
		case !strings.HasPrefix(word, "+") && (!strings.HasPrefix(word, "-") || len(word) < 2):
			return
		}
		for _, letter := range word[1:] {
			if !builtinTakes("set", letter, p.tree.Shell) {
				p.nonPortableNode(portabilityIssue{code: 3041, feature: "set " + word[:1] + string(letter)}, args[i])
			}
		}
		if !strings.HasSuffix(word, "o") || i+1 >= len(args) {
			continue
		}
		option, ok := parser.Literal(args[i+1])
		if !ok {
			return
		}
		i++
		issue := portabilityIssue{code: 3040, feature: "set -o " + option}
		switch since := shelldocs.SetOptionDashSince(option); {
		case p.dialect == dialect.Dash && since != "":
			issue.dashSince = since
			p.nonPortableNode(issue, args[i])
		case !setOptionIn(option, p.tree.Shell):
			p.nonPortableNode(issue, args[i])
		}
	}
}

func checkTrapSignals(p *pass, args []*syntax.Word) {
	if len(args) < 2 {
		return
	}
	for _, arg := range args[1:] {
		signal, ok := parser.Literal(arg)
		if !ok {
			continue
		}
		upper := strings.ToUpper(signal)
		if bashTrapSignals[upper] && !p.busyboxProvides(busyboxTrapSignals, upper) {
			p.nonPortableNode(portabilityIssue{code: 3047, feature: "Trapping " + upper}, arg)
		}
		span, spanned := p.span(arg)
		if !spanned {
			continue
		}
		if strings.HasPrefix(upper, "SIG") {
			issue := portabilityIssue{code: 3048, feature: "The SIG prefix in " + signal, alternative: upper[len("SIG"):], replacement: upper[len("SIG"):]}
			p.nonPortable(issue, span, p.replacementFix(issue, span)...)
		}
		if signal != upper {
			issue := portabilityIssue{code: 3049, feature: "The lowercase signal name " + signal, alternative: upper, replacement: upper}
			p.nonPortable(issue, span, p.replacementFix(issue, span)...)
		}
	}
}

func checkPrintfFormat(p *pass, args []*syntax.Word) {
	if len(args) == 0 {
		return
	}
	format := parser.LiteralChars(args[0])
	if strings.HasPrefix(format, "-") || !strings.Contains(format, "%q") {
		return
	}
	p.nonPortableNode(portabilityIssue{code: 3050, feature: "printf %q"}, args[0])
}

func checkReadOperands(p *pass, call *syntax.CallExpr) {
	if slices.ContainsFunc(call.Args[1:], func(w *syntax.Word) bool { return !startsWithDash(w) }) {
		return
	}
	p.nonPortableNode(portabilityIssue{code: 3061, feature: "read without a variable name", alternative: "read -r REPLY"}, call.Args[0])
}

func startsWithDash(w *syntax.Word) bool {
	first := w.Parts[0]
	if dq, ok := first.(*syntax.DblQuoted); ok && len(dq.Parts) > 0 {
		first = dq.Parts[0]
	}
	lit, ok := first.(*syntax.Lit)
	return ok && strings.HasPrefix(lit.Value, "-")
}

func checkPortableFlags(p *pass, name string, args []*syntax.Word) {
	if !flagCheckedBuiltins[name] {
		return
	}
	for _, arg := range args {
		word, ok := parser.Literal(arg)
		if !ok || word == "--" || !strings.HasPrefix(word, "-") {
			return
		}
		if long, isLong := strings.CutPrefix(word, "--"); isLong {
			flag, _, _ := strings.Cut(long, "=")
			p.nonPortableNode(portabilityIssue{code: 3045, feature: name + " --" + flag}, arg)
			return
		}
		for _, letter := range word[1:] {
			if !builtinTakes(name, letter, p.tree.Shell) {
				p.nonPortableNode(portabilityIssue{code: 3045, feature: name + " -" + string(letter)}, arg)
				return
			}
		}
	}
}
