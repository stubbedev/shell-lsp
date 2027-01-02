package syntax

import "github.com/stubbedev/shell-lsp/internal/text/char"

const (
	TextAlways    = "always"
	TextBreak     = "break"
	TextCase      = "case"
	TextCompound  = "compound"
	TextContinue  = "continue"
	TextCoproc    = "coproc"
	TextDeclare   = "declare"
	TextDo        = "do"
	TextDone      = "done"
	TextElif      = "elif"
	TextElse      = "else"
	TextEnd       = "end"
	TextEnum      = "enum"
	TextEsac      = "esac"
	TextExit      = "exit"
	TextExport    = "export"
	TextFi        = "fi"
	TextFloat     = "float"
	TextFor       = "for"
	TextForeach   = "foreach"
	TextFunction  = "function"
	TextIf        = "if"
	TextIn        = "in"
	TextInteger   = "integer"
	TextLet       = "let"
	TextLocal     = "local"
	TextNameref   = "nameref"
	TextNamespace = "namespace"
	TextNocorrect = "nocorrect"
	TextReadonly  = "readonly"
	TextRepeat    = "repeat"
	TextReturn    = "return"
	TextSelect    = "select"
	TextShift     = "shift"
	TextThen      = "then"
	TextTime      = "time"
	TextTypeset   = "typeset"
	TextUntil     = "until"
	TextWhile     = "while"
)

const (
	TextBang         = string(char.Bang)
	TextLeftBrace    = string(char.LeftBrace)
	TextRightBrace   = string(char.RightBrace)
	TextLeftParen    = string(char.LeftParen)
	TextRightParen   = string(char.RightParen)
	TextHash         = string(char.Hash)
	TextDollar       = string(char.Dollar)
	TextAsterisk     = string(char.Asterisk)
	TextDot          = string(char.Dot)
	TextComma        = string(char.Comma)
	TextPlus         = string(char.Plus)
	TextMinus        = string(char.Minus)
	TextEquals       = string(char.Equals)
	TextRightBracket = string(char.RightBracket)
	TextSemicolon    = string(char.Semicolon)
	TextSingleQuote  = string(char.SingleQuote)
	TextBacktick     = string(char.Backtick)
	TextVerticalBar  = string(char.VerticalBar)
	TextAmpersand    = string(char.Ampersand)
	TextBackslash    = string(char.Backslash)
	TextNewline      = string(char.Newline)
	TextTab          = string(char.Tab)
	textVerticalTab  = string(char.VerticalTab)
	textFormFeed     = string(char.FormFeed)
)

const (
	TextDoubleLeftBracket  = "[["
	TextDoubleRightBracket = "]]"
	TextDoubleLeftParen    = "(("
	TextDoubleRightParen   = "))"
	TextParens             = TextLeftParen + TextRightParen
	TextBraces             = TextLeftBrace + TextRightBrace
	TextParamStart         = TextDollar + TextLeftBrace
	TextCmdSubstStart      = TextDollar + TextLeftParen
	TextArithmBracketStart = TextDollar + string(char.LeftBracket)
	TextReplyVarStart      = TextParamStart + TextVerticalBar
	TextDollarQuote        = TextDollar + TextSingleQuote
	TextPipeBoth           = TextVerticalBar + TextAmpersand
	TextDisown             = TextAmpersand + TextVerticalBar
	TextEscapedNewline     = TextBackslash + TextNewline
	TextBatsTest           = "@test"
	textTestExistsAlias    = "-a"
	textTestSymlinkAlias   = "-h"
	TextPosixFormat        = "-p"
	textNone               = ""
	textSpace              = string(char.Space)
	textCommentBrace       = TextLeftBrace + TextHash
	textBacktickComment    = TextBacktick + TextHash
	textRequote            = TextSingleQuote + TextDollarQuote
	textEmptyQuotes        = TextSingleQuote + TextSingleQuote
	textMathPrefix         = ".sh.math."
	textPatternChars       = "*?[]"
	textMkshNameBreaks     = "#= \t\n" // what ends or cannot be in a name of an mksh function
	textParamOperators     = ":-=?+#%/^,@"
	textBraceSeparators    = TextComma + TextDot
)

const (
	zshParamAliases            = "aliases"
	zshParamBuiltins           = "builtins"
	zshParamCommands           = "commands"
	zshParamCompstate          = "compstate"
	zshParamDisAliases         = "dis_aliases"
	zshParamDisBuiltins        = "dis_builtins"
	zshParamDisFunctions       = "dis_functions"
	zshParamDisFunctionsSource = "dis_functions_source"
	zshParamDisGaliases        = "dis_galiases"
	zshParamDisSaliases        = "dis_saliases"
	zshParamFunctions          = "functions"
	zshParamFunctionsSource    = "functions_source"
	zshParamGaliases           = "galiases"
	zshParamHistory            = "history"
	zshParamJobdirs            = "jobdirs"
	zshParamJobstates          = "jobstates"
	zshParamJobtexts           = "jobtexts"
	zshParamLanginfo           = "langinfo"
	zshParamMapfile            = "mapfile"
	zshParamModules            = "modules"
	zshParamNameddirs          = "nameddirs"
	zshParamOptions            = "options"
	zshParamParameters         = "parameters"
	zshParamSaliases           = "saliases"
	zshParamSysparams          = "sysparams"
	zshParamTermcap            = "termcap"
	zshParamTerminfo           = "terminfo"
	zshParamUserdirs           = "userdirs"
	zshParamUsergroups         = "usergroups"
	zshParamWidgets            = "widgets"
)

const (
	paramOpAttributes     = "a"
	paramOpKeyValue       = "k"
	paramOpUpperFirst     = "u"
	paramOpAssign         = "A"
	paramOpExpand         = "E"
	paramOpQuotedKeyValue = "K"
	paramOpLower          = "L"
	paramOpPrompt         = "P"
	paramOpUpper          = "U"
	paramOpQuote          = "Q"
)

const (
	zshSubWord      = 'w'
	zshSubEscapes   = 'p'
	zshSubLine      = 'f'
	zshSubMatch     = 'r'
	zshSubMatchLast = 'R'
	zshSubIndex     = 'i'
	zshSubIndexLast = 'I'
	zshSubKey       = 'k'
	zshSubKeyAll    = 'K'
	zshSubExact     = 'e'
	zshSubSeparator = 's'
	zshSubNth       = 'n'
	zshSubBegin     = 'b'
)

const (
	zshFlagPadLeft    = 'l'
	zshFlagPadRight   = 'r'
	zshFlagMatch      = 'I'
	zshFlagSplitWords = 'Z'
	zshFlagExtra      = '_'
	zshFlagEscapes    = 'g'
	zshFlagJoin       = 'j'
	zshFlagSplit      = 's'
)

const (
	zshModSubstitute = 's'
	zshModRepeat     = 'F'
	zshModWords      = 'W'
)

const (
	flagAssocArray    = 'A'
	flagType          = 'T'
	quotedVerb        = 'q'
	mkshControlEscape = 'c'
	zshMetaEscape     = 'M'
	zshControlEscape  = 'C'
)

const (
	escapeBell           = `\a`
	escapeBackspace      = `\b`
	escapeFormFeed       = `\f`
	escapeNewline        = `\n`
	escapeCarriageReturn = `\r`
	escapeTab            = `\t`
	escapeVerticalTab    = `\v`
	escapeByte           = `\x%02x`
	escapeUnicode        = `\u%04x`
	escapeLongUnicode    = `\U%08x`
	paddedNumber         = "%0*d"
	// tabwriter.Escape as a string, which a conversion would encode as UTF-8.
	textTabwriterEscape = "\xff"
)
