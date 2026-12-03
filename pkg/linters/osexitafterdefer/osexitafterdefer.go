// Package osexitafterdefer implements a Go analysis linter that flags
// os.Exit and log.Fatal calls made after a defer statement in the same function.
package osexitafterdefer

import (
	"go/ast"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/filecheck"
	"github.com/github/gh-aw/pkg/linters/internal/nolint"
)

// Analyzer is the os-exit-after-defer analysis pass.
var Analyzer = analyzerutil.New("osexitafterdefer", "reports os.Exit or log.Fatal calls in a function that has pending defer statements, because the deferred cleanup never runs", run)

var fatalFuncs = map[string]bool{"Fatal": true, "Fatalf": true, "Fatalln": true}

func run(pass *analysis.Pass) (any, error) {
	noLintIndex, generatedFiles, err := analyzerutil.Indexes(pass)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(pass.Pkg.Path(), ".test") {
		return nil, nil
	}

	nodeFilter := []ast.Node{
		(*ast.FuncDecl)(nil),
		(*ast.FuncLit)(nil),
	}

	return analyzerutil.Preorder(pass, nodeFilter, func(n ast.Node) {
		var body *ast.BlockStmt
		switch fn := n.(type) {
		case *ast.FuncDecl:
			body = fn.Body
		case *ast.FuncLit:
			body = fn.Body
		}
		if body == nil || filecheck.ShouldSkipFilename(pass.Fset.Position(body.Pos()).Filename, generatedFiles) {
			return
		}

		seenDefer := false
		ast.Inspect(body, func(node ast.Node) bool {
			switch x := node.(type) {
			case *ast.FuncLit:
				// Nested closures are analyzed on their own.
				return false
			case *ast.DeferStmt:
				seenDefer = true
				return false
			case *ast.CallExpr:
				if !seenDefer {
					return true
				}
				name := exitName(pass, x)
				if name == "" {
					return true
				}
				position := pass.Fset.PositionFor(x.Pos(), false)
				if nolint.HasDirectiveForLinter(position, noLintIndex, "osexitafterdefer") {
					return true
				}
				pass.ReportRangef(x, "%s called after defer in the same function; deferred cleanup will not run", name)
			}
			return true
		})
	})
}

// exitName returns "os.Exit" or "log.Fatal*" for terminating calls, else "".
func exitName(pass *analysis.Pass, call *ast.CallExpr) string {
	if _, ok := astutil.CalledOSFunc(pass, call, "Exit"); ok {
		return "os.Exit"
	}
	if pkg, name, ok := astutil.PackageCall(pass, call); ok && pkg == "log" && fatalFuncs[name] {
		return "log." + name
	}
	return ""
}
