package parser

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shellparams"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type binding struct {
	name  string
	scope ScopeID
	local bool
}

func (ix *Index) dropAssociativeKeys(keys []subscriptKey, d dialect.Dialect) {
	drop := map[int]bool{}
	associative := map[string]bool{}
	for _, k := range keys {
		is, known := associative[k.array]
		if !known {
			is = ix.Associative(k.array, d)
			associative[k.array] = is
		}
		if is {
			drop[k.reference] = true
		}
	}
	if len(drop) == 0 {
		return
	}
	kept := ix.References[:0]
	for i, ref := range ix.References {
		if !drop[i] {
			kept = append(kept, ref)
		}
	}
	ix.References = kept
}

func (ix *Index) Associative(name string, d dialect.Dialect) bool {
	name = name[strings.LastIndexByte(name, char.Dot)+1:]
	if ix.AttrsAnywhere(name).Has(AttrAssoc) {
		return true
	}
	return shellparams.IsAssociative(d, name) && !slices.ContainsFunc(ix.Definitions, func(def Definition) bool {
		return def.Kind == DefDeclare && def.Name == name
	})
}

func (ix *Index) tighten() {
	ix.Definitions = Tightened(ix.Definitions)
	ix.References = Tightened(ix.References)
	ix.Commands = Tightened(ix.Commands)
	ix.Keywords = Tightened(ix.Keywords)
}

const wastefulSlack = 8

func Tightened[T any](s []T) []T {
	if cap(s)-len(s) <= len(s)/wastefulSlack {
		return s
	}
	return slices.Clone(s)
}

func (ix *Index) buildLookups() {
	ix.localScopes = map[string][]ScopeID{}
	for _, def := range ix.Definitions {
		if !def.Local {
			continue
		}
		if scopes := ix.localScopes[def.Name]; len(scopes) == 0 || scopes[len(scopes)-1] != def.Within {
			ix.localScopes[def.Name] = append(scopes, def.Within)
		}
	}
	for name, scopes := range ix.localScopes {
		if !slices.IsSorted(scopes) {
			slices.Sort(scopes)
			ix.localScopes[name] = slices.Compact(scopes)
		}
	}
	ix.bindings = map[binding]uint32{}
	ix.attrsByName = map[string]Attr{}
	bindingOf := make([]uint32, len(ix.Definitions))
	scopeOf := make([]uint32, len(ix.Definitions))
	for i, def := range ix.Definitions {
		key := ix.visibleBinding(def.Name, def.Within)
		id, known := ix.bindings[key]
		if !known {
			id = number(len(ix.bindings))
			ix.bindings[key] = id
			ix.attrsByBinding = append(ix.attrsByBinding, 0)
		}
		bindingOf[i], scopeOf[i] = id, number(int(def.Within))
		ix.attrsByBinding[id] |= def.Attrs
		ix.attrsByName[def.Name] |= def.Attrs
	}
	ix.definitionsByBinding = groupBy(bindingOf, len(ix.bindings))
	ix.definitionsByScope = groupBy(scopeOf, len(ix.Scopes))
	ix.functionsByName = make(map[string]int, len(ix.Functions))
	ix.functionsByBody = make(map[ScopeID]int, len(ix.Functions))
	for i, fn := range ix.Functions {
		if _, seen := ix.functionsByName[fn.Name]; !seen {
			ix.functionsByName[fn.Name] = i
		}
		if _, seen := ix.functionsByBody[fn.Body]; !seen {
			ix.functionsByBody[fn.Body] = i
		}
	}
}
