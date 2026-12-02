// Package osexitinlibrary implements a Go analysis linter that flags
// os.Exit calls in library (pkg/) packages.
package osexitinlibrary

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
)

// Analyzer is the os-exit-in-library analysis pass.
var Analyzer = analyzerutil.New("osexitinlibrary", "reports os.Exit calls inside library packages where they bypass deferred cleanup and prevent testing", run)

func run(pass *analysis.Pass) (any, error) {
	pkgPath := pass.Pkg.Path()
	return analyzerutil.RunLibraryOSCalls(pass, "osexitinlibrary", []string{"Exit"}, func(call *ast.CallExpr, _ *types.Func) {
		pass.ReportRangef(call, "os.Exit called in library package %s; move process termination to a cmd/ entry-point", pkgPath)
	})
}
