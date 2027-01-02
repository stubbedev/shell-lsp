package lint

import (
	"bytes"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var bracesFamily = family{
	codes: map[finding.Code]rule.Spec{
		2051: {Severity: finding.SeverityWarning, Summary: "Braces are expanded before variables, so a range built from variables is not a range."},
		2175: {Severity: finding.SeverityStyle, Summary: "A brace range given to eval unquoted is expanded before the variable is substituted."},
		3009: {Shells: strictShells, Summary: "Brace expansion is undefined in POSIX sh."},
	},
	nodes: []nodeRule{onNode(checkBraceExpansions)},
}

const (
	expansionMarker = char.Dollar
	opaqueMarker    = char.Minus
	escapedMarker   = char.Underscore
)

type braceGroup struct {
	span                textspan.Span
	expands             bool
	rangesOverExpansion bool
}

func checkBraceExpansions(p *pass, w *syntax.Word) {
	if (p.dialect != dialect.Bash && !strictShells.Has(p.dialect)) || !hasBraceCandidate(w) || !p.parsesGlobs(w) {
		return
	}
	for _, g := range braceGroups(w) {
		if !g.expands {
			continue
		}
		p.nonPortable(portabilityIssue{code: 3009, feature: "Brace expansion " + p.excerpt(g.span), alternative: "a loop or separate words"}, g.span)
		if p.dialect == dialect.Bash && g.rangesOverExpansion {
			p.reportBraceRangeVariable(g)
		}
	}
}

func (p *pass) reportBraceRangeVariable(g braceGroup) {
	text := p.excerpt(g.span)
	if call, ok := p.parent().(*syntax.CallExpr); ok {
		if name, _ := parser.CallName(call); name == "eval" {
			p.report(2175, g.span, "Quote "+text+" so eval receives it literally and expands the range after the variable is substituted.")
			return
		}
	}
	p.report(2051, g.span, "Bash expands braces before variables, so "+text+" is not a range; use a for ((...)) loop or seq instead.")
}

func hasBraceCandidate(w *syntax.Word) bool {
	return slices.ContainsFunc(w.Parts, func(part syntax.WordPart) bool {
		lit, ok := part.(*syntax.Lit)
		return ok && strings.IndexByte(lit.Value, char.LeftBrace) >= 0
	})
}

func braceGroups(w *syntax.Word) []braceGroup {
	var rendered []byte
	var offsets []int
	for _, part := range w.Parts {
		lit, ok := part.(*syntax.Lit)
		if !ok {
			rendered = append(rendered, partMarker(part))
			offsets = append(offsets, -1)
			continue
		}
		start := parser.Offset(lit.ValuePos)
		for i := 0; i < len(lit.Value); i++ {
			c := lit.Value[i]
			if c == char.Backslash && i+1 < len(lit.Value) {
				rendered = append(rendered, escapedMarker, escapedMarker)
				offsets = append(offsets, start+i, start+i+1)
				i++
				continue
			}
			rendered = append(rendered, c)
			offsets = append(offsets, start+i)
		}
	}
	type frame struct {
		open  int
		comma bool
	}
	var stack []frame
	var groups []braceGroup
	lastRange, lastExpansionRange := -1, -1
	for i, c := range rendered {
		switch {
		case c == char.LeftBrace:
			stack = append(stack, frame{open: i})
		case c == char.Comma && len(stack) > 0:
			stack[len(stack)-1].comma = true
		case c == char.RightBrace && len(stack) > 0:
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			groups = append(groups, braceGroup{
				span:                textspan.Span{Start: offsets[f.open], End: offsets[i] + 1},
				expands:             f.comma || lastRange > f.open,
				rangesOverExpansion: lastExpansionRange > f.open,
			})
		case bytes.HasPrefix(rendered[i:], []byte("..")):
			lastRange = i
			if bytes.HasPrefix(rendered[i:], []byte("..$")) {
				lastExpansionRange = i
			}
		case bytes.HasPrefix(rendered[i:], []byte("$..")):
			lastExpansionRange = i
		}
	}
	return groups
}

func partMarker(part syntax.WordPart) byte {
	switch part.(type) {
	case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
		return expansionMarker
	}
	return opaqueMarker
}
