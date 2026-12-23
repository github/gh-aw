// Package workflowwrite keeps resolved compiler workflows read-only.
package workflowwrite

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
)

var Analyzer = analyzerutil.New("workflowwrite", "reject writes to resolved workflow fields", run)

const workflow = "github.com/github/gh-aw/pkg/workflow"

//go:embed writes.txt
var writes string

func run(pass *analysis.Pass) (any, error) {
	pkg := pass.Pkg.Path()
	if pkg != workflow && !strings.HasPrefix(pkg, workflow+"/") {
		return nil, nil
	}
	return nil, check(pass, writes)
}

func check(pass *analysis.Pass, baseline string) error {
	dir := strings.TrimPrefix(strings.TrimPrefix(pass.Pkg.Path(), workflow), "/")
	left := make(map[string]int)
	for line := range strings.Lines(baseline) {
		if fields := strings.Fields(line); len(fields) == 4 && path.Dir(fields[1]) == path.Clean(dir) {
			left[strings.TrimSpace(line)]++
		}
	}
	for _, file := range pass.Files {
		name := filepath.Base(pass.Fset.PositionFor(file.Pos(), false).Filename)
		if strings.HasSuffix(name, "_test.go") || ast.IsGenerated(file) {
			continue
		}
		for _, decl := range file.Decls {
			fn := "package"
			if f, ok := decl.(*ast.FuncDecl); ok {
				fn = f.Name.Name
				if dir == "" && f.Recv == nil && (fn == "assembleWorkflow" || fn == "bindWorkflow" || fn == "applyResolutionResults") {
					continue
				}
			}
			for n := range ast.Preorder(decl) {
				for _, dst := range destinations(pass.TypesInfo, n) {
					if !workflowField(pass.TypesInfo, dst) {
						continue
					}
					var text bytes.Buffer
					if err := format.Node(&text, token.NewFileSet(), n); err != nil {
						return err
					}
					hash := sha256.Sum256(text.Bytes())
					key := fmt.Sprintf("write %s %s %x", path.Join(dir, name), fn, hash[:8])
					if left[key] > 0 {
						left[key]--
						continue
					}
					pass.Reportf(dst.Pos(), "return a result instead of changing a workflow: %s", key)
				}
			}
		}
	}
	for key, count := range left {
		if count > 0 {
			pass.Reportf(pass.Files[0].Pos(), "remove %d stale workflowwrite exception(s): %s", count, key)
		}
	}
	return nil
}

func destinations(info *types.Info, n ast.Node) []ast.Expr {
	switch x := n.(type) {
	case *ast.AssignStmt:
		return x.Lhs
	case *ast.IncDecStmt:
		return []ast.Expr{x.X}
	case *ast.RangeStmt:
		if x.Tok == token.ASSIGN {
			return []ast.Expr{x.Key, x.Value}
		}
	case *ast.CallExpr:
		if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok {
			if b, ok := info.Uses[id].(*types.Builtin); ok {
				switch b.Name() {
				case "delete", "clear", "copy":
					return x.Args[:1]
				}
			}
		}
	}
	return nil
}

// Follow the destination, not its index or RHS. Type identity covers aliases,
// local copies and pointers without depending on the variable's spelling.
func workflowField(info *types.Info, dst ast.Expr) bool {
	for dst != nil {
		switch x := ast.Unparen(dst).(type) {
		case *ast.SelectorExpr:
			dst = x.X
		case *ast.StarExpr:
			dst = x.X
		case *ast.IndexExpr:
			dst = x.X
		case *ast.SliceExpr:
			dst = x.X
		case *ast.UnaryExpr:
			dst = x.X
		default:
			return false
		}
		t := info.TypeOf(dst)
		if t == nil {
			return false
		}
		if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
			t = ptr.Elem()
		}
		if named, ok := types.Unalias(t).(*types.Named); ok {
			obj := named.Obj()
			if obj.Name() == "Workflow" && obj.Pkg() != nil && obj.Pkg().Path() == workflow+"/model" {
				return true
			}
		}
	}
	return false
}
