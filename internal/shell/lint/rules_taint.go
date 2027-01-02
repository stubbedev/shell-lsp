package lint

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var taintFamily = family{
	codes: map[finding.Code]rule.Spec{
		2089: {Severity: finding.SeverityWarning, Summary: "Quotes or backslashes stored in a value do not group words when it is expanded."},
		2090: {Severity: finding.SeverityWarning, Summary: "Quotes or backslashes stored in a variable are passed on literally when it is expanded."},
	},
	nodes: []nodeRule{onNodes(trackQuoteTaint, &syntax.Assign{}, &syntax.WordIter{}, &syntax.ParamExp{})},
}

func trackQuoteTaint(p *pass, n syntax.Node) {
	switch n := n.(type) {
	case *syntax.Assign:
		if n.Name != nil && n.Array == nil && n.Index == nil && !n.Naked {
			p.taintFrom(n.Name.Value, n.Value, n.Append)
		}
	case *syntax.WordIter:
		if !parser.ListsWords(n) {
			break
		}
		for _, name := range parser.LoopNames(n) {
			if name != nil {
				p.taintFromItems(name.Value, n.Items)
			}
		}
	case *syntax.ParamExp:
		p.checkTaintedReference(n)
		if n.Param != nil && assignsParameter(n) && n.Exp.Word != nil {
			p.taintFrom(n.Param.Value, n.Exp.Word, false)
		}
	}
}

func (p *pass) taintFrom(name string, value *syntax.Word, appending bool) {
	if origin, ok := p.quoteOrigin(value); ok {
		p.setTaint(name, origin)
		return
	}
	if !appending {
		delete(p.quoteTaint, name)
	}
}

func (p *pass) taintFromItems(name string, items []*syntax.Word) {
	for _, item := range items {
		if origin, ok := p.quoteOrigin(item); ok {
			p.setTaint(name, origin)
			return
		}
	}
	delete(p.quoteTaint, name)
}

func (p *pass) setTaint(name string, origin textspan.Span) {
	if p.quoteTaint == nil {
		p.quoteTaint = map[string]textspan.Span{}
	}
	p.quoteTaint[name] = origin
}

func (p *pass) quoteOrigin(w *syntax.Word) (textspan.Span, bool) {
	if w == nil {
		return textspan.Span{}, false
	}
	for _, part := range w.Parts {
		switch part := part.(type) {
		case *syntax.Lit:
			if !p.tree.Unexpandable(part) && hasLiteralQuotes(parser.UnescapeLit(part.Value, false)) {
				return p.span(part)
			}
		case *syntax.SglQuoted:
			if hasLiteralQuotes(part.Value) {
				return p.span(part)
			}
		case *syntax.DblQuoted:
			for _, inner := range part.Parts {
				switch inner := inner.(type) {
				case *syntax.Lit:
					if hasLiteralQuotes(parser.UnescapeLit(inner.Value, true)) {
						return p.span(inner)
					}
				case *syntax.ParamExp:
					if origin, ok := p.plainTaint(inner); ok {
						return origin, true
					}
				}
			}
		case *syntax.ParamExp:
			if origin, ok := p.plainTaint(part); ok {
				return origin, true
			}
		}
	}
	return textspan.Span{}, false
}

func (p *pass) plainTaint(pe *syntax.ParamExp) (textspan.Span, bool) {
	if !parser.IsPlainParam(pe) {
		return textspan.Span{}, false
	}
	origin, ok := p.quoteTaint[pe.Param.Value]
	return origin, ok
}

func hasLiteralQuotes(text string) bool {
	if strings.Contains(text, `"`) || strings.Contains(text, `\ `) {
		return true
	}
	for i := range len(text) {
		if text[i] != char.SingleQuote {
			continue
		}
		if i == 0 || strings.IndexByte("/= ", text[i-1]) >= 0 || i == len(text)-1 || text[i+1] == char.Space {
			return true
		}
	}
	return false
}

func (p *pass) checkTaintedReference(pe *syntax.ParamExp) {
	if pe.Param == nil || pe.Length || len(p.quoteTaint) == 0 {
		return
	}
	origin, ok := p.quoteTaint[pe.Param.Value]
	if !ok {
		return
	}
	switch p.contextOf(pe) {
	case contextSplit, contextCommandName, contextArrayElement:
	default:
		return
	}
	if p.isArgumentOf("eval") {
		return
	}
	span, ok := p.span(pe)
	if !ok {
		return
	}
	advice := "use an array to keep arguments with spaces together"
	if !p.tree.Features().Arrays {
		advice = "use set -- or a function to keep arguments with spaces together"
	}
	p.report(2089, origin, "The quotes or backslashes in this value are stored literally and will not group words when "+pe.Param.Value+" is expanded; "+advice+".")
	p.report(2090, span, "The quotes or backslashes stored in "+pe.Param.Value+" are passed on literally, not used for grouping; "+advice+".")
}
