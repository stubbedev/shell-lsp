// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// ValidName returns whether val is a valid name as per the POSIX spec.
func ValidName(val string) bool { return validName(val) }

func validName[T string | []byte](val T) bool {
	if len(val) == 0 {
		return false
	}
	for i, r := range string(val) {
		switch {
		case char.Letter(r), r == char.Underscore:
		case i > 0 && char.Digit(r):
		default:
			return false
		}
	}
	return true
}

// kshNamePrefix reports whether val is the prefix ending with a dot of
// ksh93's ${!prefix@} or ${#prefix@}, like config. in ${!config.@}, followed
// by the @ or * which ends the parameter expansion.
func (p *Parser) kshNamePrefix(pe *ParamExp, val string) bool {
	prefix, found := strings.CutSuffix(val, TextDot)
	return p.lang.In(dialect.LangKsh93) && (pe.Excl || pe.Length) && found &&
		p.validVarName(prefix) && (p.r == char.At || p.r == char.Asterisk) && p.peek() == char.RightBrace
}

// validVarName reports whether val is a valid variable name in the language
// variant. With [dialect.LangKsh93], it may be a vname: identifiers separated by
// dots and optionally starting with one, like a.b or .sh.version. With
// [dialect.LangZsh], it may be a name in a namespace, like .space.name.
func (p *Parser) validVarName(val string) bool {
	rest, dotted := strings.CutPrefix(val, TextDot)
	namespaced := dotted && p.has(dialect.Namespaces) && strings.Count(rest, TextDot) == 1
	if !namespaced && !p.lang.In(dialect.LangKsh93) {
		return ValidName(val)
	}
	for {
		ident, after, found := strings.Cut(rest, TextDot)
		if !ValidName(ident) {
			return false
		}
		if !found {
			return true
		}
		rest = after
	}
}

func numberLiteral[T string | []byte](val T) bool {
	if len(val) == 0 {
		return false
	}
	for _, r := range string(val) {
		if !char.Digit(r) {
			return false
		}
	}
	return true
}

// funcNameRules lists the characters which no function name holds in the
// languages which restrict them by more than a name of variables.
var funcNameRules = [...]struct {
	languages dialect.Language
	excluded  string
}{
	{dialect.LangMirBSDKorn, textPatternChars + textMkshNameBreaks},
	{dialect.LangKsh93, textPatternChars},
}

// validFuncName reports whether name is a valid function name.
// Bash allows names like `a[i]`, unlike mksh.
func (p *Parser) validFuncName(name string) bool {
	if p.lang.In(dialect.LangPOSIX) {
		return ValidName(name)
	}
	for _, rule := range funcNameRules {
		if p.lang.In(rule.languages) {
			return !strings.ContainsAny(name, rule.excluded)
		}
	}
	return true
}

// validFuncWord reports whether w, which is not a plain literal, may name a
// function.
func (p *Parser) validFuncWord(w *Word) bool {
	if p.has(dialect.ComputedFuncNames) {
		return true
	}
	if !p.has(dialect.QuotedFuncNames) || !quotedLiteral(w.Parts) {
		return false
	}
	name, _ := unquotedWordBytes(w)
	return p.validFuncName(string(name))
}

// quotedLiteral reports whether parts hold text and quotes only.
func quotedLiteral(parts []WordPart) bool {
	for _, part := range parts {
		switch part := part.(type) {
		case *Lit, *SglQuoted:
		case *DblQuoted:
			if !quotedLiteral(part.Parts) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// validLoopName reports whether a loop may assign to name. Zsh also assigns to
// the positional parameters, as in `for 1 2 in words`, and takes any letter of
// the locale. Bash and ksh93 only look at the name when the loop runs.
func (p *Parser) validLoopName(name string) bool {
	switch {
	case !p.has(dialect.CheckedLoopNames):
		return true
	case !p.lang.In(dialect.LangZsh):
		return ValidName(name)
	}
	return numberLiteral(name) || !strings.ContainsFunc(name, func(r rune) bool {
		return r < utf8.RuneSelf && r != char.Underscore && !char.Letter(r) && !char.Digit(r)
	}) && !char.Digit(rune(name[0]))
}
