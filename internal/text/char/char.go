// Package char names the characters the lexers and parsers look for, and the
// classes they sort them into.
package char

const (
	Nul            = '\x00'
	Bell           = '\a'
	Backspace      = '\b'
	Tab            = '\t'
	Newline        = '\n'
	VerticalTab    = '\v'
	FormFeed       = '\f'
	CarriageReturn = '\r'
	Space          = ' '
	Bang           = '!'
	DoubleQuote    = '"'
	Hash           = '#'
	Dollar         = '$'
	Percent        = '%'
	Ampersand      = '&'
	SingleQuote    = '\''
	LeftParen      = '('
	RightParen     = ')'
	Asterisk       = '*'
	Plus           = '+'
	Comma          = ','
	Minus          = '-'
	Dot            = '.'
	Slash          = '/'
	DigitZero      = '0'
	Colon          = ':'
	Semicolon      = ';'
	LessThan       = '<'
	Equals         = '='
	GreaterThan    = '>'
	Question       = '?'
	At             = '@'
	LeftBracket    = '['
	Backslash      = '\\'
	RightBracket   = ']'
	Caret          = '^'
	Underscore     = '_'
	Backtick       = '`'
	LeftBrace      = '{'
	VerticalBar    = '|'
	RightBrace     = '}'
	Tilde          = '~'

	DigitOne   = '1'
	DigitSeven = '7'
	DigitNine  = '9'
	UpperA     = 'A'
	UpperF     = 'F'
	UpperZ     = 'Z'
	LowerA     = 'a'
	LowerF     = 'f'
	LowerZ     = 'z'
)

type Character interface{ ~byte | ~rune }

func Digit[C Character](c C) bool { return DigitZero <= c && c <= DigitNine }

func NonZeroDigit[C Character](c C) bool { return DigitOne <= c && c <= DigitNine }

func OctalDigit[C Character](c C) bool { return DigitZero <= c && c <= DigitSeven }

func HexDigit[C Character](c C) bool { return LowerHexDigit(c) || UpperA <= c && c <= UpperF }

func LowerHexDigit[C Character](c C) bool { return Digit(c) || LowerA <= c && c <= LowerF }

func Lower[C Character](c C) bool { return LowerA <= c && c <= LowerZ }

func Upper[C Character](c C) bool { return UpperA <= c && c <= UpperZ }

func Letter[C Character](c C) bool { return Lower(c) || Upper(c) }

func Alnum[C Character](c C) bool { return Letter(c) || Digit(c) }

func LowerOrDigit[C Character](c C) bool { return Lower(c) || Digit(c) }

func NameStart[C Character](c C) bool { return Letter(c) || c == Underscore }

func NameChar[C Character](c C) bool { return NameStart(c) || Digit(c) }

func Blank[C Character](c C) bool { return c == Space || c == Tab }
