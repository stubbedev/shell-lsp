// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// isPOSIXOrBashKeyword returns true if the given word is a language keyword
// in POSIX Shell or Bash.
func isPOSIXOrBashKeyword(word string) bool {
	// This list has been copied from the bash 5.1 source code, file y.tab.c +4460
	switch word {
	case
		TextBang,
		TextDoubleLeftBracket,  // only if COND_COMMAND is defined
		TextDoubleRightBracket, // only if COND_COMMAND is defined
		TextCase,
		TextCoproc, // only if COPROCESS_SUPPORT is defined
		TextDo,
		TextDone,
		TextElif,
		TextElse,
		TextEsac,
		TextFi,
		TextFor,
		TextFunction,
		TextIf,
		TextIn,
		TextSelect, // only if SELECT_COMMAND is defined
		TextThen,
		TextTime, // only if COMMAND_TIMING is defined
		TextUntil,
		TextWhile,
		TextLeftBrace,
		TextRightBrace:
		return true
	}
	return false
}

// isKeyword is like [isPOSIXOrBashKeyword], but also covers the reserved words
// of other language variants, such as zsh's.
//
// Zsh's declaration builtins like `typeset` are reserved words too,
// but they only differ from the builtins in how they parse assignment
// arguments, so they are only included when decl is true.
func isKeyword(word string, lang dialect.Language, decl bool) bool {
	if isPOSIXOrBashKeyword(word) {
		return true
	}
	if lang.In(dialect.LangZsh) {
		// See the "Reserved Words" section of the zshmisc manual.
		switch word {
		case TextEnd, TextForeach, TextNocorrect, TextRepeat:
			return true
		case TextDeclare, TextExport, TextFloat, TextInteger, TextLocal, TextReadonly, TextTypeset:
			return decl
		}
	}
	return false
}

// zshReserved reports whether the current word, right after the assignments of
// a command, is one which zsh reserves there, as it looks for reserved words
// until the command has its name. So `a=b if` is an error, and the assignment
// needs no separator before the `then` of `if a=b then`.
func (p *Parser) zshReserved() bool {
	if !p.lang.In(dialect.LangZsh) {
		return false
	}
	switch p.val {
	case TextIn, TextDoubleRightBracket, TextNocorrect:
		return false
	}
	return p.val[0] == char.LeftBrace || p.tok == _LitWord && isKeyword(p.val, p.lang, false)
}

func isBashCompoundCommand(tok token, val string) bool {
	switch tok {
	case leftParen, dblLeftParen:
		return true
	case _LitWord:
		switch val {
		case TextLeftBrace, TextIf, TextWhile, TextUntil, TextFor, TextCase, TextDoubleLeftBracket,
			TextCoproc, TextLet, TextFunction, TextDeclare, TextLocal,
			TextExport, TextReadonly, TextTypeset, TextNameref:
			return true
		}
	}
	return false
}
