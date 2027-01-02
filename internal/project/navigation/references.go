package navigation

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/scan"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var (
	ErrNoSymbol     = errors.New("no symbol at this position")
	ErrNotRenamable = errors.New("symbol cannot be renamed")
	ErrInvalidName  = errors.New("invalid name")
	ErrNameConflict = errors.New("name already in use")
)

const functionNamePunctuation = ".:-"

type Kind uint8

const (
	KindFunction Kind = iota
	KindVariable
)

func (k Kind) String() string {
	switch k {
	case KindFunction:
		return "function"
	case KindVariable:
		return "variable"
	}
	panic(fmt.Sprintf("navigation: unknown symbol kind %d", k))
}

func (k Kind) ValidName(name string) bool {
	switch k {
	case KindFunction:
		return validFunctionName(name)
	case KindVariable:
		return parser.IsName(name)
	}
	panic(fmt.Sprintf("navigation: unknown symbol kind %d", k))
}

func validFunctionName(name string) bool {
	return name != "" && parser.IsName(name[:1]) && scan.All(name, func(c byte) bool {
		return char.NameChar(c) || strings.IndexByte(functionNamePunctuation, c) >= 0
	})
}

type Symbol struct {
	Name    string
	Kind    Kind
	Binding *parser.ScopeID
	Path    string
	Span    textspan.Span
}

func (s Symbol) boundAs(scope parser.ScopeID, local bool) bool {
	if s.Binding == nil {
		return !local
	}
	return local && scope == *s.Binding
}

type Occurrence struct {
	File        *workspace.File
	Span        textspan.Span
	Write       bool
	Declaration bool
}

func SymbolAt(file *workspace.File, offset int) (Symbol, bool) {
	tree := file.Tree
	hit, ok := tree.SymbolAt(offset)
	if !ok {
		return Symbol{}, false
	}
	sym := Symbol{Name: hit.Name, Kind: KindFunction, Path: file.Path, Span: hit.Span}
	if hit.Kind != parser.HitVariable {
		return sym, true
	}
	sym.Kind = KindVariable
	if scope, local := tree.Binding(hit.Name, tree.ScopeAt(offset)); local {
		sym.Binding = &scope
	}
	return sym, true
}

func pathsOf(files []*workspace.File) map[string]bool {
	paths := make(map[string]bool, len(files))
	for _, f := range files {
		paths[f.Path] = true
	}
	return paths
}

func Group(ctx context.Context, file *workspace.File, env Env, files WorkspaceFiles) ([]*workspace.File, error) {
	group := append([]*workspace.File{file}, Chain(file, env)...)
	if files == nil {
		return group, nil
	}
	candidates, err := files(ctx)
	if err != nil {
		return nil, err
	}
	members := pathsOf(group)
	reaching := reachingWithin(maxChain, file.Path, candidates, env)
	for _, other := range candidates {
		if members[other.Path] || !reaching[other.Path] {
			continue
		}
		if slices.ContainsFunc(Chain(other, env), func(f *workspace.File) bool { return f.Path == file.Path }) {
			members[other.Path] = true
			group = append(group, other)
		}
	}
	return group, nil
}

// reachingWithin finds the files that source path over at most steps others.
func reachingWithin(steps int, path string, candidates []*workspace.File, env Env) map[string]bool {
	sourcing := map[string][]string{}
	known := pathsOf(candidates)
	for queue := slices.Clone(candidates); len(queue) > 0; {
		f := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, ref := range Sources(f, env) {
			if ref.Target == nil {
				continue
			}
			sourcing[ref.Target.Path] = append(sourcing[ref.Target.Path], f.Path)
			if !known[ref.Target.Path] {
				known[ref.Target.Path] = true
				queue = append(queue, ref.Target)
			}
		}
	}
	reaching := map[string]bool{}
	next := sourcing[path]
	for range steps {
		if len(next) == 0 {
			break
		}
		var found []string
		for _, f := range next {
			if !reaching[f] {
				reaching[f] = true
				found = append(found, sourcing[f]...)
			}
		}
		next = found
	}
	return reaching
}

func Occurrences(sym Symbol, group []*workspace.File) []Occurrence {
	var out []Occurrence
	for _, f := range group {
		if sym.Binding != nil && f.Path != sym.Path {
			continue
		}
		out = append(out, occurrencesIn(sym, f)...)
	}
	return mergeOccurrences(out)
}

func occurrencesIn(sym Symbol, f *workspace.File) []Occurrence {
	tree := f.Tree
	var out []Occurrence
	if sym.Kind == KindFunction {
		for _, fn := range tree.Functions {
			if fn.Name == sym.Name {
				out = append(out, Occurrence{File: f, Span: fn.NameSpan, Write: true, Declaration: true})
			}
		}
		for _, cmd := range tree.Commands {
			if cmd.Name == sym.Name {
				out = append(out, Occurrence{File: f, Span: cmd.NameSpan})
			}
		}
		return out
	}
	matches := func(within parser.ScopeID, at int) bool {
		return sym.boundAs(tree.Binding(sym.Name, within)) && (f.Path != sym.Path || tree.SameScript(sym.Span.Start, at))
	}
	for _, def := range tree.Definitions {
		if def.Name == sym.Name && matches(def.Within, def.NameSpan.Start) {
			out = append(out, Occurrence{File: f, Span: def.NameSpan, Write: true, Declaration: def.Kind == parser.DefDeclare})
		}
	}
	for _, ref := range tree.References {
		if ref.Name == sym.Name && matches(ref.Within, ref.Span.Start) {
			out = append(out, Occurrence{File: f, Span: ref.Span})
		}
	}
	return out
}

func mergeOccurrences(occs []Occurrence) []Occurrence {
	slices.SortStableFunc(occs, func(a, b Occurrence) int {
		return cmp.Or(cmp.Compare(a.File.Path, b.File.Path), cmp.Compare(a.Span.Start, b.Span.Start))
	})
	var out []Occurrence
	for _, o := range occs {
		if n := len(out); n > 0 && out[n-1].File.Path == o.File.Path && out[n-1].Span == o.Span {
			out[n-1].Write = out[n-1].Write || o.Write
			out[n-1].Declaration = out[n-1].Declaration || o.Declaration
			continue
		}
		out = append(out, o)
	}
	return out
}

func References(ctx context.Context, file *workspace.File, offset int, env Env, files WorkspaceFiles, includeDeclaration bool) ([]Occurrence, error) {
	occs, err := occurrencesAt(ctx, file, offset, env, files)
	if err != nil {
		return nil, err
	}
	if includeDeclaration {
		return occs, nil
	}
	declared := slices.ContainsFunc(occs, func(o Occurrence) bool { return o.Declaration })
	firstWrite := slices.IndexFunc(occs, func(o Occurrence) bool { return o.Write })
	var out []Occurrence
	for i, o := range occs {
		if o.Declaration || (!declared && i == firstWrite) {
			continue
		}
		out = append(out, o)
	}
	return out, nil
}

func occurrencesAt(ctx context.Context, file *workspace.File, offset int, env Env, files WorkspaceFiles) ([]Occurrence, error) {
	if n, ok := programNameAt(file, offset); ok {
		return programReferences(ctx, file, n, env, files)
	}
	sym, ok := SymbolAt(file, offset)
	if !ok {
		return nil, nil
	}
	group, err := Group(ctx, file, env, files)
	if err != nil {
		return nil, err
	}
	return Occurrences(sym, group), nil
}

func HighlightsAt(file *workspace.File, offset int) []Occurrence {
	if n, ok := programNameAt(file, offset); ok {
		return mergeOccurrences(n.occurrences(file))
	}
	sym, ok := SymbolAt(file, offset)
	if !ok {
		return nil
	}
	return Occurrences(sym, []*workspace.File{file})
}

func PrepareRename(ctx context.Context, file *workspace.File, offset int, env Env, files WorkspaceFiles) (Symbol, []Occurrence, error) {
	if n, ok := programNameAt(file, offset); ok {
		if refusal := n.refusal(file); refusal != "" {
			return Symbol{}, nil, fmt.Errorf("%w: %s", ErrNotRenamable, refusal)
		}
		return Symbol{Name: n.binding.Name, Kind: KindVariable, Path: file.Path, Span: n.span}, n.occurrences(file), nil
	}
	r, err := renamableAt(ctx, file, offset, env, files)
	return r.symbol, r.occurrences, err
}

type renamable struct {
	symbol      Symbol
	occurrences []Occurrence
	group       []*workspace.File
}

func renamableAt(ctx context.Context, file *workspace.File, offset int, env Env, files WorkspaceFiles) (renamable, error) {
	sym, ok := SymbolAt(file, offset)
	if !ok {
		return renamable{}, ErrNoSymbol
	}
	group, err := Group(ctx, file, env, files)
	if err != nil {
		return renamable{}, err
	}
	occs := Occurrences(sym, group)
	if !slices.ContainsFunc(occs, func(o Occurrence) bool { return o.Write }) {
		return renamable{}, fmt.Errorf("%w: %s %q is not defined in the workspace", ErrNotRenamable, sym.Kind, sym.Name)
	}
	return renamable{symbol: sym, occurrences: occs, group: group}, nil
}

func Rename(ctx context.Context, file *workspace.File, offset int, newName string, env Env, files WorkspaceFiles) ([]Occurrence, error) {
	if n, ok := programNameAt(file, offset); ok {
		return programRename(file, n, newName)
	}
	r, err := renamableAt(ctx, file, offset, env, files)
	if err != nil {
		return nil, err
	}
	sym := r.symbol
	if !sym.Kind.ValidName(newName) {
		return nil, fmt.Errorf("%w: %q is not a valid %s name", ErrInvalidName, newName, sym.Kind)
	}
	if newName == sym.Name {
		return nil, nil
	}
	target := sym
	target.Name = newName
	if conflicts := Occurrences(target, r.group); slices.ContainsFunc(conflicts, func(o Occurrence) bool { return o.Write }) {
		return nil, fmt.Errorf("%w: %s %q already exists in the same scope", ErrNameConflict, sym.Kind, newName)
	}
	return r.occurrences, nil
}
