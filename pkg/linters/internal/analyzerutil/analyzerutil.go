// Package analyzerutil provides shared analyzer setup for custom linters.
package analyzerutil

import (
	"go/ast"
	"go/types"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"

	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/filecheck"
	"github.com/github/gh-aw/pkg/linters/internal/nolint"
)

const repositoryURL = "https://github.com/github/gh-aw/tree/main/pkg/linters/"

// New creates an analyzer with the standard linter dependencies and URL.
// Additional shared fact/result analyzers (for example parentmap.Analyzer)
// can be listed in requires.
func New(name, doc string, run func(*analysis.Pass) (any, error), requires ...*analysis.Analyzer) *analysis.Analyzer {
	return NewAtPath(name, doc, name, run, requires...)
}

// NewAtPath creates an analyzer with the standard linter dependencies and URL
// for packagePath.
func NewAtPath(name, doc, packagePath string, run func(*analysis.Pass) (any, error), requires ...*analysis.Analyzer) *analysis.Analyzer {
	return &analysis.Analyzer{
		Name:     name,
		Doc:      doc,
		URL:      repositoryURL + packagePath,
		Requires: append([]*analysis.Analyzer{inspect.Analyzer, nolint.Analyzer, filecheck.Analyzer}, requires...),
		Run:      run,
	}
}

// Indexes returns the nolint directive index and the generated-file index for
// pass. Both indexes are guaranteed to be available for analyzers created with
// New or NewAtPath, which declare the producing analyzers in Requires.
func Indexes(pass *analysis.Pass) (nolint.DirectiveIndex, filecheck.GeneratedIndex, error) {
	noLintIndex, err := nolint.Index(pass)
	if err != nil {
		return nil, nil, err
	}
	generatedFiles, err := filecheck.Index(pass)
	if err != nil {
		return nil, nil, err
	}
	return noLintIndex, generatedFiles, nil
}

// Preorder runs fn for each node matching nodeFilter.
func Preorder(pass *analysis.Pass, nodeFilter []ast.Node, fn func(ast.Node)) (any, error) {
	insp, err := astutil.Inspector(pass)
	if err != nil {
		return nil, err
	}
	for cur := range insp.Root().Preorder(nodeFilter...) {
		fn(cur.Node())
	}
	return nil, nil
}

// RunLibraryOSCalls runs an analyzer pass that reports calls to the named
// functions of package os made from library packages. Command entry-point
// packages, test packages, generated files, and calls suppressed by a nolint
// directive for linterName are skipped. report is invoked for each remaining
// call with the resolved os function.
func RunLibraryOSCalls(pass *analysis.Pass, linterName string, funcNames []string, report func(call *ast.CallExpr, fn *types.Func)) (any, error) {
	if astutil.IsCommandPackage(pass) {
		return nil, nil
	}

	noLintIndex, generatedFiles, err := Indexes(pass)
	if err != nil {
		return nil, err
	}

	isTestPkg := strings.HasSuffix(pass.Pkg.Path(), ".test")
	return Preorder(pass, []ast.Node{(*ast.CallExpr)(nil)}, func(n ast.Node) {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return
		}
		position := pass.Fset.PositionFor(call.Pos(), false)
		if isTestPkg || filecheck.ShouldSkipFilename(position.Filename, generatedFiles) {
			return
		}
		// CalledOSFunc sees through parentheses such as (os.Exit)(1) and
		// resolves dot-imported calls, which a bare SelectorExpr check misses.
		fn, ok := astutil.CalledOSFunc(pass, call, funcNames...)
		if !ok {
			return
		}
		if nolint.HasDirectiveForLinter(position, noLintIndex, linterName) {
			return
		}
		report(call, fn)
	})
}
