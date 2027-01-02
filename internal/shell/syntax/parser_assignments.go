// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func (p *Parser) hasValidIdent() bool {
	if !p.tok.isLit() {
		return false
	}
	if end := p.eqlOffs; end > 0 {
		if p.val[end-1] == char.Plus && p.has(dialect.AppendAssignment) {
			end-- // a+=x
		}
		if p.validVarName(p.val[:end]) {
			return true
		}
	} else if !p.validVarName(p.val) {
		return false // *[i]=x
	}
	return p.r == char.LeftBracket // a[i]=x, as the lexer only splits after a valid name
}

func (p *Parser) getAssign(needEqual bool) *Assign {
	as := p.assign(needEqual)
	if as == nil || as.Naked || as.Array != nil || !p.zshSplit {
		return as
	}
	// Zsh does not split a '}' off the end of an assignment like `a=b}`.
	if as.Value == nil {
		as.Value = p.wordOne(p.lit(p.pos, p.val))
	} else if l, ok := as.Value.Parts[len(as.Value.Parts)-1].(*Lit); ok && l.ValueEnd == p.pos {
		l.Value += p.val
		l.ValueEnd = p.litEnd(l.ValuePos)
	} else {
		as.Value.Parts = append(as.Value.Parts, p.lit(p.pos, p.val))
	}
	p.next()
	return as
}

// assign parses an assignment, which [Parser.getAssign] wraps to keep
// a trailing '}' in its value with [dialect.LangZsh].
func (p *Parser) assign(needEqual bool) *Assign {
	as := p.nodes.assigns.in(p.text).Alloc()
	if p.eqlOffs > 0 { // foo=bar
		nameEnd := p.eqlOffs
		if p.has(dialect.AppendAssignment) && p.val[p.eqlOffs-1] == char.Plus {
			// a+=b
			as.Append = true
			nameEnd--
		}
		as.Name = p.lit(p.pos, p.val[:nameEnd])
		// since we're not using the entire p.val
		as.Name.ValueEnd = posAddCol(as.Name.ValuePos, nameEnd)
		left := p.lit(posAddCol(p.pos, 1), p.val[p.eqlOffs+1:])
		if left.Value != textNone {
			left.ValuePos = posAddCol(left.ValuePos, p.eqlOffs)
			as.Value = p.wordOne(left)
		}
		p.next()
	} else { // foo[x]=bar
		as.Name = p.lit(p.pos, p.val)
		// hasValidIdent already checks p.r is '['
		p.rune()
		p.pos = posAddCol(p.pos, 1)
		as.Index, as.Elems = p.reference(as.Name)
		if p.spaced || p.stopToken() {
			if needEqual {
				p.followErr(as.Pos(), descIndex, assgn)
			} else {
				as.Naked = true
				return as
			}
		}
		if p.tok == assgnParen {
			if !p.has(dialect.ElementLists) {
				p.curErr(msgNestedArray)
				return nil
			}
			// zsh and ksh93 allow a[i]=(values...).
			// assgnParen consumed both '=' and '(',
			// so rewrite as leftParen for array parsing below.
			p.tok = leftParen
			p.pos = posAddCol(p.pos, 1)
		} else {
			if len(p.val) > 0 && p.val[0] == char.Plus {
				as.Append = true
				p.val = p.val[1:]
				p.pos = posAddCol(p.pos, 1)
			}
			if len(p.val) < 1 || p.val[0] != char.Equals {
				if as.Append {
					p.followErr(as.Pos(), descIndexAppend, assgn)
				} else {
					p.followErr(as.Pos(), descIndex, assgn)
				}
				return nil
			}
			p.pos = posAddCol(p.pos, 1)
			p.val = p.val[1:]
			if p.val == textNone {
				p.next()
			}
		}
	}
	spacedArray := as.Value == nil && p.tok == leftParen && p.has(dialect.SpacedArrayAssignment)
	if (p.spaced && !spacedArray) || p.stopToken() {
		return as
	}
	if as.Value == nil && p.tok == leftParen {
		p.require(p.pos, dialect.Arrays)
		name := as.Name
		if as.Index != nil {
			name = nil // a[i]=(values...)
		}
		if as.Array = p.arrayExpr(name); as.Array == nil {
			return nil
		}
	} else if w := p.getWord(); w != nil {
		if as.Value == nil {
			as.Value = w
		} else {
			as.Value.Parts = append(as.Value.Parts, w.Parts...)
		}
	}
	return as
}

// arrayExpr parses an array expression, starting at its "(". With
// [dialect.LangKsh93], it may instead hold the list of a compound assignment, like
// `(a=1 b=2)` or `(typeset -i a=1; b=2)`, and its elements may themselves be
// compound or array values, like in `( (a=1) (a=2) )` or `([k]=(a=1))`.
// The subscripts of its elements are string keys if name, the array assigned,
// is associative, as in `declare -A m=([a.b]=1)`.
// It returns nil if the elements are not valid.
func (p *Parser) arrayExpr(name *Lit) *ArrayExpr {
	ae := &ArrayExpr{Lparen: p.pos}
	newQuote := p.quote
	if p.has(dialect.ArrayElementIndexes) {
		newQuote = arrayElems
	}
	old := p.preNested(newQuote)
	p.next()
	p.arraySeparators()
	if p.lang.In(dialect.LangKsh93) && p.kshCompoundStart() {
		p.quote = subCmd
		p.noLoneSemi = true
		ae.Stmts, ae.Last = p.stmtList()
		p.postNested(old)
		ae.Rparen = p.matched(ae.Lparen, leftParen, rightParen)
		return ae
	}
	for p.tok != _EOF && p.tok != rightParen {
		el := &ArrayElem{}
		el.Comments, p.accComs = p.accComs, nil
		if p.tok == leftBrack {
			left := p.pos
			el.Index, el.Elems = p.reference(name)
			if p.tok == addAssgn {
				el.Append = true
				p.tok = rightBrack // the lexer stopped right before the `=`
				p.next()
			}
			switch {
			case p.tok != assgnParen:
				p.follow(left, descKshIndex, assgn)
			case p.lang.In(dialect.LangKsh93):
				// ksh93 allows [k]=(values...), like zsh's a[i]=(values...).
				// assgnParen consumed both '=' and '(',
				// so rewrite as leftParen for the nested array below.
				p.tok = leftParen
				p.pos = posAddCol(p.pos, 1)
			default:
				p.curErr(msgNestedArray)
				return nil
			}
		}
		if p.lang.In(dialect.LangKsh93) && p.tok == leftParen {
			if el.Array = p.arrayExpr(nil); el.Array == nil {
				return nil
			}
		} else if el.Value = p.getWord(); el.Value == nil {
			switch p.tok {
			case _Newl, rightParen, leftBrack:
				// TODO: support [index]=[
			default:
				p.curErr(msgArrayWords)
				return nil
			}
		}
		if len(p.accComs) > 0 {
			c := p.accComs[0]
			if c.Pos().Line() == el.End().Line() {
				el.Comments = append(el.Comments, c)
				p.accComs = p.accComs[1:]
			}
		}
		ae.Elems = append(ae.Elems, el)
		p.arraySeparators()
		if p.lang.In(dialect.LangKsh93) {
			p.kshElementEnd(ae, el)
		}
	}
	ae.Last, p.accComs = p.accComs, nil
	p.postNested(old)
	ae.Rparen = p.matched(ae.Lparen, leftParen, rightParen)
	return ae
}

// arraySeparators skips the newlines between the elements of an array, and
// the semicolons which zsh reads like them.
func (p *Parser) arraySeparators() {
	for p.got(_Newl) || p.lang.In(dialect.LangZsh) && p.got(semicolon) {
	}
}

// kshElementEnd checks what follows el, the last element so far of a ksh93
// array: if the first one has a subscript, all of them must, and a `;` may come
// after each. Otherwise, it may only come at the end, after a word.
func (p *Parser) kshElementEnd(ae *ArrayExpr, el *ArrayElem) {
	subscripted := ae.Elems[0].Index != nil
	if p.tok == semicolon {
		semi := p.pos
		p.next()
		p.got(_Newl)
		if !subscripted && (el.Value == nil || p.tok != rightParen) {
			p.posErr(semi, msgArrayWords)
		}
	}
	if subscripted && p.tok != leftBrack && p.tok != rightParen && p.tok != _EOF {
		p.curErr(msgArraySubscripts)
	}
}

// kshCompoundStart reports whether the current token starts the list of a
// ksh93 compound assignment, like `a=1` in `x=(a=1 b=2)` or `typeset` in
// `x=(typeset -i a=1)`, rather than the first element of an array.
func (p *Parser) kshCompoundStart() bool {
	if !p.tok.isLit() {
		return false
	}
	if p.eqlOffs > 0 && p.hasValidIdent() {
		return true
	}
	if p.tok != _LitWord {
		return false
	}
	switch p.val {
	case TextTypeset, TextInteger, TextFloat, TextCompound, TextNameref, TextReadonly, TextExport, TextEnum, TextFunction, TextDot:
		return true
	}
	return false
}

// requireArraysBesideWords reports the arrays among assigns, which are not all
// of their statement, where the shell wants them to be.
func (p *Parser) requireArraysBesideWords(assigns []*Assign) {
	if p.has(dialect.ArrayBesideWords) {
		return
	}
	for _, as := range assigns {
		if as != nil && as.Array != nil {
			p.require(as.Array.Pos(), dialect.ArrayBesideWords)
		}
	}
}
