// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"fmt"
	"io"
	"iter"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/char"
)

// ParserOption is a function which can be passed to NewParser
// to alter its behavior. To apply option to existing Parser
// call it directly, for example KeepComments(true)(parser).
type ParserOption func(*Parser)

// KeepComments makes the parser parse comments and attach them to
// nodes, as opposed to discarding them.
func KeepComments(enabled bool) ParserOption {
	return func(p *Parser) { p.keepComments = enabled }
}

// LangVariant describes a shell language variant to use when tokenizing and
// parsing shell code.
type LangVariant int

const (
	// LangBash corresponds to the GNU Bash language, as described in its
	// manual at https://www.gnu.org/software/bash/manual/bash.html.
	//
	// We currently follow Bash version 5.2.
	//
	// Its string representation is "bash".
	LangBash LangVariant = 1 << iota

	// LangPOSIX corresponds to the POSIX Shell language, as described at
	// https://pubs.opengroup.org/onlinepubs/9699919799/utilities/V3_chap02.html.
	//
	// The words `[[`, `]]`, `select`, and `function`, which POSIX says may be
	// reserved with unspecified results, are rejected at the start of a command,
	// as they are reserved in the other dialects.
	//
	// Its string representation is "posix" or "sh".
	LangPOSIX

	// LangMirBSDKorn corresponds to the MirBSD Korn Shell, also known as
	// mksh, as described at http://www.mirbsd.org/htman/i386/man1/mksh.htm.
	// Note that it shares some features with Bash, due to the shared
	// ancestry that is ksh.
	//
	// We currently follow mksh version 59.
	//
	// Its string representation is "mksh".
	LangMirBSDKorn

	// LangBats corresponds to the Bash Automated Testing System language,
	// as described at https://github.com/bats-core/bats-core. Note that
	// it's just a small extension of the Bash language.
	//
	// Its string representation is "bats".
	LangBats

	// LangZsh corresponds to the Z shell, as described at https://www.zsh.org/.
	//
	// Note that its support in the syntax package is experimental and
	// incomplete for now. See https://github.com/mvdan/sh/issues/120.
	//
	// We currently follow Zsh version 5.9.
	//
	// Its string representation is "zsh".
	LangZsh

	// LangKsh93 corresponds to the AT&T Korn Shell 93, as described in its
	// manual at https://github.com/ksh93/ksh/blob/dev/src/cmd/ksh93/sh.1.
	// It shares most of its features with [LangMirBSDKorn], given their
	// shared ancestry, and adds its own, such as compound variables.
	//
	// We currently follow ksh 93u+m.
	//
	// Its string representation is "ksh93".
	LangKsh93

	langVariants = LangBash | LangPOSIX | LangMirBSDKorn | LangBats | LangZsh | LangKsh93

	// langKshLike contains the Korn shell variants.
	langKshLike = LangMirBSDKorn | LangKsh93

	// langBashLike contains Bash plus all variants which are extensions of it.
	langBashLike = LangBash | LangBats

	// langLazyParamExp contains the variants whose shells only check what
	// follows ${ when the expansion runs, so that a script with an expansion
	// like ${.sh.file} or ${(f)x} parses, and fails only if it runs it.
	langLazyParamExp = langBashLike | LangPOSIX | LangMirBSDKorn
)

// Variant changes the shell language variant that the parser will
// accept.
//
// The passed language variant must be one of the constant values defined in
// this package.
func Variant(l LangVariant) ParserOption {
	switch l {
	case LangBash, LangPOSIX, LangMirBSDKorn, LangBats, LangZsh, LangKsh93:
	default:
		panic(fmt.Sprintf(errUnknownVariant, l))
	}
	return func(p *Parser) { p.lang = l }
}

func (l LangVariant) String() string {
	switch l {
	case LangBash:
		return langNameBash
	case LangPOSIX:
		return langNamePOSIX
	case LangMirBSDKorn:
		return langNameMksh
	case LangBats:
		return langNameBats
	case LangZsh:
		return langNameZsh
	case LangKsh93:
		return langNameKsh93
	}
	return msgUnknownVariant
}

func (l LangVariant) in(l2 LangVariant) bool {
	return l&l2 == l
}

func (l LangVariant) bits() iter.Seq[LangVariant] {
	return func(yield func(LangVariant) bool) {
		for n := LangVariant(1); n < langVariants; n <<= 1 {
			if l&n == 0 {
				continue
			}
			if !yield(n) {
				return
			}
		}
	}
}

// RecoverErrors allows the parser to skip up to a maximum number of
// errors in the given input on a best-effort basis.
// This can be useful to tab-complete an interactive shell prompt,
// or when providing diagnostics on slightly incomplete shell source.
//
// Currently, this only helps with mandatory tokens from the shell grammar
// which are not present in the input. They result in position fields
// or nodes whose position report [Pos.IsRecovered] as true.
//
// For example, given the input
//
//	(foo |
//
// the result will contain two recovered positions; first, the pipe requires
// a statement to follow, and as [Stmt.Pos] reports, the entire node is recovered.
// Second, the subshell needs to be closed, so [Subshell.Rparen] is recovered.
func RecoverErrors(maximum int) ParserOption {
	return func(p *Parser) { p.recoverErrorsMax = maximum }
}

// StartAt makes the positions of the parsed nodes start at the given
// offset, line and column instead of at the beginning of the input,
// so that a fragment of a larger file can be parsed on its own and
// still report the positions it has in that file.
//
// Lines and columns are 1-based, like those of [Pos].
func StartAt(offset, line, col uint) ParserOption {
	return func(p *Parser) {
		p.startOffs, p.startLine, p.startCol = int64(offset), int64(line), int64(col)
	}
}

// NewParser allocates a new [Parser] and applies any number of options.
func NewParser(options ...ParserOption) *Parser {
	p := &Parser{
		lang:      LangBash,
		startLine: 1,
		startCol:  1,
	}
	for _, opt := range options {
		opt(p)
	}
	return p
}

// Parse reads and parses a shell program with an optional name. It
// returns the parsed program if no issues were encountered. Otherwise,
// an error is returned. Reads from r are buffered.
//
// Parse can be called more than once, but not concurrently. That is, a
// Parser can be reused once it is done working.
func (p *Parser) Parse(r io.Reader, name string) (*File, error) {
	p.reset()
	p.f = &File{Name: name}
	p.src = r
	p.rune()
	p.next()
	p.f.Stmts, p.f.Last = p.stmtList()
	if p.err == nil {
		// EOF immediately after heredoc word so no newline to
		// trigger the parsing error.
		p.doHeredocs()
	}
	return p.f, p.err
}

// Document parses a single here-document word. That is, it parses the input as
// if they were lines following a <<EOF redirection.
//
// In practice, this is the same as parsing the input as if it were within
// double quotes, but without having to escape all double quote characters.
// Similarly, the here-document word parsed here cannot be ended by any
// delimiter other than reaching the end of the input.
func (p *Parser) Document(r io.Reader) (*Word, error) {
	p.reset()
	p.f = &File{}
	p.src = r
	p.rune()
	p.quote = hdocBody
	// No line can match this stop word, as lines never contain newlines.
	p.hdocStops = [][]byte{[]byte(TextNewline)}
	p.next()
	w := p.getWord()
	return w, p.err
}

// Arithmetic parses a single arithmetic expression. That is, as if the input
// were within the $(( and )) tokens.
func (p *Parser) Arithmetic(r io.Reader) (ArithmExpr, error) {
	p.reset()
	p.f = &File{}
	p.src = r
	p.rune()
	p.quote = arithmExpr
	p.next()
	expr := p.arithmExpr(false)
	if p.err == nil && p.tok != _EOF {
		var unexpected any = p.tok
		if p.tok == _LitWord {
			unexpected = p.val
		}
		p.curErr(msgAfterArithm, unexpected)
	}
	return expr, p.err
}

// ExpansionWord parses a single word as if it were the word of an expansion
// like ${name:-word}, within the ${ and } tokens: quotes and expansions apply,
// and every other rune is literal text. This is how the text of an expansion
// which [LangBash], [LangPOSIX] and [LangMirBSDKorn] parse as a literal, like
// ${(f)"$(cmd)"}, reads, without its ${ and }.
func (p *Parser) ExpansionWord(r io.Reader) (*Word, error) {
	p.reset()
	p.f = &File{}
	p.src = r
	p.rune()
	p.quote = paramExpExp
	p.next()
	w := p.getWord()
	if p.err == nil && p.tok != _EOF {
		p.curErr(msgAfterExpansionWord, p.tok)
	}
	return w, p.err
}

// Parser holds the internal state of the parsing mechanism of a
// program.
type Parser struct {
	src io.Reader
	bs  []byte // current chunk of read bytes
	bsp uint   // offset within [Parser.bs] for the rune after [Parser.r]
	r   rune   // next rune; [runeEOF] when it went past EOF, or we stopped
	w   int    // width of [Parser.r]

	f *File

	spaced bool // whether [Parser.tok] has whitespace on its left, or otherwise starts a new word

	err     error // lexer/parser error
	readErr error // got a read error, but bytes left
	readEOF bool  // [Parser.src] already gave us an [io.EOF] error

	tok token  // current token
	val string // current value (valid if tok is _Lit*)

	// position of [Parser.r], to be converted to [Parser.pos] later
	offs, line, col int64

	// position of the first rune, as set by [StartAt]
	startOffs, startLine, startCol int64

	// escNewlPos is the position of the backslash starting the last run of
	// escaped newlines, and escNewlEnd is the offset right after the run;
	// see [Parser.litEnd].
	escNewlPos Pos
	escNewlEnd int64

	pos Pos // position of tok

	quote   quoteState // current lexer state
	eqlOffs int        // position of '=' in [Parser.val] when [Parser.tok].isLit is true

	// nakedIndex makes the lexer split words like `a[i]` even without
	// a following '=', as in `declare a[i]`.
	nakedIndex bool

	// forHeader is set while lexing the token after `for`, where "((" always
	// opens the header of a C-style loop; see [Parser.dblParenArithm].
	forHeader bool

	// tooDeep is set once nesting exceeds [maxNesting].
	tooDeep bool
	// notName is set once an arithmetic operator which assigns, like `=` or
	// `++`, follows something other than a name.
	notName bool
	// badParamText is set when the first error is text which a parameter
	// expansion cannot hold, like the quotes in ${x"y"}, which bash, POSIX
	// shells and mksh only reject when the expansion runs.
	badParamText bool

	// probing is set on [Parser.probe], so that its own lexing of "((" does
	// not probe further, which would take time exponential in the nesting.
	probing bool
	// probe is the parser [Parser.dblParenArithm] tries the text after a
	// "((" with, created when first needed.
	probe *Parser

	// assocArrays holds the names declared so far as associative arrays,
	// as `declare -A m` makes `m[a.b]` a string key rather than arithmetic.
	assocArrays map[string]bool

	// eofClosers holds the text of the closers which error recovery
	// supplied at the end of the input, innermost last, so that a caller
	// completing partial input can append them; see [ParseError.Closer].
	eofClosers []string

	// zshSubDepth counts the unclosed '[' within the current zsh subscript,
	// as brackets nest and only a matching ']' ends it.
	zshSubDepth int

	// extGlobDepth counts the unclosed '(' within the current extended glob,
	// as parentheses nest and only a matching ')' ends it.
	extGlobDepth int

	// zshBraceDepth counts the unmatched '{' within the current unquoted zsh word.
	zshBraceDepth int
	// zshRbrace is the position of a '}' split off the end of a zsh word
	// after lexing it, to be returned as the next token.
	zshRbrace Pos
	// zshSplit is set when the current token is a '}' split off the end of a zsh word.
	zshSplit bool
	// zshKeptRbrace is the position of an unmatched '}' kept at the end of a zsh word
	// right before a split '}', as in `{ foo bar}}`; see [Parser.gotRsrv].
	zshKeptRbrace Pos

	keepComments bool
	lang         LangVariant

	recoveredErrors  int
	recoverErrorsMax int

	forbidNested bool

	// list of pending heredoc bodies
	buriedHdocs int
	heredocs    []*Redirect

	hdocStops [][]byte // stack of end words for open heredocs
	// hdocParenEnds is whether the end word of the heredocs being read may
	// be followed by the `)` which closes a subshell or `$(`, as in
	// `$(cat <<EOF` ... `EOF)`, like in mksh and ksh93.
	hdocParenEnds bool

	hdocClosePos Pos // position of the last closing heredoc word

	// openNodes tracks how many entire statements, words, or expressions
	// we're currently parsing.
	// A non-zero number means that we require certain tokens or words before
	// reaching EOF, used for [Parser.incomplete].
	// It is also the nesting depth, limited by [maxNesting].
	openNodes int
	// openBquotes is how many levels of backquotes are open at the moment.
	openBquotes int
	// openBquoteDbls is how many of those backquote levels began inside
	// double quotes, where backslashes also escape double quotes.
	openBquoteDbls int

	// lastBquoteEsc is how many times the last backquote token was escaped
	lastBquoteEsc int

	rxOpenParens int

	// wordCont is set while parsing the parts of a word, when the next token
	// may continue the word, like the '#' in $foo#bar.
	wordCont bool

	// kshTypes holds the names of the types defined so far with enum or
	// typeset -T, whose commands are declarations with [LangKsh93].
	kshTypes map[string]bool

	accComs []Comment
	curComs *[]Comment

	// stops holds the reserved words which end the statement list
	// being parsed, such as "fi", "elif", and "else" in an if body.
	// An array, unlike a slice, does not make the stop words escape.
	stops [3]string

	// unsepEnds is set before parsing a statement list which ends at
	// a statement not followed by a separator, like zsh's loop conditions.
	// The list consumes it, so that nested lists do not see it.
	unsepEnds bool

	// lineCom is the position of the comment which ended the logical line
	// of the token before the current one, if any. Such a comment may be
	// on a later line when it follows escaped newlines.
	lineCom Pos

	litBatch  []Lit
	wordBatch []wordAlloc

	// readBuf holds the bytes read from [Parser.src], and grows when a
	// lookahead like [Parser.closingParenAhead] needs more of them.
	readBuf []byte
	litBuf  [bufSize]byte
	litBs   []byte
}

// incomplete reports whether the parser needs more input bytes
// to finish properly parsing a statement or word.
func (p *Parser) incomplete() bool {
	// If there are any open nodes, we need to finish them.
	// If we're constructing a literal, we need to finish it.
	return p.openNodes > 0 || len(p.litBs) > 0
}

const bufSize = 1 << 10

// maxNesting is how deeply statements, words, and expressions may be nested,
// so that a small input cannot overflow the Go stack when recursively parsing
// or walking the syntax tree. Bash fails at a few thousand nested subshells.
// [SplitBraces] applies it to brace expansions too.
const maxNesting = 10_000

// enterNode increments [Parser.openNodes], failing if [maxNesting] is exceeded.
// It must be paired with a call to [Parser.leaveNode],
// or with restoring [Parser.openNodes] to its previous value.
func (p *Parser) enterNode() {
	p.openNodes++
	if p.openNodes > maxNesting {
		p.tooDeep = true
		p.curErr(msgNesting, maxNesting)
	}
}

func (p *Parser) leaveNode() { p.openNodes-- }

func (p *Parser) reset() {
	if p.readBuf == nil {
		p.readBuf = make([]byte, bufSize)
	}
	p.tok, p.val = illegalTok, textNone
	p.eqlOffs = 0
	p.bs, p.bsp = nil, 0
	p.offs, p.line, p.col = p.startOffs, p.startLine, p.startCol
	p.escNewlPos, p.escNewlEnd = Pos{}, -1
	p.r, p.w = 0, 0
	p.err, p.readErr, p.readEOF = nil, nil, false
	p.quote, p.forbidNested, p.wordCont = noState, false, false
	p.zshBraceDepth, p.zshRbrace, p.zshSplit, p.zshKeptRbrace = 0, Pos{}, false, Pos{}
	p.openNodes, p.tooDeep, p.notName, p.badParamText = 0, false, false, false
	p.recoveredErrors = 0
	p.eofClosers = p.eofClosers[:0]
	p.heredocs, p.buriedHdocs = p.heredocs[:0], 0
	p.hdocStops = nil
	p.openBquotes = 0
	p.openBquoteDbls = 0
	p.accComs, p.curComs = nil, &p.accComs
	p.litBatch = nil
	p.wordBatch = nil
	p.litBs = nil
	clear(p.kshTypes)
	clear(p.assocArrays)
}

// nextPos returns the position of the next rune, [Parser.r].
func (p *Parser) nextPos() Pos {
	return p.newPos(p.offs+int64(p.bsp)-int64(p.w), p.col)
}

// newPos returns the position at an offset and column in the current line.
func (p *Parser) newPos(offset, col int64) Pos {
	// Basic protection against offset overflow;
	// note that an offset of 0 is valid, so we leave the maximum.
	offset = min(offset, offsetMax)
	var line uint
	if p.line <= lineMax {
		line = uint(p.line)
	}
	if col > colMax {
		col = 0
	}
	return NewPos(uint(offset), line, uint(col))
}

// litEnd returns the end of a literal starting at pos and followed by [Parser.r],
// or by a '}' split off it at [Parser.zshRbrace].
// Escaped newlines between them belong to neither,
// so that `foo\` followed by a newline ends where `foo \` does.
func (p *Parser) litEnd(pos Pos) Pos {
	end := p.zshRbrace
	if !end.IsValid() {
		end = p.nextPos()
	}
	// The last run of escaped newlines ends right before end, or with [Parser.r].
	if p.escNewlEnd == int64(end.Offset()) || p.r == escNewl {
		if pos.After(p.escNewlPos) {
			return pos // an empty literal after the escaped newlines
		}
		return p.escNewlPos
	}
	return end
}

func (p *Parser) lit(pos Pos, val string) *Lit {
	if len(p.litBatch) == 0 {
		p.litBatch = make([]Lit, 32)
	}
	l := &p.litBatch[0]
	p.litBatch = p.litBatch[1:]
	l.ValuePos = pos
	l.ValueEnd = p.litEnd(pos)
	l.Value = val
	return l
}

type wordAlloc struct {
	word  Word
	parts [1]WordPart
}

func (p *Parser) allocWord() *wordAlloc {
	if len(p.wordBatch) == 0 {
		p.wordBatch = make([]wordAlloc, 32)
	}
	alloc := &p.wordBatch[0]
	p.wordBatch = p.wordBatch[1:]
	return alloc
}

func (p *Parser) wordAnyNumber() *Word {
	alloc := p.allocWord()
	w := &alloc.word
	w.Parts = p.wordParts(alloc.parts[:0])
	return w
}

func (p *Parser) wordOne(part WordPart) *Word {
	alloc := p.allocWord()
	w := &alloc.word
	w.Parts = alloc.parts[:1]
	w.Parts[0] = part
	return w
}

func (p *Parser) call(w *Word) *CallExpr {
	var alloc struct {
		ce CallExpr
		ws [4]*Word
	}
	ce := &alloc.ce
	ce.Args = alloc.ws[:1]
	ce.Args[0] = w
	return ce
}

type quoteState uint32

const (
	// The initial state of the parser.
	noState quoteState = 1 << iota

	// Used when parsing parameter expansions; use with [Parser.rune],
	// [Parser.next] always returns [illegalTok].
	runeByRune

	subCmd
	subCmdBckquo
	// subCmdBraces is like subCmd, but for `${ stmts;}` and `${|stmts;}`,
	// whose bodies end at a word beginning with `}`.
	subCmdBraces
	dblQuotes
	hdocWord
	hdocBody
	hdocBodyTabs
	// hdocBodyBlanks is like hdocBodyTabs, but for ksh93's <<# here-documents,
	// whose lines may be indented with spaces too.
	hdocBodyBlanks
	arithmExpr
	arithmExprLet
	arithmExprCmd
	testExpr
	testExprRegexp
	switchCase
	// paramExpArithm is a subscript like ${a[i]}, which can be a string key
	// rather than an arithmetic expression when the array is associative.
	// Only used by Bash and mksh; see zshSubscript.
	paramExpArithm
	// zshSubscript is a subscript with [LangZsh], lexed like a double-quoted
	// string where brackets nest unless escaped; see [Assign.Index].
	zshSubscript
	// extGlobPattern is the pattern of an extended glob like @(a|$b),
	// lexed as literal text where parentheses nest unless escaped,
	// and which may contain quotes and expansions.
	extGlobPattern
	// paramExpSlice is a slice like ${a:i:j}, which is always arithmetic.
	paramExpSlice
	paramExpRepl
	paramExpExp
	// paramExpKey is the subscript of an associative array, like the `e/`
	// in ${tree[e/]}, which is a string key ending at a ']' outside of any
	// brackets within it.
	paramExpKey
	arrayElems

	allKeepSpaces = runeByRune | paramExpRepl | dblQuotes | hdocBody |
		hdocBodyTabs | hdocBodyBlanks | paramExpExp | zshSubscript |
		extGlobPattern | paramExpKey
	allRegTokens = noState | subCmd | subCmdBckquo | subCmdBraces |
		hdocWord | switchCase | arrayElems | testExpr
	allArithmExpr = arithmExpr | arithmExprLet | arithmExprCmd |
		paramExpArithm | paramExpSlice
	allParamExp = paramExpArithm | paramExpSlice | paramExpRepl | paramExpExp
)

type saveState struct {
	quote         quoteState
	buriedHdocs   int
	zshBraceDepth int
	wordCont      bool
	nakedIndex    bool
	accComs       []Comment
}

func (p *Parser) preNested(quote quoteState) (s saveState) {
	s.quote, s.buriedHdocs, s.zshBraceDepth = p.quote, p.buriedHdocs, p.zshBraceDepth
	s.wordCont, s.nakedIndex = p.wordCont, p.nakedIndex
	p.buriedHdocs, p.quote, p.zshBraceDepth = len(p.heredocs), quote, 0
	p.wordCont, p.nakedIndex = false, false
	s.accComs, p.accComs = p.accComs, nil
	return s
}

func (p *Parser) postNested(s saveState) {
	p.quote, p.buriedHdocs, p.zshBraceDepth = s.quote, s.buriedHdocs, s.zshBraceDepth
	p.wordCont, p.nakedIndex = s.wordCont, s.nakedIndex
	p.accComs = append(s.accComs, p.accComs...)
}

func unquotedWordBytes(w *Word) (buf []byte, quoted bool) {
	buf = make([]byte, 0, 4)
	for _, wp := range w.Parts {
		var partQuoted bool
		buf, partQuoted = unquotedWordPart(buf, wp, false)
		quoted = quoted || partQuoted
	}
	return buf, quoted
}

func unquotedWordPart(buf []byte, wp WordPart, quotes bool) (_ []byte, quoted bool) {
	switch wp := wp.(type) {
	case *Lit:
		for i := 0; i < len(wp.Value); i++ {
			// Within double quotes, only some backslashes are escapes.
			if b := wp.Value[i]; b == char.Backslash && (!quotes ||
				(i+1 < len(wp.Value) && dquoteEscaped(wp.Value[i+1]))) {
				if i++; i < len(wp.Value) {
					buf = append(buf, wp.Value[i])
				}
				quoted = true
			} else {
				buf = append(buf, b)
			}
		}
	case *SglQuoted:
		buf = append(buf, []byte(wp.Value)...)
		quoted = true
	case *DblQuoted:
		for _, wp2 := range wp.Parts {
			buf, _ = unquotedWordPart(buf, wp2, true)
		}
		quoted = true
	}
	return buf, quoted
}

func (p *Parser) doHeredocs() {
	hdocs := p.heredocs[p.buriedHdocs:]
	if len(hdocs) == 0 {
		// Nothing do do; don't even issue a read.
		return
	}
	p.rune() // consume '\n', since we know p.tok == _Newl
	old := p.quote
	p.hdocParenEnds = old == subCmd && p.lang.in(langKshLike)
	p.heredocs = p.heredocs[:p.buriedHdocs]
	for i, r := range hdocs {
		if p.err != nil {
			break
		}
		p.quote = hdocBody
		switch r.Op {
		case DashHdoc:
			p.quote = hdocBodyTabs
		case HashHdoc:
			p.quote = hdocBodyBlanks
		}
		stop, quoted := unquotedWordBytes(r.Word)
		p.hdocStops = append(p.hdocStops, stop)
		if i > 0 && p.r == char.Newline {
			p.rune()
		}
		if quoted {
			r.Hdoc = p.quotedHdocWord()
		} else {
			p.next()
			r.Hdoc = p.getWord()
		}
		if p.hdocStops[len(p.hdocStops)-1] == nil {
			r.ClosePos = p.hdocClosePos
		} else {
			// Unlike upstream, report an unclosed heredoc for every
			// language, so that shell-lsp can name the near miss;
			// the body stays in r.Hdoc.
			stop, _ := unquotedWordBytes(r.Word)
			p.posErr(r.Pos(), msgUnclosedHeredoc, stop)
		}
		p.hdocStops = p.hdocStops[:len(p.hdocStops)-1]
	}
	p.quote = old
}

func (p *Parser) got(tok token) bool {
	if p.tok == tok {
		p.next()
		return true
	}
	return false
}

func (p *Parser) gotRsrv(val string) (Pos, bool) {
	pos := p.pos
	if p.tok == _LitWord && p.val == val {
		if p.zshSplit && p.zshKeptRbrace.IsValid() {
			// zsh keeps the first `}` in a word like `bar}}`, but it would
			// close the block too once separated by a space or semicolon,
			// so the input cannot be formatted.
			p.posErr(p.zshKeptRbrace, msgUnquotedBrace, rightBrace, rightBrace)
			return pos, false
		}
		p.next()
		return pos, true
	}
	return pos, false
}

func (p *Parser) recoverError() bool {
	if p.recoveredErrors < p.recoverErrorsMax {
		p.recoveredErrors++
		return true
	}
	return false
}

type noQuote string

func (s noQuote) Format(f fmt.State, verb rune) {
	fmt.Fprint(f, string(s))
}

func (t token) Format(f fmt.State, verb rune) {
	if t < _realTokenBoundary && verb == quotedVerb {
		// EOF, Lit and the others should not be quoted in error messages
		// as they are not real shell syntax like `if` or `{`.
		fmt.Fprint(f, t.String())
	} else {
		fmt.Fprintf(f, fmt.FormatString(f, verb), t.String())
	}
}

func (p *Parser) followErr(pos Pos, left, right any) {
	p.posErr(pos, msgFollowedBy, left, right)
}

func (p *Parser) followErrExp(pos Pos, left any) {
	p.followErr(pos, left, noQuote(descExpression))
}

func (p *Parser) follow(lpos Pos, left string, tok token) {
	if !p.got(tok) {
		p.followErr(lpos, left, tok)
	}
}

func (p *Parser) followRsrv(lpos Pos, left, val string) Pos {
	pos, ok := p.gotRsrv(val)
	if !ok {
		if p.recoverCloser(wordCloser(val)) {
			return recoveredPos
		}
		p.followErr(lpos, left, val)
	}
	return pos
}

func (p *Parser) followStmts(left string, lpos Pos, stops ...string) ([]*Stmt, []Comment) {
	// Language variants disallowing empty command lists:
	// * [LangPOSIX]: "A list is a sequence of one or more AND-OR lists...".
	// * [LangBash]: "A list is a sequence of one or more pipelines..."
	//
	// Language variants allowing empty command lists:
	// * [LangZsh]: "A list is a sequence of zero or more sublists...".
	// * [LangMirBSDKorn]: "Lists of commands can be created by separating pipelines...";
	//   note that the man page is not explicit, but the shell clearly allows e.g. `{ }`.
	if p.got(semicolon) {
		if p.lang.in(LangZsh | LangMirBSDKorn) {
			return nil, nil // allow an empty list
		}
		p.followErr(lpos, left, noQuote(descStmtList))
		return nil, nil
	}
	stmts, last := p.stmtList(stops...)
	if len(stmts) < 1 && !p.lang.in(LangZsh|LangMirBSDKorn) {
		if p.recoverError() {
			return []*Stmt{{Position: recoveredPos}}, nil
		}
		p.followErr(lpos, left, noQuote(descStmtList))
	}
	return stmts, last
}

func (p *Parser) followWordTok(tok any, pos Pos) *Word {
	w := p.getWord()
	if w == nil {
		if p.recoverError() {
			return p.wordOne(&Lit{ValuePos: recoveredPos})
		}
		p.followErr(pos, tok, noQuote(descWord))
	}
	return w
}

func (p *Parser) stmtEnd(n Node, start, end string) Pos {
	pos, ok := p.gotRsrv(end)
	if !ok {
		if p.recoverCloser(wordCloser(end)) {
			return recoveredPos
		}
		p.closerErr(n.Pos(), wordCloser(end), msgStmtEnd, start, end)
	}
	return pos
}

func (p *Parser) quoteErr(lpos Pos, quote token) {
	p.closerErr(lpos, quote.String(), msgUnclosedQuote, p.tok, quote)
}

func (p *Parser) matchingErr(lpos Pos, left, right token) {
	p.closerErr(lpos, closerText(left, right), msgUnmatched, p.tok, left, right)
}

// closedQuote is like [Parser.matched] for quotes.
func (p *Parser) closedQuote(lpos Pos, quote token) Pos {
	pos := p.pos
	if !p.got(quote) {
		if p.recoverCloser(quote.String()) {
			return recoveredPos
		}
		p.quoteErr(lpos, quote)
	}
	return pos
}

// matchedRsrv is like [Parser.matched] for closing reserved words.
func (p *Parser) matchedRsrv(lpos Pos, left, right token) Pos {
	pos, ok := p.gotRsrv(right.String())
	if !ok {
		if p.recoverCloser(closerText(left, right)) {
			return recoveredPos
		}
		p.matchingErr(lpos, left, right)
	}
	return pos
}

func (p *Parser) matched(lpos Pos, left, right token) Pos {
	pos := p.pos
	if !p.got(right) {
		if p.recoverCloser(closerText(left, right)) {
			return recoveredPos
		}
		p.matchingErr(lpos, left, right)
	}
	return pos
}

// closerText returns the text which closes a construct opened by left with
// right, on a new line when right is a reserved word, like the "}" of a
// block or the "]]" of a test, so that it is read as a word of its own.
func closerText(left, right token) string {
	if left == leftBrace || left == dblLeftBrack {
		return wordCloser(right.String())
	}
	return right.String()
}

// wordCloser returns the text which closes a construct with a reserved
// word, like "fi", on a new line so that it is read as a word of its own.
func wordCloser(word string) string {
	return TextNewline + word
}

func (p *Parser) errPass(err error) {
	if p.err == nil {
		p.err = err
		p.bsp = uint(len(p.bs)) + 1
		p.r = runeEOF
		p.w = 1
		p.tok = _EOF
	}
}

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
func isKeyword(word string, lang LangVariant, decl bool) bool {
	if isPOSIXOrBashKeyword(word) {
		return true
	}
	if lang.in(LangZsh) {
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

// ParseError represents an error found when parsing a source file, from which
// the parser cannot recover.
type ParseError struct {
	Filename string
	Pos      Pos
	Text     string

	Incomplete bool

	// Closer is the text which would close the constructs left open at the
	// error, innermost last, so that a caller completing partial input can
	// append it and parse again.
	Closer string
}

func (e ParseError) Error() string {
	if e.Filename == textNone {
		return fmt.Sprintf(errPosition, e.Pos, e.Text)
	}
	return fmt.Sprintf(errFilePosition, e.Filename, e.Pos, e.Text)
}

// LangError is returned when the parser encounters code that is only valid in
// other shell language variants. The error includes what feature is not present
// in the current language variant, and what languages support it.
type LangError struct {
	Filename string
	Pos      Pos

	// Feature briefly describes which language feature caused the error.
	Feature string
	// Langs lists some of the language variants which support the feature.
	Langs []LangVariant
	// LangUsed is the language variant used which led to the error.
	LangUsed LangVariant
}

func (e LangError) Error() string {
	var sb strings.Builder
	if e.Filename != textNone {
		sb.WriteString(e.Filename)
		sb.WriteString(errPathSeparator)
	}
	sb.WriteString(e.Pos.String())
	sb.WriteString(errTextSeparator)
	sb.WriteString(e.Feature)
	if strings.HasSuffix(e.Feature, errFeaturePlural) {
		sb.WriteString(errFeatureMany)
	} else {
		sb.WriteString(errFeatureOne)
	}
	for i, lang := range e.Langs {
		if i > 0 {
			sb.WriteString(errLangSeparator)
		}
		sb.WriteString(lang.String())
	}
	sb.WriteString(errFeatureParsing)
	sb.WriteString(e.LangUsed.String())
	return sb.String()
}

func (p *Parser) posErr(pos Pos, format string, args ...any) {
	p.errPass(ParseError{
		Filename:   p.f.Name,
		Pos:        pos,
		Text:       fmt.Sprintf(format, args...),
		Incomplete: p.tok == _EOF && p.incomplete(),
	})
}

func (p *Parser) curErr(format string, args ...any) {
	p.posErr(p.pos, format, args...)
}

// paramTextErr reports text which a parameter expansion cannot hold, setting
// [Parser.badParamText] if it is the first error.
func (p *Parser) paramTextErr(pos Pos, format string, args ...any) {
	p.badParamText = p.badParamText || p.err == nil
	p.posErr(pos, format, args...)
}

func (p *Parser) checkLang(pos Pos, langSet LangVariant, format string, a ...any) {
	if p.lang.in(langSet) {
		return
	}
	if langBashLike.in(langSet) {
		// If we're reporting an error because a feature is for bash-like funcs,
		// just mention "bash" rather than "bash/bats" for the sake of clarity.
		langSet &^= LangBats
	}
	p.errPass(LangError{
		Filename: p.f.Name,
		Pos:      pos,
		Feature:  fmt.Sprintf(format, a...),
		Langs:    slices.Collect(langSet.bits()),
		LangUsed: p.lang,
	})
}

// stmts reports false if yield stopped it.
func (p *Parser) stmts(yield func(*Stmt, error) bool, stops ...string) bool {
	defer func(old [3]string) { p.stops = old }(p.stops)
	p.stops = [3]string{}
	copy(p.stops[:], stops)
	unsepEnds := p.unsepEnds
	p.unsepEnds = false
	gotEnd := true
loop:
	for p.tok != _EOF {
		newLine := p.got(_Newl)
		if !newLine && !gotEnd && unsepEnds {
			break
		}
		switch p.tok {
		case _LitWord:
			for _, stop := range stops {
				if p.val == stop {
					break loop
				}
			}
			if p.val == TextRightBrace {
				p.curErr(msgClosesBlock, rightBrace)
			}
		case rightParen:
			if p.quote == subCmd {
				break loop
			}
		case bckQuote:
			if p.backquoteEnd() {
				break loop
			}
		case dblSemicolon, semiAnd, dblSemiAnd, semiOr:
			if p.quote == switchCase {
				break loop
			}
			p.curErr(msgOnlyInCase, p.tok)
		}
		if !newLine && !gotEnd {
			p.curErr(msgSeparateStmts)
		}
		if p.tok == _EOF {
			break
		}
		s := p.getStmt(true, false, false)
		if s == nil {
			p.invalidStmtStart()
			break
		}
		gotEnd = s.Semicolon.IsValid()
		if !yield(s, p.err) {
			return false
		}
	}
	return true
}

func (p *Parser) stmtList(stops ...string) ([]*Stmt, []Comment) {
	var stmts []*Stmt
	var last []Comment
	fn := func(s *Stmt, err error) bool {
		stmts = append(stmts, s)
		return true
	}
	p.stmts(fn, stops...)
	split := len(p.accComs)
	if p.tok == _LitWord && (p.val == TextElif || p.val == TextElse || p.val == TextFi) {
		// Split the comments, so that any aligned with an opening token
		// get attached to it. For example:
		//
		//     if foo; then
		//         # inside the body
		//     # document the else
		//     else
		//     fi
		split = p.alignedComsStart()
	}
	if split > 0 { // keep last nil if empty
		last = p.accComs[:split]
	}
	p.accComs = p.accComs[split:]
	return stmts, last
}

// alignedComsStart returns the index into p.accComs where the trailing
// comments aligned with the current token begin.
func (p *Parser) alignedComsStart() int {
	split := len(p.accComs)
	for i, c := range slices.Backward(p.accComs) {
		if c.Pos().Col() != p.pos.Col() {
			break
		}
		split = i
	}
	return split
}

func (p *Parser) invalidStmtStart() {
	switch p.tok {
	case semicolon, and, or, andAnd, orOr, andPipe, andBang:
		p.curErr(msgFollowStmt, p.tok)
	case rightParen:
		p.curErr(msgClosesSubshell, p.tok)
	default:
		p.curErr(msgStmtStart, p.tok)
	}
}

func (p *Parser) getWord() *Word {
	if w := p.wordAnyNumber(); len(w.Parts) > 0 && p.err == nil {
		return w
	}
	return nil
}

func (p *Parser) getLit() *Lit {
	if p.tok.isLit() {
		l := p.lit(p.pos, p.val)
		p.next()
		return l
	}
	return nil
}

func (p *Parser) wordParts(wps []WordPart) []WordPart {
	defer func(old bool) { p.wordCont = old }(p.wordCont)
	p.wordCont = true
	for {
		p.enterNode()
		n := p.wordPart()
		p.leaveNode()
		if n == nil {
			if len(wps) == 0 {
				return nil // normalize empty lists into nil
			}
			return wps
		}
		wps = append(wps, n)
		if p.spaced {
			return wps
		}
	}
}

func (p *Parser) ensureNoNested(pos Pos) {
	if p.forbidNested {
		p.posErr(pos, msgHeredocExpansion)
	}
}

func (p *Parser) wordPart() WordPart {
	switch p.tok {
	case _Lit, _LitWord, _LitRedir:
		l := p.lit(p.pos, p.val)
		p.next()
		return l
	case dollBrace:
		p.ensureNoNested(p.pos)
		switch p.r {
		case char.VerticalBar:
			p.checkLang(p.pos, langBashLike|LangMirBSDKorn, featureReplyVar)
			fallthrough
		case char.Space, char.Tab, char.Newline:
			p.checkLang(p.pos, langBashLike|langKshLike, featureReplyStdout)
			cs := &CmdSubst{
				Left:     p.pos,
				TempFile: p.r != char.VerticalBar,
				ReplyVar: p.r == char.VerticalBar,
			}
			old := p.preNested(subCmdBraces)
			p.rune() // don't tokenize '|'
			p.next()
			cs.Stmts, cs.Last = p.stmtList(TextRightBrace)
			p.postNested(old)
			cs.Right = p.matchedRsrv(cs.Left, dollBrace, rightBrace)
			return cs
		default:
			if p.unexpandableStart() || p.unexpandableAhead() {
				return p.unexpandableParamExp()
			}
			return p.paramExp()
		}
	case dollDblParen, dollBrack:
		p.ensureNoNested(p.pos)
		return p.arithmExp(p.tok)
	case dollParen:
		p.ensureNoNested(p.pos)
		return p.cmdSubst()
	case dollar:
		pe := p.paramExp()
		if pe == nil { // was not actually a parameter expansion, like: "foo$"
			l := p.lit(p.pos, TextDollar)
			p.next()
			return l
		}
		p.ensureNoNested(pe.Dollar)
		return pe
	case assgnParen:
		p.checkLang(p.pos, LangZsh, featureProcSubst, p.tok)
		fallthrough
	case cmdIn, cmdOut:
		p.ensureNoNested(p.pos)
		ps := &ProcSubst{Op: ProcOperator(p.tok), OpPos: p.pos}
		old := p.preNested(subCmd)
		p.next()
		ps.Stmts, ps.Last = p.stmtList()
		p.postNested(old)
		ps.Rparen = p.matched(ps.OpPos, token(ps.Op), rightParen)
		return ps
	case sglQuote, dollSglQuote:
		sq := &SglQuoted{Left: p.pos, Dollar: p.tok == dollSglQuote}
		r := p.r
		for p.newLit(r); ; r = p.rune() {
			switch r {
			case char.Backslash:
				if sq.Dollar && p.rune() == mkshControlEscape && p.lang.in(LangMirBSDKorn) {
					// mksh's \c takes the next character as is, even ' or \.
					p.rune()
				}
			case char.SingleQuote:
				sq.Right = p.nextPos()
				sq.Value = p.endLit()

				p.rune()
				p.next()
				return sq
			case escNewl:
				p.litBs = append(p.litBs, char.Backslash, char.Newline)
			case runeEOF:
				p.tok = _EOF
				if p.recoverCloser(sglQuote.String()) {
					sq.Right = recoveredPos
					sq.Value = p.endLit()
					return sq
				}
				p.quoteErr(sq.Pos(), sglQuote)
				return nil
			}
		}
	case dblQuote, dollDblQuote:
		if p.quote == dblQuotes {
			// p.tok == dblQuote, as "foo$" puts $ in the lit
			return nil
		}
		return p.dblQuoted()
	case bckQuote:
		if p.backquoteEnd() {
			return nil
		}
		p.ensureNoNested(p.pos)
		cs := &CmdSubst{Left: p.pos, Backquotes: true}
		old := p.preNested(subCmdBckquo)
		p.openBquotes++
		if old.quote == dblQuotes {
			p.openBquoteDbls++
		}

		// The lexer didn't call p.rune for us, so that it could have
		// the right p.openBquotes to properly handle backslashes.
		p.rune()

		p.next()
		cs.Stmts, cs.Last = p.stmtList()
		if p.tok == bckQuote && p.lastBquoteEsc < p.openBquotes-1 {
			// e.g. found ` before the nested backquote \` was closed.
			p.tok = _EOF
			p.quoteErr(cs.Pos(), bckQuote)
		}
		// Unlike upstream, do not end the heredocs pending at the closing
		// backquote here: the fork reads their bodies from within the
		// backquote, as other shells do.
		p.postNested(old)
		p.openBquotes--
		if old.quote == dblQuotes {
			p.openBquoteDbls--
		}
		// Like above, the lexer didn't call p.rune for us.
		p.rune()
		cs.Right = p.closedQuote(cs.Pos(), bckQuote)
		return cs
	case leftParen:
		if (p.lang.in(LangZsh) || p.kshPatternGroup()) && p.r != char.RightParen {
			// Zsh glob qualifier like *(N) or .(:a), or a ksh93 pattern group
			// like ~(E)re or {2}(ab); the only case where ( immediately after
			// a word is not one is () for a function declaration, which the
			// parser handles earlier.
			return p.groupLit(1)
		}
		return nil
	case dblLeftParen:
		if p.lang.in(LangZsh) {
			// A group which starts with another one, like ((a|b)|c)*.
			return p.groupLit(2)
		}
		return nil
	case globQuest, globStar, globPlus, globAt, globExcl:
		return p.extGlob()
	default:
		return nil
	}
}

func (p *Parser) extGlob() *ExtGlob {
	p.checkLang(p.pos, langBashLike|langKshLike, featureExtGlob)
	eg := &ExtGlob{Op: GlobOperator(p.tok), OpPos: p.pos}
	old, oldDepth := p.preNested(extGlobPattern), p.extGlobDepth
	p.extGlobDepth = 0
	p.next()
	eg.Parts = p.wordParts(nil)
	p.extGlobDepth = oldDepth
	p.postNested(old)
	eg.Rparen = p.matched(eg.OpPos, token(eg.Op), rightParen)
	return eg
}

func (p *Parser) emptyGlobStmt(s *Stmt) {
	eg := p.extGlob()
	if p.compoundAhead() {
		value := strings.TrimSuffix(eg.Op.String(), TextLeftParen)
		name := &Lit{ValuePos: eg.OpPos, ValueEnd: posAddCol(eg.OpPos, len(value)), Value: value}
		if !p.validFuncName(name.Value) {
			p.posErr(name.Pos(), msgFuncName)
		}
		p.funcDecl(s, name.ValuePos, false, true, name)
		return
	}
	w := &Word{Parts: []WordPart{eg}}
	if !p.spaced {
		w.Parts = append(w.Parts, p.wordParts(nil)...)
	}
	p.callExpr(s, w, false)
}

func (p *Parser) compoundAhead() bool {
	switch p.tok {
	case leftParen, dblLeftParen:
		return true
	case _LitWord:
		switch p.val {
		case TextLeftBrace, TextDoubleLeftBracket, TextIf, TextWhile, TextUntil, TextFor, TextCase, TextSelect:
			return true
		}
	}
	return false
}

func (p *Parser) cmdSubst() *CmdSubst {
	cs := &CmdSubst{Left: p.pos}
	old := p.preNested(subCmd)
	p.next()
	cs.Stmts, cs.Last = p.stmtList()
	p.postNested(old)
	cs.Right = p.matched(cs.Left, dollParen, rightParen)
	return cs
}

func (p *Parser) dblQuoted() *DblQuoted {
	alloc := &struct {
		quoted DblQuoted
		parts  [1]WordPart
	}{
		quoted: DblQuoted{Left: p.pos, Dollar: p.tok == dollDblQuote},
	}
	q := &alloc.quoted
	old := p.quote
	p.quote = dblQuotes
	p.next()
	q.Parts = p.wordParts(alloc.parts[:0])
	p.quote = old
	q.Right = p.closedQuote(q.Pos(), dblQuote)
	return q
}

// unexpandableStart reports whether the ${ token just lexed starts an
// expansion that bash, POSIX shells and mksh can never expand, but which
// they only reject with "bad substitution" when the expansion runs: one that
// starts with a rune that cannot begin a parameter, like ${(%):-%x} or
// ${.sh.file}, or a special parameter followed by a word, like ${@name@}.
// Such expansions are common in scripts which run them only under zsh or
// ksh93, and in templates whose placeholders are filled in later.
func (p *Parser) unexpandableStart() bool {
	if !p.lang.in(langLazyParamExp) {
		return false
	}
	switch r := p.r; {
	case r == runeEOF || r == escNewl || paramNameRune(r) || r == char.Hash || r == char.Bang:
		return false
	case r == char.Percent:
		return !p.lang.in(LangMirBSDKorn)
	case singleRuneParam(r):
		next := p.peek()
		return paramNameRune(next) || next == char.LeftBrace || next == char.LeftParen
	}
	return true
}

// unexpandableAhead reports whether the ${ token just lexed starts an
// expansion which bash, POSIX shells and mksh accept when parsing but which
// holds text no expansion can, like the quotes in ${x"y"} or ${#"x"}, the
// word after the name in ${@ x} or the pattern after the subscript in
// ${a[@](a|b)}, so that they only reject it with "bad substitution" when it
// runs. The text up to the closing '}' is parsed with [Parser.probe] unless it
// is a parameter, with an optional prefix and subscript, which is followed
// by nothing or by an operator, as nearly every expansion is.
func (p *Parser) unexpandableAhead() bool {
	if p.probing || !p.lang.in(langLazyParamExp) || p.r == escNewl || p.r == runeEOF {
		return false
	}
	body, closed := p.textAhead(char.RightBrace)
	if !closed || plainParamExp(body) {
		return false
	}
	return p.probeParser().parsesBadParamText(body)
}

// plainParamExp reports whether body, the text of a parameter expansion
// between its ${ and }, is a parameter with an optional '#' or '!' prefix,
// and with an optional subscript if it is a name, followed by nothing or by
// the first rune of an operator, which never holds text that
// [Parser.unexpandableAhead] looks for.
func plainParamExp(body []byte) bool {
	rest := body
	if len(rest) > 1 && (rest[0] == char.Hash || rest[0] == char.Bang) {
		rest = rest[1:]
	}
	n := 0
	for n < len(rest) && paramNameRune(rest[n]) {
		n++
	}
	name := n > 0 && !char.Digit(rest[0])
	switch {
	case n > 0 && !name && !numberLiteral(string(rest[:n])):
		return false
	case n == 0 && len(rest) > 0 && singleRuneParam(rest[0]):
		n = 1
	case n == 0:
		return false
	}
	rest = rest[n:]
	if len(rest) > 0 && rest[0] == char.LeftBracket {
		if !name {
			return false
		}
		end, closed := closingAhead(char.RightBracket, func(i int) int {
			if i+1 < len(rest) {
				return int(rest[i+1])
			}
			return -1
		})
		if !closed {
			return false
		}
		rest = rest[end+2:]
	}
	return len(rest) == 0 || strings.IndexByte(textParamOperators, rest[0]) >= 0
}

// unexpandableParamExp parses an expansion which [Parser.unexpandableStart]
// or [Parser.unexpandableAhead] accepted as a literal holding its text, up to
// the '}' that closes it outside of quotes and nested braces, like the shells
// do.
func (p *Parser) unexpandableParamExp() *Lit {
	pos := p.pos
	var text strings.Builder
	text.WriteString(TextParamStart)
	depth, quote, escaped := 0, rune(0), false
	for ; ; p.rune() {
		r := p.r
		switch {
		case r == runeEOF:
			p.tok = _EOF
			p.matchingErr(pos, dollBrace, rightBrace)
			return p.lit(pos, text.String())
		case r == escNewl:
			continue
		case escaped:
			escaped = false
		case r == char.Backslash && quote != char.SingleQuote:
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == char.SingleQuote || r == char.DoubleQuote || r == char.Backtick:
			quote = r
		case r == char.LeftBrace:
			depth++
		case r == char.RightBrace && depth == 0:
			text.WriteRune(r)
			p.rune()
			l := p.lit(pos, text.String())
			p.next()
			return l
		case r == char.RightBrace:
			depth--
		}
		text.WriteRune(r)
	}
}

// paramExp parses a short or full parameter expansion, depending on whether
// [Parser.tok] is [dollar] or [dollBrace]. It returns nil if a [dollar] token
// does not form a valid parameter expansion, in which case it should be parsed
// as a literal.
func (p *Parser) paramExp() *ParamExp {
	old := p.quote
	p.quote = runeByRune
	// [ParamExp.Short] means we are parsing $exp rather than ${exp}.
	pe := &ParamExp{
		Dollar: p.pos,
		Short:  p.tok == dollar,
	}
	if !pe.Short && p.r == char.LeftParen {
		p.checkLang(pe.Pos(), LangZsh, featureParamFlags)
		pe.Flags = p.zshFlags()
	}
	// Zsh-only prefixes that change how the parameter is expanded.
	// They may appear in any combination, like ${=^name}.
	// Doubling the rune (${==a}, ${~~a}, ${^^a}) forces the option off.
zshPrefixLoop:
	for p.lang.in(LangZsh) {
		var field *OptState
		switch p.r {
		case char.Equals:
			field = &pe.Split
		case char.Tilde:
			field = &pe.GlobSubst
		case char.Caret:
			field = &pe.RcExpand
		default:
			break zshPrefixLoop
		}
		next, after := p.peekTwo()
		state := OptOn
		check := next
		if rune(next) == p.r {
			state = OptOff
			check = after
		}
		if check == utf8.RuneSelf || check == char.RightBrace {
			break zshPrefixLoop
		}
		// For the short form, only treat as a prefix if followed by something
		// that could start a parameter name or another zsh prefix.
		if pe.Short && check != char.Equals && check != char.Tilde && check != char.Caret &&
			!paramNameStartRune(check) {
			break zshPrefixLoop
		}
		if state == OptOff {
			p.rune() // consume the first of the doubled pair
		}
		p.rune()
		*field = state
	}
	if !pe.Short || p.lang.in(LangZsh) {
		// Prefixes, like ${#name} to get the length of a variable.
		// Note that zsh allows the short forms $#name and $+name too,
		// but not $%name nor $!name.
		switch p.r {
		case char.Hash:
			if p.paramNameStart(pe) {
				pe.Length = true
			}
		case char.Percent:
			if !pe.Short && p.paramNameStart(pe) {
				p.checkLang(pe.Pos(), LangMirBSDKorn, featureParamWidth)
				pe.Width = true
			}
		case char.Bang:
			if !pe.Short && p.paramNameStart(pe) {
				p.checkLang(pe.Pos(), langBashLike|langKshLike, featureIndirect)
				pe.Excl = true
			}
		case char.Plus:
			if p.paramNameStart(pe) {
				p.checkLang(pe.Pos(), LangZsh, featureIsSet)
				pe.IsSet = true
			}
		case char.At:
			if p.lang.in(LangKsh93) && !pe.Short && p.paramNameStart(pe) {
				pe.Attributes = true
			}
		}
	}
	if pe = p.paramExpParameter(pe); pe == nil {
		p.quote = old
		return nil // just "$"
	}
	// In short mode, any indexing or suffixes is not allowed, and we don't require '}'.
	// Zsh is an exception: $foo[1] and $foo[1,3] are valid. Note that $1[x] does not qualify.
	if pe.Short {
		if p.lang.in(LangZsh) && p.r == char.LeftBracket && (len(p.val) != 1 || !char.Digit(p.val[0])) {
			p.pos = p.nextPos()
			p.rune()
			pe.Index = p.subscript(pe.Param)
		}
		p.quote = old
		p.next()
		return pe
	}
	// Index expressions like ${foo[1]}. Note that expansion suffixes can be combined,
	// like ${foo[@]//replace/with}.
	if p.r == char.LeftBracket {
		p.checkLang(p.nextPos(), langBashLike|langKshLike|LangZsh, featureArrays)
		// In zsh some of these like ${@[-1]} or ${*[1,3]} work,
		// so we don't do this sort of check at all.
		if !p.lang.in(LangZsh) && pe.Param != nil && !p.validVarName(pe.Param.Value) {
			p.paramTextErr(p.nextPos(), msgSpecialIndex)
		}
		p.pos = p.nextPos()
		p.rune()
		pe.Index = p.subscript(pe.Param)
		switch {
		case p.lang.in(LangZsh):
			for p.r == char.LeftBracket {
				p.pos = p.nextPos()
				p.rune()
				pe.Subscripts = append(pe.Subscripts, p.eitherIndex())
			}
		case !p.lang.in(LangKsh93|langBashLike) && p.r == char.LeftBracket:
			p.checkLang(p.nextPos(), LangZsh, featureSubscripts)
		}
		pe.Elems = p.refElems()
	}
	tokRune := p.r
	p.pos = p.nextPos()
	p.tok = p.paramToken(p.r)
	if p.tok == rightBrace {
		pe.Rbrace = p.pos
		p.quote = old
		p.next()
		return pe
	}
	// Zsh applies ${#name} to the result of any further operator,
	// so ${#name%pat} is the length of ${name%pat}.
	zshLength := pe.Length && p.lang.in(LangZsh)
	if p.tok != _EOF && p.tok != illegalTok && (pe.Length && !zshLength || pe.Width || pe.IsSet || pe.Attributes) && !p.kshCountNames(pe) {
		p.curErr(msgCombinedOperators)
	}
	switch p.tok {
	case slash, dblSlash: // pattern search and replace
		p.checkLang(p.pos, langBashLike|langKshLike|LangZsh, featureReplace)
		pe.Repl = &Replace{All: p.tok == dblSlash}
		p.paramExpReplace(pe.Repl)
	case colon: // slicing
		if p.lang.in(LangZsh) && p.r == char.Slash {
			p.rune()
			pe.Repl = &Replace{Whole: true}
			p.paramExpReplace(pe.Repl)
			break
		}
		if p.lang.in(LangZsh) && (p.r == char.Ampersand || char.Letter(p.r)) {
			pos := p.nextPos()
		loop:
			for p.newLit(p.r); ; p.rune() {
				switch p.r {
				case runeEOF:
					p.tok = _EOF
					p.matchingErr(pe.Dollar, dollBrace, rightBrace)
					break loop
				case char.RightBrace:
					pe.Modifiers = append(pe.Modifiers, p.lit(pos, p.endLit()))
					pe.Rbrace = p.nextPos()
					p.rune()
					break loop
				case char.Colon:
					pe.Modifiers = append(pe.Modifiers, p.lit(pos, p.endLit()))
					p.rune()
					pos = p.nextPos()
					p.newLit(p.r)
				}
			}
			p.quote = old
			p.next()
			return pe
		}
		p.checkLang(p.pos, langBashLike|langKshLike|LangZsh, featureSlicing)
		pe.Slice = &Slice{}
		colonPos := p.pos
		p.quote = paramExpSlice
		if p.next(); p.tok != colon {
			pe.Slice.Offset = p.followArithm(colon, colonPos)
		}
		colonPos = p.pos
		if p.got(colon) {
			pe.Slice.Length = p.followArithm(colon, colonPos)
		}
		// Need to use a different matched style so arithm errors
		// get reported correctly
		p.quote = old
		pe.Rbrace = p.pos
		p.matchedArithm(pe.Dollar, dollBrace, rightBrace)
		return pe
	case caret, dblCaret, comma, dblComma: // upper/lower case
		p.checkLang(p.pos, langBashLike|LangKsh93, featureParamOperator)
		pe.Exp = p.paramExpExp()
	case at, star:
		switch {
		case p.kshCountNames(pe):
			pe.Names = ParNamesOperator(p.tok)
			p.next()
		case p.tok == star && !pe.Excl:
			p.paramTextErr(p.pos, msgParamOperator, p.tok)
		case pe.Excl && p.r == char.RightBrace:
			p.checkLang(pe.Pos(), langBashLike|LangKsh93, featureNamesPrefix, p.tok)
			pe.Names = ParNamesOperator(p.tok)
			p.next()
		case p.tok == at:
			p.checkLang(p.pos, langBashLike|LangMirBSDKorn, featureParamOperator)
			fallthrough
		default:
			pe.Exp = p.paramExpExp()
		}
	case plus, colPlus, minus, colMinus, quest, colQuest, assgn, colAssgn,
		perc, dblPerc, hash, dblHash, colHash, colPipe, colStar,
		colColAssgn, colCaret, colDblCaret:
		pe.Exp = p.paramExpExp()
	case _EOF:
	default:
		if paramNameRune(tokRune) {
			if pe.Param != nil {
				p.paramTextErr(p.pos, msgNoWordAfter, pe.Param.Value)
			} else {
				p.paramTextErr(p.pos, msgNestedParamWord)
			}
		} else {
			p.paramTextErr(p.pos, msgParamOperator, string(tokRune))
		}
	}
	if p.tok != _EOF && p.tok != rightBrace {
		p.tok = p.paramToken(p.r)
	}
	p.quote = old
	pe.Rbrace = p.matched(pe.Dollar, dollBrace, rightBrace)
	return pe
}

// refElems parses the further subscripts and members which may follow the
// first subscript of a variable reference, while lexing rune by rune: [j]
// and .name in a[i][j].name with [LangKsh93], and [j] in a[i][j] with
// [LangBash], which accepts further subscripts when parsing and rejects or
// misreads them only when running.
func (p *Parser) refElems() []RefElem {
	var elems []RefElem
	for p.lang.in(LangKsh93 | langBashLike) {
		switch {
		case p.r == char.LeftBracket:
			p.pos = p.nextPos()
			p.rune()
			elems = append(elems, RefElem{Index: p.eitherIndex()})
		case p.r == char.Dot && p.lang.in(LangKsh93):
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
	index, elems, _ := p.elemReference(name, false)
	return index, elems
}

// elemReference parses a reference like [Parser.reference]. If appendable,
// it also consumes the '+' of a "+=" which follows the reference, as in the
// array element [i]+=x, and reports whether it did.
func (p *Parser) elemReference(name *Lit, appendable bool) (ArithmExpr, []RefElem, bool) {
	if !p.lang.in(LangKsh93 | langBashLike) {
		return p.subscript(name), nil, false
	}
	old := p.quote
	p.quote = runeByRune
	index := p.subscript(name)
	elems := p.refElems()
	p.quote = old
	appended := appendable && p.r == char.Plus && p.peek() == char.Equals
	if appended {
		p.rune()
	}
	p.next()
	return index, elems, appended
}

// kshCountNames reports whether the current token is the "@" or "*" of
// ksh93's ${#prefix@} or ${#prefix*}, which count the variables whose names
// start with prefix.
func (p *Parser) kshCountNames(pe *ParamExp) bool {
	return p.lang.in(LangKsh93) && pe.Length && (p.tok == at || p.tok == star) && p.r == char.RightBrace
}

// paramNameStart reports whether a parameter name can begin after a prefix rune
// such as the '#' in ${#foo}, consuming the prefix rune if so.
// Only the long form allows a quoted nested expansion like ${#"$(foo)"} or EOF;
// in the short form the prefix rune is the parameter itself, as in "$#" or $#"$foo".
func (p *Parser) paramNameStart(pe *ParamExp) bool {
	r := p.peek()
	if paramNameStartRune(r) || (r == char.Dot && !pe.Short && p.lang.in(LangKsh93)) || (!pe.Short && (r == char.DoubleQuote || r == utf8.RuneSelf)) {
		p.rune()
		return true
	}
	return false
}

func (p *Parser) nestedParameterStart(pe *ParamExp) (left token, quotePos Pos) {
	if pe.Short {
		return illegalTok, Pos{}
	}
	if p.r == char.DoubleQuote {
		quotePos = p.nextPos()
		p.rune()
	}
	if p.r != char.Dollar {
		if quotePos.IsValid() {
			return dollar, quotePos
		}
		return illegalTok, Pos{}
	}
	switch p1 := p.peek(); p1 {
	case char.LeftBrace, char.LeftParen:
		p.pos = p.nextPos()
		p.checkLang(p.pos, LangZsh, featureNestedParam)
		if p.err != nil {
			return illegalTok, Pos{}
		}
		p.rune()
		p.rune()
		if p1 == char.LeftBrace {
			left = dollBrace
		} else { // '('
			left = dollParen
		}
	}
	return left, quotePos
}

func (p *Parser) paramExpParameter(pe *ParamExp) *ParamExp {
	// Check for Zsh nested parameter expressions like ${(f)"$(foo)"}.
	if left, quotePos := p.nestedParameterStart(pe); left != illegalTok {
		var wp WordPart
		switch p.tok = left; p.tok {
		case dollBrace: // ${#${nested parameter}}
			p.enterNode()
			wp = p.paramExp()
			p.leaveNode()
		case dollParen: // ${#$(nested command)}
			wp = p.cmdSubst()
		default: // dollar
			p.paramTextErr(pe.Pos(), msgNestedParam)
		}
		if quotePos.IsValid() {
			if p.r != char.DoubleQuote {
				p.tok = p.paramToken(p.r)
				if p.tok == illegalTok {
					p.paramTextErr(pe.Pos(), msgNestedParam)
				} else {
					p.quoteErr(quotePos, dblQuote)
				}
			}
			pe.NestedParam = &DblQuoted{
				Left:  quotePos,
				Right: p.nextPos(),
				Parts: []WordPart{wp},
			}
			p.rune()
		} else {
			pe.NestedParam = wp
		}
		return pe
	}
	// The parameter name itself, like $foo or $?.
	switch p.r {
	case char.Question, char.Minus, char.Hash:
		if pe.Length && p.peek() != char.RightBrace {
			// actually ${#-default} or ${##prefix}, not ${#-} or ${##};
			// fix the ambiguity
			pe.Length = false
			pos := p.nextPos()
			pe.Param = p.lit(posAddCol(pos, -1), TextHash)
			pe.Param.ValueEnd = pos
			break
		}
		fallthrough
	case char.At, char.Asterisk, char.Bang, char.Dollar:
		r, pos := p.r, p.nextPos()
		p.rune()
		pe.Param = p.lit(pos, string(r))
	default:
		// Note that $1a is equivalent to ${1}a, but ${1a} is not.
		// POSIX Shell says the latter is unspecified behavior, so match Bash's behavior.
		pos := p.nextPos()
		if pe.Short && p.lang.in(LangZsh) && char.Digit(p.r) {
			// Zsh reads every digit of a short positional parameter,
			// so $10 is ${10} rather than ${1}0.
			for p.newLit(p.r); char.Digit(p.r); p.rune() {
			}
			p.val = p.endLit()
		} else if pe.Short && singleRuneParam(p.r) {
			p.val = string(p.r)
			p.rune()
		} else {
			// With ksh93, ${a.b} and ${.sh.version} name variables too.
			dots := !pe.Short && p.lang.in(LangKsh93)
			for p.newLit(p.r); p.r != runeEOF; p.rune() {
				if !paramNameRune(p.r) && p.r != escNewl && (!dots || p.r != char.Dot) {
					break
				}
			}
			p.val = p.endLit()
			if !numberLiteral(p.val) && !p.validVarName(p.val) && !p.kshNamePrefix(pe, p.val) {
				if pe.Short {
					return nil // just "$"
				}
				if p.lang.in(LangZsh) && p.val == textNone {
					// Zsh allows omitting the parameter name, e.g. ${:-word}.
					return pe
				}
				p.paramTextErr(pos, msgParamName)
			}
		}
		pe.Param = p.lit(pos, p.val)
	}
	return pe
}

// paramExpReplace parses the pattern and the replacement of a search and
// replace expansion, with [Parser.r] at the rune after the first slash.
func (p *Parser) paramExpReplace(repl *Replace) {
	p.quote = paramExpRepl
	p.next()
	repl.Orig = p.getWord()
	p.quote = paramExpExp
	if p.got(slash) {
		repl.With = p.getWord()
	}
}

func (p *Parser) paramExpExp() *Expansion {
	op := ParExpOperator(p.tok)
	switch op {
	case MatchEmpty, ArrayExclude, ArrayIntersect, AssignAlways, ArrayZip, ArrayZipLongest:
		p.checkLang(p.pos, LangZsh, featureParamArg, op)
	}
	p.quote = paramExpExp
	p.next()
	if op == OtherParamOps {
		if !p.tok.isLit() {
			p.curErr(msgOperatorLiteral)
		}
		switch p.val {
		case paramOpAttributes, paramOpKeyValue, paramOpUpperFirst, paramOpAssign, paramOpExpand, paramOpQuotedKeyValue, paramOpLower, paramOpPrompt, paramOpUpper:
			p.checkLang(p.pos, langBashLike, featureParamOperator)
		case TextHash:
			p.checkLang(p.pos, LangMirBSDKorn, featureParamOperator)
		case paramOpQuote:
		}
	}
	return &Expansion{Op: op, Word: p.getWord()}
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
	if name != nil && p.assocArray(name.Value) && (!p.lang.in(LangZsh) || p.r != char.LeftParen) {
		return p.keyIndex()
	}
	if p.keySubscriptAhead() {
		return p.keyIndex()
	}
	return p.eitherIndex()
}

// keySubscriptAhead reports whether the subscript starting at the current
// rune, after its '[', is text which does not parse as an arithmetic
// expression, so that it can only be a string key.
func (p *Parser) keySubscriptAhead() bool {
	if p.probing || !p.lang.in(langBashLike|langKshLike) || p.r == char.RightBracket || p.r == escNewl || p.r == runeEOF {
		return false
	}
	body, closed := p.textAhead(char.RightBracket)
	if !closed || plainSubscript(body) {
		return false
	}
	return !p.probeParser().parsesSubscriptArithm(body)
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
	return p.assocArrays[name] || p.lang.in(LangZsh) && zshSpecialAssocArrays[name]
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
	if p.lang.in(LangZsh) {
		return p.zshSubscript(lpos)
	}
	old := p.quote
	p.quote = paramExpArithm
	p.next()
	if p.tok == star || p.tok == at {
		p.tok, p.val = _LitWord, p.tok.String()
	}
	expr := p.followArithm(leftBrack, lpos)
	p.quote = old
	p.matchedArithm(lpos, leftBrack, rightBrack)
	return expr
}

// zshSubscript parses a subscript as a word, as zsh treats the text between
// the brackets like a double-quoted string; see [Assign.Index].
func (p *Parser) zshSubscript(lpos Pos) ArithmExpr {
	var flags *FlagsArithm
	var paren *Lit // leading parentheses which are not flags, kept as text
	if p.r == char.LeftParen {
		l := p.zshFlags()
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
	old, oldDepth := p.quote, p.zshSubDepth
	p.quote, p.zshSubDepth = zshSubscript, 0
	p.next()
	w := p.getWord()
	p.quote, p.zshSubDepth = old, oldDepth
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

// zshFlags lexes parenthesized zsh flags like ${(flags)name} or ${a[(flags)b]},
// with [Parser.r] at the opening paren, leaving the rune after ')' as next.
//
// For now, for simplicity, we parse flags as just a literal.
// In the future, parsing as a word is better for cases like `${(ps.$sep.)val}`.
func (p *Parser) zshFlags() *Lit {
	lparen := p.nextPos()
	p.rune()
	p.pos = p.nextPos()
	for p.newLit(p.r); p.r != runeEOF && p.r != char.RightParen; p.rune() {
	}
	p.val = p.endLit()
	if p.r != char.RightParen {
		p.tok = _EOF // we can only get here due to EOF
		p.matchingErr(lparen, leftParen, rightParen)
	}
	flags := p.lit(p.pos, p.val)
	p.rune()
	return flags
}

func (p *Parser) stopToken() bool {
	switch p.tok {
	case _EOF, _Newl, semicolon, and, or, andAnd, orOr, orAnd, andPipe, andBang,
		dblSemicolon, semiAnd, dblSemiAnd, semiOr, rightParen:
		return true
	case bckQuote:
		return p.backquoteEnd()
	case _LitWord:
		// Zsh does not require a semicolon to close a block.
		return p.lang.in(LangZsh) && p.val == TextRightBrace
	}
	return false
}

func (p *Parser) backquoteEnd() bool {
	return p.lastBquoteEsc < p.openBquotes
}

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
	return p.lang.in(LangKsh93) && (pe.Excl || pe.Length) && found &&
		p.validVarName(prefix) && (p.r == char.At || p.r == char.Asterisk) && p.peek() == char.RightBrace
}

// validVarName reports whether val is a valid variable name in the language
// variant. With [LangKsh93], it may be a vname: identifiers separated by
// dots and optionally starting with one, like a.b or .sh.version.
func (p *Parser) validVarName(val string) bool {
	if !p.lang.in(LangKsh93) {
		return ValidName(val)
	}
	rest := strings.TrimPrefix(val, TextDot)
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

// validFuncName reports whether name is a valid function name.
// Bash allows names like `a[i]`, unlike mksh.
func (p *Parser) validFuncName(name string) bool {
	switch {
	case p.lang.in(LangPOSIX):
		return ValidName(name)
	case p.lang.in(langKshLike):
		return !strings.ContainsAny(name, textPatternChars)
	}
	return true
}

func (p *Parser) hasValidIdent() bool {
	if !p.tok.isLit() {
		return false
	}
	if end := p.eqlOffs; end > 0 {
		if p.val[end-1] == char.Plus && p.lang.in(langBashLike|langKshLike|LangZsh) {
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
// a trailing '}' in its value with [LangZsh].
func (p *Parser) assign(needEqual bool) *Assign {
	as := &Assign{}
	if p.eqlOffs > 0 { // foo=bar
		nameEnd := p.eqlOffs
		if p.lang.in(langBashLike|langKshLike|LangZsh) && p.val[p.eqlOffs-1] == char.Plus {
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
			if !p.lang.in(LangZsh) {
				p.curErr(msgNestedArray)
				return nil
			}
			// zsh allows a[i]=(values...).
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
	if p.spaced || p.stopToken() {
		return as
	}
	if as.Value == nil && p.tok == leftParen {
		p.checkLang(p.pos, langBashLike|langKshLike|LangZsh, featureArrays)
		name := as.Name
		if as.Index != nil {
			name = nil // zsh's a[i]=(values...)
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
// [LangKsh93], it may instead hold the list of a compound assignment, like
// `(a=1 b=2)` or `(typeset -i a=1; b=2)`, and its elements may themselves be
// compound or array values, like in `( (a=1) (a=2) )` or `([k]=(a=1))`.
// The subscripts of its elements are string keys if name, the array assigned,
// is associative, as in `declare -A m=([a.b]=1)`.
// It returns nil if the elements are not valid.
func (p *Parser) arrayExpr(name *Lit) *ArrayExpr {
	ae := &ArrayExpr{Lparen: p.pos}
	newQuote := p.quote
	if p.lang.in(langBashLike | LangZsh | LangKsh93) {
		newQuote = arrayElems
	}
	old := p.preNested(newQuote)
	p.next()
	p.got(_Newl)
	if p.lang.in(LangKsh93) && p.kshCompoundStart() {
		p.quote = subCmd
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
			el.Index, el.Elems, el.Append = p.elemReference(name, true)
			switch {
			case p.tok != assgnParen:
				p.follow(left, descKshIndex, assgn)
			case p.lang.in(LangKsh93):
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
		if p.lang.in(LangKsh93) && p.tok == leftParen {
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
		p.got(_Newl)
	}
	ae.Last, p.accComs = p.accComs, nil
	p.postNested(old)
	ae.Rparen = p.matched(ae.Lparen, leftParen, rightParen)
	return ae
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

func (p *Parser) peekRedir() bool {
	switch p.tok {
	case _LitRedir, rdrOut, appOut, rdrIn, rdrInOut, dplIn, dplOut,
		rdrClob, appClob, hdoc, dashHdoc, wordHdoc,
		rdrAll, rdrAllClob, appAll, appAllClob,
		hashHdoc, rdrOutRepl, rdrInOutTr, seekIn, seekInCopy, seekOut:
		return true
	}
	return false
}

func (p *Parser) doRedirect(s *Stmt) {
	var r *Redirect
	if s.Redirs == nil {
		var alloc struct {
			redirs [4]*Redirect
			redir  Redirect
		}
		s.Redirs = alloc.redirs[:0]
		r = &alloc.redir
		s.Redirs = append(s.Redirs, r)
	} else {
		r = &Redirect{}
		s.Redirs = append(s.Redirs, r)
	}
	r.N = p.getLit()
	if r.N != nil && r.N.Value[0] == char.LeftBrace {
		p.checkLang(r.N.Pos(), langBashLike|LangZsh|LangKsh93, featureVarRedirect)
	}
	r.Op, r.OpPos = RedirOperator(p.tok), p.pos
	switch r.Op {
	case RdrAll, AppAll:
		p.checkLang(p.pos, langBashLike|langKshLike|LangZsh, featureRedirect, r.Op)
	case AppClob, RdrAllClob, AppAllClob:
		p.checkLang(p.pos, LangZsh, featureRedirect, r.Op)
	}
	p.next()
	switch r.Op {
	case Hdoc, DashHdoc, HashHdoc:
		old := p.quote
		p.quote, p.forbidNested = hdocWord, true
		r.Word = p.followWordTok(token(r.Op), r.OpPos)
		if r.Word != nil {
			// Only queue heredocs with a word, unlike a broken "<<" alone.
			p.heredocs = append(p.heredocs, r)
		}
		p.quote, p.forbidNested = old, false
		if p.tok == _Newl {
			p.gotLineCom(s)
			p.doHeredocs()
		}
	case WordHdoc:
		p.checkLang(r.OpPos, langBashLike|langKshLike|LangZsh, featureHerestring)
		r.Word = p.followWordTok(token(r.Op), r.OpPos)
	case SeekIn, SeekOut:
		switch {
		case p.tok == dblLeftParen:
			// ksh93's <#((expr)) seeks to the offset that expr evaluates to.
			r.Word = p.wordOne(p.arithmExp(dblLeftParen))
		case r.Op == SeekIn && p.tok == rightParen && p.quote == subCmd:
			// ksh93's $(n<#) expands to the offset of file descriptor n.
		default:
			r.Word = p.followWordTok(token(r.Op), r.OpPos)
		}
	default:
		r.Word = p.followWordTok(token(r.Op), r.OpPos)
	}
}

func (p *Parser) getStmt(readEnd, binCmd, fnBody bool) *Stmt {
	defer func(n int) { p.openNodes = n }(p.openNodes)
	p.enterNode()
	pos, ok := p.gotRsrv(TextBang)
	s := &Stmt{Position: pos}
	if ok {
		s.Negated = true
		if p.stopToken() {
			p.posErr(s.Pos(), msgNegatedAlone, exclMark)
		}
		if _, ok := p.gotRsrv(TextBang); ok {
			p.posErr(s.Pos(), msgNegatedTwice)
		}
	}
	if s = p.gotStmtPipe(s, false); s == nil || p.err != nil {
		return nil
	}
	// instead of using recursion, iterate manually
	for p.tok == andAnd || p.tok == orOr {
		if binCmd {
			// left associativity: in a list of BinaryCmds, the
			// right recursion should only read a single element
			return s
		}
		// Each operator in a chain nests the syntax tree one level deeper.
		p.enterNode()
		b := &BinaryCmd{
			OpPos: p.pos,
			Op:    BinCmdOperator(p.tok),
			X:     s,
		}
		p.next()
		p.got(_Newl)
		b.Y = p.getStmt(false, true, false)
		if b.Y == nil || p.err != nil {
			if p.recoverError() {
				b.Y = &Stmt{Position: recoveredPos}
			} else {
				p.followErr(b.OpPos, b.Op, noQuote(descStmt))
				return nil
			}
		}
		s = &Stmt{Position: s.Position}
		s.Cmd = b
		s.Comments, b.X.Comments = b.X.Comments, nil
	}
	if readEnd {
		switch p.tok {
		case semicolon, and, orAnd, andPipe, andBang:
			s.Background = p.tok == and
			s.Coprocess = p.tok == orAnd
			s.Disown = p.tok == andPipe || p.tok == andBang
			s.Semicolon = p.pos
			p.next()
		}
	}
	if !binCmd && !fnBody {
		p.gotLineCom(s)
	}
	return s
}

// gotLineCom attaches the comment which ended the logical line to s.
func (p *Parser) gotLineCom(s *Stmt) {
	if len(p.accComs) > 0 && p.accComs[0].Hash == p.lineCom {
		s.Comments = append(s.Comments, p.accComs[0])
		p.accComs = p.accComs[1:]
	}
}

// posixReserved reports a word which POSIX says may be reserved with
// unspecified results, as an error is more helpful than parsing it as a
// command name. It is only reserved when it starts a command,
// so not after a redirect.
func (p *Parser) posixReserved(s *Stmt, pos Pos, feature string) {
	if len(s.Redirs) == 0 {
		p.checkLang(pos, langBashLike|LangMirBSDKorn|LangZsh, featurePlain, feature)
	}
}

func (p *Parser) gotStmtPipe(s *Stmt, binCmd bool) *Stmt {
	s.Comments, p.accComs = p.accComs, nil
	for p.peekRedir() {
		p.doRedirect(s)
	}
	redirsStart := len(s.Redirs)
	switch p.tok {
	case _LitWord:
		if p.gotBlock(s) {
			break
		}
		// Set for POSIX words which [Parser.posixReserved] rejects
		// unless they name a func declaration.
		var rsrvFeature string
		switch p.val {
		case TextIf:
			p.ifClause(s)
		case TextWhile, TextUntil:
			p.whileClause(s)
		case TextFor:
			p.forClause(s)
		case TextForeach:
			if p.lang.in(LangZsh) {
				p.forClause(s)
			}
		case TextRepeat:
			if p.lang.in(LangZsh) {
				p.repeatClause(s)
			}
		case TextEnd:
			if p.lang.in(LangZsh) {
				p.curErr(msgEndsForeach, p.val)
			}
		case TextCase:
			p.caseClause(s)
		case TextRightBrace, TextThen, TextElif, TextElse, TextFi, TextDo, TextDone, TextEsac, TextBang:
			// Only reserved as the first word, so not after a redirect,
			// except in zsh.
			if redirsStart > 0 && !p.lang.in(LangZsh) {
				break
			}
			switch p.val {
			case TextRightBrace:
				p.curErr(msgClosesBlock, rightBrace)
			case TextThen, TextElif, TextElse:
				p.curErr(msgOnlyInIf, p.val)
			case TextFi:
				p.curErr(msgEndsIf, p.val)
			case TextDo:
				p.curErr(msgOnlyInLoop, p.val)
			case TextDone:
				p.curErr(msgEndsLoop, p.val)
			case TextEsac:
				p.curErr(msgEndsCase, p.val)
			case TextBang:
				if !s.Negated {
					p.curErr(msgOnlyInStmt, exclMark)
				}
			}
		case TextDoubleLeftBracket, TextDoubleRightBracket:
			if !p.lang.in(langBashLike | langKshLike | LangMirBSDKorn | LangZsh) {
				// Unlike `function` and `select`, not valid func names either.
				p.posixReserved(s, p.pos, featureTest)
			} else if p.val == TextDoubleLeftBracket {
				p.testClause(s)
			} else {
				p.curErr(msgClosesTest, dblRightBrack)
			}
		case TextLet:
			if p.lang.in(langBashLike | langKshLike | LangZsh) {
				p.letClause(s)
			}
		case TextFunction:
			if p.lang.in(langBashLike | langKshLike | LangZsh) {
				p.bashFuncDecl(s)
			} else {
				rsrvFeature = featureFunction
			}
		case TextDeclare, TextLocal, TextExport, TextReadonly, TextTypeset, TextNameref:
			if p.isDeclKeyword() {
				p.declClause(s, nil)
			}
		case TextTime:
			if p.lang.in(langBashLike | langKshLike | LangZsh) {
				p.timeClause(s)
			}
		case TextNamespace:
			if p.lang.in(LangKsh93) {
				p.namespaceClause(s)
			}
		case TextCoproc:
			switch {
			case p.lang.in(langBashLike): // Note that mksh lacks this one.
				p.coprocClause(s)
			case p.lang.in(LangZsh):
				p.zshCoprocClause(s)
			}
		case TextSelect:
			if p.lang.in(langBashLike | langKshLike | LangZsh) {
				p.forClause(s)
			} else {
				rsrvFeature = featureSelect
			}
		case TextBatsTest:
			// Like ShellCheck, a space after @test starts a Bats test
			// block in any language but zsh, even outside .bats files.
			if p.r == char.Space && !p.lang.in(LangZsh) {
				p.testDecl(s)
			}
		}
		if s.Cmd != nil {
			break
		}
		if p.hasValidIdent() {
			p.callExpr(s, nil, true)
			break
		}
		name := p.lit(p.pos, p.val)
		p.next()
		// In zsh, ( after a word is a glob qualifier unless followed
		// immediately by ), which is the func declaration syntax.
		if p.tok == leftParen && (!p.lang.in(LangZsh) || p.r == char.RightParen) {
			p.next()
			p.follow(name.ValuePos, descFuncStart, rightParen)
			if !p.validFuncName(name.Value) {
				p.posErr(name.Pos(), msgFuncName)
			}
			p.funcDecl(s, name.ValuePos, false, true, name)
		} else {
			if rsrvFeature != textNone {
				p.posixReserved(s, name.ValuePos, rsrvFeature)
			}
			w := p.wordOne(name)
			if (p.lang.in(LangZsh) || p.kshPatternGroup()) && !p.spaced {
				w.Parts = append(w.Parts, p.wordParts(nil)...)
			}
			p.callExpr(s, w, false)
		}
	case bckQuote:
		if p.backquoteEnd() {
			break
		}
		fallthrough
	case _Lit, dollBrace, dollDblParen, dollParen, dollar, cmdIn, assgnParen, cmdOut,
		sglQuote, dollSglQuote, dblQuote, dollDblQuote, dollBrack,
		globQuest, globStar, globPlus, globAt, globExcl:
		if p.gotBlock(s) {
			break
		}
		if p.hasValidIdent() {
			p.callExpr(s, nil, true)
			break
		}
		if p.tok.isExtGlob() && p.r == char.RightParen {
			p.emptyGlobStmt(s)
			break
		}
		w := p.wordAnyNumber()
		if p.got(leftParen) {
			p.posErr(w.Pos(), msgFuncName)
		}
		p.callExpr(s, w, false)
	case leftParen:
		if p.r == char.RightParen {
			p.rune()
			fpos := p.pos
			p.next()
			if p.tok == _LitWord && p.val == TextLeftBrace {
				p.checkLang(fpos, LangZsh, featureAnonymousFunc)
			}
			p.funcDecl(s, fpos, false, true)
			break
		}
		p.subshell(s)
	case dblLeftParen:
		p.arithmExpCmd(s)
	}
	if s.Cmd == nil && len(s.Redirs) == 0 {
		// No statement found; leave the comments for the caller.
		p.accComs = append(s.Comments, p.accComs...)
		return nil
	}
	if redirsStart > 0 && s.Cmd != nil {
		if _, ok := s.Cmd.(*CallExpr); !ok {
			p.checkLang(s.Pos(), LangZsh, featureLeadingRedirect)
		}
	}
	for p.peekRedir() {
		p.doRedirect(s)
	}
	// instead of using recursion, iterate manually
	defer func(n int) { p.openNodes = n }(p.openNodes)
	for p.tok == or || p.tok == orAnd {
		if binCmd {
			// left associativity: in a list of BinaryCmds, the
			// right recursion should only read a single element
			return s
		}
		if p.tok == orAnd && p.lang.in(langKshLike) {
			// No need to check for LangPOSIX, as on that language
			// we parse |& as two tokens.
			break
		}
		// Each operator in a chain nests the syntax tree one level deeper.
		p.enterNode()
		b := &BinaryCmd{OpPos: p.pos, Op: BinCmdOperator(p.tok), X: s}
		p.next()
		p.got(_Newl)
		if b.Y = p.gotStmtPipe(&Stmt{Position: p.pos}, true); b.Y == nil || p.err != nil {
			if p.recoverError() {
				b.Y = &Stmt{Position: recoveredPos}
			} else {
				p.followErr(b.OpPos, b.Op, noQuote(descStmt))
				break
			}
		}
		s = &Stmt{Position: s.Position}
		s.Cmd = b
		s.Comments, b.X.Comments = b.X.Comments, nil
		// in "! x | y", the bang applies to the entire pipeline
		s.Negated = b.X.Negated
		b.X.Negated = false
	}
	return s
}

func (p *Parser) subshell(s *Stmt) {
	sub := &Subshell{Lparen: p.pos}
	old := p.preNested(subCmd)
	// Unlike a command substitution, a subshell does not postpone the
	// pending here-documents: their bodies start after its first newline.
	p.buriedHdocs = old.buriedHdocs
	p.next()
	sub.Stmts, sub.Last = p.followStmts(TextLeftParen, sub.Lparen)
	p.postNested(old)
	sub.Rparen = p.matched(sub.Lparen, leftParen, rightParen)
	s.Cmd = sub
}

func (p *Parser) arithmExpCmd(s *Stmt) {
	ar := &ArithmCmd{Left: p.pos}
	old := p.preNested(arithmExprCmd)
	p.next()
	if p.got(hash) {
		p.checkLang(ar.Pos(), LangMirBSDKorn, featureUnsigned)
		ar.Unsigned = true
	}
	ar.X = p.followArithm(dblLeftParen, ar.Left)
	ar.Right = p.arithmEnd(dblLeftParen, ar.Left, old)
	s.Cmd = ar
}

// gotBlock parses a block if the current token in command position opens one,
// as well as a zsh `{ try-list } always { always-list }`.
func (p *Parser) gotBlock(s *Stmt) bool {
	b := p.openBlock()
	if b == nil {
		return false
	}
	if p.tok != _LitWord || p.val != TextAlways {
		s.Cmd = b
		return true
	}
	// "always" must directly follow the closing brace on the same line.
	p.checkLang(p.pos, LangZsh, featureAlways)
	tc := &TryClause{Try: b, AlwaysPos: p.pos}
	p.next()
	for p.got(_Newl) || p.got(semicolon) {
	}
	if tc.Always = p.openBlock(); tc.Always == nil {
		if !p.recoverError() {
			p.followErr(tc.AlwaysPos, TextAlways, TextLeftBrace)
		}
		// Keep the node complete even in a partial tree after an error.
		tc.Always = &Block{Lbrace: recoveredPos, Rbrace: recoveredPos}
	}
	s.Cmd = tc
	return true
}

// openBlock parses a block if the current token in command position opens one,
// returning nil otherwise. Zsh also allows `{}`, and splits a leading `{`
// off any longer word, as in `{foo bar}`.
func (p *Parser) openBlock() *Block {
	lbrace := p.pos
	switch {
	case p.tok == _LitWord && p.val == TextLeftBrace:
		p.next()
		return p.blockBody(lbrace)
	case p.tok == _LitWord && p.val == TextBraces && p.lang.in(LangZsh):
		b := &Block{Lbrace: lbrace, Rbrace: posAddCol(lbrace, 1)}
		b.Last, p.accComs = p.accComs, nil // e.g. `always # c\n{}`
		p.next()
		return b
	case !p.lang.in(LangZsh), p.tok != _LitWord && p.tok != _Lit,
		!strings.HasPrefix(p.val, TextLeftBrace), p.val == TextBraces,
		strings.HasPrefix(p.val, textCommentBrace): // would start a comment
		return nil
	}
	end := zshLbraceEnd(p.val)
	if end == 0 && p.zshBraceDepth > 0 {
		p.zshBraceDepth-- // the lexer counted the leading '{' as open
	}
	rest := p.val[1:]
	if rest == textNone { // followed by a quote or expansion, as in `{$foo}`
		p.next()
		return p.blockBody(lbrace)
	}
	p.pos = posAddCol(p.pos, 1)
	if p.eqlOffs > 0 {
		p.eqlOffs--
	}
	if p.tok == _LitWord && end == len(p.val) {
		// The '}' closing the leading '{' ends the word, and is now unmatched.
		rbrace := posAddCol(p.pos, len(rest)-1)
		if p.zshRbrace.IsValid() {
			// A '}' was already split off the word, as in `{{foo}}`.
			p.zshKeptRbrace = rbrace
		} else if p.r != char.LeftParen && !strings.Contains(rest, TextNewline) {
			rest = rest[:len(rest)-1]
			p.zshRbrace = rbrace
		}
	}
	p.val = rest
	return p.blockBody(lbrace)
}

// zshLbraceEnd returns the offset just past the '}' which closes the '{'
// starting a literal, or zero if there is none.
func zshLbraceEnd(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case char.Backslash:
			i++ // escaped byte follows
		case char.LeftBrace:
			depth++
		case char.RightBrace:
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return 0
}

func (p *Parser) blockBody(lbrace Pos) *Block {
	b := &Block{Lbrace: lbrace}
	b.Stmts, b.Last = p.followStmts(TextLeftBrace, b.Lbrace, TextRightBrace)
	b.Rbrace = p.matchedRsrv(b.Lbrace, leftBrace, rightBrace)
	return b
}

func (p *Parser) ifClause(s *Stmt) {
	rootIf := &IfClause{Position: p.pos}
	p.next()
	p.ifBranch(rootIf, TextIf)
	curIf := rootIf
	defer func(n int) { p.openNodes = n }(p.openNodes)
	for !curIf.Short && p.tok == _LitWord && p.val == TextElif {
		// Each elif nests the syntax tree one level deeper.
		p.enterNode()
		elf := &IfClause{Position: p.pos}
		curIf.Last, p.accComs = p.accComs, nil
		p.next()
		p.ifBranch(elf, TextElif)
		curIf.Else = elf
		curIf = elf
	}
	if !curIf.Short {
		if elsePos, ok := p.gotRsrv(TextElse); ok {
			curIf.Last, p.accComs = p.accComs, nil
			els := &IfClause{Position: elsePos}
			// After a branch in braces, zsh allows "else { list }" without "fi";
			// otherwise, a brace group simply starts the "else" list.
			if curIf.Braces && p.tok == _LitWord && p.val == TextLeftBrace {
				els.Braces = true
				els.Then, els.ThenLast, els.Rbrace = p.bracedBody(rootIf, TextIf)
			} else {
				els.Then, els.ThenLast = p.followStmts(TextElse, els.Position, TextFi)
			}
			curIf.Else = els
			curIf = els
		}
	}
	if curIf.Braces || curIf.Short {
		// zsh's alternate forms do not end with "fi".
		s.Cmd = rootIf
		return
	}
	curIf.Last, p.accComs = p.accComs, nil
	rootIf.FiPos = p.stmtEnd(rootIf, TextIf, TextFi)
	for els := rootIf.Else; els != nil; els = els.Else {
		// All the nested IfClauses share the same FiPos.
		els.FiPos = rootIf.FiPos
	}
	s.Cmd = rootIf
}

// ifBranch parses the condition and body of an "if" or "elif" branch.
func (p *Parser) ifBranch(ic *IfClause, rsrv string) {
	// A zsh condition ends at a statement not followed by a separator,
	// so that the body can follow as in `if a { b }`.
	p.unsepEnds = p.lang.in(LangZsh)
	ic.Cond, ic.CondLast = p.followStmts(rsrv, ic.Position, TextThen)
	p.unsepEnds = false // followStmts may return without parsing a list
	if p.lang.in(LangZsh) {
		switch {
		case p.tok == _LitWord && p.val == TextLeftBrace:
			ic.Braces = true
			ic.ThenPos = p.pos
			ic.Then, ic.ThenLast, ic.Rbrace = p.bracedBody(ic, rsrv)
			return
		case p.shortBodyStart():
			ic.Short = true
			ic.Then = p.shortBody()
			return
		}
	}
	ic.ThenPos = p.followRsrv(ic.Position, rsrv+descCond, TextThen)
	ic.Then, ic.ThenLast = p.followStmts(TextThen, ic.ThenPos, TextFi, TextElif, TextElse)
}

// bracedBody parses the body of a compound command in braces, starting at the
// current "{" token, and returns its statements and the position of "}".
func (p *Parser) bracedBody(n Node, rsrv string) ([]*Stmt, []Comment, Pos) {
	lbrace := p.pos
	p.next()
	stmts, last := p.followStmts(TextLeftBrace, lbrace, TextRightBrace)
	return stmts, last, p.stmtEnd(n, rsrv, TextRightBrace)
}

// shortBodyStart reports whether the current token starts the single sublist
// which forms the body of one of zsh's short forms of complex commands,
// such as `if [[ cond ]] body`.
func (p *Parser) shortBodyStart() bool {
	if p.stopToken() {
		return false
	}
	if p.tok == _LitWord {
		switch p.val {
		case TextThen, TextElif, TextElse, TextFi, TextDo, TextDone, TextEsac, TextLeftBrace, TextRightBrace:
			return false
		}
	}
	return true
}

// shortBody parses the single sublist which forms the body of one of zsh's
// short forms of complex commands. Any separator after it is left to the
// statement holding the complex command.
func (p *Parser) shortBody() []*Stmt {
	s := p.getStmt(false, false, true)
	if s == nil {
		if p.err == nil {
			p.invalidStmtStart()
		}
		return nil
	}
	return []*Stmt{s}
}

// whileClause parses a while or until loop.
func (p *Parser) whileClause(s *Stmt) {
	rsrv := p.val
	wc := &WhileClause{WhilePos: p.pos, Until: rsrv == TextUntil}
	p.next()
	// A zsh loop condition ends at a statement not followed by a separator,
	// so that the body can follow as in `while ((x)) { body }`.
	p.unsepEnds = p.lang.in(LangZsh)
	wc.Cond, wc.CondLast = p.followStmts(rsrv, wc.WhilePos, TextDo)
	p.unsepEnds = false // followStmts may return without parsing a list
	var end string
	wc.DoPos, end, wc.Do, wc.DoLast, wc.DonePos = p.loopBody(s, wc, rsrv)
	wc.Braces, wc.Short = end == TextRightBrace, end == textNone
	s.Cmd = wc
}

// forClause parses a for, foreach, or select loop.
func (p *Parser) forClause(s *Stmt) {
	rsrv := p.val
	fc := &ForClause{ForPos: p.pos, Select: rsrv == TextSelect}
	p.forHeader = rsrv == TextFor
	p.next()
	p.forHeader = false
	fc.Loop = p.loop(rsrv, fc.ForPos)
	var end string
	fc.DoPos, end, fc.Do, fc.DoLast, fc.DonePos = p.loopBody(s, fc, rsrv)
	fc.Braces, fc.Foreach, fc.Short = end == TextRightBrace, end == TextEnd, end == textNone
	s.Cmd = fc
}

func (p *Parser) repeatClause(s *Stmt) {
	rc := &RepeatClause{RepeatPos: p.pos}
	p.next()
	rc.Count = p.followWordTok(TextRepeat, rc.RepeatPos)
	var end string
	rc.DoPos, end, rc.Do, rc.DoLast, rc.DonePos = p.loopBody(s, rc, TextRepeat)
	rc.Braces, rc.Short = end == TextRightBrace, end == textNone
	s.Cmd = rc
}

// loopBody parses the body of the loop n, as `do list done` or `{ list }`.
// With [LangZsh], it can also be `list end` in a foreach loop,
// or a single statement in the short form, for which it returns an empty end.
func (p *Parser) loopBody(s *Stmt, n Node, rsrv string) (doPos Pos, end string, body []*Stmt, last []Comment, donePos Pos) {
	// Comments left over from the header go before the body,
	// including those between zsh's parenthesized words.
	s.Comments, p.accComs = append(s.Comments, p.accComs...), nil
	if p.lang.in(LangZsh) {
		for p.got(semicolon) || p.got(_Newl) {
		}
	}
	start := TextDo
	end = TextDone
	if pos, ok := p.gotRsrv(TextLeftBrace); ok {
		p.checkLang(pos, langBashLike|langKshLike|LangZsh, featureBraceLoop, rsrv)
		doPos = pos
		start, end = TextLeftBrace, TextRightBrace
	} else if pos, ok := p.gotRsrv(TextDo); ok {
		doPos = pos
	} else if !p.lang.in(LangZsh) {
		header := rsrv + descForWords
		if _, ok := n.(*WhileClause); ok {
			header = rsrv + descCond
		}
		doPos = p.followRsrv(n.Pos(), header, TextDo)
	} else if rsrv == TextForeach {
		start, end = TextForeach, TextEnd
	} else {
		end = textNone
	}
	switch {
	case end != textNone:
		body, last = p.followStmts(start, doPos, end)
		donePos = p.stmtEnd(n, rsrv, end)
	case p.tok == _LitWord && slices.Contains(p.stops[:], p.val):
		// The short form, allowed by zsh's SHORT_LOOPS option, which is on by default.
		// Like zsh, allow an empty body, such as before the enclosing list's closing word.
		// Any comments are left for the enclosing list.
	default:
		stmt := p.getStmt(false, false, true)
		switch {
		case stmt != nil:
			// Comments before the body go before the implied `do`, as with the long form.
			s.Comments, stmt.Comments = append(s.Comments, stmt.Comments...), nil
			body = []*Stmt{stmt}
		case p.tok == and || p.tok == andPipe || p.tok == andBang:
			// Unlike `|` or `&&`, zsh does not allow backgrounding an empty body.
			p.invalidStmtStart()
		}
	}
	return doPos, end, body, last, donePos
}

func (p *Parser) loop(ftok string, fpos Pos) Loop {
	if ftok != TextFor {
		return p.wordIter(ftok, fpos)
	}
	switch p.tok {
	case leftParen, dblLeftParen:
		p.checkLang(p.pos, langBashLike|LangZsh|LangKsh93, featureCStyleFor)
	}
	if p.tok == dblLeftParen {
		cl := &CStyleLoop{Lparen: p.pos}
		old := p.preNested(arithmExprCmd)
		p.next()
		cl.Init = p.arithmExpr(false)
		if !p.got(dblSemicolon) {
			p.follow(p.pos, descCStyleExpr, semicolon)
			cl.Cond = p.arithmExpr(false)
			p.follow(p.pos, descCStyleExpr, semicolon)
		}
		cl.Post = p.arithmExpr(false)
		cl.Rparen = p.arithmEnd(dblLeftParen, cl.Lparen, old)
		p.got(semicolon)
		p.got(_Newl)
		return cl
	}
	return p.wordIter(ftok, fpos)
}

func (p *Parser) wordIter(ftok string, fpos Pos) *WordIter {
	wi := &WordIter{}
	if wi.Name = p.getLit(); wi.Name == nil {
		p.followErr(fpos, ftok, noQuote(descLiteral))
	}
	for ftok != TextSelect && p.iterName() {
		// Zsh assigns the words to any number of names in turn, like
		// `for key value in ${(kv)assoc}`, and a name may be a positional
		// parameter, as in `for 1 2 in "${(@0)tmp}"`.
		if wi.Names == nil {
			p.checkLang(fpos, LangZsh, featureMultiNameFor)
			wi.Names = []*Lit{wi.Name}
			wi.Name = nil
		}
		wi.Names = append(wi.Names, p.getLit())
	}
	if p.got(semicolon) {
		p.got(_Newl)
		return wi
	}
	newLine := p.got(_Newl)
	zsh := p.lang.in(LangZsh)
	if pos, ok := p.gotRsrv(TextIn); ok {
		wi.InPos = pos
		for !p.stopToken() {
			p.wordIterItem(wi)
		}
		semi := p.got(semicolon)
		newl := p.got(_Newl)
		if zsh && !semi && !newl && !p.recoverError() {
			// Without the separator, zsh would not know where the words end.
			p.followErr(fpos, ftok+descForInWords, noQuote(descForSeparator))
		}
	} else if zsh && !newLine && p.tok == leftParen && p.r != char.RightParen {
		// Zsh's alternate form, where newlines and semicolons may separate the words.
		wi.Lparen = p.pos
		p.next()
		for p.tok != rightParen && p.tok != _EOF {
			if !p.got(_Newl) && !p.got(semicolon) {
				p.wordIterItem(wi)
			}
		}
		wi.Rparen = p.matched(wi.Lparen, leftParen, rightParen)
	} else {
		do := p.tok == _LitWord && p.val == TextDo
		// With zsh, the body can also follow in braces or in the short form,
		// like `for i\n echo $i` or `for i () echo $i` with an anonymous function.
		zshBody := zsh && (newLine || p.tok == leftParen || (p.tok == _LitWord && p.val == TextLeftBrace))
		if !do && !zshBody {
			want := descForBody
			if zsh {
				want = descZshForBody
			}
			p.followErr(fpos, ftok+descForName, noQuote(want))
		}
	}
	return wi
}

// iterName reports whether the current token is one more name for a for loop
// to assign words to, as opposed to what follows the names. With zsh a name
// need not be a valid variable name, as in `for 1 2 in words`.
func (p *Parser) iterName() bool {
	if p.tok != _LitWord {
		return false
	}
	switch p.val {
	case TextIn, TextLeftBrace, TextRightBrace, TextThen, TextElif, TextElse, TextFi, TextDo, TextDone, TextEsac, TextEnd:
		return false
	}
	if !p.lang.in(LangZsh) && !ValidName(p.val) {
		return false
	}
	return !isKeyword(p.val, p.lang, true)
}

func (p *Parser) wordIterItem(wi *WordIter) {
	if w := p.getWord(); w == nil {
		p.curErr(msgWordList)
	} else {
		wi.Items = append(wi.Items, w)
	}
}

func (p *Parser) caseClause(s *Stmt) {
	cc := &CaseClause{Case: p.pos}
	p.next()
	cc.Word = p.getWord()
	if cc.Word == nil {
		p.followErr(cc.Case, TextCase, noQuote(descWord))
	}
	end := TextEsac
	p.got(_Newl)
	if pos, ok := p.gotRsrv(TextLeftBrace); ok {
		cc.In = pos
		cc.Braces = true
		p.checkLang(cc.Pos(), LangMirBSDKorn|LangZsh, featureCaseBrace)
		end = TextRightBrace
	} else {
		cc.In = p.followRsrv(cc.Case, descCaseWord, TextIn)
	}
	cc.Items = p.caseItems(end)
	cc.Last, p.accComs = p.accComs, nil
	cc.Esac = p.stmtEnd(cc, TextCase, end)
	s.Cmd = cc
}

func (p *Parser) caseItems(stop string) (items []*CaseItem) {
	p.got(_Newl)
	for p.tok != _EOF && (p.tok != _LitWord || p.val != stop) {
		ci := &CaseItem{}
		ci.Comments, p.accComs = p.accComs, nil
		if p.lang.in(LangZsh) {
			ci.Patterns, ci.Lparen = p.zshCasePatterns()
		} else {
			if p.tok == leftParen {
				ci.Lparen = p.pos
				p.next()
			}
			for p.tok != _EOF {
				if w := p.getWord(); w == nil {
					p.curErr(msgPatternWords)
				} else {
					ci.Patterns = append(ci.Patterns, w)
				}
				if p.tok == rightParen {
					break
				}
				if !p.got(or) {
					p.curErr(msgPatternSeparator, or)
				}
			}
		}
		if len(ci.Patterns) == 0 { // reached EOF right after "("
			if !p.recoverError() {
				p.curErr(msgPatternWords)
			}
			ci.Patterns = append(ci.Patterns, p.wordOne(&Lit{ValuePos: recoveredPos}))
		}
		old := p.preNested(switchCase)
		p.next()
		ci.Stmts, ci.Last = p.stmtList(stop)
		p.postNested(old)
		switch p.tok {
		case dblSemicolon, semiAnd, dblSemiAnd, semiOr:
		default:
			ci.Op = Break
			items = append(items, ci)
			return items
		}
		ci.Last = append(ci.Last, p.accComs...)
		p.accComs = nil
		ci.OpPos = p.pos
		ci.Op = CaseOperator(p.tok)
		p.next()
		p.got(_Newl)

		// Split the comments:
		//
		// case x in
		// a)
		//   foo
		//   ;;
		//   # comment for a
		// # comment for b
		// b)
		//   [...]
		split := p.alignedComsStart()
		ci.Comments = append(ci.Comments, p.accComs[:split]...)
		p.accComs = p.accComs[split:]

		items = append(items, ci)
	}
	return items
}

// zshCasePatterns parses the patterns of a case item with [LangZsh], up to the
// ")" which ends them, left as the current token. A leading "(" either opens
// the list of patterns, as in `(a|b) cmd`, or starts a parenthesized group
// which is part of the first pattern, as in `(a|b)*) cmd`; zsh tells them
// apart by what follows the matching ")". The position of the opening "("
// is valid only when the parentheses surround the list of patterns.
func (p *Parser) zshCasePatterns() (pats []*Word, listLparen Pos) {
	switch p.tok {
	case leftParen, dblLeftParen:
		lparen := p.pos
		group, bars, rparen := p.zshPatternGroup(lparen, p.tok == dblLeftParen)
		if p.err != nil {
			return nil, Pos{}
		}
		switch p.r {
		case char.Space, char.Tab, char.CarriageReturn, char.Newline, escNewl, char.Semicolon, char.Ampersand, runeEOF:
			if slices.Contains(group, nil) {
				p.posErr(lparen, msgPatternWords)
			}
			return group, lparen // the optional "(" before the patterns
		}
		pats = append(pats, p.zshGroupWord(lparen, group, bars, rparen))
	default:
		pats = append(pats, p.zshCasePattern())
	}
	for p.tok == or {
		p.next()
		pats = append(pats, p.zshCasePattern())
	}
	if p.tok != rightParen {
		p.curErr(msgPatternSeparator, or)
	}
	return pats, Pos{}
}

// zshCasePattern parses a single zsh case pattern, which may start with a
// parenthesized group of patterns.
func (p *Parser) zshCasePattern() *Word {
	switch p.tok {
	case leftParen, dblLeftParen:
		lparen := p.pos
		group, bars, rparen := p.zshPatternGroup(lparen, p.tok == dblLeftParen)
		return p.zshGroupWord(lparen, group, bars, rparen)
	}
	w := p.getWord()
	if w == nil {
		p.curErr(msgPatternWords)
	}
	return w
}

// zshPatternGroup parses the patterns of a parenthesized group, separated by
// "|", after its "(" at lparen, and returns them with the positions of the
// "|" and of the closing ")", which is left as the current token. If nested
// is set, the "(" was lexed as part of "((", so the first pattern starts with
// another group, as in `((a|b)|c)`.
func (p *Parser) zshPatternGroup(lparen Pos, nested bool) (pats []*Word, bars []Pos, rparen Pos) {
	// A '#' directly after '(' is part of the pattern, like in `(#i)foo`.
	defer func(old bool) { p.wordCont = old }(p.wordCont)
	p.wordCont = true
	if nested {
		inner := posAddCol(lparen, 1)
		group, innerBars, innerRparen := p.zshPatternGroup(inner, false)
		pats = append(pats, p.zshGroupWord(inner, group, innerBars, innerRparen))
	} else {
		p.next()
		pats = append(pats, p.zshGroupAlternative())
	}
	for p.err == nil && p.tok == or {
		bars = append(bars, p.pos)
		p.next()
		pats = append(pats, p.zshGroupAlternative())
	}
	rparen = p.pos
	if p.err == nil && p.tok != rightParen {
		p.matchingErr(lparen, leftParen, rightParen)
	}
	return pats, bars, rparen
}

// zshGroupAlternative parses one of the patterns separated by "|" in a
// parenthesized group, which zsh allows to be empty, as in `(|l)server` or
// `(un|)install`; an empty one is returned as nil.
func (p *Parser) zshGroupAlternative() *Word {
	if p.tok == or || p.tok == rightParen {
		return nil
	}
	return p.zshCasePattern()
}

// zshGroupWord builds the word for a pattern starting with a parenthesized
// group, consuming the closing ")" and whatever continues the word after it.
func (p *Parser) zshGroupWord(lparen Pos, group []*Word, bars []Pos, rparen Pos) *Word {
	if p.err != nil {
		return nil
	}
	// A '#' directly after the closing ')' continues the word,
	// like in `(a)#b)`, rather than starting a comment.
	defer func(old bool) { p.wordCont = old }(p.wordCont)
	p.wordCont = true
	punct := func(pos Pos, val string) *Lit {
		return &Lit{ValuePos: pos, ValueEnd: posAddCol(pos, len(val)), Value: val}
	}
	parts := []WordPart{punct(lparen, TextLeftParen)}
	for i, w := range group {
		if i > 0 {
			parts = append(parts, punct(bars[i-1], TextVerticalBar))
		}
		if w != nil {
			parts = append(parts, w.Parts...)
		}
	}
	parts = append(parts, punct(rparen, TextRightParen))
	p.next()
	if !p.spaced {
		parts = p.wordParts(parts)
	}
	return &Word{Parts: parts}
}

func (p *Parser) testClause(s *Stmt) {
	tc := &TestClause{Left: p.pos}
	old := p.preNested(testExpr)
	p.next()
	if tc.X = p.testExprOr(); tc.X == nil {
		p.followErrExp(tc.Left, dblLeftBrack)
	}
	// Like the comments in a for clause's header,
	// the comments inside the test belong to its statement.
	s.Comments = append(s.Comments, p.accComs...)
	p.accComs = nil
	tc.Right = p.matchedRsrv(tc.Left, dblLeftBrack, dblRightBrack)
	p.postNested(old)
	s.Cmd = tc
}

// testExprOr parses a test expression, in which || binds less tightly than
// &&, like bash, mksh, ksh93 and zsh evaluate it: a && b || c is
// (a && b) || c, and a || b && c is a || (b && c).
func (p *Parser) testExprOr() TestExpr {
	return p.testExprList(orOr, p.testExprAnd)
}

func (p *Parser) testExprAnd() TestExpr {
	return p.testExprList(andAnd, p.testExprBinary)
}

// testExprList parses one or more operands joined by op, grouping them from
// the right, like a || (b || c).
func (p *Parser) testExprList(op token, operand func() TestExpr) TestExpr {
	p.got(_Newl)
	left := operand()
	if left == nil {
		return left
	}
	p.got(_Newl)
	if p.tok != op {
		return left
	}
	b := &BinaryTest{
		OpPos: p.pos,
		Op:    BinTestOperator(op),
		X:     left,
	}
	p.next()
	p.enterNode()
	b.Y = p.testExprList(op, operand)
	p.leaveNode()
	if b.Y == nil {
		p.followErrExp(b.OpPos, b.Op)
	}
	return b
}

// testExprBinary parses one or more comparisons joined by their operators,
// without the && or || around them, so that the shell's precedence applies.
func (p *Parser) testExprBinary() TestExpr {
	p.got(_Newl)
	left := p.testExprUnary()
	if left == nil {
		return left
	}
	for {
		p.got(_Newl)
		switch p.tok {
		case andAnd, orOr, _EOF, rightParen:
			return left
		case _LitWord:
			if p.val == TextDoubleRightBracket {
				return left
			}
			if lw, ok := left.(*Word); ok && binaryTestOps[p.val] == 0 && p.zshModuleTestName(p.val) {
				left = p.zshInfixModuleTest(lw)
				continue
			}
			if p.tok = token(binaryTestOps[p.val]); p.tok == illegalTok {
				p.curErr(msgTestOperator, p.val)
			}
		case rdrIn, rdrOut:
		case _Lit:
			p.curErr(msgTestOperatorLiteral)
		default:
			p.curErr(msgTestOperator, p.tok)
		}
		b := &BinaryTest{
			OpPos: p.pos,
			Op:    BinTestOperator(p.tok),
			X:     left,
		}
		if b.Op == TsReMatch {
			p.checkLang(p.pos, langBashLike|LangZsh|LangKsh93, featureRegexTest)
			p.rxOpenParens = 0
			// TODO(mvdan): Using nested states within a regex will break in
			// all sorts of ways. The better fix is likely to use a stop
			// token, like we do with heredocs.
			p.quote = testExprRegexp
		}
		if _, ok := b.X.(*Word); !ok {
			p.posErr(b.OpPos, msgComplexTest,
				AndTest, OrTest, dblRightBrack)
		}
		p.next()
		b.Y = p.followWordTok(token(b.Op), b.OpPos)
		left = b
	}
}

func (p *Parser) testExprUnary() TestExpr {
	switch p.tok {
	case _EOF, rightParen:
		return nil
	case _LitWord:
		op := token(unaryTestOps[p.val])
		switch op {
		case illegalTok:
		case tsRefVar: // not available in mksh nor zsh
			if p.lang.in(langBashLike | LangKsh93) {
				p.tok = op
			}
		case tsModif: // not available in mksh
			if p.lang.in(langBashLike | LangZsh | LangKsh93) {
				p.tok = op
			}
		default:
			p.tok = op
		}
	}
	switch p.tok {
	case exclMark:
		u := &UnaryTest{OpPos: p.pos, Op: TsNot}
		p.next()
		p.enterNode()
		u.X = p.testExprBinary()
		p.leaveNode()
		if u.X == nil {
			p.followErrExp(u.OpPos, u.Op)
		}
		return u
	case tsExists, tsRegFile, tsDirect, tsCharSp, tsBlckSp, tsNmPipe,
		tsSocket, tsSmbLink, tsSticky, tsGIDSet, tsUIDSet, tsGrpOwn,
		tsUsrOwn, tsModif, tsRead, tsWrite, tsExec, tsNoEmpty,
		tsFdTerm, tsEmpStr, tsNempStr, tsOptSet, tsVarSet, tsRefVar:
		u := &UnaryTest{OpPos: p.pos, Op: UnTestOperator(p.tok)}
		p.next()
		u.X = p.followWordTok(token(u.Op), u.OpPos)
		return u
	case leftParen:
		pe := &ParenTest{Lparen: p.pos}
		p.next()
		if pe.X = p.testExprOr(); pe.X == nil {
			p.followErrExp(pe.Lparen, leftParen)
		}
		pe.Rparen = p.matched(pe.Lparen, leftParen, rightParen)
		return pe
	case _LitWord:
		if p.val == TextDoubleRightBracket {
			return nil
		}
		fallthrough
	default:
		if w := p.getWord(); w != nil {
			if mt := p.zshPrefixModuleTest(w); mt != nil {
				return mt
			}
			return w
		}
		// otherwise we'd return a typed nil above
		return nil
	}
}

// zshModuleTestName reports whether name, read where a test operator could
// be, names a zsh condition provided by a module: zsh accepts any word
// starting with '-' there and looks the condition up when the test runs.
func (p *Parser) zshModuleTestName(name string) bool {
	return p.lang.in(LangZsh) && len(name) > 1 && name[0] == char.Minus
}

// zshPrefixModuleTest parses the arguments of a prefix zsh condition provided
// by a module, like [[ -prefix -c ]] or [[ -between 1 a b ]], after its name
// w. It returns nil if w is not such a name, or if what follows is a binary
// operator, in which case w is its left operand.
func (p *Parser) zshPrefixModuleTest(w *Word) *ModuleTest {
	if len(w.Parts) != 1 {
		return nil
	}
	name, ok := w.Parts[0].(*Lit)
	if !ok || !p.zshModuleTestName(name.Value) || unaryTestOps[name.Value] != 0 {
		return nil
	}
	if p.tok == _LitWord && binaryTestOps[p.val] != 0 {
		return nil
	}
	mt := &ModuleTest{Name: name}
	for !p.testOperandsEnd() {
		arg := p.getWord()
		if arg == nil {
			break
		}
		mt.Args = append(mt.Args, arg)
	}
	if len(mt.Args) == 0 {
		return nil
	}
	return mt
}

// zshInfixModuleTest parses an infix zsh condition provided by a module, like
// [[ $s -pcre-match pat ]], whose name is the current token, after its left
// operand.
func (p *Parser) zshInfixModuleTest(left *Word) *ModuleTest {
	mt := &ModuleTest{Left: left, Name: p.lit(p.pos, p.val)}
	p.next()
	if arg := p.getWord(); arg != nil {
		mt.Args = []*Word{arg}
	} else {
		p.followErr(mt.Name.Pos(), mt.Name.Value, noQuote(descWord))
	}
	return mt
}

// testOperandsEnd reports whether the current token ends the operands of a
// test expression.
func (p *Parser) testOperandsEnd() bool {
	switch p.tok {
	case _EOF, _Newl, andAnd, orOr, rightParen:
		return true
	case _LitWord:
		return p.val == TextDoubleRightBracket
	}
	return false
}

func (p *Parser) isDeclKeyword() bool {
	switch p.val {
	case TextDeclare:
		return p.lang.in(langBashLike | LangZsh) // Note that mksh lacks this one.
	case TextLocal: // ksh93 lacks this one.
		return p.lang.in(langBashLike | LangMirBSDKorn | LangZsh)
	case TextExport, TextReadonly, TextTypeset, TextNameref:
		return p.lang.in(langBashLike | langKshLike | LangZsh)
	}
	return false
}

func (p *Parser) declClause(s *Stmt, assigns []*Assign) {
	ds := &DeclClause{Variant: p.lit(p.pos, p.val), Assigns: assigns}
	p.nakedIndex = true
	p.next()
	p.declArgs(ds)
	p.recordKshTypes(ds)
	p.nakedIndex = false
	s.Cmd = ds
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

func (p *Parser) timeClause(s *Stmt) {
	tc := &TimeClause{Time: p.pos}
	p.next()
	if _, ok := p.gotRsrv(TextPosixFormat); ok {
		tc.PosixFormat = true
	}
	p.enterNode()
	tc.Stmt = p.gotStmtPipe(&Stmt{Position: p.pos}, false)
	p.leaveNode()
	s.Cmd = tc
}

func (p *Parser) coprocClause(s *Stmt) {
	cc := &CoprocClause{Coproc: p.pos}
	p.enterNode()
	defer p.leaveNode()
	if p.next(); isBashCompoundCommand(p.tok, p.val) {
		// has no name
		cc.Stmt = p.gotStmtPipe(&Stmt{Position: p.pos}, false)
		s.Cmd = cc
		return
	}
	cc.Name = p.getWord()
	cc.Stmt = p.gotStmtPipe(&Stmt{Position: p.pos}, false)
	if cc.Stmt == nil {
		if cc.Name == nil {
			p.posErr(cc.Coproc, msgCoprocCommand)
			return
		}
		// name was in fact the stmt
		cc.Stmt = &Stmt{Position: cc.Name.Pos()}
		cc.Stmt.Cmd = p.call(cc.Name)
		cc.Name = nil
	} else if cc.Name != nil {
		if call, ok := cc.Stmt.Cmd.(*CallExpr); ok {
			// name was in fact the start of a call
			call.Args = append([]*Word{cc.Name}, call.Args...)
			cc.Name = nil
		}
	}
	s.Cmd = cc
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

func (p *Parser) bashFuncDecl(s *Stmt) {
	fpos := p.pos
	p.next()
	names := make([]*Lit, 0, 1)
	var params []*Lit
	for p.tok == _LitWord && p.val != TextLeftBrace {
		if !p.validFuncName(p.val) {
			p.curErr(msgFuncName)
			return
		}
		names = append(names, p.lit(p.pos, p.val))
		p.next()
	}
	hasParens := p.got(leftParen)
	switch len(names) {
	case 0:
		if hasParens || (p.tok == _LitWord && p.val == TextLeftBrace) {
			p.checkLang(fpos, LangZsh, featureAnonymousFunc)
		} else if !p.lang.in(LangZsh) {
			p.followErr(fpos, TextFunction, noQuote(descName))
		}
		names = nil // avoid non-nil zero-length slices
	case 1:
		// allowed in all variants
	default:
		if p.lang.in(LangKsh93) && strings.HasPrefix(names[0].Value, textMathPrefix) {
			// The other words name the arguments of an arithmetic function.
			params = names[1:]
			names = names[:1]
			break
		}
		p.checkLang(fpos, LangZsh, featureMultiNameFunc)
	}
	if hasParens {
		p.follow(fpos, TextFunction+textSpace+descFuncStart, rightParen)
	}
	p.funcDecl(s, fpos, true, hasParens, names...).Params = params
}

func (p *Parser) testDecl(s *Stmt) {
	td := &TestDecl{Position: p.pos}
	p.next()
	for !p.testBodyStart() {
		w := p.getWord()
		if w == nil {
			break
		}
		td.Description = append(td.Description, w)
	}
	if len(td.Description) == 0 {
		p.followErr(td.Position, TextBatsTest, noQuote(descDescription))
	}
	if !p.testBodyStart() {
		p.followErr(td.Position, descTest, TextLeftBrace)
	} else {
		td.Body = p.getStmt(false, false, true)
	}
	s.Cmd = td
}

// testBodyStart reports whether the current token opens the body of a Bats
// test. Like Bats, which matches the line against a regular expression, the
// body starts at the last { after a blank on the line, so any { before it
// belongs to the description, as in @test a { b {.
func (p *Parser) testBodyStart() bool {
	if p.tok != _LitWord || p.val != TextLeftBrace {
		return false
	}
	prev := p.r
	if prev == char.Newline || prev == runeEOF {
		return true
	}
	for i := 0; ; i++ {
		b := p.byteAhead(i)
		if b < 0 || b == char.Newline {
			return true
		}
		if b == char.LeftBrace && (prev == char.Space || prev == char.Tab) {
			return false
		}
		prev = rune(b)
	}
}

func (p *Parser) unexpectedInCallExpr(ce *CallExpr) {
	// Note that we'll only keep the first error that happens.
	if len(ce.Args) > 0 {
		if cmd := ce.Args[0].Lit(); isBashCompoundCommand(_LitWord, cmd) {
			p.checkLang(p.pos, langBashLike, featureBuiltin, cmd)
		}
	}
	p.curErr(msgCommandWords, p.tok)
	if p.err != nil && p.tok != _EOF {
		// The error was recorded, and a recovered parse carries on, so that
		// skipping the token keeps the caller's loop moving towards EOF.
		p.next()
	}
}

func (p *Parser) callExpr(s *Stmt, w *Word, assign bool) {
	ce := p.call(w)
	if w == nil {
		ce.Args = ce.Args[:0]
	}
	if assign {
		ce.Assigns = append(ce.Assigns, p.getAssign(true))
	}
loop:
	for {
		switch p.tok {
		case _EOF, _Newl, semicolon, and, or, andAnd, orOr, orAnd, andPipe, andBang,
			dblSemicolon, semiAnd, dblSemiAnd, semiOr:
			break loop
		case _LitWord:
			if p.kshTypeDecl(s, ce) {
				return
			}
			if len(ce.Args) == 0 && p.hasValidIdent() {
				ce.Assigns = append(ce.Assigns, p.getAssign(true))
				break
			}
			if len(ce.Args) == 0 && p.isDeclKeyword() {
				p.checkInlineAssigns(ce.Assigns)
				p.declClause(s, ce.Assigns)
				return
			}
			if p.stopToken() || p.funsubEnd() {
				break loop
			}
			w := p.wordOne(p.lit(p.pos, p.val))
			p.next()
			if (p.lang.in(LangZsh) || p.kshPatternGroup()) && !p.spaced {
				w.Parts = append(w.Parts, p.wordParts(nil)...)
			}
			ce.Args = append(ce.Args, w)
		case _Lit:
			if len(ce.Args) == 0 && p.hasValidIdent() {
				ce.Assigns = append(ce.Assigns, p.getAssign(true))
				break
			}
			ce.Args = append(ce.Args, p.wordAnyNumber())
		case bckQuote:
			if p.backquoteEnd() {
				break loop
			}
			fallthrough
		case dollBrace, dollDblParen, dollParen, dollar, cmdIn, assgnParen, cmdOut,
			sglQuote, dollSglQuote, dblQuote, dollDblQuote, dollBrack,
			globQuest, globStar, globPlus, globAt, globExcl:
			ce.Args = append(ce.Args, p.wordAnyNumber())
		case dblLeftParen:
			if p.lang.in(LangZsh) {
				ce.Args = append(ce.Args, p.wordAnyNumber())
				break
			}
			p.curErr(msgOpensArithm, p.tok)
		case leftParen:
			if p.lang.in(LangZsh) && p.r != char.RightParen {
				ce.Args = append(ce.Args, p.wordAnyNumber())
				break
			}
			if p.lang.in(LangZsh) && len(ce.Assigns) == 0 {
				// Zsh defines many functions at once with `foo bar () { ... }`.
				if names, ok := funcNames(ce.Args); ok {
					p.next()
					p.follow(names[0].ValuePos, descFuncStart, rightParen)
					p.funcDecl(s, names[0].ValuePos, false, true, names...)
					return
				}
			}
			p.unexpectedInCallExpr(ce)
		case rightParen:
			if p.quote == subCmd {
				break loop
			}
			p.unexpectedInCallExpr(ce)
		default:
			if p.peekRedir() {
				p.doRedirect(s)
				continue
			}
			p.unexpectedInCallExpr(ce)
		}
	}
	if len(ce.Args) == 0 {
		ce.Args = nil
	} else if !p.lang.in(LangZsh) {
		// Zsh allows arrays and elements in assignments before a command,
		// like `a=(1 2) cmd`, which apply for the command's duration.
		p.checkInlineAssigns(ce.Assigns)
	}
	s.Cmd = ce
}

// funsubEnd reports whether the current word is a `}` which closes a
// `${ stmts;}` even as an argument, as in `${ echo foo }`, like in mksh and
// ksh93; bash needs a separator before it.
func (p *Parser) funsubEnd() bool {
	return p.quote == subCmdBraces && p.lang.in(langKshLike) && p.val == TextRightBrace
}

func (p *Parser) checkInlineAssigns(assigns []*Assign) {
	for _, asgn := range assigns {
		if asgn.Index != nil || asgn.Array != nil {
			p.posErr(asgn.Pos(), msgInlineArray)
		}
	}
}

func (p *Parser) funcDecl(s *Stmt, pos Pos, long, withParens bool, names ...*Lit) *FuncDecl {
	fd := &FuncDecl{
		Position: pos,
		RsrvWord: long,
		Parens:   withParens,
	}
	if len(names) == 1 {
		fd.Name = names[0]
	} else {
		fd.Names = names
	}
	if p.lang.in(LangZsh) {
		// Zsh allows a separator before the body, as in `function f; cmd`.
		p.got(semicolon)
	}
	p.got(_Newl)
	// TODO: reject any body which isn't a compound command, like a quoted word
	if fd.Body = p.getStmt(false, false, true); fd.Body == nil {
		p.followErr(fd.Pos(), descFunc, noQuote(descStmt))
	} else if tc, ok := fd.Body.Cmd.(*TryClause); ok {
		// Zsh only allows `always` after a block which is a statement by itself.
		p.posErr(tc.AlwaysPos, msgAlwaysAfterFunc)
	}
	if len(names) == 0 && p.lang.in(LangZsh) {
		p.anonFuncArgs(s, fd)
	}
	s.Cmd = fd
	return fd
}

// anonFuncArgs parses the words following a zsh anonymous function body,
// which are its arguments. Redirects may be mixed with them.
func (p *Parser) anonFuncArgs(s *Stmt, fd *FuncDecl) {
	for !p.stopToken() {
		switch {
		case p.peekRedir():
			p.doRedirect(s)
			continue
		case p.tok == leftParen && p.r == char.RightParen:
			return
		}
		w := p.getWord()
		if w == nil {
			return
		}
		fd.Args = append(fd.Args, w)
	}
}

// kshPatternGroup reports whether the current "(" token, right after a literal
// word part, starts one of the ksh93 pattern groups whose prefix is not one
// of the extended globs, like {2}(ab), {1,3}(ab), ~(E)re, %(pairs) or *-(x).
func (p *Parser) kshPatternGroup() bool {
	if !p.lang.in(LangKsh93) || p.tok != leftParen || p.spaced || p.val == textNone {
		return false
	}
	switch p.val[len(p.val)-1] {
	case char.RightBrace, char.Tilde, char.Percent, char.Minus:
		return true
	}
	return false
}

// groupLit lexes a zsh glob qualifier, a zsh or ksh93 parenthesized group, or
// a ksh93 pattern group as a literal, like (N), (a|(b|c)) or the (E) in
// ~(E)re, after its opening parentheses, of which there are
// depth. Nested groups and quoted strings, which glob qualifiers like
// (e:'...':) use, may contain closing parentheses.
func (p *Parser) groupLit(depth int) *Lit {
	pos := p.pos
	opening := strings.Repeat(TextLeftParen, depth)
	p.pos = p.nextPos()
	var quote rune
loop:
	for p.newLit(p.r); p.r != runeEOF; p.rune() {
		switch {
		case quote == char.SingleQuote:
			if p.r == char.SingleQuote {
				quote = 0
			}
		case p.r == char.Backslash:
			p.rune()
		case quote == char.DoubleQuote:
			if p.r == char.DoubleQuote {
				quote = 0
			}
		case p.r == char.SingleQuote, p.r == char.DoubleQuote:
			quote = p.r
		case p.r == char.LeftParen:
			depth++
		case p.r == char.RightParen:
			if depth--; depth == 0 {
				break loop
			}
		}
	}
	if p.r != char.RightParen {
		p.tok = _EOF // we can only get here due to EOF
		p.matchingErr(pos, leftParen, rightParen)
	}
	p.rune()
	p.val = p.endLit()
	l := p.lit(pos, opening+p.val)
	p.next()
	return l
}

// arithmExp parses an arithmetic expansion starting at the current left
// token: "$((", "$[", or "((" for the bare ((expr)) of ksh93's seek
// redirections.
func (p *Parser) arithmExp(left token) *ArithmExp {
	ar := &ArithmExp{Left: p.pos, Bracket: left == dollBrack, Bare: left == dblLeftParen}
	old := p.preNested(arithmExpr)
	p.next()
	if !p.lang.in(LangZsh) && p.got(hash) {
		p.checkLang(ar.Pos(), LangMirBSDKorn, featureUnsigned)
		ar.Unsigned = true
	}
	ar.X = p.followArithm(left, ar.Left)
	if ar.Bracket {
		if p.tok != rightBrack {
			if p.recoverCloser(rightBrack.String()) {
				ar.Right = recoveredPos
				return ar
			}
			p.arithmMatchingErr(ar.Left, dollBrack, rightBrack)
		}
		p.postNested(old)
		ar.Right = p.pos
		p.next()
	} else {
		ar.Right = p.arithmEnd(left, ar.Left, old)
	}
	return ar
}

// zshCoprocClause parses a zsh coproc clause, which unlike bash's takes no
// name: the rest of the pipeline is the coprocess.
func (p *Parser) zshCoprocClause(s *Stmt) {
	cc := &CoprocClause{Coproc: p.pos}
	p.enterNode()
	defer p.leaveNode()
	p.next()
	if cc.Stmt = p.gotStmtPipe(&Stmt{Position: p.pos}, false); cc.Stmt == nil {
		p.posErr(cc.Coproc, msgCoprocCommand)
	}
	s.Cmd = cc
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

// kshTypeDecl turns a call with [LangKsh93] into a declaration clause when
// it is named after a type defined earlier with enum or typeset -T, or when
// one of its arguments, the current token, is an assignment of a compound or
// array value. Such a command is a declaration command created by enum or
// typeset -T, as in `Pt_t p=(x=1 y=2)`, which ksh93 parses as one once its
// type is defined, even if the type is defined in another file. It reports
// whether it did so.
func (p *Parser) kshTypeDecl(s *Stmt, ce *CallExpr) bool {
	if !p.lang.in(LangKsh93) || len(ce.Assigns) > 0 || len(ce.Args) == 0 {
		return false
	}
	names, ok := funcNames(ce.Args[:1])
	if !ok {
		return false
	}
	if !p.kshTypes[names[0].Value] && (p.r != char.LeftParen || p.eqlOffs != len(p.val)-1 || !p.hasValidIdent()) {
		return false
	}
	ds := &DeclClause{Variant: names[0]}
	for _, w := range ce.Args[1:] {
		if lits, ok := funcNames([]*Word{w}); ok && p.validVarName(lits[0].Value) {
			ds.Args = append(ds.Args, &Assign{Naked: true, Name: lits[0]})
		} else {
			ds.Args = append(ds.Args, &Assign{Naked: true, Value: w})
		}
	}
	p.declArgs(ds)
	p.recordKshTypes(ds)
	s.Cmd = ds
	return true
}

// recordKshTypes remembers the types which a declaration clause defines with
// [LangKsh93], like Pt_t in `typeset -T Pt_t=(x=0)` or Color_t in
// `enum Color_t=(red green)`, so that later commands named after them are
// parsed as declarations.
func (p *Parser) recordKshTypes(ds *DeclClause) {
	if !p.lang.in(LangKsh93) {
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
			ds.Args = append(ds.Args, p.getAssign(false))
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
		} else {
			p.followErr(p.pos, ds.Variant.Value, noQuote(descAssignments))
		}
	}
}

// closerErr is [Parser.posErr] for a construct which is missing its closer.
func (p *Parser) closerErr(pos Pos, closer string, format string, args ...any) {
	err := ParseError{
		Filename:   p.f.Name,
		Pos:        pos,
		Text:       fmt.Sprintf(format, args...),
		Incomplete: p.tok == _EOF && p.incomplete(),
	}
	if closer != textNone {
		err.Closer = strings.Join(p.eofClosers, textNone) + closer
	}
	p.errPass(err)
}

// recoverCloser is like [Parser.recoverError], for a missing closer, given
// as the text which would close the construct. When the input has ended,
// the text is noted too, so that an error about a construct around this
// one can tell what would close both; see [ParseError.Closer].
func (p *Parser) recoverCloser(closer string) bool {
	if !p.recoverError() {
		return false
	}
	if p.tok == _EOF {
		p.eofClosers = append(p.eofClosers, closer)
	}
	return true
}

// braceGroup parses a list of statements in braces, starting at the current
// "{" token.
func (p *Parser) braceGroup() *Block {
	b := &Block{Lbrace: p.pos}
	p.next()
	b.Stmts, b.Last = p.followStmts(TextLeftBrace, b.Lbrace, TextRightBrace)
	if pos, ok := p.gotRsrv(TextRightBrace); ok {
		b.Rbrace = pos
	} else if p.recoverCloser(wordCloser(rightBrace.String())) {
		b.Rbrace = recoveredPos
	} else {
		p.matchingErr(b.Lbrace, leftBrace, rightBrace)
	}
	return b
}

// closesBlock reports whether the current token is a "}" which closes a block
// with [LangZsh], which unlike other shells does not require a separator
// before it, as in `{ local x }`.
func (p *Parser) closesBlock() bool {
	return p.lang.in(LangZsh) && p.tok == _LitWord && p.val == TextRightBrace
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

// funcNames returns the names of the words before `()` in a zsh function
// declaration such as `foo bar () { ... }`, if they are all literal.
func funcNames(words []*Word) ([]*Lit, bool) {
	names := make([]*Lit, 0, len(words))
	for _, w := range words {
		if len(w.Parts) != 1 {
			return nil, false
		}
		lit, ok := w.Parts[0].(*Lit)
		if !ok {
			return nil, false
		}
		names = append(names, lit)
	}
	return names, true
}
