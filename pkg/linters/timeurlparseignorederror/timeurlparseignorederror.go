// Package timeurlparseignorederror implements a Go analysis linter that flags
// time and URL parsing calls where the error return is discarded.
package timeurlparseignorederror

import (
	"go/ast"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/filecheck"
	"github.com/github/gh-aw/pkg/linters/internal/nolint"
)

// Analyzer is the time-url-parse-ignored-error analysis pass.
var Analyzer = analyzerutil.New("timeurlparseignorederror", "reports time and URL parsing calls where the error return is discarded", run)

var parseFuncs = map[string]map[string]bool{
	"time": {
		"Parse":           true,
		"ParseInLocation": true,
	},
	"net/url": {
		"Parse": true,
	},
}

func run(pass *analysis.Pass) (any, error) {
	nolintIndex, generatedFiles, err := analyzerutil.Indexes(pass)
	if err != nil {
		return nil, err
	}

	nodeFilter := []ast.Node{(*ast.AssignStmt)(nil), (*ast.ExprStmt)(nil)}
	return analyzerutil.Preorder(pass, nodeFilter, func(n ast.Node) {
		analyzeParseStmt(pass, n, generatedFiles, nolintIndex)
	})
}

func analyzeParseStmt(pass *analysis.Pass, n ast.Node, generatedFiles filecheck.GeneratedIndex, nolintIndex nolint.DirectiveIndex) {
	stmt, ok := n.(ast.Stmt)
	if !ok {
		return
	}
	call, pkgPath, funcName, ok := astutil.MatchDiscardedErrorCall(pass, stmt)
	if !ok || !parseFuncs[pkgPath][funcName] {
		return
	}
	position := pass.Fset.PositionFor(call.Pos(), false)
	if filecheck.ShouldSkipFilename(position.Filename, generatedFiles) {
		return
	}
	if nolint.HasDirectiveForLinter(position, nolintIndex, "timeurlparseignorederror") {
		return
	}
	pass.ReportRangef(call, "error return from %s.%s is discarded; parse failures can silently produce a zero value or nil result", pkgPath, funcName)
}
