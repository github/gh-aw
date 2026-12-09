package analyzerutil

import (
	"go/ast"
	"go/token"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/filecheck"
	"github.com/github/gh-aw/pkg/linters/internal/nolint"
	"github.com/github/gh-aw/pkg/linters/internal/parentmap"
)

// TypeAssertion describes a type assertion x.(T) visited by ForEachTypeAssertion.
type TypeAssertion struct {
	// Expr is the type assertion expression. Expr.Type is never nil.
	Expr *ast.TypeAssertExpr
	// Pos is the resolved source position of Expr.
	Pos token.Position
	// NoLint is the nolint directive index for the pass.
	NoLint nolint.DirectiveIndex
	// Parents maps nodes of the containing file to their parents. It may be nil
	// when the containing file cannot be located.
	Parents map[ast.Node]ast.Node
}

// TwoValueOKIdent reports whether the assertion uses the two-value form
// (v, ok := x.(T), v, ok = x.(T) or var v, ok = x.(T)) and returns the ok
// identifier. It returns false when parent information is unavailable.
func (a TypeAssertion) TwoValueOKIdent() (*ast.Ident, bool) {
	if a.Parents == nil {
		return nil, false
	}
	return astutil.TwoValueTypeAssertionOKIdent(a.Expr, a.Parents)
}

// IsSuppressed reports whether a nolint directive for linterName covers the assertion.
func (a TypeAssertion) IsSuppressed(linterName string) bool {
	return nolint.HasDirectiveForLinter(a.Pos, a.NoLint, linterName)
}

// ForEachTypeAssertion calls fn for every type assertion expression in pass,
// skipping type-switch guards (x.(type)) and nodes in generated files. The
// analyzer must list parentmap.Analyzer in its requirements.
func ForEachTypeAssertion(pass *analysis.Pass, fn func(TypeAssertion)) (any, error) {
	noLintIndex, generatedFiles, err := Indexes(pass)
	if err != nil {
		return nil, err
	}

	// Reuse the per-package parent maps shared by all parent-aware analyzers.
	fileParents, err := parentmap.Of(pass)
	if err != nil {
		return nil, err
	}

	nodeFilter := []ast.Node{
		(*ast.TypeAssertExpr)(nil),
	}

	return Preorder(pass, nodeFilter, func(n ast.Node) {
		typeAssert, ok := n.(*ast.TypeAssertExpr)
		if !ok {
			return
		}

		// Type-switch guards have nil Type; skip them.
		if typeAssert.Type == nil {
			return
		}

		pos := pass.Fset.PositionFor(typeAssert.Pos(), false)
		if filecheck.ShouldSkipFilename(pos.Filename, generatedFiles) {
			return
		}

		var parents map[ast.Node]ast.Node
		if f := astutil.FileForPos(pass.Files, typeAssert.Pos()); f != nil {
			parents = fileParents[f]
		}

		fn(TypeAssertion{Expr: typeAssert, Pos: pos, NoLint: noLintIndex, Parents: parents})
	})
}
