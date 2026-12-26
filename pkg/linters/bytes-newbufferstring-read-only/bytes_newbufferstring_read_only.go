// Package bytesnewbufferstringreadonly reports mutable buffers passed directly
// to io.Reader parameters.
package bytesnewbufferstringreadonly

import (
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/astutil"
	"github.com/github/gh-aw/pkg/linters/internal/coverage"
)

// Analyzer reports bytes.NewBufferString calls passed directly to io.Reader parameters.
var Analyzer = analyzerutil.NewAtPath("bytesnewbufferstringreadonly", "reports bytes.NewBufferString passed directly to io.Reader parameters", "bytes-newbufferstring-read-only", run)

var hotThreshold *int

func init() {
	hotThreshold = coverage.RegisterHotThresholdFlag(Analyzer)
}

func run(pass *analysis.Pass) (any, error) {
	noLintIndex, generatedFiles, err := analyzerutil.Indexes(pass)
	if err != nil {
		return nil, err
	}

	return analyzerutil.Preorder(pass, []ast.Node{(*ast.CallExpr)(nil)}, func(n ast.Node) {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return
		}
		signature, ok := pass.TypesInfo.TypeOf(call.Fun).(*types.Signature)
		if !ok {
			return
		}
		params := signature.Params()
		for i, arg := range call.Args {
			index := i
			if signature.Variadic() && index >= params.Len()-1 {
				if call.Ellipsis.IsValid() {
					continue
				}
				index = params.Len() - 1
			}
			if index >= params.Len() {
				continue
			}
			param := params.At(index).Type()
			if signature.Variadic() && index == params.Len()-1 {
				slice, ok := param.(*types.Slice)
				if !ok {
					continue
				}
				param = slice.Elem()
			}
			if !isIOReader(param) {
				continue
			}
			buffer, ok := astutil.UnwrapParenExpr(arg).(*ast.CallExpr)
			if !ok || !isNewBufferString(pass, buffer) {
				continue
			}
			pos := pass.Fset.PositionFor(buffer.Pos(), false)
			if analyzerutil.IsSuppressed(pos, generatedFiles, noLintIndex, "bytesnewbufferstringreadonly") ||
				!coverage.ShouldApply(pass, buffer.Pos(), *hotThreshold) {
				continue
			}
			pass.ReportRangef(buffer, "bytes.NewBufferString passed to io.Reader can use strings.NewReader instead")
		}
	})
}

func isIOReader(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	return ok && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "io" && named.Obj().Name() == "Reader"
}

func isNewBufferString(pass *analysis.Pass, call *ast.CallExpr) bool {
	var ident *ast.Ident
	switch fun := astutil.UnwrapParenExpr(call.Fun).(type) {
	case *ast.SelectorExpr:
		ident = fun.Sel
	case *ast.Ident:
		ident = fun
	default:
		return false
	}
	fn, ok := pass.TypesInfo.Uses[ident].(*types.Func)
	return ok && fn.Pkg() != nil && fn.Pkg().Path() == "bytes" && fn.Name() == "NewBufferString"
}
