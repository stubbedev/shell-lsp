// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"fmt"
	"io"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

// ParserOption is a function which can be passed to NewParser
// to alter its behavior. To apply option to existing Parser
// call it directly, for example KeepComments(parser).
type ParserOption func(*Parser)

// KeepComments makes the parser parse comments and attach them to
// nodes, as opposed to discarding them.
func KeepComments(p *Parser) { p.keepComments = true }

// Variant changes the shell language variant that the parser will
// accept.
//
// The passed language variant must be one of the constant values defined in
// this package.
func Variant(l dialect.Language) ParserOption {
	switch l {
	case dialect.LangBash, dialect.LangPOSIX, dialect.LangMirBSDKorn, dialect.LangBats, dialect.LangZsh, dialect.LangKsh93, dialect.LangBashPOSIX, dialect.LangDash, dialect.LangBusybox:
	default:
		panic(fmt.Sprintf(errUnknownVariant, l))
	}
	return func(p *Parser) { p.lang = l }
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

// SharedText gives the parser the input as a string which starts at the given
// offset. Literals which stand in it as they are share its memory rather than
// each getting a copy, so the nodes keep the text in memory.
func SharedText(text string, offset uint) ParserOption {
	return func(p *Parser) { p.text, p.textStart = text, int64(offset) }
}

// NewParser allocates a new [Parser] and applies any number of options.
func NewParser(options ...ParserOption) *Parser {
	p := &Parser{
		lang:      dialect.LangBash,
		startLine: 1,
		startCol:  1,
		ahead:     &lookahead{},
	}
	for _, opt := range options {
		opt(p)
	}
	return p
}

// Parse reads and parses a shell program. It
// returns the parsed program if no issues were encountered. Otherwise,
// an error is returned. Reads from r are buffered.
//
// Parse can be called more than once, but not concurrently. That is, a
// Parser can be reused once it is done working.
func (p *Parser) Parse(r io.Reader) (*File, error) {
	p.reset()
	p.f = &File{}
	p.src = r
	p.rune()
	p.next()
	p.f.Stmts, p.f.Last = p.stmtList()
	if p.err == nil {
		// EOF immediately after heredoc word so no newline to
		// trigger the parsing error.
		p.doHeredocs()
	}
	for _, n := range p.unsettled {
		n.settle()
	}
	return p.f, p.err
}

// settle has n, which is complete, hold the positions it takes from the nodes
// within it. Where here-documents are pending it waits for these, as n may end
// after one of them.
func (p *Parser) settle(n settler) {
	switch {
	case p.err != nil:
	case len(p.heredocs) > 0:
		p.unsettled = append(p.unsettled, n)
	default:
		n.settle()
	}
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
// which [dialect.LangBash], [dialect.LangPOSIX] and [dialect.LangMirBSDKorn] parse as a literal, like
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

	parseFailure
	// errOffset is how far the input was read when err was set.
	errOffset int64
	// closed is the position of the opener whose closer was read last.
	closed Pos

	readErr error // got a read error, but bytes left
	readEOF bool  // [Parser.src] already gave us an [io.EOF] error

	tok token  // current token
	val string // current value (valid if tok is _Lit*)

	// position of [Parser.r], to be converted to [Parser.pos] later
	offs, line, col int64

	// position of the first rune, as set by [StartAt]
	startOffs, startLine, startCol int64
	// startNodes and startQuoted are the nesting depth and whether single
	// quotes are text at the start of the input, which are those around what
	// [Parser.probe] reads.
	startNodes  int
	startQuoted bool
	// srcEnd is the offset at which the input of [Parser.probe] ends.
	srcEnd int64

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

	// probing is set on [Parser.probe], so that its own lexing of "((" does
	// not probe further, which would take time exponential in the nesting.
	probing bool

	// operand is how the text of the innermost expansion is read.
	operand operandState
	// openers holds the brackets left open in the operands being read,
	// innermost last; see [Parser.operandBracket].
	openers []opener
	// closedTo is the offset up to which every quoted zsh subscript closes, and
	// unclosedTo the end of the last string found to hold one which does not;
	// see [Parser.quotedSubscriptCloses].
	closedTo, unclosedTo int64

	// probe is the parser [Parser.dblParenArithm] tries the text after a
	// "((" with, created when first needed.
	probe *Parser
	// ahead is shared with probe.
	ahead *lookahead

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

	// group is the glob group whose text is being lexed with [globGroup].
	group openGroup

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

	zshLbraces zshLbraces

	keepComments bool
	lang         dialect.Language

	recoveredErrors  int
	recoverErrorsMax int

	forbidNested bool

	// list of pending heredoc bodies
	buriedHdocs int
	heredocs    []*Redirect
	// unsettled are the nodes which wait for heredocs; see [Parser.settle].
	unsettled []settler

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
	// It is also the nesting depth, limited by [MaxNesting].
	openNodes int
	// openBquotes is how many levels of backquotes are open at the moment.
	openBquotes int
	// openBquoteDbls is how many of those backquote levels began inside
	// double quotes, where backslashes also escape double quotes.
	openBquoteDbls int

	// lastBquoteEsc is how many times the last backquote token was escaped
	lastBquoteEsc int

	// rxOpenParens and rxOpenBracks count the unclosed '(', and with
	// [dialect.LangKsh93] the unclosed '[', of the regex being lexed.
	rxOpenParens, rxOpenBracks int

	// wordCont is set while parsing the parts of a word, when the next token
	// may continue the word, like the '#' in $foo#bar.
	wordCont bool

	// kshTypes holds the names of the types defined so far with enum or
	// typeset -T, whose commands are declarations with [dialect.LangKsh93].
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

	// noLoneSemi is set before parsing a statement list in which ksh93 takes no
	// lone `;`. The list consumes it, like [Parser.unsepEnds].
	noLoneSemi bool
	// loneSemi is the first lone `;` in the last statement list, if the list
	// holds no statement.
	loneSemi Pos

	// lineCom is the position of the comment which ended the logical line
	// of the token before the current one, if any. Such a comment may be
	// on a later line when it follows escaped newlines.
	lineCom Pos

	nodes nodeSlabs
	// openStmts holds the statements of the lists being parsed, innermost last.
	openStmts []*Stmt

	// text is the input as a string, if known, which starts at the offset
	// textStart; literals share its memory. See [SharedText].
	text      string
	textStart int64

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

// MaxNesting is how deeply statements, words, and expressions may be nested,
// so that a small input cannot overflow the Go stack when recursively parsing
// or walking the syntax tree. Bash fails at a few thousand nested subshells.
// [SplitBraces] applies it to brace expansions too.
const MaxNesting = 10_000

// enterNode increments [Parser.openNodes], failing if [MaxNesting] is exceeded.
// It must be paired with a call to [Parser.leaveNode],
// or with restoring [Parser.openNodes] to its previous value.
func (p *Parser) enterNode() {
	p.openNodes++
	if p.openNodes > MaxNesting {
		p.tooDeep = true
		p.curErr(msgNesting, MaxNesting)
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
	p.parseFailure, p.closed, p.readErr, p.readEOF = parseFailure{}, Pos{}, nil, false
	p.quote, p.forbidNested, p.wordCont = noState, false, false
	p.zshBraceDepth, p.zshRbrace, p.zshSplit, p.zshKeptRbrace = 0, Pos{}, false, Pos{}
	p.zshLbraces.ends = p.zshLbraces.ends[:0]
	p.openNodes = p.startNodes
	p.recoveredErrors = 0
	p.eofClosers = p.eofClosers[:0]
	p.heredocs, p.buriedHdocs = p.heredocs[:0], 0
	clear(p.unsettled)
	p.unsettled = p.unsettled[:0]
	p.hdocStops = nil
	p.openBquotes = 0
	p.openBquoteDbls = 0
	p.accComs, p.curComs = nil, &p.accComs
	p.nodes = nodeSlabs{}
	clear(p.openStmts[:cap(p.openStmts)])
	p.openStmts = p.openStmts[:0]
	p.litBs = nil
	p.operand, p.openers = operandState{quoted: p.startQuoted}, p.openers[:0]
	p.closedTo, p.unclosedTo = 0, 0
	clear(p.kshTypes)
	clear(p.assocArrays)
	if !p.probing {
		clear(p.ahead.ends)
		clear(p.ahead.probes)
	}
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
	l := p.nodes.lits.in(p.text).Alloc()
	l.ValuePos = pos
	l.ValueEnd = p.litEnd(pos)
	l.Value = val
	return l
}

func (p *Parser) stmtAt(pos Pos) *Stmt {
	s := p.nodes.stmts.in(p.text).Alloc()
	s.Position = pos
	return s
}

func (p *Parser) call(w *Word) *CallExpr {
	alloc := p.nodes.calls.in(p.text).Alloc()
	ce := &alloc.call
	ce.Args = alloc.args[:1]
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
	// zshSubscript is a subscript with [dialect.LangZsh], lexed like a double-quoted
	// string where brackets nest unless escaped; see [Assign.Index].
	zshSubscript
	// extGlobPattern is the pattern of an extended glob like @(a|$b),
	// lexed as literal text where parentheses nest unless escaped,
	// and which may contain quotes and expansions.
	extGlobPattern
	// globGroup is the text of a zsh or ksh93 group like (a|$b), lexed as
	// literal text which may contain quotes and expansions; see [openGroup].
	globGroup
	// paramExpSlice is a slice like ${a:i:j}, which is always arithmetic.
	paramExpSlice
	paramExpRepl
	paramExpExp
	// paramExpKey is the subscript of an associative array, like the `e/`
	// in ${tree[e/]}, which is a string key ending at a ']' outside of any
	// brackets within it.
	paramExpKey
	// paramExpModifier is a zsh modifier like the gs/a/b/ in ${a:gs/a/b/},
	// which ends at a ':' outside of its arguments.
	paramExpModifier
	arrayElems

	allKeepSpaces = runeByRune | paramExpRepl | dblQuotes | hdocBody |
		hdocBodyTabs | hdocBodyBlanks | paramExpExp | zshSubscript |
		extGlobPattern | globGroup | paramExpKey | paramExpModifier
	allRegTokens = noState | subCmd | subCmdBckquo | subCmdBraces |
		hdocWord | switchCase | arrayElems | testExpr
	allArithmExpr = arithmExpr | arithmExprLet | arithmExprCmd |
		paramExpArithm | paramExpSlice
	allParamExp = paramExpArithm | paramExpSlice | paramExpRepl | paramExpExp |
		paramExpModifier
	// quotedText are the states which read text like that in double quotes.
	quotedText = dblQuotes | hdocText | arithmExpr | arithmExprCmd
	hdocText   = hdocBody | hdocBodyTabs | hdocBodyBlanks
	// operandText are the states which [Parser.operand] tells the end of.
	operandText = paramExpRepl | paramExpExp | paramExpModifier
	// expansionText are the states within an expansion, whose text is quoted
	// if the expansion is.
	expansionText = runeByRune | allParamExp | paramExpKey | zshSubscript
)

// openGroup is a group lexed with [globGroup].
type openGroup struct {
	lparen Pos
	// depth counts the parentheses left to close. It is zero between the
	// parentheses around the patterns of a case item, where a '|' or ')' is
	// a token rather than text.
	depth int32
	outer quoteState // the state to go back to after the last ')'
}

type saveState struct {
	quote         quoteState
	buriedHdocs   int
	zshBraceDepth int
	wordCont      bool
	nakedIndex    bool
	group         openGroup
	accComs       []Comment
}

func (p *Parser) preNested(quote quoteState) (s saveState) {
	s.quote, s.buriedHdocs, s.zshBraceDepth = p.quote, p.buriedHdocs, p.zshBraceDepth
	s.wordCont, s.nakedIndex, s.group = p.wordCont, p.nakedIndex, p.group
	p.buriedHdocs, p.quote, p.zshBraceDepth = len(p.heredocs), quote, 0
	p.wordCont, p.nakedIndex = false, false
	s.accComs, p.accComs = p.accComs, nil
	return s
}

func (p *Parser) postNested(s saveState) {
	p.quote, p.buriedHdocs, p.zshBraceDepth = s.quote, s.buriedHdocs, s.zshBraceDepth
	p.wordCont, p.nakedIndex, p.group = s.wordCont, s.nakedIndex, s.group
	p.accComs = append(s.accComs, p.accComs...)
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
	if p.tok == _LitWord && p.val == val && !p.startsGlob() {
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
