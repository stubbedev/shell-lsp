package parser

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/builtin/getopt"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type optionArgument = getopt.Argument[*syntax.Word]

var assigningBuiltins = map[string]map[string]Attr{
	"read":      {"-a": AttrArray},
	"mapfile":   nil,
	"readarray": nil,
	"printf":    {"-v": 0},
	"wait":      {"-p": 0},
}

func (b *builder) builtinAssignments(call *syntax.CallExpr, name string, args []*syntax.Word) {
	if name == "getopts" {
		if len(args) >= 2 {
			b.argumentDefinition(call, optionArgument{Word: args[1]}, 0)
		}
		return
	}
	targets, assigns := assigningBuiltins[name]
	if !assigns {
		return
	}
	parsed := getopt.Parse(getopt.Commands[name], args, Literal)
	for _, opt := range parsed.Options {
		if attrs, assigns := targets[opt.Name]; assigns && opt.Argument != nil {
			b.argumentDefinition(call, *opt.Argument, attrs)
		}
	}
	switch name {
	case "mapfile", "readarray":
		if len(parsed.Operands) > 0 {
			b.argumentDefinition(call, optionArgument{Word: parsed.Operands[0]}, AttrArray)
		}
	case "read":
		for _, w := range parsed.Operands {
			if lit, ok := singleLit(w); ok && strings.Contains(lit, "[") {
				// A subscripted name only assigns that element, which
				// shellcheck does not count as assigning the array either.
				continue
			}
			b.argumentDefinition(call, optionArgument{Word: w}, 0)
		}
	}
}

func (b *builder) argumentDefinition(call *syntax.CallExpr, arg optionArgument, attrs Attr) {
	value, ok := arg.Text(Literal)
	if !ok || len(arg.Word.Parts) != 1 {
		return
	}
	if p, ok := parameterAt(value, nameStart(arg.Word)+arg.Offset, attrs); ok {
		b.builtinDefinition(call, p, b.span(arg.Word))
	}
}

func (b *builder) builtinDefinition(call *syntax.CallExpr, p namedParameter, span textspan.Span) {
	b.index.Definitions = append(b.index.Definitions, Definition{
		Name:     p.name,
		NameSpan: p.span,
		Span:     span,
		Kind:     DefBuiltin,
		Attrs:    p.attrs,
		Within:   b.scope(),
		Node:     call,
	})
}

func (b *builder) namedOperands(call *syntax.CallExpr, name string, args []*syntax.Word) {
	parse, ok := dialectNameCommands[b.dialect][name]
	if !ok {
		return
	}
	operands := parse(args)
	for _, p := range operands.reads {
		b.reference(p.name, p.span, ValueRead)
	}
	for _, p := range operands.assigns {
		b.builtinDefinition(call, p, p.span)
	}
	if len(operands.command) == 0 {
		return
	}
	if inner, ok := Literal(operands.command[0]); ok {
		b.namedOperands(call, inner, operands.command[1:])
	}
}

type declVariant struct {
	attrs  Attr
	local  bool
	scoped bool
	types  bool
}

var declVariants = map[string]declVariant{
	"declare":  {scoped: true},
	"typeset":  {scoped: true},
	"local":    {local: true},
	"export":   {attrs: AttrExport},
	"readonly": {attrs: AttrReadonly},
	"nameref":  {attrs: AttrNameref, scoped: true},
	"integer":  {attrs: AttrInteger, scoped: true},
	"float":    {scoped: true},
	"enum":     {types: true},
}

func (b *builder) assigns(assigns []*syntax.Assign, kind DefinitionKind) {
	for _, assign := range assigns {
		b.assign(assign, kind, declFlags{}, false)
	}
}

func (b *builder) declaration(n *syntax.DeclClause) {
	variant := declVariants[n.Variant.Value]
	b.index.Commands = append(b.index.Commands, Command{
		Name:     n.Variant.Value,
		NameSpan: b.span(n.Variant),
		Span:     b.span(n),
		Within:   b.scope(),
	})
	if b.compounds > 0 {
		return
	}
	b.assigns(n.Assigns, DefCommandEnv)
	flags := variant.flags()
	for _, arg := range n.Args {
		if arg.Name == nil {
			flags = b.declarationWord(variant, flags, arg.Value)
			continue
		}
		if !flags.namesVariables() {
			continue
		}
		b.assign(arg, DefDeclare, flags, variant.isLocal(b.scope(), flags.global))
	}
}

func (b *builder) declarationWords(variant declVariant, args []*syntax.Word) {
	flags := variant.flags()
	for _, arg := range args {
		flags = b.declarationWord(variant, flags, arg)
	}
}

func (b *builder) declarationWord(variant declVariant, flags declFlags, arg *syntax.Word) declFlags {
	value, literal := Literal(arg)
	if literal && (strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+")) {
		return b.applyFlags(flags, value)
	}
	if !literal {
		lead, ok := arg.Parts[0].(*syntax.Lit)
		if !ok || !strings.Contains(lead.Value, "=") {
			return flags
		}
		value = lead.Value
	}
	name, _, _ := strings.Cut(value, "=")
	if !flags.namesVariables() || !IsName(name) {
		return flags
	}
	start := nameStart(arg)
	b.index.Definitions = append(b.index.Definitions, Definition{
		Name:     name,
		NameSpan: textspan.Span{Start: start, End: start + len(name)},
		Span:     b.span(arg),
		Kind:     DefDeclare,
		Attrs:    flags.attrs,
		Cleared:  flags.cleared,
		Local:    variant.isLocal(b.scope(), flags.global),
		Within:   b.scope(),
		Node:     arg,
	})
	return flags
}

func nameStart(w *syntax.Word) int {
	start := offset(w.Pos())
	switch w.Parts[0].(type) {
	case *syntax.SglQuoted, *syntax.DblQuoted:
		return start + 1
	}
	return start
}

func (v declVariant) flags() declFlags {
	return declFlags{attrs: v.attrs, definesType: v.types}
}

func (v declVariant) isLocal(scope ScopeID, global bool) bool {
	if v.local {
		return true
	}
	return v.scoped && scope != FileScope && !global
}

type declFlags struct {
	attrs       Attr
	cleared     Attr
	global      bool
	inspects    bool
	definesType bool
}

func (f declFlags) namesVariables() bool { return !f.inspects && !f.definesType }

var flagAttrs = map[rune]Attr{
	'a': AttrArray, 'A': AttrAssoc, 'x': AttrExport, 'r': AttrReadonly, 'i': AttrInteger, 'n': AttrNameref,
	'u': AttrTransformed, 'l': AttrTransformed, 'L': AttrTransformed, 'R': AttrTransformed, 'Z': AttrTransformed,
	'U': AttrTransformed, 'E': AttrTransformed, 'F': AttrTransformed,
}

func (b *builder) applyFlags(f declFlags, word string) declFlags {
	set := strings.HasPrefix(word, "-")
	if !set && !strings.HasPrefix(word, "+") {
		return f
	}
	for _, flag := range word[1:] {
		attr, isAttr := flagAttrs[flag]
		switch {
		case flag == 'g':
			f.global = set
		case flag == 'f' || flag == 'p' || flag == 'F' && b.lang.In(dialect.LangBashLike):
			f.inspects = set
		case flag == 'T' && b.lang == dialect.LangKsh93:
			f.definesType = set
		case !isAttr:
		case set:
			f.attrs |= attr
			f.cleared &^= attr
		default:
			f.cleared |= attr
			f.attrs &^= attr
		}
	}
	return f
}

func (b *builder) assign(n *syntax.Assign, kind DefinitionKind, flags declFlags, local bool) {
	if n.Name == nil {
		return
	}
	if root, _, member := strings.Cut(n.Name.Value, "."); member && IsName(root) {
		b.referenceStart(n.Name, root, ValueRead)
		return
	}
	if !IsName(n.Name.Value) {
		return
	}
	attrs := flags.attrs
	if n.Array != nil && !compound(n.Array) && !attrs.Has(AttrAssoc) {
		attrs |= AttrArray
	}
	b.index.Definitions = append(b.index.Definitions, Definition{
		Name:     n.Name.Value,
		NameSpan: b.span(n.Name),
		Span:     b.span(n),
		Kind:     kind,
		Attrs:    attrs,
		Cleared:  flags.cleared,
		Local:    local,
		Within:   b.scope(),
		Value:    assignedWord(n),
		Node:     n,
	})
}

func (b *builder) forClause(n *syntax.ForClause) {
	iter, ok := n.Loop.(*syntax.WordIter)
	if !ok {
		return
	}
	for _, name := range LoopNames(iter) {
		if name == nil || !IsName(name.Value) {
			continue
		}
		b.index.Definitions = append(b.index.Definitions, Definition{
			Name:     name.Value,
			NameSpan: b.span(name),
			Span:     b.span(iter),
			Kind:     DefLoop,
			Within:   b.scope(),
			Node:     iter,
		})
	}
}

func (b *builder) coproc(n *syntax.CoprocClause) {
	name, ok := Literal(n.Name)
	if !ok || !IsName(name) {
		return
	}
	span := b.span(n.Name)
	b.index.Definitions = append(b.index.Definitions, Definition{
		Name:     name,
		NameSpan: span,
		Span:     textspan.Span{Start: offset(n.Pos()), End: span.End},
		Kind:     DefBuiltin,
		Attrs:    AttrArray,
		Within:   b.scope(),
		Node:     n,
	})
}
