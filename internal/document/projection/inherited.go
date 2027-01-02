package projection

import (
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelldocs"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const continuation = "\\\n"

// Inherited holds the variables which a host passes to its scripts. Every
// script gets assignments for the ones it names and for the ones a shell reads
// by itself, as all of them in each script grow with the square of the file.
type Inherited struct {
	parent   *Inherited
	names    map[string]bool
	order    []string
	implicit []string
}

// Prelude is what a host runs or sets before a script of its own.
type Prelude struct {
	Options   string
	Inherited *Inherited
	Value     string
}

// inheritance says which names reach the script whose prelude is a span: the
// first ones of its own scope, which may grow after it, and all of the parents.
type inheritance struct {
	span  int
	scope *Inherited
	own   int
}

// OpenSubshell starts a subshell with assignments for what script reads.
func (b *Builder) OpenSubshell(at int, p Prelude, script string) {
	b.inherits = append(b.inherits, inheritance{span: len(b.spans), scope: p.Inherited, own: len(p.Inherited.order)})
	b.Opaque(at, at, subshellOpen+p.Options+p.Inherited.assignments(script, p.Value))
}

// InheritedNames returns every name a host passes to the script at offset, also
// the ones which the script does not mention.
func (m *Map) InheritedNames(offset ProjOffset) []string {
	script := m.ScriptOf(offset)
	if script == len(m.scripts) {
		return nil
	}
	i := sort.Search(len(m.inherits), func(i int) bool { return m.spans[m.inherits[i].span].proj > offset })
	if i == 0 || int(m.spans[m.inherits[i-1].span].proj) < m.scripts[script].Start {
		return nil
	}
	at := m.inherits[i-1]
	names := slices.Clone(at.scope.order[:at.own])
	for outer := at.scope.parent; outer != nil; outer = outer.parent {
		names = append(names, outer.order...)
	}
	return names
}

func Inherit(names []string) *Inherited {
	i := &Inherited{}
	for _, name := range names {
		i.Add(name)
	}
	return i
}

func (i *Inherited) Child() *Inherited {
	if i != nil && len(i.names) == 0 {
		return i.parent.Child()
	}
	child := &Inherited{parent: i}
	if i != nil {
		child.implicit = slices.Clip(i.implicit)
	}
	return child
}

func (i *Inherited) Add(name string) {
	if i.has(name) {
		return
	}
	if i.names == nil {
		i.names = map[string]bool{}
	}
	i.names[name] = true
	i.order = append(i.order, name)
	if implicit(name) {
		i.implicit = append(i.implicit, name)
	}
}

func (i *Inherited) has(name string) bool {
	for at := i; at != nil; at = at.parent {
		if at.names[name] {
			return true
		}
	}
	return false
}

func implicit(name string) bool {
	return slices.ContainsFunc([]dialect.Dialect{dialect.Zsh, dialect.Ksh}, func(d dialect.Dialect) bool {
		return shelldocs.KnownParameters(dialect.Shell{Dialect: d}).Has(name)
	})
}

func (i *Inherited) assignments(script, value string) string {
	if len(i.names) == 0 && i.parent == nil {
		return ""
	}
	read := slices.Clone(i.implicit)
	read = i.appendRead(read, script)
	if strings.Contains(script, continuation) {
		read = i.appendRead(read, unfolded(script))
	}
	slices.Sort(read)
	var sb strings.Builder
	for _, name := range slices.Compact(read) {
		sb.WriteString(name)
		sb.WriteString("=" + value + "\n")
	}
	return sb.String()
}

func (i *Inherited) appendRead(read []string, script string) []string {
	for at := 0; at < len(script); at++ {
		if !char.NameStart(script[at]) {
			continue
		}
		start := at
		for at < len(script) && char.NameChar(script[at]) {
			at++
		}
		if name := script[start:at]; i.has(name) {
			read = append(read, name)
		}
	}
	return read
}

func unfolded(script string) string {
	var sb strings.Builder
	for {
		before, after, folded := strings.Cut(script, continuation)
		sb.WriteString(before)
		if !folded {
			return sb.String()
		}
		script = strings.TrimLeft(after, " \t")
	}
}
