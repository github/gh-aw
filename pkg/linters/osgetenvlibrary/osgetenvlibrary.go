// Package osgetenvlibrary implements a Go analysis linter that flags
// os.Getenv and os.LookupEnv calls in non-main, non-test packages.
package osgetenvlibrary

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
)

// Analyzer is the os-getenv-in-library analysis pass.
var Analyzer = analyzerutil.New("osgetenvlibrary", "reports calls to os.Getenv or os.LookupEnv in non-main, non-test packages", run)

func run(pass *analysis.Pass) (any, error) {
	return analyzerutil.RunLibraryOSCalls(pass, "osgetenvlibrary", []string{"Getenv", "LookupEnv"}, func(call *ast.CallExpr, fn *types.Func) {
		pass.ReportRangef(call, "os.%s couples the library to the process environment; pass configuration explicitly instead", fn.Name())
	})
}
