// Package stepyaml keeps new compiler steps and job settings structured.
package stepyaml

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
)

var Analyzer = analyzerutil.New("stepyaml", "reject hand-written workflow steps and job settings", run)

const workflow = "github.com/github/gh-aw/pkg/workflow"

//go:embed steps.txt
var steps string

//go:embed jobs.txt
var jobs string

var (
	stepLine    = regexp.MustCompile(`^(?:- +(?:name|id|if|uses|with|run|env|shell|working-directory|continue-on-error|timeout-minutes)|uses|run|shell|working-directory):(?:\s|$)`)
	jobLine     = regexp.MustCompile(`^(?:name|if|env|runs-on|needs|steps|strategy|services|container|environment|permissions|concurrency|outputs|defaults|timeout-minutes|continue-on-error):(?:\s|$)`)
	fieldLine   = regexp.MustCompile(`^(?:name|id|if|with|env|timeout-minutes|continue-on-error):(?:\s|$)`)
	jobFragment = regexp.MustCompile(`^(?:(?:runs-on|needs|environment|concurrency|timeout-minutes|continue-on-error): +|(?:strategy|services|container):(?:\s|$))`)
)

func run(pass *analysis.Pass) (any, error) {
	if pass.Pkg.Path() != workflow {
		return nil, nil
	}
	check(pass, steps, jobs)
	return nil, nil
}

func check(pass *analysis.Pass, stepList, jobList string) {
	// Consume one matching entry per occurrence, including identical writes.
	left := make(map[string]int)
	for line := range strings.Lines(stepList + "\n" + jobList) {
		if key := strings.TrimSpace(line); key != "" {
			left[key]++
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
			}
			report := func(pos token.Pos, kind, text string) {
				hash := sha256.Sum256([]byte(text))
				key := fmt.Sprintf("%s %s %s %x", kind, name, fn, hash[:8])
				if left[key] > 0 {
					left[key]--
					return
				}
				pass.Reportf(pos, "use actions.ActionStep, actions.RunStep or typed job fields instead of YAML: %s", key)
			}
			inspect(pass.TypesInfo, decl, name+":"+fn, report)
		}
	}
	for key, count := range left {
		if count > 0 {
			pass.Reportf(pass.Files[0].Pos(), "remove %d stale stepyaml exception(s): %s", count, key)
		}
	}
}

func inspect(info *types.Info, decl ast.Decl, owner string, report func(token.Pos, string, string)) {
	ast.Inspect(decl, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.KeyValueExpr:
			if key, ok := x.Key.(*ast.Ident); ok && key.Name == "Run" {
				if field, ok := info.Uses[key].(*types.Var); ok && field.IsField() && field.Pkg() != nil && field.Pkg().Path() == workflow+"/actions" {
					return false
				}
			}
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				if field, ok := lhs.(*ast.SelectorExpr); ok && field.Sel.Name == "Fields" && stepType(info.TypeOf(field.X)) == "RawStep" {
					report(field.Pos(), "RawStep", field.Sel.Name)
				}
			}
		case *ast.BinaryExpr:
			if x.Op == token.EQL || x.Op == token.NEQ {
				return false
			}
			if x.Op == token.ADD {
				return !checkText(info, x, report)
			}
		case *ast.BasicLit:
			if x.Kind == token.STRING {
				checkText(info, x, report)
			}
		case *ast.CompositeLit:
			kind := stepType(info.TypeOf(x))
			if kind == "RawStep" || (kind != "" && len(x.Elts) != 0) {
				report(x.Pos(), kind, types.ExprString(x))
			}
		case *ast.CallExpr:
			if info.Types[x.Fun].IsType() {
				if kind := stepType(info.TypeOf(x)); kind != "" {
					report(x.Pos(), kind, types.ExprString(x))
				}
			}
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
				fn, ok := info.Uses[sel.Sel].(*types.Func)
				if ok {
					switch fn.FullName() {
					case "strings.HasPrefix", "strings.TrimPrefix", "strings.Contains", "strings.Cut", "fmt.Errorf":
						return false
					}
				}
			}
		case *ast.Ident:
			obj, ok := info.Uses[x].(*types.Func)
			if !ok || obj.Pkg() == nil {
				break
			}
			switch obj.FullName() {
			case workflow + ".ConvertStepToYAML", workflow + ".convertStepToYAML":
				report(x.Pos(), "map-to-step", x.Name)
			case "(*" + workflow + ".compilation).renderStepFromMap":
				if owner != "redact_secrets.go:generateCustomSecretMaskingStep" {
					report(x.Pos(), "renderStepFromMap", x.Name)
				}
			case workflow + "/actions.AuthoredStep":
				if owner != "compiler_yaml_step_conversion.go:renderStepFromMap" {
					report(x.Pos(), "AuthoredStep", x.Name)
				}
			case workflow + "/jobsteps.LegacyText":
				if owner != "engine_execution.go:legacySteps" {
					report(x.Pos(), "LegacyText", x.Name)
				}
			}
		}
		return true
	})
}

func checkText(info *types.Info, expr ast.Expr, report func(token.Pos, string, string)) bool {
	value := info.Types[expr].Value
	if value == nil || value.Kind() != constant.String {
		return false
	}
	for line := range strings.SplitSeq(constant.StringVal(value), "\n") {
		if kind := yamlKind(line); kind != "" {
			report(expr.Pos(), kind, line)
		}
	}
	return true
}

func stepType(t types.Type) string {
	if ptr, ok := types.Unalias(t).(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return ""
	}
	switch named.Obj().Pkg().Path() + "." + named.Obj().Name() {
	case workflow + ".GitHubActionStep", workflow + "/actions.RawStep":
		return named.Obj().Name()
	}
	return ""
}

func yamlKind(line string) string {
	text := strings.TrimLeft(line, " ")
	indent := len(line) - len(text)
	if indent > 8 {
		return ""
	}
	if stepLine.MatchString(text) || (indent == 8 && fieldLine.MatchString(text)) {
		return "step"
	}
	if indent == 4 && jobLine.MatchString(text) {
		return "job"
	}
	if indent == 0 && jobFragment.MatchString(text) {
		return "job"
	}
	return ""
}
