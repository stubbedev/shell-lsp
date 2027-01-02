package lint

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/getopt"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

var fileOpsFamily = family{
	codes: map[finding.Code]rule.Spec{
		2114: {Severity: finding.SeverityWarning, Summary: "rm removes a system directory or everything in it."},
		2115: {Severity: finding.SeverityWarning, Summary: "A removal path built from expansions removes a top-level path if they are empty."},
		2174: {Severity: finding.SeverityWarning, Summary: "mkdir -p with -m only sets the mode of the deepest directory."},
		2186: {Severity: finding.SeverityWarning, Tag: finding.TagDeprecated, Summary: "tempfile is deprecated and missing from many systems."},
		2224: {Severity: finding.SeverityError, Summary: "mv is given only one path and no destination."},
		2225: {Severity: finding.SeverityError, Summary: "cp is given only one path and no destination."},
		2226: {Severity: finding.SeverityWarning, Summary: "ln is given only one path and no link name."},
		2230: {Severity: finding.SeverityInfo, Optional: rule.OptionalDeprecateWhich, Summary: "which is not standard and behaves differently between systems."},
		2253: {Severity: finding.SeverityWarning, Summary: "chmod -r removes read permission instead of changing modes recursively."},
		2267: {Severity: finding.SeverityInfo, Tag: finding.TagDeprecated, Summary: "xargs -i is deprecated."},
	},
	commands: []commandRule{
		{match: matchBase, names: []string{"rm"}, check: checkRemoval},
		{match: matchBase, names: []string{"mkdir"}, check: checkMkdirMode},
		{match: matchBase, names: []string{"mv"}, check: checkMissingDestination(2224, "")},
		{match: matchBase, names: []string{"cp"}, check: checkMissingDestination(2225, "")},
		{match: matchBase, names: []string{"ln"}, check: checkMissingDestination(2226, " Give . explicitly to link into the current directory.")},
		{match: matchBase, names: []string{"chmod"}, check: checkChmodLowerR},
		{match: matchBase, names: []string{"tempfile"}, check: checkTempfile},
		{match: matchBase, names: []string{"which"}, check: checkWhich},
		{match: matchBase, names: []string{"xargs"}, check: checkXargsReplace},
	},
}

const maxBraceAlternatives = 1000

var importantPaths = func() map[string]bool {
	out := map[string]bool{}
	for _, base := range []string{
		"", "/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib64", "/media", "/mnt", "/opt", "/proc", "/root", "/run",
		"/sbin", "/srv", "/sys", "/usr", "/usr/bin", "/usr/include", "/usr/lib", "/usr/libexec", "/usr/lib64", "/usr/local",
		"/usr/sbin", "/usr/share", "/var",
	} {
		for _, suffix := range []string{"", "/", "/*", "/*/*"} {
			if path := base + suffix; path != "" {
				out[path] = true
			}
		}
	}
	return out
}()

func checkRemoval(p *pass, c command) {
	flags := c.options()
	recursive := flags.Has("-r", "--recursive", "-R")
	for _, arg := range flags.Operands {
		checkRemovedPath(p, arg, recursive)
	}
}

func (sc *script) emptyGuardFix(arg *syntax.Word) []finding.Fix {
	var edits []textedit.Edit
	syntax.Walk(arg, func(n syntax.Node) bool {
		pe, ok := n.(*syntax.ParamExp)
		if !ok {
			return true
		}
		if span, ok := sc.span(pe); ok && pe.Param != nil && parser.IsName(pe.Param.Value) && parser.IsPlainParam(pe) {
			edits = append(edits, textedit.Edit{Start: span.Start, End: span.End, NewText: "${" + pe.Param.Value + ":?}"})
		}
		return false
	})
	if len(edits) == 0 {
		return nil
	}
	return []finding.Fix{finding.ReviewFix("Abort when the variable is empty with ${var:?}", edits...)}
}

func checkRemovedPath(p *pass, arg *syntax.Word, recursive bool) {
	split := *arg
	syntax.SplitBraces(&split)
	count := 0
	for alternative, err := range syntax.ExpandBraces(&split) {
		if count++; err != nil || count > maxBraceAlternatives {
			return
		}
		if !recursive && !p.isGlob(alternative) {
			continue
		}
		text, literal := parser.Text(alternative, "")
		path := normalizePath(text)
		switch {
		case !importantPaths[path]:
		case literal:
			p.reportNode(2114, arg, "This removes "+path+"; make sure that is intended, or guard the path.")
			return
		case !guardsEmpty(alternative):
			p.reportNode(2115, arg, "If the expansions here are empty, this removes "+path+"; use ${var:?} so an empty variable aborts instead.", p.emptyGuardFix(arg)...)
			return
		}
	}
}

func guardsEmpty(w *syntax.Word) bool {
	return parser.Any(w, func(n syntax.Node) bool {
		pe, ok := n.(*syntax.ParamExp)
		if !ok || pe.Exp == nil {
			return false
		}
		switch pe.Exp.Op {
		case syntax.ErrorUnsetOrNull, syntax.DefaultUnsetOrNull, syntax.AssignUnsetOrNull:
			return true
		}
		return false
	})
}

func normalizePath(path string) string {
	path = squeezeRuns(path, "/*")
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		return path
	}
	return resolveDotSegments(trimmed)
}

func resolveDotSegments(path string) string {
	segments := strings.Split(path, "/")
	resolved := make([]string, 0, len(segments))
	for _, seg := range segments {
		switch {
		case seg == ".":
		case seg != "..":
			resolved = append(resolved, seg)
		case len(resolved) == 0:
			resolved = append(resolved, seg)
		case resolved[len(resolved)-1] == "":
		case resolved[len(resolved)-1] == "..":
			resolved = append(resolved, seg)
		default:
			resolved = resolved[:len(resolved)-1]
		}
	}
	if len(resolved) == 1 && resolved[0] == "" && strings.HasPrefix(path, "/") {
		return "/"
	}
	return strings.Join(resolved, "/")
}

func squeezeRuns(s, chars string) string {
	var sb strings.Builder
	copied := 0
	for i := 1; i < len(s); i++ {
		if s[i] == s[i-1] && strings.IndexByte(chars, s[i]) >= 0 {
			sb.WriteString(s[copied:i])
			copied = i + 1
		}
	}
	if copied == 0 {
		return s
	}
	sb.WriteString(s[copied:])
	return sb.String()
}

func singleRelativeName(path string) bool {
	name := path
	for {
		rest, ok := strings.CutPrefix(name, "./")
		if !ok {
			rest, ok = strings.CutPrefix(name, "../")
		}
		if !ok {
			break
		}
		name = rest
	}
	return name != path && name != "" && !strings.Contains(name, "/")
}

func checkMkdirMode(p *pass, c command) {
	flags := c.options()
	if !flags.Has("-p", "--parents") || !flags.Has("-m", "--mode") || len(c.args) < 2 {
		return
	}
	nested := false
	for _, arg := range c.args[1:] {
		lit, ok := parser.Literal(arg)
		if !ok || (strings.Contains(lit, "/") && !singleRelativeName(lit)) {
			nested = true
			break
		}
	}
	if !nested {
		return
	}
	for _, arg := range c.args {
		lit, _ := parser.Literal(arg)
		if strings.HasPrefix(lit, "--mode") || (isShortCluster(lit) && lit[0] == char.Minus && strings.Contains(lit, "m")) {
			p.reportNode(2174, arg, "With -p, -m only sets the mode of the deepest directory; the parents get the default mode. Create the parents separately or chmod them afterwards.")
			return
		}
	}
}

func checkMissingDestination(code finding.Code, hint string) func(p *pass, c command) {
	return func(p *pass, c command) {
		flags := c.options()
		if len(flags.Operands) != 1 || flags.Has("-t") || p.mayExpandToSeveralWords(flags.Operands[0]) ||
			slices.ContainsFunc(flags.Options, abbreviatesTargetDirectory) {
			return
		}
		p.reportNode(code, c.call, c.name+" is given only one path and no destination."+hint)
	}
}

func abbreviatesTargetDirectory(opt getopt.Option[*syntax.Word]) bool {
	long, ok := strings.CutPrefix(opt.Name, getopt.EndOfOptions)
	return ok && long != "" && strings.HasPrefix("target-directory", long)
}

func checkChmodLowerR(p *pass, c command) {
	for _, arg := range c.args {
		if parser.LiteralIs(arg, "-r") {
			p.reportNode(2253, arg, "chmod -r removes read permission; use -R to change modes recursively.")
		}
	}
}

func checkTempfile(p *pass, c command) {
	p.reportNode(2186, c.word, "tempfile is deprecated and missing from many systems; use mktemp instead.")
}

func checkWhich(p *pass, c command) {
	var fixes []finding.Fix
	span, ok := p.span(c.word)
	if ok && c.word.Lit() == "which" && len(c.args) > 0 && !slices.ContainsFunc(c.args, func(w *syntax.Word) bool { return strings.HasPrefix(roughText(w), "-") }) {
		fixes = append(fixes, finding.ReviewFix("Replace which with command -v", textedit.Edit{Start: span.Start, End: span.End, NewText: "command -v"}))
	}
	p.reportNode(2230, c.word, "which is not standard and behaves differently between systems; use command -v instead.", fixes...)
}

func checkXargsReplace(p *pass, c command) {
	parsed := c.options()
	if !parsed.Complete {
		return
	}
	for _, opt := range parsed.Options {
		if opt.Name == "-i" {
			p.reportNode(2267, opt.Word, "xargs -i is deprecated; use -I {} instead.")
			return
		}
	}
}
