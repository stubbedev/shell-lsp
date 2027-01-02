package lint

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
)

func TestEveryCodeInTheSourceIsInTheCatalog(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	checked := map[string]*types.Package{}
	conf := types.Config{
		Importer: importerFunc(func(p string) (*types.Package, error) {
			if pkg, ok := checked[p]; ok {
				return pkg, nil
			}
			return types.NewPackage(p, path.Base(p)), nil
		}),
		Error: func(error) {},
	}
	const findingPath = "github.com/stubbedev/shell-lsp/internal/check/finding"
	var files []*ast.File
	for _, source := range []struct{ path, dir string }{
		{findingPath, "../../check/finding"},
		{"github.com/stubbedev/shell-lsp/internal/check/hostcheck", "../../check/hostcheck"},
		{"github.com/stubbedev/shell-lsp/internal/shell/lint", "."},
	} {
		parsed := sourceFiles(t, fset, source.dir)
		checked[source.path], _ = conf.Check(source.path, fset, parsed, info)
		if source.path != findingPath {
			files = append(files, parsed...)
		}
	}
	codeType := checked[findingPath].Scope().Lookup("Code").Type()
	codeValue := func(expr ast.Expr) (constant.Value, bool) {
		tv, ok := info.Types[expr]
		return tv.Value, ok && tv.Value != nil && types.Identical(tv.Type, codeType)
	}
	sites := 0
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		if expr, ok := n.(ast.Expr); ok {
			if value, ok := codeValue(expr); ok {
				number, exact := constant.Uint64Val(value)
				switch {
				case !exact:
					t.Errorf("%s: code %s is not a whole number", fset.Position(expr.Pos()), value)
				case number == 0:
				default:
					sites++
					if _, ok := catalog[finding.Code(number)]; !ok {
						t.Errorf("%s: %s is used but missing from the catalog", fset.Position(expr.Pos()), finding.Code(number))
					}
				}
				return false
			}
		}
		switch n := n.(type) {
		case *ast.GenDecl:
			return n.Tok != token.CONST
		case *ast.CallExpr:
			return !info.Types[n.Fun].IsType()
		case *ast.CaseClause:
			for _, stmt := range n.Body {
				ast.Inspect(stmt, visit)
			}
			return false
		case *ast.BinaryExpr:
			for _, operand := range []ast.Expr{n.X, n.Y} {
				if _, constant := codeValue(operand); !constant {
					ast.Inspect(operand, visit)
				}
			}
			return false
		}
		return true
	}
	for _, f := range files {
		ast.Inspect(f, visit)
	}
	if sites < len(catalog) {
		t.Errorf("found %d code sites, fewer than the %d catalog entries; the scan no longer sees the source", sites, len(catalog))
	}
}

func sourceFiles(t *testing.T, fset *token.FileSet, dir string) []*ast.File {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }
