// Package broadparam keeps compiler helpers dependent on just the inputs they use.
package broadparam

import (
	_ "embed"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
)

const workflow = "github.com/github/gh-aw/pkg/workflow"

//go:embed exceptions.txt
var exceptions string

var Analyzer = analyzerutil.New("broadparam", "pass only the compiler inputs or workflow section a helper needs", run)

var listFailures bool

func init() {
	Analyzer.Flags.BoolVar(&listFailures, "list", false, "also report recorded functions that can be narrowed now")
}

func run(pass *analysis.Pass) (any, error) {
	pkg := pass.Pkg.Path()
	if pkg == workflow || strings.HasPrefix(pkg, workflow+"/") {
		check(pass, exceptions, listFailures)
	}
	return nil, nil
}

func check(pass *analysis.Pass, baseline string, list bool) {
	dir := strings.TrimPrefix(strings.TrimPrefix(pass.Pkg.Path(), workflow), "/")
	left := make(map[string]struct{})
	for line := range strings.Lines(baseline) {
		left[strings.TrimSpace(line)] = struct{}{}
	}
	interfaces := interfaceMethods(pass)
	for _, file := range pass.Files {
		name := filepath.Base(pass.Fset.PositionFor(file.Pos(), false).Filename)
		if strings.HasSuffix(name, "_test.go") || ast.IsGenerated(file) {
			continue
		}
		prefix := path.Join(dir, name) + " "
		record := func(pos token.Pos, symbol, reason string) {
			key := prefix + symbol
			_, known := left[key]
			delete(left, key)
			if reason != "" && (!known || list) {
				pass.Reportf(pos, "%s: %s", key, reason)
			}
		}
		owner := "package"
		literals := make(map[string]int)
		ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
			if len(stack) == 1 {
				owner = "package"
			}
			switch x := n.(type) {
			case *ast.FuncDecl:
				sig, ok := pass.TypesInfo.Defs[x.Name].Type().(*types.Signature)
				if !ok {
					return false
				}
				owner = x.Name.Name
				if recv := sig.Recv(); recv != nil {
					owner = strings.TrimPrefix(types.TypeString(recv.Type(), types.RelativeTo(pass.Pkg)), "*") + "." + owner
				}
				if x.Body != nil {
					checkFunction(pass.TypesInfo, sig, x.Body, implements(sig, x.Name.Name, interfaces), func(reason string) {
						record(x.Pos(), owner, reason)
					})
				}
			case *ast.FuncLit:
				sig, ok := pass.TypesInfo.TypeOf(x).(*types.Signature)
				if !ok {
					return false
				}
				checkFunction(pass.TypesInfo, sig, x.Body, false, func(reason string) {
					parts := []string{owner}
					for _, parent := range stack {
						switch p := parent.(type) {
						case *ast.ValueSpec:
							parts = append(parts, p.Names[0].Name)
						case *ast.AssignStmt:
							if id, ok := p.Lhs[0].(*ast.Ident); ok {
								parts = append(parts, id.Name)
							}
						case *ast.KeyValueExpr:
							if id, ok := p.Key.(*ast.Ident); ok {
								parts = append(parts, id.Name)
							}
						}
					}
					key := strings.Join(parts, ".")
					literals[key]++
					record(x.Pos(), fmt.Sprintf("%s.func%d", key, literals[key]), reason)
				})
			case *ast.TypeSpec:
				t := pass.TypesInfo.TypeOf(x.Type)
				_, named := types.Unalias(t).(*types.Named)
				if x.Assign.IsValid() && (named || broad(t) != "") {
					break
				}
				if s, ok := t.Underlying().(*types.Struct); ok && broad(t) == "" {
					for field := range s.Fields() {
						if storesBroad(field.Type(), make(map[types.Type]bool)) {
							record(x.Pos(), x.Name.Name+"."+field.Name(), "store only the required inputs, not "+field.Type().String())
						}
					}
				} else if storesBroad(t, make(map[types.Type]bool)) {
					record(x.Pos(), x.Name.Name, "store only the required inputs, not "+t.String())
				}
			case *ast.StructType:
				if _, named := stack[len(stack)-1].(*ast.TypeSpec); !named && storesBroad(pass.TypesInfo.TypeOf(x), make(map[types.Type]bool)) {
					record(x.Pos(), owner+".anonymous", "store only the required inputs in anonymous structs")
				}
			}
			return true
		})
		// Native and wasm builds see different files.
		for key := range left {
			if strings.HasPrefix(key, prefix) {
				pass.Reportf(file.Pos(), "remove stale broadparam exception: %s", key)
			}
		}
	}
}

func broad(t types.Type) string {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	named, ok := t.(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return ""
	}
	name := named.Obj().Name()
	switch named.Obj().Pkg().Path() {
	case workflow:
		switch name {
		case "Compiler", "resolver", "compilation", "operation":
			return name
		}
	case workflow + "/model":
		if name == "Workflow" {
			return name
		}
	}
	return ""
}

func storesBroad(t types.Type, seen map[types.Type]bool) bool {
	if broad(t) != "" {
		return true
	}
	t = types.Unalias(t)
	if seen[t] {
		return false
	}
	seen[t] = true
	switch v := t.(type) {
	case *types.Named:
		return storesBroad(v.Underlying(), seen)
	case *types.Struct:
		for f := range v.Fields() {
			if storesBroad(f.Type(), seen) {
				return true
			}
		}
	case *types.Map:
		return storesBroad(v.Key(), seen) || storesBroad(v.Elem(), seen)
	case interface{ Elem() types.Type }:
		return storesBroad(v.Elem(), seen)
	}
	return false
}

func interfaceMethods(pass *analysis.Pass) map[string][]*types.Interface {
	methods := make(map[string][]*types.Interface)
	seen := make(map[*types.Interface]bool)
	add := func(t types.Type) {
		iface, ok := t.Underlying().(*types.Interface)
		if !ok || seen[iface] || !iface.IsMethodSet() {
			return
		}
		seen[iface] = true
		for m := range iface.Methods() {
			methods[m.Name()] = append(methods[m.Name()], iface)
		}
	}
	for _, tv := range pass.TypesInfo.Types {
		if tv.IsType() {
			add(tv.Type)
		}
	}
	// A plugin can implement an imported interface without naming it.
	for _, pkg := range pass.Pkg.Imports() {
		scope := pkg.Scope()
		for _, name := range scope.Names() {
			if obj, ok := scope.Lookup(name).(*types.TypeName); ok && obj.Exported() {
				add(obj.Type())
			}
		}
	}
	return methods
}

func implements(sig *types.Signature, name string, methods map[string][]*types.Interface) bool {
	if r := sig.Recv(); r != nil {
		for _, iface := range methods[name] {
			if types.Implements(r.Type(), iface) || types.Implements(types.NewPointer(r.Type()), iface) {
				return true
			}
		}
	}
	return false
}

func checkFunction(info *types.Info, sig *types.Signature, body *ast.BlockStmt, required bool, record func(string)) {
	var reasons []string
	found := false
	check := func(v *types.Var) {
		kind := broad(v.Type())
		if kind == "" {
			return
		}
		found = true
		if !required {
			if reason := narrower(info, body, v, kind); reason != "" {
				reasons = append(reasons, reason)
			}
		}
	}
	if sig.Recv() != nil {
		check(sig.Recv())
	}
	for v := range sig.Params().Variables() {
		check(v)
	}
	if found {
		record(strings.Join(reasons, "; "))
	}
}

func narrower(info *types.Info, body *ast.BlockStmt, param *types.Var, kind string) string {
	section := ""
	whole := false
	aliases := map[types.Object]bool{param: true}
	ast.PreorderStack(body, nil, func(id ast.Node, stack []ast.Node) bool {
		ident, ok := id.(*ast.Ident)
		if whole || !ok || !aliases[info.Uses[ident]] {
			return !whole
		}
		var rhs ast.Expr = ident
		for {
			switch stack[len(stack)-1].(type) {
			case *ast.ParenExpr, *ast.StarExpr:
				rhs, _ = stack[len(stack)-1].(ast.Expr)
				stack = stack[:len(stack)-1]
				continue
			}
			break
		}
		parent := stack[len(stack)-1]
		// Only follow new locals. A later reassignment is itself a whole-value use.
		var local *ast.Ident
		switch p := parent.(type) {
		case *ast.AssignStmt:
			if i := slices.Index(p.Rhs, rhs); i >= 0 && len(p.Lhs) == len(p.Rhs) {
				local, _ = p.Lhs[i].(*ast.Ident)
			}
		case *ast.ValueSpec:
			if i := slices.Index(p.Values, rhs); i >= 0 && len(p.Names) == len(p.Values) {
				local = p.Names[i]
			}
		}
		if local != nil && local.Name == "_" {
			return true
		}
		if obj := info.Defs[local]; obj != nil && broad(obj.Type()) == kind {
			aliases[obj] = true
			return true
		}
		if cmp, ok := parent.(*ast.BinaryExpr); ok && (info.Types[cmp.X].IsNil() || info.Types[cmp.Y].IsNil()) {
			return true
		}
		sel, ok := parent.(*ast.SelectorExpr)
		if !ok || info.Selections[sel] == nil || info.Selections[sel].Kind() != types.FieldVal {
			whole = true
			return false
		}
		field := sel.Sel.Name
		if kind == "Workflow" {
			whole = section != "" && section != field
		} else {
			whole = !inputField(kind, field)
		}
		section = field
		return !whole
	})
	if whole {
		return ""
	}
	if section == "" {
		return "drop unused " + kind + " input"
	}
	if kind == "Workflow" {
		return "pass " + section + " instead of the whole workflow"
	}
	return "pass settings, action references, engines, reporter or file inputs instead of " + kind
}

func inputField(kind, field string) bool {
	if kind == "compilation" {
		return field == "settings" || field == "engines" || field == "refs"
	}
	switch field {
	case "worker", "priorManifests", "fileTracker", "activeImports", "workflowReads":
		return false
	}
	return true
}
