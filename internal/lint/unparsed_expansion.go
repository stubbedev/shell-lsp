package lint

import (
	"regexp"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/parser"
	"github.com/stubbedev/shell-lsp/internal/scan"
	"github.com/stubbedev/shell-lsp/third_party/mvdan-sh/syntax"
)

const (
	bracedOpen          = "${"
	bracedClose         = "}"
	specialVariableRune = "*@#?-$!"
	extglobRune         = "?*+@!"
	guardingOperators   = "-=?+"
	expansionStandIn    = "${VAR}"
)

var quotedAlternativeModifier = regexp.MustCompile(`(^|\]):?\+`)

type unparsedExpansion struct {
	braced string
	name   string
}

func unparsedExpansionOf(tree *parser.Tree, lit *syntax.Lit) (unparsedExpansion, bool) {
	if !tree.Unexpandable(lit) {
		return unparsedExpansion{}, false
	}
	braced := lit.Value[len(bracedOpen) : len(lit.Value)-len(bracedClose)]
	if startsExtglob(braced) {
		return unparsedExpansion{braced: braced}, true
	}
	if word, ok := tree.ExpansionWord(lit); ok {
		braced = oversimplified(word.Parts)
	}
	return unparsedExpansion{braced: braced, name: bracedReference(braced)}, true
}

func (e unparsedExpansion) operator() string {
	return strings.TrimPrefix(bracedModifier(e.braced, e.name), ":")
}

func (e unparsedExpansion) guarded() bool {
	op := e.operator()
	return op != "" && strings.IndexByte(guardingOperators, op[0]) >= 0
}

func (e unparsedExpansion) assigns() bool {
	return strings.HasPrefix(e.operator(), "=")
}

func (e unparsedExpansion) needsQuoting() bool {
	counting := strings.HasPrefix(e.braced, "#")
	array := e.name == "@" || !counting && strings.Contains(e.braced, "[@]")
	return !counting && !array && !quotedAlternativeModifier.MatchString(bracedModifier(e.braced, e.name)) && !spacelessSpecials[e.name]
}

func oversimplified(parts []syntax.WordPart) string {
	var out strings.Builder
	for _, part := range parts {
		switch part := part.(type) {
		case *syntax.Lit:
			out.WriteString(part.Value)
		case *syntax.SglQuoted:
			out.WriteString(part.Value)
		case *syntax.DblQuoted:
			out.WriteString(oversimplified(part.Parts))
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
			out.WriteString(expansionStandIn)
		}
	}
	return out.String()
}

func bracedReference(s string) string {
	if namesByPrefix(s) {
		return ""
	}
	rest := s
	if rest != "" && strings.IndexByte("!#", rest[0]) >= 0 {
		rest = rest[1:]
	}
	if n := scan.While(rest, scan.NameChar); n > 0 {
		return rest[:n]
	}
	for _, candidate := range []string{rest, s} {
		if candidate != "" && strings.IndexByte(specialVariableRune, candidate[0]) >= 0 {
			return candidate[:1]
		}
	}
	return s
}

func startsExtglob(s string) bool {
	return len(s) > 1 && strings.IndexByte(extglobRune, s[0]) >= 0 && s[1] == '('
}

func namesByPrefix(s string) bool {
	if len(s) < 2 || s[0] != '!' || !scan.NameChar(s[1]) {
		return false
	}
	end := 2 + scan.While(s[2:], scan.NameChar)
	return end < len(s) && strings.IndexByte("*?@", s[end]) >= 0
}

func bracedModifier(s, name string) string {
	if name == "" {
		return ""
	}
	candidates := []string{s}
	if s != "" && strings.IndexByte("#!", s[0]) >= 0 {
		candidates = []string{s[1:], s}
	}
	for _, c := range candidates {
		if rest, ok := strings.CutPrefix(c, name); ok {
			return rest
		}
	}
	return ""
}
