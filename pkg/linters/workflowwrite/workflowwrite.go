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
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, decl := range file.Decls {
			fn := "package"
			if f, ok := decl.(*ast.FuncDecl); ok {
				fn = f.Name.Name
				if dir == "" && f.Recv == nil && (fn == "assembleWorkflow" || fn == "bindWorkflow" || fn == "externalEngineWorkflow") {
					continue
				}
			}
			// Deferred closures can capture pointers assigned later in the body.
			aliases := make(map[types.Object]bool)
			for n := range ast.Preorder(decl) {
				trackAddresses(pass.TypesInfo, n, aliases)
			}
			for n := range ast.Preorder(decl) {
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
			params := make(map[types.Object]int)
			for i := range fn.Signature().Params().Len() {
				param := fn.Signature().Params().At(i)
				if sharedStorage(param.Type()) {
					params[param] = i
				}
			}
			for n := range ast.Preorder(f.Body) {
				for _, dst := range destinations(pass.TypesInfo, n, nil) {
					_, call := n.(*ast.CallExpr)
					root, _ := writeRoot(pass.TypesInfo, dst, call)
					if i, ok := params[root]; ok {
						writers[fn] = append(writers[fn], i)
						delete(params, root)
					}
				}
			}
		}
	}
	return writers
}

func sharedStorage(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Map, *types.Slice:
		return true
	}
	return false
}

func trackAddresses(info *types.Info, n ast.Node, aliases map[types.Object]bool) {
	record := func(lhs, rhs ast.Expr) {
		id, ok := lhs.(*ast.Ident)
		if !ok || id.Name == "_" {
			return
		}
		// A reassignment in one branch cannot rule out aliases on other paths.
		obj := info.ObjectOf(id)
		if obj == nil {
			return
		}
		_, copiedStruct := obj.Type().Underlying().(*types.Struct)
		_, field := ast.Unparen(rhs).(*ast.SelectorExpr)
		if (copiedStruct && field || sharedStorage(obj.Type())) && workflowField(info, rhs, aliases, true) {
			aliases[obj] = true
		}
	}
	switch x := n.(type) {
	case *ast.AssignStmt:
		if len(x.Lhs) == len(x.Rhs) {
			for i, lhs := range x.Lhs {
				record(lhs, x.Rhs[i])
			}
		} else if len(x.Lhs) == 2 && len(x.Rhs) == 1 {
			record(x.Lhs[0], x.Rhs[0])
		}
	case *ast.RangeStmt:
		record(x.Key, x.X)
		record(x.Value, x.X)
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
		if receiver := methodReceiver(info, x, "(*"+workflow+"/model/permission.Permissions).Set"); receiver != nil {
			return []ast.Expr{receiver}
		}
		if id, ok := ast.Unparen(x.Fun).(*ast.Ident); ok {
			if b, ok := info.Uses[id].(*types.Builtin); ok {
				switch b.Name() {
				case "delete", "clear", "copy":
					return x.Args[:1]
				case "append":
					if len(x.Args) > 1 {
						return x.Args[:1]
					}
				}
			}
		}
		if mutators != nil {
			var args []ast.Expr
			fn := typeutil.StaticCallee(info, x)
			for _, i := range mutators[fn] {
				variadic := fn.Signature().Variadic() && i == fn.Signature().Params().Len()-1
				if methodExpression(info, x) {
					i++
				}
				if variadic && i < len(x.Args) {
					args = append(args, x.Args[i:]...)
					continue
				}
				if i < len(x.Args) {
					args = append(args, x.Args[i])
				}
			}
			return args
		}
	}
	return nil
}

func methodExpression(info *types.Info, call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	return ok && info.Selections[sel] != nil && info.Selections[sel].Kind() == types.MethodExpr
}

func methodReceiver(info *types.Info, call *ast.CallExpr, name string) ast.Expr {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	if fn, ok := info.Uses[sel.Sel].(*types.Func); ok && fn.FullName() == name {
		if methodExpression(info, call) {
			return call.Args[0]
		}
		return sel.X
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
	root, direct := writeRoot(info, dst, indirect)
	return direct || aliases[root]
}

func writeRoot(info *types.Info, dst ast.Expr, indirect bool) (types.Object, bool) {
	for dst != nil {
		switch x := ast.Unparen(dst).(type) {
		case *ast.Ident:
			if indirect {
				return info.ObjectOf(x), false
			}
			return nil, false
		case *ast.SelectorExpr:
			if promotedWorkflowField(info.Selections[x]) {
				return nil, true
			}
			dst = x.X
		case *ast.StarExpr:
			dst = x.X
		case *ast.IndexExpr:
			dst = x.X
		case *ast.SliceExpr:
			dst = x.X
		case *ast.TypeAssertExpr:
			dst = x.X
		case *ast.CallExpr:
			// EffectiveTools returns the workflow's Tools pointer when set.
			dst = methodReceiver(info, x, "(*"+workflow+"/model.Workflow).EffectiveTools")
			if dst == nil {
				return nil, false
			}
		case *ast.UnaryExpr:
			dst = x.X
		default:
			return nil, false
		}
		t := info.TypeOf(dst)
		if t == nil {
			return nil, false
		}
		// A copied struct shares its reference fields, not its scalar fields.
		indirect = indirect || sharedStorage(t)

		if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
			t = ptr.Elem()
		}
		if named, ok := types.Unalias(t).(*types.Named); ok {
			obj := named.Obj()
			if obj.Name() == "Workflow" && obj.Pkg() != nil && obj.Pkg().Path() == workflow+"/model" {
				return nil, true
			}
		}
	}
	return nil, false
}
