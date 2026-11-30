// Package regexpmatchstringinfunction implements a Go analysis linter that
// flags calls to regexp.MatchString and regexp.Match with a constant pattern
// inside function bodies. Each call recompiles the pattern; it should be
// hoisted to a package-level regexp.MustCompile variable.
package regexpmatchstringinfunction

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/filecheck"
	"github.com/github/gh-aw/pkg/linters/internal/nolint"
	"github.com/github/gh-aw/pkg/logger"
)

var pkgLog = logger.New("linters:regexpmatchstringinfunction")

// matchFuncNames are the package-level regexp functions that compile their
// pattern on every call.
var matchFuncNames = []string{"MatchString", "Match"}

// Analyzer is the regexp-matchstring-in-function analysis pass.
var Analyzer = analyzerutil.New("regexpmatchstringinfunction", "reports regexp.MatchString and regexp.Match calls with a constant pattern inside functions, which recompile the pattern on every call; hoist it to a package-level regexp.MustCompile variable", run)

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
		if !ok || !astutil.IsRegexpCompileCall(pass, call, matchFuncNames...) {
			continue
		}
		if !astutil.HasConstantStringArg(pass, call, 0) {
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
		if !inside {
			continue
		}
		if nolint.HasDirectiveForLinter(pos, noLintIndex, "regexpmatchstringinfunction") {
			continue
		}
		pkgLog.Printf("flagging in-function regexp match with constant pattern at %s", pos)
		pass.Report(analysis.Diagnostic{
			Pos:     call.Pos(),
			End:     call.End(),
			Message: "regexp match with constant pattern recompiles it on every call; hoist the pattern to a package-level regexp.MustCompile variable and use its MatchString method",
		})
	}

	return nil, nil
}
