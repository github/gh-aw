// Package ossetenvlibrary implements a Go analysis linter that flags
// os.Setenv and os.Unsetenv calls in non-main, non-test packages.
package ossetenvlibrary

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
)

// Analyzer is the os-setenv-in-library analysis pass.
var Analyzer = analyzerutil.New("ossetenvlibrary", "reports calls to os.Setenv or os.Unsetenv in non-main, non-test packages", run)

func run(pass *analysis.Pass) (any, error) {
	return analyzerutil.RunLibraryOSCalls(pass, "ossetenvlibrary", []string{"Setenv", "Unsetenv"}, func(call *ast.CallExpr, fn *types.Func) {
		pass.ReportRangef(call, "os.%s mutates the process environment; pass configuration explicitly instead", fn.Name())
	})
}
