package parser

import "slices"

type Import struct {
	Name string
	Tree *Tree
}

func ImportedFunction(imports []Import, name string) (Import, Function, bool) {
	for _, imp := range imports {
		if fn, ok := imp.Tree.FunctionNamed(name); ok {
			return imp, fn, true
		}
	}
	return Import{}, Function{}, false
}

func ImportedGlobal(imports []Import, name string) (Import, bool) {
	for _, imp := range imports {
		if imp.Tree.Visible(name, FileScope).Len() > 0 {
			return imp, true
		}
	}
	return Import{}, false
}

// scannedImports is how many imports a lookup asks one by one. A script that
// sources more files than that gets an index of the names they define.
const scannedImports = 64

type ImportLookup struct {
	imports   []Import
	functions map[string]int
	globals   map[string]int
}

func NewImportLookup(imports []Import) ImportLookup {
	lookup := ImportLookup{imports: imports}
	if len(imports) <= scannedImports {
		return lookup
	}
	lookup.functions, lookup.globals = map[string]int{}, map[string]int{}
	for i, imp := range slices.Backward(imports) {
		for name := range imp.Tree.functionsByName {
			lookup.functions[name] = i
		}
		for bound := range imp.Tree.bindings {
			if !bound.local || bound.scope == FileScope {
				lookup.globals[bound.name] = i
			}
		}
	}
	return lookup
}

func (l ImportLookup) Function(name string) (Import, Function, bool) {
	return ImportedFunction(narrowed(l.imports, l.functions, name), name)
}

func (l ImportLookup) Global(name string) (Import, bool) {
	return ImportedGlobal(narrowed(l.imports, l.globals, name), name)
}

func narrowed(imports []Import, first map[string]int, name string) []Import {
	if first == nil {
		return imports
	}
	at, defined := first[name]
	if !defined {
		return nil
	}
	return imports[at : at+1]
}
