package lint

import (
	"regexp"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/scan"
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
		braced = oversimplified(tree, word.Parts)
	}
	return unparsedExpansion{braced: braced, name: bracedReference(braced)}, true
}

func (sc *script) unexpandable(part syntax.WordPart) bool {
	lit, ok := part.(*syntax.Lit)
	return ok && sc.tree.Unexpandable(lit)
}

func (sc *script) holdsUnexpandable(parts []syntax.WordPart) bool {
	return slices.ContainsFunc(parts, func(part syntax.WordPart) bool {
		if dq, ok := part.(*syntax.DblQuoted); ok {
			return sc.holdsUnexpandable(dq.Parts)
		}
		return sc.unexpandable(part)
	})
}

func (sc *script) expandableWord(w *syntax.Word) *syntax.Word {
	if !slices.ContainsFunc(w.Parts, sc.unexpandable) {
		return w
	}
	return &syntax.Word{Parts: slices.DeleteFunc(slices.Clone(w.Parts), sc.unexpandable)}
}

func (e unparsedExpansion) operator() string {
	return strings.TrimPrefix(bracedModifier(e.braced, e.name), ":")
}

func (e unparsedExpansion) guarded() bool {
	op := e.operator()
	return op != "" && strings.IndexByte(guardingOperators, op[0]) >= 0
}

func (e unparsedExpansion) readsPositional() bool {
	return !e.guarded() && positional(e.name)
}

func (e unparsedExpansion) assigns() bool {
	return strings.HasPrefix(e.operator(), "=")
}

func (e unparsedExpansion) counting() bool {
	return strings.HasPrefix(e.braced, "#")
}

func (e unparsedExpansion) alternative() bool {
	return quotedAlternativeModifier.MatchString(bracedModifier(e.braced, e.name))
}

func (e unparsedExpansion) kind() expansionKind {
	switch {
	case e.counting():
		return expandsScalar
	case e.name == "@" || strings.Contains(e.braced, "[@]"):
		return expandsElements
	case strings.HasPrefix(e.braced, "*") || parser.IsName(e.name) && strings.HasPrefix(e.braced, e.name+"[*]"):
		return expandsJoined
	}
	return expandsScalar
}

func (e unparsedExpansion) needsQuoting() bool {
	return !e.counting() && e.kind() != expandsElements && !e.alternative() && !spacelessSpecials[e.name]
}

func oversimplified(tree *parser.Tree, parts []syntax.WordPart) string {
	var out strings.Builder
	for _, part := range parts {
		switch part := part.(type) {
		case *syntax.Lit:
			if tree.Unexpandable(part) {
				out.WriteString(expansionStandIn)
				continue
			}
			out.WriteString(part.Value)
		case *syntax.SglQuoted:
			out.WriteString(part.Value)
		case *syntax.DblQuoted:
			out.WriteString(oversimplified(tree, part.Parts))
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
	if n := scan.While(rest, char.NameChar); n > 0 {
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
	return len(s) > 1 && strings.IndexByte(extglobRune, s[0]) >= 0 && s[1] == char.LeftParen
}

func namesByPrefix(s string) bool {
	if len(s) < 2 || s[0] != char.Bang || !char.NameChar(s[1]) {
		return false
	}
	end := 2 + scan.While(s[2:], char.NameChar)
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
