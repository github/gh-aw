// Package osexitinlibrary implements a Go analysis linter that flags
// os.Exit calls in library (pkg/) packages.
package osexitinlibrary

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
)

// Analyzer is the os-exit-in-library analysis pass.
var Analyzer = analyzerutil.New("osexitinlibrary", "reports os.Exit calls inside library packages where they bypass deferred cleanup and prevent testing", run)

func run(pass *analysis.Pass) (any, error) {
	pkgPath := pass.Pkg.Path()
	return analyzerutil.LibraryCalls(pass, "osexitinlibrary", func(call *ast.CallExpr) {
		// CalledOSFunc sees through parentheses such as (os.Exit)(1) and
		// resolves dot-imported calls, which a bare SelectorExpr check misses.
		if _, ok := astutil.CalledOSFunc(pass, call, "Exit"); !ok {
			return
		}
		pass.ReportRangef(call, "os.Exit called in library package %s; move process termination to a cmd/ entry-point", pkgPath)
	})
}
