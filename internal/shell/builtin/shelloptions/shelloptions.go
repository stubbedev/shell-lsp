package shelloptions

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Options struct {
	Allexport      bool
	Errexit        bool
	Pipefail       bool
	InheritErrexit bool
	Lastpipe       bool
	Execfail       bool
	GlobSubst      bool
	ShWordSplit    bool
	ExtendedGlob   bool
	KshGlob        bool
	NoBareGlobQual bool
	ExtGlob        bool
	GlobStar       bool
	NoCaseMatch    bool
	NoCaseGlob     bool
	Noglob         bool
	NullGlob       bool
	FailGlob       bool
	NoPatsubAmp    bool
	RematchPCRE    bool
	Dynamic        bool
}

type StrictMode struct {
	Errexit  bool
	Nounset  bool
	Pipefail bool
}

func StrictModeOf(tree *parser.Tree) StrictMode {
	shebang := shebangOptionChanges(tree.Text(), tree.Shell)
	m := StrictMode{Errexit: turnsOn(shebang, "errexit"), Nounset: turnsOn(shebang, "nounset"), Pipefail: turnsOn(shebang, "pipefail")}
	for _, c := range tree.Commands {
		if m.Errexit && m.Nounset && m.Pipefail {
			break
		}
		set := StrictModeSetBy(c.Name, c.Args, tree.Shell)
		m = StrictMode{Errexit: m.Errexit || set.Errexit, Nounset: m.Nounset || set.Nounset, Pipefail: m.Pipefail || set.Pipefail}
	}
	return m
}

func StrictModeSetBy(command string, args []*syntax.Word, s dialect.Shell) StrictMode {
	changes := optionChanges(command, args, s)
	return StrictMode{Errexit: turnsOn(changes, "errexit"), Nounset: turnsOn(changes, "nounset"), Pipefail: turnsOn(changes, "pipefail")}
}

type optionChange struct {
	name string
	on   bool
}

func turnsOn(changes []optionChange, name string) bool {
	return slices.Contains(changes, optionChange{name: name, on: true})
}

func unwrap(command string, args []*syntax.Word) (string, []*syntax.Word) {
	for (command == "builtin" || command == "command") && len(args) > 0 {
		inner, ok := parser.Literal(args[0])
		if !ok {
			return "", nil
		}
		command, args = inner, args[1:]
	}
	return command, args
}

func optionCommand(name string) bool {
	switch name {
	case "set", "shopt", "setopt", "unsetopt", "emulate":
		return true
	}
	return false
}

func mayChangeOptions(name string) bool {
	return optionCommand(name) || name == "builtin" || name == "command"
}

func setsUnknownOptions(command string, args []*syntax.Word) bool {
	command, args = unwrap(command, args)
	return optionCommand(command) && slices.ContainsFunc(args, func(w *syntax.Word) bool {
		_, ok := parser.Literal(w)
		return !ok
	})
}

func optionChanges(command string, args []*syntax.Word, s dialect.Shell) []optionChange {
	command, args = unwrap(command, args)
	switch command {
	case "set":
		return setOptionChanges(args, s)
	case "shopt":
		return shoptOptionChanges(args)
	case "setopt", "unsetopt":
		var changes []optionChange
		for _, a := range args {
			if lit, ok := parser.Literal(a); ok && !strings.HasPrefix(lit, "-") {
				changes = append(changes, optionChange{name: zshOption(lit, command == "unsetopt"), on: true})
			}
		}
		return changes
	case "emulate":
		return emulateOptionChanges(args)
	}
	return nil
}

func setOptionChanges(args []*syntax.Word, s dialect.Shell) []optionChange {
	words := make([]string, 0, len(args))
	for _, a := range args {
		lit, ok := parser.Literal(a)
		if !ok {
			break
		}
		words = append(words, lit)
	}
	return setWordChanges(words, s)
}

func setWordChanges(words []string, s dialect.Shell) []optionChange {
	var changes []optionChange
	var owed []bool
	for _, word := range words {
		if len(owed) > 0 {
			changes = append(changes, optionChange{name: optionName(word), on: owed[0]})
			owed = owed[1:]
			continue
		}
		if len(word) < 2 || (word[0] != char.Minus && word[0] != char.Plus) || word == "--" {
			return changes
		}
		on := word[0] == char.Minus
		for i := 1; i < len(word); i++ {
			if word[i] == 'o' {
				owed = append(owed, on)
			} else if name, ok := shelldocs.SetLetter(word[i], s); ok {
				changes = append(changes, optionChange{name: name, on: on})
			}
		}
	}
	return changes
}

func shoptOptionChanges(args []*syntax.Word) []optionChange {
	var names []string
	on, changing := false, false
	for _, a := range args {
		lit, ok := parser.Literal(a)
		if !ok {
			return nil
		}
		if len(lit) > 1 && lit[0] == char.Minus {
			if strings.ContainsRune(lit, 's') {
				on, changing = true, true
			}
			if strings.ContainsRune(lit, 'u') {
				on, changing = false, true
			}
			continue
		}
		names = append(names, optionName(lit))
	}
	if !changing {
		return nil
	}
	changes := make([]optionChange, len(names))
	for i, name := range names {
		changes[i] = optionChange{name: name, on: on}
	}
	return changes
}

var shEmulation = []string{"globsubst", "shwordsplit", "nobareglobqual"}

var emulations = map[string][]string{
	"sh":   shEmulation,
	"bash": shEmulation,
	"ksh":  append(slices.Clip(shEmulation), "kshglob"),
}

func emulateOptionChanges(args []*syntax.Word) []optionChange {
	var changes []optionChange
	for i := 0; i < len(args); i++ {
		lit, ok := parser.Literal(args[i])
		if !ok {
			return changes
		}
		switch {
		case lit == "-o" || lit == "+o":
			if i+1 < len(args) {
				if name, ok := parser.Literal(args[i+1]); ok {
					changes = append(changes, optionChange{name: zshOption(name, lit == "+o"), on: true})
				}
				i++
			}
		case strings.HasPrefix(lit, "-"):
		default:
			for _, name := range emulations[lit] {
				changes = append(changes, optionChange{name: name, on: true})
			}
		}
	}
	return changes
}

func optionName(word string) string {
	return strings.ToLower(strings.ReplaceAll(word, "_", ""))
}

func zshOption(word string, unset bool) string {
	name := optionName(word)
	if !unset {
		return name
	}
	if rest, ok := strings.CutPrefix(name, "no"); ok {
		return rest
	}
	return "no" + name
}

type PerShell struct {
	tree    *parser.Tree
	base    Options
	changes []shellChange
	shells  []Options
}

type shellChange struct {
	command parser.Command
	shell   parser.ShellID
	changes []optionChange
	dynamic bool
}

type Effect struct {
	changes []optionChange
	dynamic bool
}

func EffectOf(trees ...*parser.Tree) Effect {
	var e Effect
	for _, tree := range trees {
		for _, c := range tree.Commands {
			if !mayChangeOptions(c.Name) || tree.ShellAt(c.Span.Start) != parser.FileShell {
				continue
			}
			for _, change := range optionChanges(c.Name, c.Args, tree.Shell) {
				if !slices.Contains(e.changes, change) {
					e.changes = append(e.changes, change)
				}
			}
			e.dynamic = e.dynamic || setsUnknownOptions(c.Name, c.Args)
		}
	}
	return e
}

func Scan(tree *parser.Tree, sourced map[textspan.Span]Effect) PerShell {
	p := PerShell{tree: tree, base: Options{ExtendedGlob: tree.Dialect == dialect.Zsh && dialect.CompletionFile(tree.Text())}}
	for _, change := range shebangOptionChanges(tree.Text(), tree.Shell) {
		p.base.apply(change)
	}
	for _, c := range tree.Commands {
		changes, dynamic := commandOptions(c, tree.Shell, sourced)
		if len(changes) > 0 || dynamic {
			p.changes = append(p.changes, shellChange{command: c, shell: tree.ShellAt(c.Span.Start), changes: changes, dynamic: dynamic})
		}
	}
	p.shells = p.perShell()
	return p
}

func commandOptions(c parser.Command, s dialect.Shell, sourced map[textspan.Span]Effect) ([]optionChange, bool) {
	if c.IsSourceBuiltin() {
		effect := sourced[c.Span]
		return effect.changes, effect.dynamic
	}
	if !mayChangeOptions(c.Name) {
		return nil, false
	}
	return optionChanges(c.Name, c.Args, s), setsUnknownOptions(c.Name, c.Args)
}

func (p PerShell) perShell() []Options {
	if len(p.changes) == 0 {
		return nil
	}
	own := make([][]int, len(p.tree.Shells))
	for i, c := range p.changes {
		own[c.shell] = append(own[c.shell], i)
	}
	options := make([]Options, len(p.tree.Shells))
	for i := range options {
		inherited := p.base
		if shell := parser.ShellID(i); shell != parser.FileShell {
			inherited = options[p.tree.Shells[shell].Parent]
		}
		options[i] = p.applied(inherited, own[i])
	}
	return options
}

// applied adds changes to the options a shell inherits. A change only ever
// turns a field on, so their order does not matter.
func (p PerShell) applied(opts Options, changes []int) Options {
	for _, at := range changes {
		c := p.changes[at]
		opts.Dynamic = opts.Dynamic || c.dynamic
		for _, change := range c.changes {
			opts.apply(change)
		}
	}
	return opts
}

func (p PerShell) At(offset int) Options {
	if p.shells == nil {
		return p.base
	}
	return p.shells[p.tree.ShellAt(offset)]
}

// Enablers holds, for every shell of a script, which of the commands that turn
// an option on there ends first.
type Enablers struct {
	tree  *parser.Tree
	first []*parser.Command
}

func (p PerShell) Enablers(name string) Enablers {
	e := Enablers{tree: p.tree, first: make([]*parser.Command, len(p.tree.Shells))}
	for i := range p.changes {
		if c := &p.changes[i]; turnsOn(c.changes, name) {
			e.add(c.shell, &c.command)
		}
	}
	for i := int(parser.FileShell) + 1; i < len(e.first); i++ {
		if inherited := e.first[p.tree.Shells[i].Parent]; inherited != nil {
			e.add(parser.ShellID(i), inherited)
		}
	}
	return e
}

func (e Enablers) add(shell parser.ShellID, command *parser.Command) {
	if first := e.first[shell]; first == nil || command.Span.End < first.Span.End {
		e.first[shell] = command
	}
}

func (e Enablers) FirstAt(offset int) (parser.Command, bool) {
	first := e.first[e.tree.ShellAt(offset)]
	if first == nil {
		return parser.Command{}, false
	}
	return *first, true
}

func (o *Options) apply(change optionChange) {
	if !change.on {
		if change.name == "patsubreplacement" {
			o.NoPatsubAmp = true
		}
		return
	}
	switch change.name {
	case "allexport":
		o.Allexport = true
	case "errexit":
		o.Errexit = true
	case "pipefail":
		o.Pipefail = true
	case "inheriterrexit", "posix":
		o.InheritErrexit = true
	case "lastpipe":
		o.Lastpipe = true
	case "execfail":
		o.Execfail = true
	case "globsubst":
		o.GlobSubst = true
	case "shwordsplit":
		o.ShWordSplit = true
	case "extendedglob":
		o.ExtendedGlob = true
	case "kshglob":
		o.KshGlob = true
	case "nobareglobqual":
		o.NoBareGlobQual = true
	case "extglob":
		o.ExtGlob = true
	case "globstar":
		o.GlobStar = true
	case "nocasematch":
		o.NoCaseMatch = true
	case "nocaseglob":
		o.NoCaseGlob = true
	case "noglob":
		o.Noglob = true
	case "nullglob":
		o.NullGlob = true
	case "failglob":
		o.FailGlob = true
	case "rematchpcre":
		o.RematchPCRE = true
	}
}

func shebangOptionChanges(text string, s dialect.Shell) []optionChange {
	found, ok := InvokeShebang(text)
	if !ok {
		return nil
	}
	return found.Flags.changes(s)
}
