package parser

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
