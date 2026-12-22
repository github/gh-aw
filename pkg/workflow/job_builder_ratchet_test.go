//go:build !integration

package workflow

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestJobBuildersIndependentOfCompiler(t *testing.T) {
	exceptions := map[string]string{
		"buildActivationJob":                 "combines prompt generation, trigger checks and setup",
		"buildMainJob":                       "coordinates engine execution, tools and storage",
		"assembleConsolidatedSafeOutputsJob": "coordinates handlers, credentials and output policy",
		"assembleDetectionJob":               "combines detector engines, checkouts and artifacts",
		"buildConclusionContent":             "collects results, usage and status across the job graph",
	}
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		for _, decl := range src.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || (!takesCompiler(fn.Recv) && !takesCompiler(fn.Type.Params)) {
				continue
			}
			if createsJob(fn.Body) {
				if _, allowed := exceptions[fn.Name.Name]; allowed {
					delete(exceptions, fn.Name.Name)
					continue
				}
				t.Errorf("%s: %s builds a Job with the compiler; pass action references, prepared steps and only the settings it needs instead", fset.Position(fn.Pos()), fn.Name)
			}
		}
	}
	require.Empty(t, exceptions, "remove obsolete compiler exceptions")
}

func takesCompiler(fields *ast.FieldList) bool {
	if fields == nil {
		return false
	}
	for _, field := range fields.List {
		for node := range ast.Preorder(field.Type) {
			if id, ok := node.(*ast.Ident); ok {
				switch id.Name {
				case "Compiler", "compilerInputs", "compilation":
					return true
				}
			}
		}
	}
	return false
}

func createsJob(body *ast.BlockStmt) bool {
	for node := range ast.Preorder(body) {
		var typ ast.Expr
		switch n := node.(type) {
		case *ast.CompositeLit:
			typ = n.Type
		case *ast.ValueSpec:
			typ = n.Type
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "new" && len(n.Args) == 1 {
				typ = n.Args[0]
			}
		}
		if id, ok := typ.(*ast.Ident); ok && id.Name == "Job" {
			return true
		}
	}
	return false
}
