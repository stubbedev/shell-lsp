package makefile

import (
	"sort"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Span = textspan.Span

type Word struct {
	Text string
	Span Span
	Expr Expr
}

type Assignment struct {
	Name      Word
	Op        string
	Keyword   Span
	Value     Expr
	Modifiers []Word
	Targets   []Word
	Span      Span
	Define    bool
	Deferred  bool
	Readings  []*Reading
	End       Span
}

type Reading struct {
	From         int
	Text         string
	Value        Expr
	Fragments    []Fragment
	Unexpanded   []Span
	Unterminated []int
}

type Fragment struct {
	Assignment *Assignment
	Start      int
}

type RecipeLine struct {
	Span   Span
	Inline bool
	Expr   Expr
}

type Rule struct {
	Targets       []Word
	Prereqs       []Word
	OrderOnly     []Word
	Patterns      []Word
	DoubleColon   bool
	Grouped       bool
	Colon         int
	Header        Span
	Recipe        []RecipeLine
	Span          Span
	NoTargets     bool
	MayBeUpToDate bool
	OnThisMachine bool
}

func (r *Rule) Pattern() bool {
	return len(r.Patterns) == 0 && len(r.Targets) > 0 && hasPercent(r.Targets[0].Text)
}

func hasPercent(s string) bool {
	for i := range len(s) {
		if s[i] == char.Percent && (i-len(strings.TrimRight(s[:i], `\`)))%2 == 0 {
			return true
		}
	}
	return false
}

type IncludeKind uint8

const (
	IncludeRequired IncludeKind = iota
	IncludeOptional
)

type Include struct {
	Keyword Word
	Files   []Word
	Kind    IncludeKind
	Span    Span
}

type Directive struct {
	Keyword Word
	Names   []Word
	Args    Expr
	Span    Span
}

type Conditional struct {
	Open   Directive
	Else   []Directive
	End    *Directive
	Span   Span
	Broken bool
}

type Error struct {
	Span    Span
	Message string
	Kind    ErrorKind
}

type ErrorKind uint8

const (
	ErrSyntax ErrorKind = iota
	ErrConditional
	ErrDefine
	ErrRecipePrefix
	ErrRecipeOutsideRule
	ErrUnterminated
	ErrDeferredUnterminated
	ErrPatternUnterminated
	ErrPatternMismatch
)

type File struct {
	Text         string
	Assignments  []*Assignment
	Rules        []*Rule
	Includes     []*Include
	Directives   []*Directive
	Conditionals []*Conditional
	Expressions  []Expr
	Comments     []Span
	Errors       []Error
	ExportAll    bool

	values   settledValues
	lines    *textline.Table
	assigned map[string][]*Assignment
	targeted map[string][]*Assignment
	computed bool
	declared map[string][]int
}

func newFile(text string) *File {
	return &File{Text: text, lines: textline.NewTable(text), assigned: map[string][]*Assignment{}, targeted: map[string][]*Assignment{}, declared: map[string][]int{}}
}

func (f *File) addAssignment(a *Assignment) {
	f.Assignments = append(f.Assignments, a)
	f.assigned[a.Name.Text] = append(f.assigned[a.Name.Text], a)
	if len(a.Targets) > 0 {
		key := a.targetKey()
		f.targeted[key] = append(f.targeted[key], a)
	}
	f.computed = f.computed || len(a.Targets) == 0 && a.Name.Expr.Dynamic()
}

// AssignedLike lists the assignments of the same name to the same targets, and
// for one without targets all of the name.
func (f *File) assignedLike(a *Assignment) []*Assignment {
	if len(a.Targets) > 0 {
		return f.targeted[a.targetKey()]
	}
	return f.assigned[a.Name.Text]
}

func (a *Assignment) targetKey() string {
	var key strings.Builder
	key.WriteString(a.Name.Text)
	for _, t := range a.Targets {
		key.WriteByte(0)
		key.WriteString(fileName(t.Text))
	}
	return key.String()
}

func (f *File) addDirective(d *Directive) {
	f.Directives = append(f.Directives, d)
	for _, n := range d.Names {
		f.declared[n.Text] = append(f.declared[n.Text], d.Span.Start)
	}
}

func (f *File) declares(name string, from, to int) bool {
	starts := f.declared[name]
	i := sort.SearchInts(starts, from)
	return i < len(starts) && starts[i] < to
}

func (f *File) line(offset int) int { return f.lines.Line(offset) }
