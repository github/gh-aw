// Package osgetenvlibrary implements a Go analysis linter that flags
// os.Getenv and os.LookupEnv calls in non-main, non-test packages.
package osgetenvlibrary

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
)

// Analyzer is the os-getenv-in-library analysis pass.
var Analyzer = analyzerutil.New("osgetenvlibrary", "reports calls to os.Getenv or os.LookupEnv in non-main, non-test packages", run)

func run(pass *analysis.Pass) (any, error) {
	return analyzerutil.LibraryCalls(pass, "osgetenvlibrary", func(call *ast.CallExpr) {
		fn, ok := astutil.CalledOSFunc(pass, call, "Getenv", "LookupEnv")
		if !ok {
			return
		}
		switch fn.Name() {
		case "Getenv":
			pass.ReportRangef(call, "os.Getenv couples the library to the process environment; pass configuration explicitly instead")
		case "LookupEnv":
			pass.ReportRangef(call, "os.LookupEnv couples the library to the process environment; pass configuration explicitly instead")
		}
	})
}
