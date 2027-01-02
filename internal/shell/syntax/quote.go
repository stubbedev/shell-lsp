// Copyright (c) 2021, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type QuoteError struct {
	ByteOffset int
	Message    string
}

func (e QuoteError) Error() string {
	return fmt.Sprintf(msgQuote, e.ByteOffset, e.Message)
}

// Quote returns s quoted as a single word which expands to s
// in the given language variant, such as when building a script
// from arbitrary strings. The result is also valid in an array subscript
// like name[word], or in an unquoted parameter expansion like ${name:-word}.
//
// The shortest quoting is chosen on a best-effort basis.
// Strings which need no quoting are returned unchanged,
// and may also be surrounded by single quotes.
//
// A [*QuoteError] is returned when s cannot be quoted in lang,
// such as null bytes in any variant, or non-printable characters in POSIX.
func Quote(s string, lang dialect.Language) (string, error) {
	if s == textNone {
		// Special case; an empty string must always be quoted,
		// as otherwise it expands to zero fields.
		return textEmptyQuotes, nil
	}
	shellChars := false
	nonPrintable := false
	offs := 0
	for rem := s; len(rem) > 0; {
		r, size := utf8.DecodeRuneInString(rem)
		switch r {
		// Like regOps; token characters.
		case char.Semicolon, char.DoubleQuote, char.SingleQuote, char.LeftParen, char.RightParen, char.Dollar, char.VerticalBar, char.Ampersand, char.GreaterThan, char.LessThan, char.Backtick,
			// Whitespace; might result in multiple fields.
			char.Space, char.Tab, char.CarriageReturn, char.Newline,
			// Escape sequences would be expanded.
			char.Backslash,
			// Would start a comment unless quoted.
			char.Hash,
			// Might result in brace expansion, or end a parameter expansion.
			char.LeftBrace, char.RightBrace,
			// Might result in tilde expansion.
			char.Tilde,
			// Might result in globbing, or end an array subscript.
			char.Asterisk, char.Question, char.LeftBracket, char.RightBracket,
			// Might result in an assignment.
			char.Equals:
			shellChars = true
		case char.Nul:
			return textNone, &QuoteError{ByteOffset: offs, Message: quoteErrNull}
		}
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			if lang.In(dialect.LangPOSIX) {
				return textNone, &QuoteError{ByteOffset: offs, Message: quoteErrPOSIX}
			}
			nonPrintable = true
		}
		rem = rem[size:]
		offs += size
	}
	if !shellChars && !nonPrintable && !isKeyword(s, lang, false) {
		// Nothing to quote; avoid allocating.
		return s, nil
	}

	// Single quotes are usually best,
	// as they don't require any escaping of characters.
	// If we have any invalid utf8 or non-printable runes,
	// use $'' so that we can escape them.
	// Note that we can't use double quotes for those.
	var b strings.Builder
	if nonPrintable {
		b.WriteString(TextDollarQuote)
		lastRequoteIfHex := false
		offs := 0
		for rem := s; len(rem) > 0; {
			nextRequoteIfHex := false
			r, size := utf8.DecodeRuneInString(rem)
			switch {
			case r == char.SingleQuote, r == char.Backslash:
				b.WriteByte(char.Backslash)
				b.WriteRune(r)
			case unicode.IsPrint(r) && r != utf8.RuneError:
				if lastRequoteIfHex && char.HexDigit(r) {
					b.WriteString(textRequote)
				}
				b.WriteRune(r)
			case r == char.Bell:
				b.WriteString(escapeBell)
			case r == char.Backspace:
				b.WriteString(escapeBackspace)
			case r == char.FormFeed:
				b.WriteString(escapeFormFeed)
			case r == char.Newline:
				b.WriteString(escapeNewline)
			case r == char.CarriageReturn:
				b.WriteString(escapeCarriageReturn)
			case r == char.Tab:
				b.WriteString(escapeTab)
			case r == char.VerticalTab:
				b.WriteString(escapeVerticalTab)
			case r < utf8.RuneSelf, r == utf8.RuneError && size == 1:
				// \xXX, fixed at two hexadecimal characters.
				fmt.Fprintf(&b, escapeByte, rem[0])
				// Unfortunately, mksh and ksh93 allow \x to consume more hex
				// characters. Ensure that we don't allow it to read more than two.
				if lang.In(dialect.LangKshLike) {
					nextRequoteIfHex = true
				}
			case r > utf8.MaxRune:
				// Not a valid Unicode code point?
				return textNone, &QuoteError{ByteOffset: offs, Message: quoteErrRange}
			case lang.In(dialect.LangMirBSDKorn) && r > 0xFFFD:
				// From the CAVEATS section in R59's man page:
				//
				// mksh currently uses OPTU-16 internally, which is the same as
				// UTF-8 and CESU-8 with 0000..FFFD being valid codepoints.
				return textNone, &QuoteError{ByteOffset: offs, Message: quoteErrMksh}
			case r < 0x10000:
				// \uXXXX, fixed at four hexadecimal characters.
				fmt.Fprintf(&b, escapeUnicode, r)
			default:
				// \UXXXXXXXX, fixed at eight hexadecimal characters.
				fmt.Fprintf(&b, escapeLongUnicode, r)
			}
			rem = rem[size:]
			lastRequoteIfHex = nextRequoteIfHex
			offs += size
		}
		b.WriteString(TextSingleQuote)
		return b.String(), nil
	}

	// Single quotes without any need for escaping.
	if !strings.Contains(s, TextSingleQuote) {
		return TextSingleQuote + s + TextSingleQuote, nil
	}

	// The string contains single quotes,
	// so fall back to double quotes.
	b.WriteByte(char.DoubleQuote)
	for _, r := range s {
		switch r {
		case char.DoubleQuote, char.Backslash, char.Backtick, char.Dollar:
			b.WriteByte(char.Backslash)
		}
		b.WriteRune(r)
	}
	b.WriteByte(char.DoubleQuote)
	return b.String(), nil
}
