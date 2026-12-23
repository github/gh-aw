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
	"golang.org/x/tools/go/types/typeutil"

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
	mutators := pointerWriters(pass)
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
			aliases := make(map[types.Object]bool)
			for n := range ast.Preorder(decl) {
				trackAddresses(pass.TypesInfo, n, aliases)
				for _, dst := range destinations(pass.TypesInfo, n, mutators) {
					_, call := n.(*ast.CallExpr)
					if !workflowField(pass.TypesInfo, dst, aliases, call) {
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

// Index direct writes through pointer parameters so calls passing a field
// address are checked without banning read-only helpers.
func pointerWriters(pass *analysis.Pass) map[*types.Func][]int {
	writers := make(map[*types.Func][]int)
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Body == nil {
				continue
			}
			fn, ok := pass.TypesInfo.Defs[f.Name].(*types.Func)
			if !ok {
				continue
			}
			params := fn.Signature().Params()
			for n := range ast.Preorder(f.Body) {
				for _, dst := range destinations(pass.TypesInfo, n, nil) {
					star, ok := ast.Unparen(dst).(*ast.StarExpr)
					if !ok {
						continue
					}
					if id, ok := ast.Unparen(star.X).(*ast.Ident); ok {
						for i := range params.Len() {
							if params.At(i) == pass.TypesInfo.Uses[id] {
								writers[fn] = append(writers[fn], i)
							}
						}
					}
				}
			}
		}
	}
	return writers
}

func trackAddresses(info *types.Info, n ast.Node, aliases map[types.Object]bool) {
	record := func(lhs, rhs ast.Expr) {
		id, ok := lhs.(*ast.Ident)
		if !ok || id.Name == "_" {
			return
		}
		if _, ok := types.Unalias(info.TypeOf(id)).(*types.Pointer); ok {
			aliases[info.ObjectOf(id)] = workflowField(info, rhs, aliases, true)
		}
	}
	switch x := n.(type) {
	case *ast.AssignStmt:
		if len(x.Lhs) == len(x.Rhs) {
			for i, lhs := range x.Lhs {
				record(lhs, x.Rhs[i])
			}
		}
	case *ast.ValueSpec:
		if len(x.Names) == len(x.Values) {
			for i, id := range x.Names {
				record(id, x.Values[i])
			}
		}
	}
}

func destinations(info *types.Info, n ast.Node, mutators map[*types.Func][]int) []ast.Expr {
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
				case "append":
					if _, ok := ast.Unparen(x.Args[0]).(*ast.SliceExpr); ok && len(x.Args) > 1 {
						return x.Args[:1]
					}
				}
			}
		}
		if mutators != nil {
			var args []ast.Expr
			for _, i := range mutators[typeutil.StaticCallee(info, x)] {
				if i < len(x.Args) {
					args = append(args, x.Args[i])
				}
			}
			return args
		}
	}
	return nil
}

func promotedWorkflowField(sel *types.Selection) bool {
	if sel == nil || len(sel.Index()) < 2 || sel.Kind() != types.FieldVal {
		return false
	}
	field := sel.Obj()
	pkg := field.Pkg()
	if pkg == nil || pkg.Path() != workflow+"/model" {
		return false
	}
	obj := pkg.Scope().Lookup("Workflow")
	if obj == nil {
		return false
	}
	member, _, _ := types.LookupFieldOrMethod(obj.Type(), true, pkg, field.Name())
	return member == field
}

// Follow the destination, not its index or RHS. Type identity covers aliases,
// local copies and pointers without depending on the variable's spelling.
func workflowField(info *types.Info, dst ast.Expr, aliases map[types.Object]bool, indirect bool) bool {
	for dst != nil {
		switch x := ast.Unparen(dst).(type) {
		case *ast.Ident:
			return indirect && aliases[info.ObjectOf(x)]
		case *ast.SelectorExpr:
			if promotedWorkflowField(info.Selections[x]) {
				return true
			}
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
		indirect = true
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
