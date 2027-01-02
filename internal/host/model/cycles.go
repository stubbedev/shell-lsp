package model

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
)

type node struct {
	file, symbol int
}

// A longer circle is printed without its middle.
const maxPrintedNames = 16

const (
	pathArrow    = " -> "
	pathEllipsis = "…"
)

// A trail is the way from a definition back to itself.
type trail struct {
	length int
	name   func(i int) string
}

func (t trail) String() string {
	names := make([]string, 0, min(t.length, maxPrintedNames+1))
	for i := 0; i < t.length; i++ {
		if t.length > maxPrintedNames && i == maxPrintedNames/2 {
			names = append(names, pathEllipsis)
			i = t.length - maxPrintedNames/2
		}
		names = append(names, t.name(i))
	}
	return strings.Join(names, pathArrow)
}

// A circle is a definition that depends on itself: the reference that leads
// back to it, and the definitions on the way.
type circle struct {
	symbol int
	ref    int32
	trail  trail
}

func (m *Module) cycles(file int, checks Checks, expanded func() *expansions) []finding.Finding {
	ix := m.Files[file]
	var eager []node
	onUse := false
	for i := range ix.Symbols {
		switch rules := checks.Of(ix.Symbols[i].Kind); {
		case rules.Circular == 0 || ix.Symbols[i].Inert:
		case rules.Expanded == OnUse:
			onUse = true
		default:
			eager = append(eager, node{file, i})
		}
	}
	var circles []circle
	collect := func(x *expansions, expanded Expansion) {
		for _, c := range x.circular(file) {
			if rules := checks.Of(ix.Symbols[c.symbol].Kind); rules.Circular != 0 && rules.Expanded == expanded {
				circles = append(circles, c)
			}
		}
	}
	if len(eager) > 0 {
		collect(m.expansionsOf(eager), Eager)
	}
	if onUse {
		collect(expanded(), OnUse)
	}
	slices.SortFunc(circles, func(a, b circle) int { return a.symbol - b.symbol })
	out := make([]finding.Finding, 0, len(circles))
	for _, c := range circles {
		s := &ix.Symbols[c.symbol]
		message := fmt.Sprintf("%s `%s` depends on itself", s.Kind, s.Name)
		if c.trail.length > 1 {
			message = fmt.Sprintf("%s `%s` is circular: `%s%s%s`", s.Kind, s.Name, s.Name, pathArrow, c.trail)
		}
		out = append(out, hostcheck.Finding(checks.Of(s.Kind).Circular, ix.Refs[c.ref].Span, message))
	}
	return out
}
