// Package bytesnewbufferstringreadonly implements a Go analysis linter that flags
// bytes.NewBufferString results passed directly to io.Reader parameters.
package bytesnewbufferstringreadonly

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
)

// Analyzer is the bytes-newbufferstring-read-only analysis pass.
var Analyzer = analyzerutil.NewAtPath(
	"bytesnewbufferstringreadonly",
	"reports bytes.NewBufferString values passed directly to io.Reader parameters where strings.NewReader avoids the mutable buffer and its extra allocation",
	"bytes-newbufferstring-read-only",
	run,
)

func run(pass *analysis.Pass) (any, error) {
	nolintIndex, generatedFiles, err := analyzerutil.Indexes(pass)
	if err != nil {
		return nil, err
	}

	nodeFilter := []ast.Node{(*ast.CallExpr)(nil)}
	return analyzerutil.Preorder(pass, nodeFilter, func(n ast.Node) {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return
		}
		sig, ok := pass.TypesInfo.TypeOf(call.Fun).(*types.Signature)
		if !ok {
			return // type conversion or unresolved callee
		}
		for i, arg := range call.Args {
			inner, ok := astutil.UnwrapParenExpr(arg).(*ast.CallExpr)
			if !ok {
				continue
			}
			pkgPath, funcName, ok := astutil.PackageCall(pass, inner)
			if !ok || pkgPath != "bytes" || funcName != "NewBufferString" {
				continue
			}
			if !isIOReader(paramType(sig, call, i)) {
				continue
			}
			position := pass.Fset.PositionFor(inner.Pos(), false)
			if analyzerutil.IsSuppressed(position, generatedFiles, nolintIndex, "bytesnewbufferstringreadonly") {
				continue
			}
			pass.ReportRangef(inner, "bytes.NewBufferString result is only read by %s; use strings.NewReader(x) to avoid the mutable buffer and extra allocation", calleeName(call))
		}
	})
}

// paramType returns the type of the parameter receiving argument i, using the
// element type for variadic parameters. It returns nil if there is none.
func paramType(sig *types.Signature, call *ast.CallExpr, i int) types.Type {
	params := sig.Params()
	n := params.Len()
	if n == 0 {
		return nil
	}
	if sig.Variadic() && i >= n-1 {
		last := params.At(n - 1).Type()
		if call.Ellipsis.IsValid() {
			return nil // slice passed as-is; the argument is not an element
		}
		if s, ok := last.(*types.Slice); ok {
			return s.Elem()
		}
		return nil
	}
	if i >= n {
		return nil
	}
	return params.At(i).Type()
}

func isIOReader(t types.Type) bool {
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	obj := named.Obj()
	return obj.Pkg() != nil && obj.Pkg().Path() == "io" && obj.Name() == "Reader"
}

func calleeName(call *ast.CallExpr) string {
	switch fun := astutil.UnwrapParenExpr(call.Fun).(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	}
	return "the callee"
}
