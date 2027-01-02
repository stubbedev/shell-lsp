// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func (p *Parser) isDeclKeyword() bool {
	switch p.val {
	case TextDeclare:
		return p.has(dialect.DeclareBuiltin) // Note that mksh lacks this one.
	case TextLocal: // ksh93 lacks this one.
		return p.has(dialect.LocalBuiltin)
	case TextExport, TextReadonly, TextTypeset:
		return p.has(dialect.TypesetBuiltins)
	case TextNameref:
		return p.has(dialect.NamerefBuiltin)
	}
	return false
}

func (p *Parser) declClause(s *Stmt, assigns []*Assign) {
	ds := &DeclClause{Variant: p.lit(p.pos, p.val), Assigns: assigns}
	p.nakedIndex = true
	p.next()
	p.declArgs(ds)
	p.nakedIndex = false
	if p.tok == leftParen {
		p.declaredFuncs(s, ds)
		return
	}
	p.recordKshTypes(ds)
	s.Cmd = ds
}

// declaredFuncs parses a function declaration which started out as a
// declaration clause. Its first word may name a function in any shell, as in
// `export() { ...; }`, and with zsh it is just one name of several in
// `local f() { ...; }`.
func (p *Parser) declaredFuncs(s *Stmt, ds *DeclClause) {
	words := make([]*Word, 1, 1+len(ds.Args))
	words[0] = p.wordOne(ds.Variant)
	for _, as := range ds.Args {
		switch {
		case as == nil || !as.Naked || as.Index != nil || !p.lang.In(dialect.LangZsh):
			p.declArgErr(ds)
			return
		case as.Name != nil:
			words = append(words, p.wordOne(as.Name))
		default:
			words = append(words, as.Value)
		}
	}
	if len(ds.Assigns) > 0 || !p.emptyParens() {
		p.declArgErr(ds)
		return
	}
	p.wordsFuncDecl(s, words)
}

func (p *Parser) declArgErr(ds *DeclClause) {
	p.followErr(p.pos, ds.Variant.Value, noQuote(descAssignments))
}

func (p *Parser) letClause(s *Stmt) {
	lc := &LetClause{Let: p.pos}
	old := p.preNested(arithmExprLet)
	p.next()
	for !p.stopToken() && !p.peekRedir() {
		x := p.arithmExpr(true)
		if x == nil {
			break
		}
		lc.Exprs = append(lc.Exprs, x)
	}
	if len(lc.Exprs) == 0 {
		p.followErrExp(lc.Let, TextLet)
	}
	p.postNested(old)
	s.Cmd = lc
}

func (p *Parser) namespaceClause(s *Stmt) {
	nc := &NamespaceClause{Namespace: p.pos}
	p.next()
	if nc.Name = p.getLit(); nc.Name == nil {
		p.followErr(nc.Namespace, TextNamespace, noQuote(descName))
	}
	if p.tok != _LitWord || p.val != TextLeftBrace {
		p.followErr(nc.Namespace, descNamespace, leftBrace)
	}
	nc.Body = p.braceGroup()
	s.Cmd = nc
}

// kshTypeDecl turns a call with [dialect.LangKsh93] into a declaration clause when
// it is named after a type defined earlier with enum or typeset -T, or when
// one of its arguments, the current token, is an assignment of a compound or
// array value. Such a command is a declaration command created by enum or
// typeset -T, as in `Pt_t p=(x=1 y=2)`, which ksh93 parses as one once its
// type is defined, even if the type is defined in another file. It reports
// whether it did so.
func (p *Parser) kshTypeDecl(s *Stmt, ce *CallExpr) bool {
	if !p.lang.In(dialect.LangKsh93) || len(ce.Assigns) > 0 || len(ce.Args) == 0 {
		return false
	}
	variant, ok := singleLit(ce.Args[:1])
	if !ok {
		return false
	}
	if !p.kshTypes[variant.Value] && (p.r != char.LeftParen || p.eqlOffs != len(p.val)-1 || !p.hasValidIdent()) {
		return false
	}
	ds := &DeclClause{Variant: variant}
	for _, w := range ce.Args[1:] {
		if name, ok := singleLit([]*Word{w}); ok && p.validVarName(name.Value) {
			ds.Args = append(ds.Args, &Assign{Naked: true, Name: name})
		} else {
			ds.Args = append(ds.Args, &Assign{Naked: true, Value: w})
		}
	}
	p.declArgs(ds)
	if p.tok == leftParen {
		p.declArgErr(ds)
	}
	p.recordKshTypes(ds)
	s.Cmd = ds
	return true
}

// recordKshTypes remembers the types which a declaration clause defines with
// [dialect.LangKsh93], like Pt_t in `typeset -T Pt_t=(x=0)` or Color_t in
// `enum Color_t=(red green)`, so that later commands named after them are
// parsed as declarations.
func (p *Parser) recordKshTypes(ds *DeclClause) {
	if !p.lang.In(dialect.LangKsh93) {
		return
	}
	switch ds.Variant.Value {
	case TextEnum:
	case TextTypeset:
		if !slices.ContainsFunc(ds.Args, func(as *Assign) bool {
			if as == nil || !as.Naked || as.Value == nil {
				return false
			}
			flags := as.Value.Lit()
			return strings.HasPrefix(flags, TextMinus) && strings.ContainsRune(flags, flagType)
		}) {
			return
		}
	default:
		return
	}
	for _, as := range ds.Args {
		if as == nil || as.Name == nil || as.Array == nil {
			continue
		}
		if p.kshTypes == nil {
			p.kshTypes = make(map[string]bool)
		}
		p.kshTypes[as.Name.Value] = true
	}
}

// declArgs parses the arguments of a declaration clause. The names it
// declares after an option like -A are recorded as associative arrays
// before their values are parsed, as in `declare -A m=([k/]=v)`.
func (p *Parser) declArgs(ds *DeclClause) {
	assoc := false
	for !p.stopToken() && !p.peekRedir() && !p.closesBlock() {
		if p.hasValidIdent() {
			if assoc {
				p.recordAssocArray(p.assignedName())
			}
			as := p.getAssign(false)
			if as != nil && as.Array != nil {
				p.require(as.Array.Pos(), dialect.DeclaredArrays)
			}
			ds.Args = append(ds.Args, as)
		} else if p.tok == _LitWord && p.validVarName(p.val) {
			if assoc {
				p.recordAssocArray(p.val)
			}
			ds.Args = append(ds.Args, &Assign{
				Naked: true,
				Name:  p.getLit(),
			})
		} else if w := p.getWord(); w != nil {
			if flags := w.Lit(); len(flags) > 1 && flags[0] == char.Minus && strings.ContainsRune(flags[1:], flagAssocArray) {
				assoc = true
			}
			ds.Args = append(ds.Args, &Assign{
				Naked: true,
				Value: w,
			})
		} else if p.tok == leftParen {
			return // the caller knows whether the words name functions
		} else {
			p.declArgErr(ds)
		}
	}
}
