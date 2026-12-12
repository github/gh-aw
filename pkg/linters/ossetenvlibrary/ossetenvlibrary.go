// Package ossetenvlibrary implements a Go analysis linter that flags
// os.Setenv and os.Unsetenv calls in non-main, non-test packages.
package ossetenvlibrary

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
)

// Analyzer is the os-setenv-in-library analysis pass.
var Analyzer = analyzerutil.New("ossetenvlibrary", "reports calls to os.Setenv or os.Unsetenv in non-main, non-test packages", run)

func run(pass *analysis.Pass) (any, error) {
	return analyzerutil.LibraryCalls(pass, "ossetenvlibrary", func(call *ast.CallExpr) {
		fn, ok := astutil.CalledOSFunc(pass, call, "Setenv", "Unsetenv")
		if !ok {
			return
		}
		switch fn.Name() {
		case "Setenv":
			pass.ReportRangef(call, "os.Setenv mutates the process environment; pass configuration explicitly instead")
		case "Unsetenv":
			pass.ReportRangef(call, "os.Unsetenv mutates the process environment; pass configuration explicitly instead")
		}
	})
}
