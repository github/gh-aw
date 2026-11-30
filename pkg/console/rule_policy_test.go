//go:build !integration

package console

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestProductionGoUsesConsoleRules(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" || path == filepath.Join(root, "pkg", "console") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !strings.ContainsAny(string(source), "━─═") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, source, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if literal, ok := node.(*ast.BasicLit); ok && literal.Kind == token.STRING {
				value, err := strconv.Unquote(literal.Value)
				if err == nil {
					for _, char := range []string{"━", "─", "═"} {
						if strings.Contains(value, strings.Repeat(char, 3)) {
							t.Errorf("%s: use console rule helpers instead of a literal rule", fset.Position(literal.Pos()))
						}
					}
				}
			}
			if call, ok := node.(*ast.CallExpr); ok && len(call.Args) > 0 {
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || selector.Sel.Name != "Repeat" {
					return true
				}
				pkg, ok := selector.X.(*ast.Ident)
				literal, literalOK := call.Args[0].(*ast.BasicLit)
				if ok && pkg.Name == "strings" && literalOK && literal.Kind == token.STRING {
					value, err := strconv.Unquote(literal.Value)
					if err == nil && (value == "━" || value == "─" || value == "═") {
						t.Errorf("%s: use console rule helpers instead of strings.Repeat", fset.Position(call.Pos()))
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
