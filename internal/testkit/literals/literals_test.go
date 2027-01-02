package literals_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

const (
	internalDir     = "../.."
	goFiles         = "*.go"
	testSuffix      = "_test.go"
	generatedSuffix = "_string.go"
	errNoFiles      = "no Go files in %s"
	errLiteral      = "%s: literal %s outside a const declaration"

	charPackage   = "text/char"
	syntaxPackage = "shell/syntax"
)

func TestLiteralsOnlyInConstDeclarations(t *testing.T) {
	t.Parallel()

	for _, pkg := range []string{charPackage, syntaxPackage} {
		t.Run(pkg, func(t *testing.T) {
			t.Parallel()

			paths, err := filepath.Glob(filepath.Join(internalDir, pkg, goFiles))
			if err != nil {
				t.Fatal(err)
			}
			if len(paths) == 0 {
				t.Fatalf(errNoFiles, pkg)
			}
			fset := token.NewFileSet()
			for _, path := range paths {
				if strings.HasSuffix(path, testSuffix) || strings.HasSuffix(path, generatedSuffix) {
					continue
				}
				file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
				if err != nil {
					t.Fatal(err)
				}
				for _, lit := range outsideConsts(file) {
					t.Errorf(errLiteral, fset.Position(lit.Pos()), lit.Value)
				}
			}
		})
	}
}

func outsideConsts(file *ast.File) []*ast.BasicLit {
	var found []*ast.BasicLit
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GenDecl:
			return n.Tok != token.CONST && n.Tok != token.IMPORT
		case *ast.Field:
			return n.Tag == nil
		case *ast.BasicLit:
			if n.Kind == token.STRING || n.Kind == token.CHAR {
				found = append(found, n)
			}
		}
		return true
	})
	return found
}
