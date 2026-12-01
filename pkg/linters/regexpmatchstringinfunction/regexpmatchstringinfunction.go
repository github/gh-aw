// Package regexpmatchstringinfunction reports repeated regexp matching with
// constant patterns that can be compiled once.
package regexpmatchstringinfunction

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/coverage"
	"github.com/github/gh-aw/pkg/linters/internal/filecheck"
	"github.com/github/gh-aw/pkg/linters/internal/nolint"
	"github.com/github/gh-aw/pkg/logger"
)

var pkgLog = logger.New("linters:regexpmatchstringinfunction")

// Analyzer reports package-level regexp match calls with constant patterns in functions.
var Analyzer = analyzerutil.New("regexpmatchstringinfunction", "reports regexp match calls with constant patterns inside functions", run)

var hotThreshold *int

func init() {
	hotThreshold = coverage.RegisterHotThresholdFlag(Analyzer)
}

func run(pass *analysis.Pass) (any, error) {
	insp, err := astutil.Inspector(pass)
	if err != nil {
		return nil, err
	}

	pkgLog.Printf("analyzing package %s", pass.Pkg.Path())
	noLintIndex, generatedFiles, err := analyzerutil.Indexes(pass)
	if err != nil {
		return nil, err
	}

	for cur := range insp.Root().Preorder((*ast.CallExpr)(nil)) {
		call, ok := cur.Node().(*ast.CallExpr)
		if !ok || !astutil.IsRegexpCompileCall(pass, call, "MatchString", "Match") ||
			!astutil.HasConstantStringArg(pass, call, 0) {
			continue
		}

		pos := pass.Fset.PositionFor(call.Pos(), false)
		if filecheck.ShouldSkipFilename(pos.Filename, generatedFiles) {
			continue
		}
		inside := false
		for range cur.Enclosing((*ast.FuncDecl)(nil), (*ast.FuncLit)(nil)) {
			inside = true
			break
		}
		if !inside || nolint.HasDirectiveForLinter(pos, noLintIndex, "regexpmatchstringinfunction") ||
			!coverage.ShouldApply(pass, call.Pos(), *hotThreshold) {
			continue
		}
		pkgLog.Printf("flagging in-function regexp matching at %s", pos)
		pass.Report(analysis.Diagnostic{
			Pos:     call.Pos(),
			End:     call.End(),
			Message: "regexp match with constant pattern inside function recompiles the pattern; use a package-level compiled regexp",
		})
	}
	return nil, nil
}
