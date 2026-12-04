package hardcodedfilepath

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/astutil"
)

func TestIsLogOrPrintCallWithParenthesizedPackage(t *testing.T) {
	t.Parallel()

	expr, err := parser.ParseExpr("((log).Printf)(\"message\")")
	if err != nil {
		t.Fatal(err)
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		t.Fatalf("expected call expression, got %T", expr)
	}
	selector, ok := astutil.UnwrapParenExpr(call.Fun).(*ast.SelectorExpr)
	if !ok {
		t.Fatalf("expected selector expression, got %T", call.Fun)
	}
	ident, ok := astutil.UnwrapParenExpr(selector.X).(*ast.Ident)
	if !ok {
		t.Fatalf("expected package identifier, got %T", selector.X)
	}

	logPackage := types.NewPackage("log", "log")
	pass := &analysis.Pass{
		TypesInfo: &types.Info{
			Uses: map[*ast.Ident]types.Object{
				ident: types.NewPkgName(token.NoPos, nil, "log", logPackage),
			},
		},
	}
	if !isLogOrPrintCall(pass, call) {
		t.Fatal("expected parenthesized log package call to be recognized")
	}
}
