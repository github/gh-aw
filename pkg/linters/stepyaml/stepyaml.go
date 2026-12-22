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
	stepLine  = regexp.MustCompile(`^(?:- +(?:name|id|if|uses|with|run|env|shell|working-directory|continue-on-error|timeout-minutes)|uses|run|shell|working-directory):(?:\s|$)`)
	jobLine   = regexp.MustCompile(`^(?:runs-on|needs|steps|strategy|services|container|environment|permissions|concurrency|outputs|defaults|timeout-minutes|continue-on-error):(?:\s|$)`)
	fieldLine = regexp.MustCompile(`^(?:name|id|if|with|env|timeout-minutes|continue-on-error):(?:\s|$)`)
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
		if key := strings.TrimSpace(line); key != "" && !strings.HasPrefix(key, "#") {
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
			ast.Inspect(decl, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.BasicLit, *ast.BinaryExpr:
					expr, ok := n.(ast.Expr)
					if !ok {
						break
					}
					value := pass.TypesInfo.Types[expr].Value
					if value != nil && value.Kind() == constant.String {
						for line := range strings.SplitSeq(constant.StringVal(value), "\n") {
							if kind := yamlKind(line); kind != "" {
								report(n.Pos(), kind, line)
							}
						}
						return false
					}
				case *ast.CompositeLit:
					kind := stepType(pass.TypesInfo.TypeOf(x))
					if kind == "RawStep" || (kind != "" && len(x.Elts) != 0) {
						report(x.Pos(), kind, types.ExprString(x))
					}
				case *ast.CallExpr:
					if pass.TypesInfo.Types[x.Fun].IsType() {
						if kind := stepType(pass.TypesInfo.TypeOf(x)); kind != "" {
							report(x.Pos(), kind, types.ExprString(x))
						}
					}
				case *ast.Ident:
					obj, ok := pass.TypesInfo.Uses[x].(*types.Func)
					if !ok || obj.Pkg() == nil {
						break
					}
					switch obj.FullName() {
					case workflow + "/actions.AuthoredStep":
						if name != "compiler_yaml_step_conversion.go" || fn != "renderStepFromMap" {
							report(x.Pos(), "AuthoredStep", x.Name)
						}
					case workflow + "/jobsteps.LegacyText":
						if name != "engine_execution.go" || fn != "legacySteps" {
							report(x.Pos(), "LegacyText", x.Name)
						}
					}
				}
				return true
			})
		}
	}
	for key, count := range left {
		if count > 0 {
			pass.Reportf(pass.Files[0].Pos(), "remove %d stale stepyaml exception(s): %s", count, key)
		}
	}
}

func stepType(t types.Type) string {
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
	if stepLine.MatchString(text) || (indent >= 8 && fieldLine.MatchString(text)) {
		return "step"
	}
	if (indent == 4 || indent == 0) && (jobLine.MatchString(text) || (indent == 4 && fieldLine.MatchString(text))) {
		return "job"
	}
	return ""
}
