package lint

import (
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

var caseFamily = family{
	codes: map[finding.Code]rule.Spec{
		2194: {Severity: finding.SeverityWarning, Summary: "The case word is a constant, so the same branch is taken every time."},
		2195: {Severity: finding.SeverityWarning, Summary: "A case pattern can never match the case word."},
		2221: {Severity: finding.SeverityWarning, Summary: "A case pattern also matches everything a later pattern matches, so that one is never reached."},
		2222: {Severity: finding.SeverityWarning, Summary: "A case pattern never matches because an earlier pattern catches everything it would."},
	},
	nodes: []nodeRule{onNode(checkCaseClause)},
}

type globToken struct {
	kind globKind
	char byte
}

type globKind uint8

const (
	globChar globKind = iota
	globOne
	globAny
)

type globPattern []globToken

func checkCaseClause(p *pass, c *syntax.CaseClause) {
	if c.Word == nil {
		return
	}
	if p.isConstantWord(c.Word, true) {
		if span, ok := p.span(c.Word); ok {
			p.report(2194, span, "The case word is a constant, so the same branch is taken every time; did you mean to use a variable?")
		}
	} else {
		p.checkImpossiblePatterns(c)
	}
	p.checkShadowedPatterns(c)
}

func (p *pass) checkImpossiblePatterns(c *syntax.CaseClause) {
	word := p.globOf(c.Word)
	for _, item := range c.Items {
		for _, pattern := range item.Patterns {
			if overlaps(word, p.globOf(pattern)) {
				continue
			}
			if span, ok := p.span(pattern); ok {
				p.report(2195, span, "This pattern can never match the case word, so the branch is dead code.")
			}
		}
	}
}

func (p *pass) checkShadowedPatterns(c *syntax.CaseClause) {
	var patterns []*syntax.Word
	for _, item := range c.Items {
		if item.Op == syntax.Break || item.Op == 0 {
			patterns = append(patterns, item.Patterns...)
		}
	}
	fuzzy := make([]globPattern, len(patterns))
	for i, pattern := range patterns {
		fuzzy[i] = p.globOf(pattern)
	}
	nextLiteral := map[string]int{}
	for i, pattern := range slices.Backward(patterns) {
		text, literal := fuzzy[i].literal()
		if !literal {
			continue
		}
		if j, repeated := nextLiteral[text]; repeated && isExactGlob(pattern) {
			p.reportShadowed(pattern, patterns[j])
		}
		nextLiteral[text] = i
	}
	comparisons := 0
	for i, pattern := range patterns {
		if _, literal := fuzzy[i].literal(); literal {
			continue
		}
		exact, ok := p.exactGlob(pattern)
		if !ok {
			continue
		}
		for j := i + 1; j < len(patterns) && comparisons < maxShadowComparisons; j++ {
			comparisons++
			if covers(exact, fuzzy[j]) {
				p.reportShadowed(pattern, patterns[j])
				break
			}
		}
	}
}

const maxShadowComparisons = 1 << 16

func (g globPattern) literal() (string, bool) {
	text := make([]byte, len(g))
	for i, token := range g {
		if token.kind != globChar {
			return "", false
		}
		text[i] = token.char
	}
	return string(text), true
}

func (p *pass) reportShadowed(earlier, later *syntax.Word) {
	first, ok := p.span(earlier)
	if !ok {
		return
	}
	second, ok := p.span(later)
	if !ok {
		return
	}
	p.report(2221, first, "This pattern also matches everything the pattern on line "+strconv.Itoa(p.tree.SourceLine(second.Start))+" matches, so that one is never reached.")
	p.report(2222, second, "This pattern never matches because the pattern on line "+strconv.Itoa(p.tree.SourceLine(first.Start))+" catches everything it would.")
}

func (sc *script) globOf(w *syntax.Word) globPattern {
	var out globPattern
	for i, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			if sc.tree.Unexpandable(part) {
				out = append(out, globToken{kind: globAny})
				continue
			}
			value := part.Value
			if i == 0 && strings.HasPrefix(value, "~") {
				out = append(out, globToken{kind: globAny})
				_, rest, found := strings.Cut(value, "/")
				if !found {
					continue
				}
				value = "/" + rest
			}
			out = appendGlobLiteral(out, value, true)
		case *syntax.SglQuoted:
			out = appendGlobLiteral(out, part.Value, false)
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if lit, ok := inner.(*syntax.Lit); ok && !sc.tree.Unexpandable(lit) {
					out = appendGlobLiteral(out, lit.Value, false)
					continue
				}
				out = append(out, globToken{kind: globAny})
			}
		default:
			out = append(out, globToken{kind: globAny})
		}
	}
	return out
}

func appendGlobLiteral(out globPattern, s string, active bool) globPattern {
	var brackets groupCursor
	if active {
		brackets = bracketsOf(s)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case !active:
		case c == char.Backslash && i+1 < len(s):
			i++
			c = s[i]
		case c == char.Asterisk:
			out = append(out, globToken{kind: globAny})
			continue
		case c == char.Question:
			out = append(out, globToken{kind: globOne})
			continue
		case c == char.LeftBracket:
			if end, ok := brackets.endAt(i); ok {
				out = append(out, globToken{kind: globOne})
				i = end - 1
				continue
			}
		}
		out = append(out, globToken{kind: globChar, char: c})
	}
	return out
}

func (sc *script) exactGlob(w *syntax.Word) (globPattern, bool) {
	if !isExactGlob(w) || slices.ContainsFunc(w.Parts, sc.unexpandable) {
		return nil, false
	}
	return sc.globOf(w), true
}

func isExactGlob(w *syntax.Word) bool {
	for i, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			if (i == 0 && strings.HasPrefix(part.Value, "~")) || strings.ContainsAny(part.Value, "[]") {
				return false
			}
		case *syntax.SglQuoted:
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				if _, ok := inner.(*syntax.Lit); !ok {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

// overlaps reports whether some text matches both patterns. When both hold a
// `*`, their middles can follow each other in one text, so only the ends count.
func overlaps(a, b globPattern) bool {
	aHead, _, aTail, aOpen := a.ends()
	bHead, _, bTail, bOpen := b.ends()
	switch {
	case aOpen && bOpen:
		head, tail := min(len(aHead), len(bHead)), min(len(aTail), len(bTail))
		return compatible.all(aHead[:head], bHead[:head]) &&
			compatible.all(aTail[len(aTail)-tail:], bTail[len(bTail)-tail:])
	case aOpen:
		return a.matches(b, compatible)
	}
	return b.matches(a, compatible)
}

var compatible tokenRelation = func(a, b globToken) bool {
	return a.kind == globOne || b.kind == globOne || a.char == b.char
}

// covers reports whether general matches every text which specific matches.
func covers(general, specific globPattern) bool { return general.matches(specific, includes) }

var includes tokenRelation = func(general, specific globToken) bool {
	return specific == general || general.kind == globOne && specific.kind == globChar
}

// tokenRelation says whether a token other than `*` of one pattern goes with a
// token of another.
type tokenRelation func(token, other globToken) bool

func (related tokenRelation) all(pattern, other globPattern) bool {
	for i, token := range pattern {
		if !related(token, other[i]) {
			return false
		}
	}
	return true
}

// ends splits a pattern into what stands before its first `*`, from there to
// its last one, and after that. Without a `*` everything is the head.
func (g globPattern) ends() (head, middle, tail globPattern, open bool) {
	first := slices.IndexFunc(g, globToken.isAny)
	if first < 0 {
		return g, nil, nil, false
	}
	last := len(g) - 1
	for !g[last].isAny() {
		last--
	}
	return g[:first], g[first : last+1], g[last+1:], true
}

func (t globToken) isAny() bool { return t.kind == globAny }

func (t globToken) isOne() bool { return t.kind == globOne }

// matches reports whether the tokens of text can be divided over the pattern,
// where a `*` takes any run of them. Taking the first place where the tokens
// between two `*` fit leaves the most for the rest.
func (g globPattern) matches(text globPattern, related tokenRelation) bool {
	head, middle, tail, open := g.ends()
	if !open {
		return len(g) == len(text) && related.all(g, text)
	}
	if len(head)+len(tail) > len(text) ||
		!related.all(head, text) || !related.all(tail, text[len(text)-len(tail):]) {
		return false
	}
	text = text[len(head) : len(text)-len(tail)]
	exact := !slices.ContainsFunc(g, globToken.isOne) && !slices.ContainsFunc(text, globToken.isOne)
	for len(middle) > 0 {
		middle = middle[1:]
		next := slices.IndexFunc(middle, globToken.isAny)
		if next <= 0 {
			continue
		}
		var at int
		if exact {
			at = text.index(middle[:next])
		} else {
			at = text.indexRelated(middle[:next], related)
		}
		if at < 0 {
			return false
		}
		text, middle = text[at+next:], middle[next:]
	}
	return true
}

func (g globPattern) indexRelated(segment globPattern, related tokenRelation) int {
	for at := range len(g) - len(segment) + 1 {
		if related.all(segment, g[at:]) {
			return at
		}
	}
	return -1
}

// index finds equal tokens in one pass: borders[i] is the length of the longest
// start of segment which also ends at i, where the search goes on after a
// mismatch.
func (g globPattern) index(segment globPattern) int {
	borders := make([]int, len(segment))
	matched := 0
	extend := func(token globToken) {
		for matched > 0 && token != segment[matched] {
			matched = borders[matched-1]
		}
		if token == segment[matched] {
			matched++
		}
	}
	for i, token := range segment[1:] {
		extend(token)
		borders[i+1] = matched
	}
	matched = 0
	for i, token := range g {
		if extend(token); matched == len(segment) {
			return i + 1 - matched
		}
	}
	return -1
}
