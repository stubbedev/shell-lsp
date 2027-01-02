// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// refElems parses the further subscripts and members which may follow the
// first subscript of a variable reference, while lexing rune by rune: [j]
// and .name in a[i][j].name with [dialect.LangKsh93], and [j] in a[i][j] with
// [dialect.LangBash], which accepts further subscripts when parsing and rejects or
// misreads them only when running.
func (p *Parser) refElems() []RefElem {
	var elems []RefElem
	for p.has(dialect.ElementReferences) {
		switch {
		case p.r == char.LeftBracket:
			p.pos = p.nextPos()
			p.rune()
			elems = append(elems, RefElem{Index: p.eitherIndex()})
		case p.r == char.Dot && p.lang.In(dialect.LangKsh93):
			p.rune()
			pos := p.nextPos()
			for p.newLit(p.r); paramNameRune(p.r); p.rune() {
			}
			name := p.endLit()
			if !ValidName(name) {
				p.posErr(pos, msgParamName)
				return elems
			}
			elems = append(elems, RefElem{Member: p.lit(pos, name)})
		default:
			return elems
		}
	}
	return elems
}

// reference parses the subscript of the array named by name, after its '[',
// followed by any further subscripts and members, like the [j] in a[i][j]=x or
// [i][j]=x, and then lexes the next token.
func (p *Parser) reference(name *Lit) (ArithmExpr, []RefElem) {
	if !p.has(dialect.ElementReferences) {
		return p.subscript(name), nil
	}
	old := p.quote
	p.quote = runeByRune
	index := p.subscript(name)
	elems := p.refElems()
	p.quote = old
	p.tok = rightBrack // tells next that a `=` belongs to the subscript
	p.next()
	return index, elems
}

// subscript parses the subscript of the array named by name, after its '['.
// The subscript of an array declared associative earlier, like with
// `declare -A name`, or of one of the associative arrays which zsh modules
// provide, like functions, is a string key, so it is parsed as a word rather
// than as an arithmetic expression; zsh subscript flags, like the `(r)` in
// ${name[(r)pattern]}, still apply to it.
// Outside zsh and POSIX, a subscript which does not parse as arithmetic, like
// the `:` in `m=([:]=x)`, is a string key too, as the shells only find out
// whether an array is associative when they run the script, and ShellCheck
// accepts it as well.
func (p *Parser) subscript(name *Lit) ArithmExpr {
	if name != nil && p.assocArray(name.Value) && (!p.lang.In(dialect.LangZsh) || p.r != char.LeftParen) {
		return p.keyIndex()
	}
	if p.probing && p.has(dialect.KeySubscripts) {
		return p.probedIndex()
	}
	if p.keySubscriptAhead() {
		return p.keyIndex()
	}
	return p.eitherIndex()
}

// probedIndex is [Parser.eitherIndex] for [Parser.probe], which notes how it
// went for [Parser.keySubscriptAhead].
func (p *Parser) probedIndex() ArithmExpr {
	key := p.probeStart(leftBrack)
	if p.knownBad(key) {
		return nil
	}
	lpos, old := p.pos, p.quote
	expr := p.arithmIndex(lpos)
	// What a period ends may be a decimal number, which
	// [Parser.parsesSubscriptArithm] tells.
	decides := p.err != nil || p.tok != period
	rpos := p.pos
	p.quote = old
	p.matchedArithm(lpos, leftBrack, rightBrack)
	if decides && !literalIndex(expr) {
		p.noteProbe(key, lpos, rpos)
	}
	return expr
}

// literalIndex reports whether a subscript is a literal, which is read faster
// than how that went is looked up.
func literalIndex(expr ArithmExpr) bool {
	w, ok := expr.(*Word)
	if !ok {
		return false
	}
	_, ok = singleLit([]*Word{w})
	return ok
}

// keySubscriptAhead reports whether the subscript starting at the current
// rune, after its '[', is text which does not parse as an arithmetic
// expression, so that it can only be a string key.
func (p *Parser) keySubscriptAhead() bool {
	if !p.has(dialect.KeySubscripts) || p.r == char.RightBracket || p.r == escNewl || p.r == runeEOF {
		return false
	}
	body, closed := p.textAhead(char.RightBracket)
	if !closed || plainSubscript(body) {
		return false
	}
	key := p.probeStart(leftBrack)
	if found, known := p.probed(key, key.start+int64(len(body))); known {
		return found.err != nil
	}
	return !p.probeParser(key).parsesSubscriptArithm(body)
}

// plainSubscript reports whether a subscript is a name, a number, `@` or `*`,
// all of which parse as arithmetic, so that it needs no probing.
func plainSubscript(body []byte) bool {
	if len(body) == 1 && (body[0] == char.At || body[0] == char.Asterisk) {
		return true
	}
	for _, b := range body {
		if !char.Alnum(b) && b != char.Underscore {
			return false
		}
	}
	return true
}

// assocArray reports whether name is an associative array, so that its
// subscripts are string keys.
func (p *Parser) assocArray(name string) bool {
	return p.assocArrays[name] || p.lang.In(dialect.LangZsh) && zshSpecialAssocArrays[name]
}

// zshSpecialAssocArrays holds the associative arrays which zsh modules
// provide, from zsh/parameter, zsh/zleparameter, zsh/complete, zsh/mapfile,
// zsh/terminfo, zsh/termcap, zsh/langinfo and zsh/system.
var zshSpecialAssocArrays = map[string]bool{
	zshParamAliases: true, zshParamBuiltins: true, zshParamCommands: true, zshParamCompstate: true,
	zshParamDisAliases: true, zshParamDisBuiltins: true, zshParamDisFunctions: true,
	zshParamDisFunctionsSource: true, zshParamDisGaliases: true, zshParamDisSaliases: true,
	zshParamFunctions: true, zshParamFunctionsSource: true, zshParamGaliases: true,
	zshParamHistory: true, zshParamJobdirs: true, zshParamJobstates: true, zshParamJobtexts: true,
	zshParamLanginfo: true, zshParamMapfile: true, zshParamModules: true, zshParamNameddirs: true,
	zshParamOptions: true, zshParamParameters: true, zshParamSaliases: true, zshParamSysparams: true,
	zshParamTermcap: true, zshParamTerminfo: true, zshParamUserdirs: true, zshParamUsergroups: true,
	zshParamWidgets: true,
}

// keyIndex parses the subscript of an associative array as a word, which
// may hold any characters, like `e/` or `a.b`, up to the ']' which closes it.
func (p *Parser) keyIndex() ArithmExpr {
	old := p.quote
	lpos := p.pos
	p.quote = paramExpKey
	p.next()
	var key ArithmExpr
	if w := p.getWord(); w != nil {
		key = w
	} else {
		p.followErrExp(lpos, leftBrack)
	}
	p.quote = old
	p.matchedArithm(lpos, leftBrack, rightBrack)
	return key
}

func (p *Parser) eitherIndex() ArithmExpr {
	lpos := p.pos
	if p.lang.In(dialect.LangZsh) {
		return p.zshSubscript(lpos)
	}
	old := p.quote
	expr := p.arithmIndex(lpos)
	p.quote = old
	p.matchedArithm(lpos, leftBrack, rightBrack)
	return expr
}

func (p *Parser) arithmIndex(lpos Pos) ArithmExpr {
	p.quote = paramExpArithm
	p.next()
	if p.tok == star || p.tok == at {
		p.tok, p.val = _LitWord, p.tok.String()
	}
	return p.followArithm(leftBrack, lpos)
}

// zshSubscript parses a subscript as a word, as zsh treats the text between
// the brackets like a double-quoted string; see [Assign.Index].
func (p *Parser) zshSubscript(lpos Pos) ArithmExpr {
	var flags *FlagsArithm
	var paren *Lit // leading parentheses which are not flags, kept as text
	if p.r == char.LeftParen {
		l := p.subscriptFlags()
		if zshSubFlagsValid(l.Value) {
			flags = &FlagsArithm{Flags: l}
		} else {
			// zsh evaluates ${a[(1+1)*2]} as arithmetic rather than flags.
			l.Value = TextLeftParen + l.Value + TextRightParen
			l.ValuePos = posAddCol(l.ValuePos, -1)
			l.ValueEnd = posAddCol(l.ValueEnd, 1)
			paren = l
		}
	}
	old, oldDepth, oldOperand := p.quote, p.zshSubDepth, p.operand
	if old != runeByRune { // not the subscript of an expansion
		p.operand.quoted = old&quotedText != 0
	}
	p.quote, p.zshSubDepth = zshSubscript, 0
	p.next()
	w := p.getWord()
	p.quote, p.zshSubDepth, p.operand = old, oldDepth, oldOperand
	p.matchedArithm(lpos, leftBrack, rightBrack)
	if paren != nil {
		if w == nil {
			w = p.wordOne(paren)
		} else if first, ok := w.Parts[0].(*Lit); ok {
			first.Value = paren.Value + first.Value
			first.ValuePos = paren.ValuePos
		} else {
			w.Parts = append([]WordPart{paren}, w.Parts...)
		}
	}
	if flags != nil {
		if w != nil {
			flags.X = w
		}
		p.settle(flags)
		return flags
	}
	if w == nil {
		p.followErrExp(lpos, leftBrack)
		return nil
	}
	return w
}

// zshSubFlagsValid reports whether the text between the parentheses starting
// a zsh subscript is a sequence of subscript flags. The flags s, n, and b take
// an argument between a repeated delimiter, like (s:.:w).
func zshSubFlagsValid(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case zshSubWord, zshSubEscapes, zshSubLine, zshSubMatch, zshSubMatchLast, zshSubIndex, zshSubIndexLast, zshSubKey, zshSubKeyAll, zshSubExact:
		case zshSubSeparator, zshSubNth, zshSubBegin:
			i++
			if i >= len(s) {
				return false
			}
			end := strings.IndexByte(s[i+1:], s[i])
			if end < 0 {
				return false
			}
			i += 1 + end
		default:
			return false
		}
	}
	return true
}

func (p *Parser) recordAssocArray(name string) {
	if p.assocArrays == nil {
		p.assocArrays = make(map[string]bool)
	}
	p.assocArrays[name] = true
}

// assignedName returns the name assigned by the current token, which
// [Parser.hasValidIdent] has accepted, like the `a` in `a=1`, `a+=1` or `a[i]=1`.
func (p *Parser) assignedName() string {
	if p.eqlOffs > 0 {
		return strings.TrimSuffix(p.val[:p.eqlOffs], TextPlus)
	}
	return p.val
}
