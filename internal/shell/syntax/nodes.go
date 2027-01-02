// Copyright (c) 2016, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"math"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// Node represents a syntax tree node.
type Node interface {
	// Pos returns the position of the first character of the node. Comments
	// are ignored, except if the node is a [*File].
	Pos() Pos
	// End returns the position of the character immediately after the node.
	// If the character is a newline, the line number won't cross into the
	// next line. Comments are ignored, except if the node is a [*File].
	End() Pos
}

// File represents a shell source file.
type File struct {
	Stmts []*Stmt
	Last  []Comment
}

func (f *File) Pos() Pos { return stmtsPos(f.Stmts, f.Last) }
func (f *File) End() Pos { return stmtsEnd(f.Stmts, f.Last) }

func stmtsPos(stmts []*Stmt, last []Comment) Pos {
	if len(stmts) > 0 {
		s := stmts[0]
		sPos := s.Pos()
		if len(s.Comments) > 0 {
			if cPos := s.Comments[0].Pos(); sPos.After(cPos) {
				return cPos
			}
		}
		return sPos
	}
	if len(last) > 0 {
		return last[0].Pos()
	}
	return Pos{}
}

func stmtsEnd(stmts []*Stmt, last []Comment) Pos {
	if len(last) > 0 {
		return last[len(last)-1].End()
	}
	if len(stmts) > 0 {
		s := stmts[len(stmts)-1]
		sEnd := s.End()
		if len(s.Comments) > 0 {
			// The comments are sorted by position; a comment which trails
			// the statement on the same line is last.
			if cEnd := s.Comments[len(s.Comments)-1].End(); cEnd.After(sEnd) {
				return cEnd
			}
		}
		return sEnd
	}
	return Pos{}
}

// settler is a node which starts or ends where a node within it does, which may
// do so as well, and so on for as long as the input nests them. It holds the
// positions once [Parser.settle] calls settle, which comes after the nodes
// within it, as following them from every node would take time quadratic in the
// nesting. A node made by hand need not hold them.
type settler interface {
	Node
	settle()
	lastPos() Pos
}

func settledEnd(end Pos, n settler) Pos {
	if end != (Pos{}) {
		return end
	}
	return n.lastPos()
}

// Settle brings the positions up to date which the nodes below root hold of
// the nodes within them, for when those changed.
func Settle(root Node) {
	var open []Node
	Walk(root, func(n Node) bool {
		if n != nil {
			open = append(open, n)
			return true
		}
		last := len(open) - 1
		if s, ok := open[last].(settler); ok {
			s.settle()
		}
		open = open[:last]
		return true
	})
}

// NewBinaryTest returns the test which joins x and y by op, at opPos.
func NewBinaryTest(opPos Pos, op BinTestOperator, x, y TestExpr) *BinaryTest {
	b := &BinaryTest{OpPos: opPos, Op: op, X: x, Y: y}
	b.settle()
	return b
}

// NewUnaryTest returns the test which applies op, at opPos, to x.
func NewUnaryTest(opPos Pos, op UnTestOperator, x TestExpr) *UnaryTest {
	u := &UnaryTest{OpPos: opPos, Op: op, X: x}
	u.settle()
	return u
}

// Pos is a position within a shell source file.
type Pos struct {
	offs, lineCol uint32
}

const (
	// Offsets use 32 bits for a reasonable amount of precision.
	// We reserve a few of the highest values to represent types of invalid positions.
	// We leave some space before the real uint32 maximum so that we can easily detect
	// when arithmetic on invalid positions is done by mistake.
	offsetRecovered = math.MaxUint32 - 10
	offsetMax       = math.MaxUint32 - 11

	// We used to split line and column numbers evenly in 16 bits, but line numbers
	// are significantly more important in practice. Use more bits for them.

	lineBitSize = 18
	lineMax     = (1 << lineBitSize) - 1

	colBitSize = 32 - lineBitSize
	colMax     = (1 << colBitSize) - 1
	colBitMask = colMax
)

// NewPos creates a position with the given offset, line, and column.
//
// Note that [Pos] uses a limited number of bits to store these numbers.
// If line or column overflow their allocated space, they are replaced with 0.
func NewPos(offset, line, column uint) Pos {
	// Basic protection against offset overflow;
	// note that an offset of 0 is valid, so we leave the maximum.
	offset = min(offset, offsetMax)
	if line > lineMax {
		line = 0 // protect against overflows; rendered as "?"
	}
	if column > colMax {
		column = 0 // protect against overflows; rendered as "?"
	}
	return Pos{
		offs:    uint32(offset),
		lineCol: (uint32(line) << colBitSize) | uint32(column),
	}
}

// Offset returns the byte offset of the position in the original source file.
// Byte offsets start at 0. Invalid positions always report the offset 0.
//
// Offset has basic protection against overflows; if an input is too large,
// offset numbers will stop increasing past a very large number.
func (p Pos) Offset() uint {
	if p.offs > offsetMax {
		return 0 // invalid
	}
	return uint(p.offs)
}

// Line returns the line number of the position, starting at 1.
// Invalid positions always report the line number 0.
//
// Line is protected against overflows; if an input has too many lines, extra
// lines will have a line number of 0, rendered as "?" by [Pos.String].
func (p Pos) Line() uint { return uint(p.lineCol >> colBitSize) }

// Col returns the column number of the position, starting at 1. It counts in
// bytes. Invalid positions always report the column number 0.
//
// Col is protected against overflows; if an input line has too many columns,
// extra columns will have a column number of 0, rendered as "?" by [Pos.String].
func (p Pos) Col() uint { return uint(p.lineCol & colBitMask) }

func (p Pos) String() string {
	var b strings.Builder
	if line := p.Line(); line > 0 {
		b.WriteString(strconv.FormatUint(uint64(line), 10))
	} else {
		b.WriteByte(char.Question)
	}
	b.WriteByte(char.Colon)
	if col := p.Col(); col > 0 {
		b.WriteString(strconv.FormatUint(uint64(col), 10))
	} else {
		b.WriteByte(char.Question)
	}
	return b.String()
}

// IsValid reports whether the position contains useful position information.
// Some positions returned via [Parse] may be invalid: for example, [Stmt.Semicolon]
// will only be valid if a statement contained a closing token such as ';'.
//
// Recovered positions, as reported by [Pos.IsRecovered], are not considered valid
// given that they don't contain position information.
// Positions whose line or column overflowed are still valid, as they keep their offset.
func (p Pos) IsValid() bool {
	// An offset of 0 is always line 1 and column 1, so only the zero Pos is missing.
	return p.offs <= offsetMax && p != Pos{}
}

var recoveredPos = Pos{offs: offsetRecovered}

// IsRecovered reports whether the position that the token or node belongs to
// was missing in the original input and recovered via [RecoverErrors].
func (p Pos) IsRecovered() bool { return p == recoveredPos }

// After reports whether the position p is after p2. It is a more expressive
// version of p.Offset() > p2.Offset().
// It always returns false if p is an invalid position.
func (p Pos) After(p2 Pos) bool {
	if !p.IsValid() {
		return false
	}
	return p.offs > p2.offs
}

func posAddCol(p Pos, n int) Pos {
	if !p.IsValid() {
		return p
	}
	// Clamp the offset, and drop columns which no longer fit,
	// just like [NewPos] does. Note that a column of zero is already unknown,
	// so adding to it would only make up a number.
	offs := min(max(int64(p.offs)+int64(n), 0), offsetMax)
	col := int64(p.Col())
	if col > 0 {
		if col += int64(n); col < 1 || col > colMax {
			col = 0 // protect against overflows; rendered as "?"
		}
	}
	p.offs = uint32(offs)
	p.lineCol = (p.lineCol &^ colBitMask) | uint32(col)
	return p
}

func posMax(p1, p2 Pos) Pos {
	if p2.After(p1) {
		return p2
	}
	return p1
}

// Comment represents a single comment on a single line.
type Comment struct {
	Hash Pos
	Text string
}

func (c *Comment) Pos() Pos { return c.Hash }
func (c *Comment) End() Pos { return posAddCol(c.Hash, 1+len(c.Text)) }

// Stmt represents a statement, also known as a "complete command". It is
// compromised of a command and other components that may come before or after
// it.
type Stmt struct {
	Comments   []Comment
	Cmd        Command
	Position   Pos
	Semicolon  Pos  // position of ';', '&', or '|&', if any
	Negated    bool // ! stmt, or any odd number of them
	Background bool // stmt &
	Coprocess  bool // mksh's |&
	Disown     bool // zsh's &| or &!

	// CancelledBangs counts the pairs of `!` in front of the statement which
	// undo each other, like the one in `! ! foo`.
	CancelledBangs uint32

	Redirs []*Redirect // stmt >a <b
}

// Empty reports whether s is a lone `;`, which [dialect.LangKsh93] takes for the
// commands of a list that must not be left out, as in `{ ; }`.
func (s *Stmt) Empty() bool {
	return s.Cmd == nil && len(s.Redirs) == 0 && s.Semicolon.IsValid()
}

func (s *Stmt) Pos() Pos { return s.Position }
func (s *Stmt) End() Pos {
	var end Pos
	if s.Semicolon.IsValid() {
		end = posAddCol(s.Semicolon, 1) // ';' or '&'
		if s.Coprocess || s.Disown {
			end = posAddCol(end, 1) // '|&' or '&|' or '&!'
		}
	} else {
		end = s.Position
		if s.Negated || s.CancelledBangs > 0 {
			end = posAddCol(end, 1)
		}
		if s.Cmd != nil {
			end = s.Cmd.End()
		}
	}
	// Heredoc bodies follow any separator.
	for _, r := range s.Redirs {
		end = posMax(end, r.End())
	}
	return end
}

// Command represents all nodes that are simple or compound commands, including
// function declarations.
//
// These are [*CallExpr], [*IfClause], [*WhileClause], [*ForClause], [*RepeatClause],
// [*CaseClause], [*Block], [*TryClause], [*Subshell], [*BinaryCmd], [*FuncDecl],
// [*ArithmCmd], [*TestClause], [*DeclClause], [*LetClause], [*TimeClause],
// [*CoprocClause], and [*NamespaceClause].
type Command interface {
	Node
	commandNode()
}

func (*CallExpr) commandNode()        {}
func (*IfClause) commandNode()        {}
func (*WhileClause) commandNode()     {}
func (*ForClause) commandNode()       {}
func (*RepeatClause) commandNode()    {}
func (*CaseClause) commandNode()      {}
func (*Block) commandNode()           {}
func (*TryClause) commandNode()       {}
func (*Subshell) commandNode()        {}
func (*BinaryCmd) commandNode()       {}
func (*FuncDecl) commandNode()        {}
func (*ArithmCmd) commandNode()       {}
func (*TestClause) commandNode()      {}
func (*DeclClause) commandNode()      {}
func (*LetClause) commandNode()       {}
func (*TimeClause) commandNode()      {}
func (*CoprocClause) commandNode()    {}
func (*TestDecl) commandNode()        {}
func (*NamespaceClause) commandNode() {}

// Assign represents an assignment to a variable.
//
// Here and elsewhere, Index can mean either an index expression into an indexed
// array, or a string key into an associative array. With [dialect.LangZsh] it is always
// a [*Word], optionally inside a [*FlagsArithm], as zsh treats a subscript like
// a double-quoted string and only evaluates it as arithmetic at run time
// when the array turns out to be indexed.
//
// If Index is non-nil, the value will be a word and not an array as nested
// arrays are not allowed.
//
// If Naked is true and Name is nil, the assignment is part of a [DeclClause] and
// the argument (in the Value field) will be evaluated at run-time. This
// includes parameter expansions, which may expand to assignments or options.
type Assign struct {
	Append bool       // +=
	Naked  bool       // without '='
	Name   *Lit       // must be a valid name
	Index  ArithmExpr // [i], ["k"]
	Elems  []RefElem  // [j] and .name in a[i][j].name=x with [dialect.LangKsh93], [j] with [dialect.LangBash]
	Value  *Word      // =val
	Array  *ArrayExpr // =(arr)
}

func (a *Assign) Pos() Pos {
	if a.Name == nil {
		return a.Value.Pos()
	}
	return a.Name.Pos()
}

func (a *Assign) End() Pos {
	if a.Value != nil {
		return a.Value.End()
	}
	if a.Array != nil {
		return a.Array.End()
	}
	if a.Index != nil {
		end := refEnd(a.Index, a.Elems)
		if a.Naked {
			return end
		}
		return posAddCol(end, len(TextEquals))
	}
	if a.Naked {
		return a.Name.End()
	}
	return posAddCol(a.Name.End(), 1)
}

// Redirect represents an input/output redirection.
type Redirect struct {
	OpPos    Pos
	ClosePos Pos // closing word of a here-document; unset if it ended at EOF or a backquote
	Op       RedirOperator
	N        *Lit  // fd>, or {varname}> with [dialect.LangBash] or [dialect.LangZsh]
	Word     *Word // >word; nil only for ksh93's $(n<#)
	Hdoc     *Word // here-document body
}

func (r *Redirect) Pos() Pos {
	if r.N != nil {
		return r.N.Pos()
	}
	return r.OpPos
}

func (r *Redirect) End() Pos {
	if r.Hdoc != nil {
		return r.Hdoc.End()
	}
	if r.Word == nil {
		return posAddCol(r.OpPos, len(r.Op.String()))
	}
	return r.Word.End()
}

// CallExpr represents a command execution or function call, otherwise known as
// a "simple command".
//
// If Args is empty, Assigns apply to the shell environment. Otherwise, they are
// variables that cannot be arrays and which only apply to the call.
type CallExpr struct {
	Assigns []*Assign // a=x b=y args
	Args    []*Word
}

func (c *CallExpr) Pos() Pos {
	if len(c.Assigns) > 0 {
		return c.Assigns[0].Pos()
	}
	return c.Args[0].Pos()
}

func (c *CallExpr) End() Pos {
	if len(c.Args) == 0 {
		return c.Assigns[len(c.Assigns)-1].End()
	}
	return c.Args[len(c.Args)-1].End()
}

// Subshell represents a series of commands that should be executed in a nested
// shell environment.
type Subshell struct {
	Lparen, Rparen Pos

	Stmts []*Stmt
	Last  []Comment
}

func (s *Subshell) Pos() Pos { return s.Lparen }
func (s *Subshell) End() Pos { return posAddCol(s.Rparen, 1) }

// Block represents a series of commands that should be executed in a nested
// scope. It is essentially a list of statements within curly braces.
type Block struct {
	Lbrace, Rbrace Pos

	Stmts []*Stmt
	Last  []Comment
}

func (b *Block) Pos() Pos { return b.Lbrace }
func (b *Block) End() Pos { return posAddCol(b.Rbrace, 1) }

// TryClause represents a zsh try block followed by an always block, like
// `{ try-list } always { always-list }`. The always block also runs when the
// try block is left early via `break`, `continue`, or `return`.
//
// This node will only appear with [dialect.LangZsh].
type TryClause struct {
	Try       *Block
	AlwaysPos Pos // position of "always"
	Always    *Block
}

func (t *TryClause) Pos() Pos { return t.Try.Pos() }
func (t *TryClause) End() Pos { return t.Always.End() }

// NamespaceClause represents a ksh93 name space, whose commands create variables
// and functions within it, such as `namespace foo { bar=1; }`.
//
// This node will only appear with [dialect.LangKsh93].
type NamespaceClause struct {
	Namespace Pos
	Name      *Lit
	Body      *Block
}

func (n *NamespaceClause) Pos() Pos { return n.Namespace }
func (n *NamespaceClause) End() Pos { return n.Body.End() }

// IfClause represents an if statement.
//
// With [dialect.LangZsh], each branch may use one of the alternate forms instead of
// "then": a body in braces, as in `if cond { body }`, or a single sublist, as
// in `if cond body`. An if statement whose last branch uses either of them
// does not end with "fi".
type IfClause struct {
	Position Pos // position of the starting "if", "elif", or "else" token
	ThenPos  Pos // position of "then", or of "{" with Braces; empty with Short or if this is an "else"
	FiPos    Pos // position of "fi", shared with .Else if non-nil; empty without "fi", which zsh allows after a body in braces
	Rbrace   Pos // position of "}" with Braces

	Braces bool // zsh's alternate form with { } instead of "then"
	Short  bool // zsh's short form, where Then is a single sublist

	Cond     []*Stmt
	CondLast []Comment
	Then     []*Stmt
	ThenLast []Comment

	Else *IfClause // if non-nil, an "elif" or an "else"

	Last []Comment // comments on the first "elif", "else", or "fi"

	end Pos // see [settler]
}

func (c *IfClause) Pos() Pos { return c.Position }
func (c *IfClause) End() Pos { return settledEnd(c.end, c) }
func (c *IfClause) settle()  { c.end = c.lastPos() }

func (c *IfClause) lastPos() Pos {
	if c.FiPos != (Pos{}) {
		return posAddCol(c.FiPos, len(TextFi))
	}
	switch {
	case c.Else != nil:
		return c.Else.End()
	case c.Braces:
		return posAddCol(c.Rbrace, len(TextRightBrace))
	case c.Short:
		if len(c.Then) > 0 {
			return c.Then[len(c.Then)-1].End()
		}
		return posAddCol(c.Position, len(TextIf)) // as long as "elif"
	}
	return Pos{}
}

// WhileClause represents a while or an until clause.
type WhileClause struct {
	WhilePos, DoPos, DonePos Pos
	Until                    bool
	Braces                   bool // zsh's form with { } instead of do/done
	Short                    bool // zsh's form with a single statement and no do/done

	Cond     []*Stmt
	CondLast []Comment
	Do       []*Stmt
	DoLast   []Comment

	end Pos // see [settler]
}

func (w *WhileClause) Pos() Pos { return w.WhilePos }
func (w *WhileClause) End() Pos { return settledEnd(w.end, w) }
func (w *WhileClause) settle()  { w.end = w.lastPos() }

func (w *WhileClause) lastPos() Pos {
	if end, ok := loopEnd(w.Braces, false, w.Short, w.DonePos, w.Do); ok {
		return end
	}
	if len(w.Cond) > 0 {
		return w.Cond[len(w.Cond)-1].End()
	}
	return posAddCol(w.WhilePos, len(TextWhile)) // as long as "until"
}

// loopEnd returns the end of a loop body closed at donePos by `done`, `}`, or `end`,
// or at its last statement in the short form, reporting false if it has none.
func loopEnd(braces, foreach, short bool, donePos Pos, do []*Stmt) (Pos, bool) {
	switch {
	case short:
		if len(do) > 0 {
			return do[len(do)-1].End(), true
		}
		return Pos{}, false
	case braces:
		return posAddCol(donePos, len(TextRightBrace)), true
	case foreach:
		return posAddCol(donePos, len(TextEnd)), true
	}
	return posAddCol(donePos, len(TextDone)), true
}

// ForClause represents a for or a select clause. The latter is only present in
// Bash, mksh, and zsh.
type ForClause struct {
	ForPos, DoPos, DonePos Pos
	Select                 bool
	Foreach                bool // zsh's form `foreach name (words) list end`
	Braces                 bool // form with { } instead of do/done
	Short                  bool // zsh's form with a single statement and no do/done
	Loop                   Loop

	Do     []*Stmt
	DoLast []Comment

	end Pos // see [settler]
}

func (f *ForClause) Pos() Pos { return f.ForPos }
func (f *ForClause) End() Pos { return settledEnd(f.end, f) }
func (f *ForClause) settle()  { f.end = f.lastPos() }

func (f *ForClause) lastPos() Pos {
	if end, ok := loopEnd(f.Braces, f.Foreach, f.Short, f.DonePos, f.Do); ok {
		return end
	}
	return f.Loop.End()
}

// RepeatClause represents a zsh repeat loop, like `repeat word do list done`,
// which runs the list as many times as the word evaluates to arithmetically.
// Unlike [ForClause], it has no [Loop].
//
// This node will only appear with [dialect.LangZsh].
type RepeatClause struct {
	RepeatPos, DoPos, DonePos Pos
	Braces                    bool // form with { } instead of do/done
	Short                     bool // form with a single statement and no do/done

	Count *Word

	Do     []*Stmt
	DoLast []Comment

	end Pos // see [settler]
}

func (r *RepeatClause) Pos() Pos { return r.RepeatPos }
func (r *RepeatClause) End() Pos { return settledEnd(r.end, r) }
func (r *RepeatClause) settle()  { r.end = r.lastPos() }

func (r *RepeatClause) lastPos() Pos {
	if end, ok := loopEnd(r.Braces, false, r.Short, r.DonePos, r.Do); ok {
		return end
	}
	return r.Count.End()
}

// Loop holds either [*WordIter] or [*CStyleLoop].
type Loop interface {
	Node
	loopNode()
}

func (*WordIter) loopNode()   {}
func (*CStyleLoop) loopNode() {}

// WordIter represents the iteration of a variable over a series of words in a
// for clause. Without "in" or parentheses, the iteration is over the shell's
// positional parameters.
type WordIter struct {
	// Only one of these is set at a time.
	Name  *Lit
	Names []*Lit // When iterating with many names with [dialect.LangZsh].

	InPos          Pos // position of "in"
	Lparen, Rparen Pos // in zsh's form `for name (words)`, without "in"

	Items []*Word
}

func (w *WordIter) Pos() Pos {
	if len(w.Names) > 0 {
		return w.Names[0].Pos()
	}
	return w.Name.Pos()
}

func (w *WordIter) End() Pos {
	if w.Lparen.IsValid() {
		return posAddCol(w.Rparen, 1)
	}
	if len(w.Items) > 0 {
		return w.Items[len(w.Items)-1].End()
	}
	last := w.Name
	if len(w.Names) > 0 {
		last = w.Names[len(w.Names)-1]
	}
	return posMax(last.End(), posAddCol(w.InPos, 2))
}

// CStyleLoop represents the behavior of a for clause similar to the C
// language.
//
// This node will only appear with [dialect.LangBash].
type CStyleLoop struct {
	Lparen, Rparen Pos
	// Init, Cond, Post can each be nil, if the for loop construct omits it.
	Init, Cond, Post ArithmExpr
}

func (c *CStyleLoop) Pos() Pos { return c.Lparen }
func (c *CStyleLoop) End() Pos { return posAddCol(c.Rparen, 2) }

// BinaryCmd represents a binary expression between two statements.
type BinaryCmd struct {
	OpPos Pos
	Op    BinCmdOperator
	X, Y  *Stmt
}

func (b *BinaryCmd) Pos() Pos { return b.X.Pos() }
func (b *BinaryCmd) End() Pos { return b.Y.End() }

// FuncDecl represents the declaration of a function.
type FuncDecl struct {
	Position Pos
	RsrvWord bool // non-posix "function f" style
	Parens   bool // with () parentheses, can only be false when RsrvWord==true
	// Separated is set if a semicolon or newline ends the names with
	// [dialect.LangZsh], which reads any words before it as more names.
	Separated bool

	// Only one of these is set at a time.
	// Neither is set when declaring an anonymous func with [dialect.LangZsh].
	Name *Lit
	// Names holds the names which are not one plain literal: the quoted name
	// of `"f"() { ... }` with zsh and the Korn shells, and with
	// [dialect.LangZsh] many names, or any computed by expansions.
	Names []*Word

	// Params name the arguments of a ksh93 arithmetic function with
	// [dialect.LangKsh93], such as x and y in `function .sh.math.hypot x y { ... }`.
	Params []*Lit

	// Body has neither a command nor redirects if the declaration ends without
	// one, as `f()` may with [dialect.LangMirBSDKorn] and `function f` with
	// [dialect.LangZsh].
	Body *Stmt

	// Args are the arguments to an anonymous func with [dialect.LangZsh],
	// which runs immediately.
	Args []*Word

	end Pos // see [settler]
}

func (f *FuncDecl) Pos() Pos { return f.Position }

func (f *FuncDecl) anonymous() bool { return f.Name == nil && len(f.Names) == 0 }

func (f *FuncDecl) bodyless() bool { return f.Body.Cmd == nil && len(f.Body.Redirs) == 0 }

func (f *FuncDecl) End() Pos { return settledEnd(f.end, f) }
func (f *FuncDecl) settle()  { f.end = f.lastPos() }

func (f *FuncDecl) lastPos() Pos {
	if len(f.Args) > 0 {
		return f.Args[len(f.Args)-1].End()
	}
	return f.Body.End()
}

// Word represents a shell word, containing one or more word parts contiguous to
// each other. The word is delimited by word boundaries, such as spaces,
// newlines, semicolons, or parentheses.
type Word struct {
	Parts []WordPart
}

func (w *Word) Pos() Pos { return w.Parts[0].Pos() }
func (w *Word) End() Pos { return w.Parts[len(w.Parts)-1].End() }

// Lit returns the word as a string when it is a simple literal,
// made up of [*Lit] word parts only.
// An empty string is returned otherwise.
//
// For example, the word "foo" will return "foo",
// but the word "foo${bar}" will return "".
func (w *Word) Lit() string {
	// In the usual case, we'll have either a single part that's a literal,
	// or one of the parts being a non-literal. Using strings.Join instead
	// of a strings.Builder avoids extra work in these cases, since a single
	// part is a shortcut, and many parts don't incur string copies.
	lits := make([]string, 0, 1)
	for _, part := range w.Parts {
		lit, ok := part.(*Lit)
		if !ok {
			return textNone
		}
		lits = append(lits, lit.Value)
	}
	return strings.Join(lits, textNone)
}

// WordPart represents all nodes that can form part of a word.
//
// These are [*Lit], [*SglQuoted], [*DblQuoted], [*ParamExp], [*CmdSubst], [*ArithmExp],
// [*ProcSubst], and [*ExtGlob].
type WordPart interface {
	Node
	wordPartNode()
}

func (*Lit) wordPartNode()       {}
func (*SglQuoted) wordPartNode() {}
func (*DblQuoted) wordPartNode() {}
func (*ParamExp) wordPartNode()  {}
func (*CmdSubst) wordPartNode()  {}
func (*ArithmExp) wordPartNode() {}
func (*ProcSubst) wordPartNode() {}
func (*ExtGlob) wordPartNode()   {}
func (*BraceExp) wordPartNode()  {}

// Lit represents a string literal.
//
// Note that a parsed string literal may not appear as-is in the original source
// code, as it is possible to split literals by escaping newlines. The splitting
// is lost, but the end position is not.
type Lit struct {
	ValuePos, ValueEnd Pos
	Value              string
}

func (l *Lit) Pos() Pos { return l.ValuePos }
func (l *Lit) End() Pos { return l.ValueEnd }

// SglQuoted represents a string within single quotes.
type SglQuoted struct {
	Left, Right Pos
	Dollar      bool // $''
	Value       string
}

func (q *SglQuoted) Pos() Pos { return q.Left }
func (q *SglQuoted) End() Pos { return posAddCol(q.Right, 1) }

// DblQuoted represents a list of nodes within double quotes.
type DblQuoted struct {
	Left, Right Pos
	Dollar      bool // $""
	Parts       []WordPart
}

func (q *DblQuoted) Pos() Pos { return q.Left }
func (q *DblQuoted) End() Pos { return posAddCol(q.Right, 1) }

// CmdSubst represents a command substitution.
type CmdSubst struct {
	Left, Right Pos

	Stmts []*Stmt
	Last  []Comment

	Backquotes bool // deprecated `foo`
	TempFile   bool // mksh's ${ foo;}
	ReplyVar   bool // mksh's ${|foo;}
}

func (c *CmdSubst) Pos() Pos { return c.Left }
func (c *CmdSubst) End() Pos { return posAddCol(c.Right, 1) }

// OptState represents a boolean option which may be unset
// on top of being explicitly set on or off.
type OptState uint8

const (
	OptUnset OptState = iota // option not set
	OptOn                    // option set to true
	OptOff                   // option set to false
)

// ParamExp represents a parameter expansion.
type ParamExp struct {
	Dollar Pos
	Rbrace Pos // or where the short form with an index ends; see [settler]

	Short bool // $a instead of ${a}

	// Only one of these is set at a time.
	Excl   bool // ${!a}
	Length bool // ${#a}
	Width  bool // mksh's ${%a}
	IsSet  bool // ${+a} with [dialect.LangZsh]

	// Attributes is set for ksh93's ${@a}, which expands to the type or the
	// attributes of a, with [dialect.LangKsh93].
	Attributes bool

	// Zsh expansion prefixes that override shell options for this expansion.
	// They can stack with one another and with the operators above.
	// The doubled forms (${==a}, ${~~a}, ${^^a}) force the option off.
	Split     OptState // ${=a} / ${==a} word splitting with [dialect.LangZsh]
	GlobSubst OptState // ${~a} / ${~~a} treat value as a glob pattern with [dialect.LangZsh]
	RcExpand  OptState // ${^a} / ${^^a} RC_EXPAND_PARAM-style array expansion with [dialect.LangZsh]

	// EscapedOp is set when a backslash precedes the operator, as in
	// ${a\:#b}, which the grammar of [dialect.LangZsh] accepts.
	EscapedOp bool

	Names ParNamesOperator // ${!prefix*} or ${!prefix@}

	// Only one of Param and [ParamExtras.NestedParam] is set at a time,
	// or neither with [dialect.LangZsh] when the name is omitted.
	Param *Lit

	Index ArithmExpr // ${a[i]}, ${a["k"]}; see [Assign.Index] for [dialect.LangZsh]

	// Only one of these, Names and [ParamExtras.Modifiers] is set at a time,
	// but for a Slice followed by modifiers.
	Slice *Slice     // ${a:x:y}
	Repl  *Replace   // ${a/x/y}
	Exp   *Expansion // ${a:-b}, ${a#b}, etc

	// Extras is nil unless one of its fields is set. Nearly every expansion
	// does without them, and they would double the size of the node.
	Extras *ParamExtras
}

// ParamExtras holds the parts of a [ParamExp] that few expansions have.
type ParamExtras struct {
	Flags *Lit // ${(flags)a} with [dialect.LangZsh]

	// A nested parameter expression in the form of [*ParamExp] or [*CmdSubst],
	// or either of those in a [*DblQuoted]. Only possible with [dialect.LangZsh].
	NestedParam WordPart

	// Subscripts holds any further subscripts after [ParamExp.Index],
	// applied in order, as in ${a[1][2]}. Only possible with [dialect.LangZsh].
	Subscripts []ArithmExpr

	// Elems holds the further subscripts and members after [ParamExp.Index],
	// as in ${a[i][j].name}. It may hold [j] with [dialect.LangKsh93], and with
	// [dialect.LangBash], which has no multidimensional arrays and rejects or misreads
	// them only when running.
	Elems []RefElem

	Modifiers []*Word // ${a:h2} with [dialect.LangZsh]
}

func (p *ParamExp) extras() *ParamExtras {
	if p.Extras == nil {
		p.Extras = &ParamExtras{}
	}
	return p.Extras
}

var noExtras ParamExtras

func (p *ParamExp) readExtras() *ParamExtras {
	if p.Extras == nil {
		return &noExtras
	}
	return p.Extras
}

func (p *ParamExp) Flags() *Lit { return p.readExtras().Flags }

func (p *ParamExp) NestedParam() WordPart { return p.readExtras().NestedParam }

func (p *ParamExp) Subscripts() []ArithmExpr { return p.readExtras().Subscripts }

func (p *ParamExp) Elems() []RefElem { return p.readExtras().Elems }

func (p *ParamExp) Modifiers() []*Word { return p.readExtras().Modifiers }

// simple returns true if the parameter expansion is of the form $name or ${name},
// only expanding a name without any further logic.
func (p *ParamExp) simple() bool {
	return p.Param != nil && p.Flags() == nil &&
		!p.Excl && !p.Length && !p.Width && !p.IsSet && !p.Attributes &&
		p.Split == OptUnset && p.GlobSubst == OptUnset && p.RcExpand == OptUnset &&
		p.NestedParam() == nil && p.Index == nil && len(p.Subscripts()) == 0 &&
		len(p.Elems()) == 0 &&
		len(p.Modifiers()) == 0 && p.Slice == nil &&
		p.Repl == nil && p.Names == 0 && p.Exp == nil
}

func (p *ParamExp) Pos() Pos {
	if p.Dollar.IsValid() {
		return p.Dollar
	}
	return p.Param.Pos()
}

func (p *ParamExp) End() Pos {
	if !p.Short {
		return posAddCol(p.Rbrace, 1)
	}
	return settledEnd(p.Rbrace, p)
}

func (p *ParamExp) settle() {
	if p.Short && p.Index != nil {
		p.Rbrace = p.lastPos()
	}
}

// lastPos returns the end of the short form.
func (p *ParamExp) lastPos() Pos {
	// In short mode, we can only end in either an index or a simple name.
	if p.Index != nil {
		return refEnd(p.Index, p.Elems())
	}
	return p.Param.End()
}

func (p *ParamExp) nakedIndex() bool {
	// A naked index is arr[x] inside arithmetic, without a leading '$'.
	// In that case Dollar is unset, unlike $arr[x] where it holds the '$' position.
	return p.Short && p.Index != nil && !p.Dollar.IsValid()
}

// RefElem is a further subscript or member after the first subscript of a
// variable reference, such as [j] or .name in ${a[i][j].name} with
// [dialect.LangKsh93], [j] in ${a[i][j]} with [dialect.LangBash], which has no
// multidimensional arrays, or [j] in ${a[i][j]} with [dialect.LangZsh], which applies
// each subscript to the result of the one before.
// Only one of its fields is set.
type RefElem struct {
	Index  ArithmExpr
	Member *Lit
}

// refEnd returns the end position of a variable reference which ends with
// the subscript index, closed by "]", and the further elements elems.
func refEnd(index ArithmExpr, elems []RefElem) Pos {
	if len(elems) == 0 {
		return posAddCol(index.End(), len(TextRightBracket))
	}
	last := elems[len(elems)-1]
	if last.Member != nil {
		return last.Member.End()
	}
	return posAddCol(last.Index.End(), len(TextRightBracket))
}

// Slice represents a character slicing expression inside a [ParamExp].
//
// This node will only appear with [dialect.LangBash] and [dialect.LangMirBSDKorn].
// [dialect.LangZsh] uses a subscript word like ${a[i,j]} in [ParamExp.Index] instead.
type Slice struct {
	Offset, Length ArithmExpr
}

// Replace represents a search and replace expression inside a [ParamExp].
type Replace struct {
	All        bool
	Whole      bool // ${a:/x/y} with [dialect.LangZsh], replacing only a match of the whole value
	Orig, With *Word
}

// Expansion represents string manipulation in a [ParamExp] other than those
// covered by [Replace].
type Expansion struct {
	Op   ParExpOperator
	Word *Word
}

// ArithmExp represents an arithmetic expansion.
type ArithmExp struct {
	Left, Right Pos
	Bracket     bool // deprecated $[expr] form
	Bare        bool // ((expr)) without $, in ksh93's <#((expr)) seek redirections
	Unsigned    bool // mksh's $((# expr))

	X ArithmExpr
}

func (a *ArithmExp) Pos() Pos { return a.Left }
func (a *ArithmExp) End() Pos {
	if a.Bracket {
		return posAddCol(a.Right, 1)
	}
	return posAddCol(a.Right, 2)
}

// ArithmCmd represents an arithmetic command.
//
// This node will only appear with [dialect.LangBash] and [dialect.LangMirBSDKorn].
type ArithmCmd struct {
	Left, Right Pos
	Unsigned    bool // mksh's ((# expr))

	X ArithmExpr
}

func (a *ArithmCmd) Pos() Pos { return a.Left }
func (a *ArithmCmd) End() Pos { return posAddCol(a.Right, 2) }

// ArithmExpr represents all nodes that form arithmetic expressions.
//
// These are [*BinaryArithm], [*UnaryArithm], [*ParenArithm], [*FlagsArithm],
// [*CallArithm], and [*Word].
type ArithmExpr interface {
	Node
	arithmExprNode()
}

func (*BinaryArithm) arithmExprNode() {}
func (*UnaryArithm) arithmExprNode()  {}
func (*ParenArithm) arithmExprNode()  {}
func (*FlagsArithm) arithmExprNode()  {}
func (*CallArithm) arithmExprNode()   {}
func (*Word) arithmExprNode()         {}

// BinaryArithm represents a binary arithmetic expression.
//
// If Op is any assign operator, X will be a word with a single [*Lit] whose value
// is a valid name.
//
// Ternary operators like "a ? b : c" are fit into this structure. Thus, if
// Op==[TernQuest], Y will be a [*BinaryArithm] with Op==[TernColon].
// [TernColon] does not appear in any other scenario.
type BinaryArithm struct {
	OpPos Pos
	Op    BinAritOperator
	X, Y  ArithmExpr

	start, end Pos // see [settler]
}

func (b *BinaryArithm) Pos() Pos {
	if b.start != (Pos{}) {
		return b.start
	}
	return b.X.Pos()
}
func (b *BinaryArithm) End() Pos { return settledEnd(b.end, b) }
func (b *BinaryArithm) settle()  { b.start, b.end = b.X.Pos(), b.lastPos() }

func (b *BinaryArithm) lastPos() Pos { return b.Y.End() }

// UnaryArithm represents an unary arithmetic expression. The unary operator
// may come before or after the sub-expression.
//
// If Op is [Inc] or [Dec], X will be a word with a single [*Lit] whose value is a
// valid name, or one holding an expansion which may expand to a name, either of
// them in double quotes or in parentheses.
type UnaryArithm struct {
	OpPos Pos
	Op    UnAritOperator
	Post  bool
	X     ArithmExpr

	end Pos // see [settler]
}

func (u *UnaryArithm) Pos() Pos {
	if u.Post {
		return u.X.Pos()
	}
	return u.OpPos
}

func (u *UnaryArithm) End() Pos { return settledEnd(u.end, u) }
func (u *UnaryArithm) settle()  { u.end = u.lastPos() }

func (u *UnaryArithm) lastPos() Pos {
	if u.Post {
		return posAddCol(u.OpPos, 2)
	}
	return u.X.End()
}

// ParenArithm represents an arithmetic expression within parentheses.
type ParenArithm struct {
	Lparen, Rparen Pos

	X ArithmExpr
}

func (p *ParenArithm) Pos() Pos { return p.Lparen }
func (p *ParenArithm) End() Pos { return posAddCol(p.Rparen, 1) }

// FlagsArithm represents zsh subscript flags attached to a subscript,
// such as ${array[(flags)expr]}. X is a [*Word] holding the rest of the
// subscript, or nil when the flags are alone. With Brackets, it instead holds
// the output base of an arithmetic expression, such as $(( [#16] expr )).
//
// This node will only appear with [dialect.LangZsh].
type FlagsArithm struct {
	Flags    *Lit
	Brackets bool // [flags] instead of (flags)
	X        ArithmExpr

	end Pos // see [settler]
}

func (z *FlagsArithm) Pos() Pos { return posAddCol(z.Flags.Pos(), -1) }
func (z *FlagsArithm) End() Pos { return settledEnd(z.end, z) }
func (z *FlagsArithm) settle()  { z.end = z.lastPos() }

func (z *FlagsArithm) lastPos() Pos {
	if z.X != nil {
		return z.X.End()
	}
	return posAddCol(z.Flags.End(), 1) // closing paren or bracket
}

// CallArithm represents a math function call in an arithmetic expression,
// such as abs(-5) or atan(y, x). Each argument is an expression without
// a top-level comma.
//
// This node will only appear with [dialect.LangZsh].
type CallArithm struct {
	Name           *Lit
	Lparen, Rparen Pos

	Args []ArithmExpr
}

func (c *CallArithm) Pos() Pos { return c.Name.Pos() }
func (c *CallArithm) End() Pos { return posAddCol(c.Rparen, 1) }

// CaseClause represents a case (switch) clause.
type CaseClause struct {
	Case, In, Esac Pos
	Braces         bool // deprecated mksh form with braces instead of in/esac

	Word  *Word
	Items []*CaseItem
	Last  []Comment
}

func (c *CaseClause) Pos() Pos { return c.Case }
func (c *CaseClause) End() Pos {
	if c.Braces {
		return posAddCol(c.Esac, len(TextRightBrace))
	}
	return posAddCol(c.Esac, len(TextEsac))
}

// CaseItem represents a pattern list (case) within a [CaseClause].
type CaseItem struct {
	Op       CaseOperator
	OpPos    Pos // unset if it was finished by "esac"
	Lparen   Pos // unset if the patterns have no optional opening "("
	Comments []Comment
	Patterns []*Word

	Stmts []*Stmt
	Last  []Comment
}

func (c *CaseItem) Pos() Pos {
	if c.Lparen.IsValid() {
		return c.Lparen
	}
	return c.Patterns[0].Pos()
}

func (c *CaseItem) End() Pos {
	if c.OpPos.IsValid() {
		return posAddCol(c.OpPos, len(c.Op.String()))
	}
	return stmtsEnd(c.Stmts, c.Last)
}

// TestClause represents a Bash extended test clause.
//
// This node will only appear with [dialect.LangBash] and [dialect.LangMirBSDKorn].
type TestClause struct {
	Left, Right Pos

	X TestExpr
}

func (t *TestClause) Pos() Pos { return t.Left }
func (t *TestClause) End() Pos { return posAddCol(t.Right, 2) }

// TestExpr represents all nodes that form test expressions.
//
// These are [*BinaryTest], [*UnaryTest], [*ParenTest], [*ModuleTest], and [*Word].
type TestExpr interface {
	Node
	testExprNode()
}

func (*BinaryTest) testExprNode() {}
func (*UnaryTest) testExprNode()  {}
func (*ParenTest) testExprNode()  {}
func (*ModuleTest) testExprNode() {}
func (*Word) testExprNode()       {}

// BinaryTest represents a binary test expression.
type BinaryTest struct {
	OpPos Pos
	Op    BinTestOperator
	X, Y  TestExpr

	start, end Pos // see [settler]
}

func (b *BinaryTest) Pos() Pos {
	if b.start != (Pos{}) {
		return b.start
	}
	return b.X.Pos()
}
func (b *BinaryTest) End() Pos { return settledEnd(b.end, b) }
func (b *BinaryTest) settle()  { b.start, b.end = b.X.Pos(), b.lastPos() }

func (b *BinaryTest) lastPos() Pos { return b.Y.End() }

// UnaryTest represents a unary test expression. The unary operator may come
// before or after the sub-expression.
type UnaryTest struct {
	OpPos Pos
	Op    UnTestOperator
	X     TestExpr

	end Pos // see [settler]
}

func (u *UnaryTest) Pos() Pos { return u.OpPos }
func (u *UnaryTest) End() Pos { return settledEnd(u.end, u) }
func (u *UnaryTest) settle()  { u.end = u.lastPos() }

func (u *UnaryTest) lastPos() Pos { return u.X.End() }

// ParenTest represents a test expression within parentheses.
type ParenTest struct {
	Lparen, Rparen Pos

	X TestExpr
}

func (p *ParenTest) Pos() Pos { return p.Lparen }
func (p *ParenTest) End() Pos { return posAddCol(p.Rparen, 1) }

// ModuleTest represents a zsh condition which a module provides and which
// zsh looks up by name when the test runs. A prefix condition takes any
// number of arguments, like the completion conditions in [[ -prefix -c ]]
// or [[ -between 1 a b ]]; an infix one has a left operand and a single
// argument, like [[ $s -pcre-match pat ]].
//
// This node will only appear with [dialect.LangZsh].
type ModuleTest struct {
	Left *Word // nil for a prefix condition
	Name *Lit
	Args []*Word
}

func (m *ModuleTest) Pos() Pos {
	if m.Left != nil {
		return m.Left.Pos()
	}
	return m.Name.Pos()
}

func (m *ModuleTest) End() Pos {
	if len(m.Args) > 0 {
		return m.Args[len(m.Args)-1].End()
	}
	return m.Name.End()
}

// DeclClause represents a Bash declare clause.
//
// Args can contain a mix of regular and naked assignments. The naked
// assignments can represent either options or variable names.
//
// This node will only appear with [dialect.LangBash], [dialect.LangMirBSDKorn], and [dialect.LangZsh].
type DeclClause struct {
	// Variant is one of "declare", "local", "export", "readonly",
	// "typeset", or "nameref", or with [dialect.LangKsh93], a declaration command
	// created by enum or typeset -T and given a compound or array value.
	Variant *Lit
	Args    []*Assign

	// Assigns are prefix assignments like in [CallExpr.Assigns],
	// such as the "a=x" in "a=x declare b=y".
	Assigns []*Assign
}

func (d *DeclClause) Pos() Pos {
	if len(d.Assigns) > 0 {
		return d.Assigns[0].Pos()
	}
	return d.Variant.Pos()
}

func (d *DeclClause) End() Pos {
	if len(d.Args) > 0 {
		return d.Args[len(d.Args)-1].End()
	}
	return d.Variant.End()
}

// ArrayExpr represents a Bash array expression.
//
// This node will only appear with [dialect.LangBash].
type ArrayExpr struct {
	Lparen, Rparen Pos

	Elems []*ArrayElem

	// Stmts holds the list of a compound assignment with [dialect.LangKsh93], such as
	// `(a=1 b=2)` or `(typeset -i a=1; b=2)`, instead of Elems.
	Stmts []*Stmt

	Last []Comment
}

func (a *ArrayExpr) Pos() Pos { return a.Lparen }
func (a *ArrayExpr) End() Pos { return posAddCol(a.Rparen, 1) }

// ArrayElem represents a Bash array element.
//
// Index can be nil; for example, declare -a x=(value).
// Value can be nil; for example, declare -A x=([index]=).
// Finally, neither can be nil; for example, declare -A x=([index]=value)
//
// With [dialect.LangKsh93], Array may hold a nested compound or array value instead
// of Value; for example, x=( (a=1) ) or x=([index]=(a=1)).
type ArrayElem struct {
	Index    ArithmExpr
	Elems    []RefElem // [j] in [i][j]=x with [dialect.LangBash] and [dialect.LangKsh93]
	Append   bool      // [i]+=x with [dialect.LangBash] and [dialect.LangKsh93]
	Value    *Word
	Array    *ArrayExpr
	Comments []Comment
}

func (a *ArrayElem) Pos() Pos {
	switch {
	case a.Index != nil:
		return a.Index.Pos()
	case a.Array != nil:
		return a.Array.Pos()
	}
	return a.Value.Pos()
}

// open returns where the text of the element starts, with the bracket of its index.
func (a *ArrayElem) open() Pos {
	if a.Index != nil {
		return posAddCol(a.Pos(), -len(leftBrack.String()))
	}
	return a.Pos()
}

func (a *ArrayElem) End() Pos {
	switch {
	case a.Value != nil:
		return a.Value.End()
	case a.Array != nil:
		return a.Array.End()
	}
	return posAddCol(refEnd(a.Index, a.Elems), len(TextEquals))
}

// ExtGlob represents a Bash extended globbing expression. Note that these are
// parsed independently of whether or not `shopt -s extglob` has been used,
// as the parser runs statically and independently of any interpreter.
//
// Parts holds everything between the parentheses, including any nested
// parentheses and the '|' separators, as word parts, so that expansions
// like the $alts in @($alts|x) are parsed like in any other word. It is
// empty for an empty pattern, as in *().
//
// This node will only appear with [dialect.LangBash] and [dialect.LangMirBSDKorn].
type ExtGlob struct {
	OpPos  Pos
	Op     GlobOperator
	Parts  []WordPart
	Rparen Pos
}

func (e *ExtGlob) Pos() Pos { return e.OpPos }
func (e *ExtGlob) End() Pos { return posAddCol(e.Rparen, 1) }

// ProcSubst represents a Bash process substitution.
//
// This node will only appear with [dialect.LangBash].
type ProcSubst struct {
	OpPos, Rparen Pos
	Op            ProcOperator

	Stmts []*Stmt
	Last  []Comment
}

func (s *ProcSubst) Pos() Pos { return s.OpPos }
func (s *ProcSubst) End() Pos { return posAddCol(s.Rparen, 1) }

// TimeClause represents a Bash time clause. PosixFormat corresponds to the -p
// flag.
//
// This node will only appear with [dialect.LangBash] and [dialect.LangMirBSDKorn].
type TimeClause struct {
	Time        Pos
	PosixFormat bool
	Stmt        *Stmt

	end Pos // see [settler]
}

func (c *TimeClause) Pos() Pos { return c.Time }
func (c *TimeClause) End() Pos { return settledEnd(c.end, c) }
func (c *TimeClause) settle()  { c.end = c.lastPos() }

func (c *TimeClause) lastPos() Pos {
	if c.Stmt == nil {
		return posAddCol(c.Time, 4)
	}
	return c.Stmt.End()
}

// CoprocClause represents a Bash coproc clause.
//
// This node will only appear with [dialect.LangBash] and [dialect.LangZsh],
// where Name is always nil.
type CoprocClause struct {
	Coproc Pos
	Name   *Word
	Stmt   *Stmt

	end Pos // see [settler]
}

func (c *CoprocClause) Pos() Pos { return c.Coproc }
func (c *CoprocClause) End() Pos { return settledEnd(c.end, c) }
func (c *CoprocClause) settle()  { c.end = c.lastPos() }

func (c *CoprocClause) lastPos() Pos { return c.Stmt.End() }

// LetClause represents a Bash let clause.
//
// This node will only appear with [dialect.LangBash] and [dialect.LangMirBSDKorn].
type LetClause struct {
	Let   Pos
	Exprs []ArithmExpr
}

func (l *LetClause) Pos() Pos { return l.Let }
func (l *LetClause) End() Pos { return l.Exprs[len(l.Exprs)-1].End() }

// BraceExp represents a Bash brace expression, such as "{a,f}" or "{1..10}".
//
// This node will only appear as a result of [SplitBraces].
type BraceExp struct {
	Lbrace, Rbrace Pos

	Sequence bool // {x..y[..incr]} instead of {x,y[,...]}
	Elems    []*Word
}

func (b *BraceExp) Pos() Pos { return b.Lbrace }
func (b *BraceExp) End() Pos { return posAddCol(b.Rbrace, 1) }

// TestDecl represents the declaration of a Bats test function.
type TestDecl struct {
	Position Pos
	// Description holds the words of the test's name, every word up to the
	// `{` opening the body, as Bats reads a name like `@test a b c {`.
	// It holds at least one word.
	Description []*Word
	Body        *Stmt
}

func (f *TestDecl) Pos() Pos { return f.Position }
func (f *TestDecl) End() Pos { return f.Body.End() }
