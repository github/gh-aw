// Package typeassertionnil implements a Go analysis linter that flags
// type assertions to pointer types without an ok-check before dereferencing,
// which can cause nil pointer panics.
package typeassertionnil

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/parentmap"
)

// Analyzer is the type-assertion-nil analysis pass.
var Analyzer = analyzerutil.New("typeassertionnil", "reports type assertions to pointer types without ok-check before dereferencing", run, parentmap.Analyzer)

func run(pass *analysis.Pass) (any, error) {
	return analyzerutil.ForEachTypeAssertion(pass, func(ta analyzerutil.TypeAssertion) {
		if ta.IsSuppressed("typeassertionnil") {
			return
		}

		// Get the type information to determine if it's truly a pointer
		t := pass.TypesInfo.TypeOf(ta.Expr.Type)
		if t == nil {
			return
		}
		if _, isPtr := types.Unalias(t).(*types.Pointer); !isPtr {
			return
		}

		// Skip the safe two-value form: v, ok := x.(*T) or v, ok = x.(*T)
		if _, isTwoValue := ta.TwoValueOKIdent(); isTwoValue {
			return
		}

		// Flag the unchecked type assertion to a pointer type
		pass.ReportRangef(
			ta.Expr,
			"type assertion to %s without ok-check; use the two-value form v, ok := ... to safely check if the assertion succeeds",
			getTypeName(ta.Expr.Type),
		)
	})
}

// getTypeName returns a string representation of a type node
func getTypeName(typeNode ast.Expr) string {
	if star, ok := astutil.UnwrapParenExpr(typeNode).(*ast.StarExpr); ok {
		if ident, ok := astutil.UnwrapParenExpr(star.X).(*ast.Ident); ok {
			return "*" + ident.Name
		}
		if sel, ok := astutil.UnwrapParenExpr(star.X).(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok {
				return "*" + pkg.Name + "." + sel.Sel.Name
			}
		}
	}
	if ident, ok := astutil.UnwrapParenExpr(typeNode).(*ast.Ident); ok {
		return ident.Name
	}
	return "pointer type"
}
