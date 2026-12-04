// Package osexitafterdefer reports process termination after deferred cleanup.
package osexitafterdefer

import (
	"go/ast"
	"go/token"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/filecheck"
	"github.com/github/gh-aw/pkg/linters/internal/nolint"
)

// Analyzer reports termination calls following a defer in the same function.
var Analyzer = analyzerutil.New("osexitafterdefer", "reports os.Exit and log.Fatal calls following a defer in the same function; deferred cleanup is skipped", run)

func run(pass *analysis.Pass) (any, error) {
	noLintIndex, generatedFiles, err := analyzerutil.Indexes(pass)
	if err != nil {
		return nil, err
	}

	return analyzerutil.Preorder(pass, []ast.Node{(*ast.FuncDecl)(nil), (*ast.FuncLit)(nil)}, func(n ast.Node) {
		var body *ast.BlockStmt
		switch fn := n.(type) {
		case *ast.FuncDecl:
			body = fn.Body
		case *ast.FuncLit:
			body = fn.Body
		}
		if body == nil || filecheck.ShouldSkipFilename(pass.Fset.PositionFor(body.Pos(), false).Filename, generatedFiles) {
			return
		}

		var firstDeferEnd token.Pos
		ast.Inspect(body, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			if stmt, ok := n.(*ast.DeferStmt); ok && firstDeferEnd == token.NoPos {
				firstDeferEnd = stmt.End()
			}
			return true
		})
		if firstDeferEnd == token.NoPos {
			return
		}
		ast.Inspect(body, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok || call.Pos() <= firstDeferEnd {
				return true
			}
			name := terminationCall(pass, call)
			if name == "" {
				return true
			}
			pos := pass.Fset.PositionFor(call.Pos(), false)
			if !nolint.HasDirectiveForLinter(pos, noLintIndex, "osexitafterdefer") {
				pass.ReportRangef(call, "%s after defer skips deferred cleanup", name)
			}
			return true
		})
	})
}

func terminationCall(pass *analysis.Pass, call *ast.CallExpr) string {
	pkgPath, funcName, ok := astutil.PackageCall(pass, call)
	if !ok {
		return ""
	}
	switch {
	case pkgPath == "os" && funcName == "Exit":
		return "os.Exit"
	case pkgPath == "log" && (funcName == "Fatal" || funcName == "Fatalf" || funcName == "Fatalln"):
		return "log." + funcName
	}
	return ""
}
