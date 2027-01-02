package parser

import (
	"fmt"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/scan"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type ScopeID int

const FileScope ScopeID = 0

type Scope struct {
	Span   textspan.Span
	Parent ScopeID
}

type ShellID int

const FileShell ShellID = 0

type Shell struct {
	Span   textspan.Span
	Parent ShellID
}

type Function struct {
	Name      string
	NameSpan  textspan.Span
	Span      textspan.Span
	Body      ScopeID
	Within    ScopeID
	Namespace string
	Doc       string
	Decl      *syntax.FuncDecl
}

func (f Function) NamesArgZero(d dialect.Dialect) bool {
	switch d {
	case dialect.Zsh:
		return true
	case dialect.Ksh:
		return f.Decl != nil && f.Decl.RsrvWord
	case dialect.Bash, dialect.Posix, dialect.Dash, dialect.Busybox:
		return false
	}
	panic(fmt.Sprintf("parser: unknown dialect %d", d))
}

type DefinitionKind uint8

const (
	DefAssign DefinitionKind = iota
	DefCommandEnv
	DefDeclare
	DefLoop
	DefArithmetic
	DefBuiltin
	DefDescriptor
)

type Attr uint8

const (
	AttrArray Attr = 1 << iota
	AttrAssoc
	AttrExport
	AttrReadonly
	AttrInteger
	AttrNameref
	AttrTransformed
)

func (a Attr) Has(flag Attr) bool { return a&flag != 0 }

type Definition struct {
	Name     string
	NameSpan textspan.Span
	Span     textspan.Span
	Kind     DefinitionKind
	Attrs    Attr
	Cleared  Attr
	Local    bool
	Within   ScopeID
	Value    *syntax.Word
	Node     syntax.Node
}

func (d *Definition) AssignsElement() bool {
	switch n := d.Node.(type) {
	case *syntax.Assign:
		return n.Index != nil
	case *syntax.BinaryArithm:
		_, element := ArithmeticElement(n.X)
		return element
	case *syntax.UnaryArithm:
		_, element := ArithmeticElement(n.X)
		return element
	}
	return false
}

type Reference struct {
	Name   string
	Span   textspan.Span
	Within ScopeID
	Role   ReadRole
}

type Command struct {
	Name     string
	NameSpan textspan.Span
	Span     textspan.Span
	Args     []*syntax.Word
	Within   ScopeID
}

type Redirect struct {
	Op     syntax.RedirOperator
	OpSpan textspan.Span
	Span   textspan.Span
	Target textspan.Span
}

type Comment struct {
	Span textspan.Span
	Text string
}

type Keyword struct {
	Name string
	Span textspan.Span
}

type Test struct {
	Name     string
	Segments []string
	NameSpan textspan.Span
	Span     textspan.Span
}

func (t Test) Literal() bool { return len(t.Segments) == 1 }

type Index struct {
	Scopes      []Scope
	Shells      []Shell
	Functions   []Function
	Definitions []Definition
	References  []Reference
	Commands    []Command
	Redirects   []Redirect
	Heredocs    []Heredoc
	Comments    []Comment
	Keywords    []Keyword
	Tests       []Test
	Statements  int

	// ComputedFunctions are the declarations with a name that an expansion
	// computes, whether or not Functions lists them under another one.
	ComputedFunctions []*syntax.FuncDecl

	expansionWords map[*syntax.Lit]*syntax.Word

	bindings             map[binding]uint32
	definitionsByBinding groups
	attrsByBinding       []Attr
	attrsByName          map[string]Attr
	definitionsByScope   groups
	localScopes          map[string][]ScopeID
	functionsByName      map[string]int
	functionsByBody      map[ScopeID]int
}

func IsDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if !char.Digit(s[i]) {
			return false
		}
	}
	return true
}

func IsName(s string) bool {
	return s != "" && char.NameStart(s[0]) && scan.All(s, char.NameChar)
}
