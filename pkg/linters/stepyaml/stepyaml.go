// Package stepyaml keeps compiler steps and job settings structured.
package stepyaml

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
)

var Analyzer = analyzerutil.New("stepyaml", "reject hand-written workflow steps and job settings", run)

const workflow = "github.com/github/gh-aw/pkg/workflow"

var (
	stepLine    = regexp.MustCompile(`^(?:- +(?:name|id|if|uses|with|run|env|shell|working-directory|continue-on-error|timeout-minutes)|uses|run|shell|working-directory):(?:\s|$)`)
	jobLine     = regexp.MustCompile(`^(?:name|if|env|with|secrets|runs-on|needs|steps|strategy|services|container|environment|permissions|concurrency|outputs|defaults|timeout-minutes|continue-on-error):(?:\s|$)`)
	fieldLine   = regexp.MustCompile(`^(?:name|id|if|with|env|timeout-minutes|continue-on-error):(?:\s|$)`)
	jobFragment = regexp.MustCompile(`^(?:(?:runs-on|needs|environment|concurrency|timeout-minutes|continue-on-error): +|(?:strategy|services|container):(?:\s|$))`)
)

func run(pass *analysis.Pass) (any, error) {
	pkg := pass.Pkg.Path()
	if pkg != workflow && (!strings.HasPrefix(pkg, workflow+"/") || pkg == workflow+"/actions") {
		return nil, nil
	}
	dir := strings.TrimPrefix(strings.TrimPrefix(pkg, workflow), "/")
	report := func(pos token.Pos, kind string) {
		pass.Reportf(pos, "use actions.ActionStep, actions.RunStep or typed job fields instead of YAML: %s", kind)
	}
	ignored := nonYAMLText(pass)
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
			inspect(pass.TypesInfo, decl, path.Join(dir, name)+":"+fn, ignored, report)
		}
	}
	return nil, nil
}

// Ignore only the payload or pattern, not calls nested inside its arguments.
func nonYAMLText(pass *analysis.Pass) map[ast.Expr]bool {
	info := pass.TypesInfo
	ignored := make(map[ast.Expr]bool)
	values := make(map[types.Object]ast.Expr)
	uses := make(map[types.Object]int)
	for _, obj := range info.Uses {
		uses[obj]++
	}
	script := func(key *ast.Ident, value ast.Expr) {
		field, ok := info.Uses[key].(*types.Var)
		if !ok || key.Name != "Run" || !field.IsField() || field.Pkg() == nil || field.Pkg().Path() != workflow+"/actions" {
			return
		}
		if id, ok := ast.Unparen(value).(*ast.Ident); ok {
			uses[info.Uses[id]]--
		}
		markScript(value, ignored)
	}
	for _, file := range pass.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if len(x.Lhs) == len(x.Rhs) {
					for i, lhs := range x.Lhs {
						if sel, ok := lhs.(*ast.SelectorExpr); ok {
							script(sel.Sel, x.Rhs[i])
						}
					}
				}
				if id, ok := x.Lhs[0].(*ast.Ident); ok && len(x.Lhs) == 1 && x.Tok == token.DEFINE {
					values[info.Defs[id]] = x.Rhs[0]
				}
			case *ast.ValueSpec:
				if len(x.Names) == 1 && len(x.Values) == 1 {
					values[info.Defs[x.Names[0]]] = x.Values[0]
				}
			case *ast.KeyValueExpr:
				if key, ok := x.Key.(*ast.Ident); ok {
					script(key, x.Value)
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok {
					if fn, ok := info.Uses[id].(*types.Func); ok && fn.FullName() == workflow+".NewValidationError" && len(x.Args) == 4 {
						markScript(x.Args[3], ignored)
					}
				}
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok {
					break
				}
				if fn, ok := info.Uses[sel.Sel].(*types.Func); ok {
					switch fn.FullName() {
					case "strings.HasPrefix", "strings.TrimPrefix", "strings.Contains", "strings.Cut", "strings.CutPrefix":
						ignored[x.Args[1]] = true
					case "fmt.Errorf", "errors.New":
						markScript(x.Args[0], ignored)
					}
				}
			}
			return true
		})
	}
	for obj, expr := range values {
		if count, used := uses[obj]; used && count == 0 {
			markScript(expr, ignored)
		}
	}
	return ignored
}

func markScript(value ast.Expr, ignored map[ast.Expr]bool) {
	ast.Inspect(value, func(n ast.Node) bool {
		if expr, ok := n.(ast.Expr); ok {
			ignored[expr] = true
		}
		return true
	})
}

func inspect(info *types.Info, decl ast.Decl, owner string, ignored map[ast.Expr]bool, report func(token.Pos, string)) {
	ast.Inspect(decl, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range x.Lhs {
				if field, ok := lhs.(*ast.SelectorExpr); ok && field.Sel.Name == "Fields" && stepType(info.TypeOf(field.X)) == "RawStep" {
					report(field.Pos(), "RawStep")
				}
			}
		case *ast.BinaryExpr:
			if ignored[x] && info.Types[x].Value != nil {
				return false
			}
			if x.Op == token.EQL || x.Op == token.NEQ {
				ignored[x.X], ignored[x.Y] = true, true
			}
			if x.Op == token.ADD && !ignored[x] {
				if checkText(info, x, report) {
					return false
				}
				if rhs := info.Types[x.Y].Value; rhs != nil && rhs.Kind() == constant.String && jobLine.MatchString(constant.StringVal(rhs)) {
					report(x.Y.Pos(), "job")
					ignored[x.Y] = true
				}
			}
		case *ast.BasicLit:
			if x.Kind == token.STRING && !ignored[x] {
				checkText(info, x, report)
			}
		case *ast.CompositeLit:
			kind := stepType(info.TypeOf(x))
			if kind == "RawStep" || (kind != "" && len(x.Elts) != 0) {
				report(x.Pos(), kind)
			}
		case *ast.CallExpr:
			if info.Types[x.Fun].IsType() {
				if kind := stepType(info.TypeOf(x)); kind != "" {
					report(x.Pos(), kind)
				}
			}
		case *ast.Ident:
			obj, ok := info.Uses[x].(*types.Func)
			if !ok || obj.Pkg() == nil {
				break
			}
			switch obj.Origin().FullName() {
			case workflow + ".ConvertStepToYAML", workflow + ".convertStepToYAML":
				if owner != "safe_outputs_authorization.go:authorizationStepFragment" {
					report(x.Pos(), "map-to-step")
				}
			case "(*" + workflow + ".compilation).renderStepFromMap":
				if owner != "redact_secrets.go:generateCustomSecretMaskingStep" {
					report(x.Pos(), "renderStepFromMap")
				}
			case workflow + "/actions.AuthoredStep":
				if owner != "lint/authored_execution.go:checkAuthoredTemplateInjection" && owner != "jobsteps/actions.go:Authored" {
					report(x.Pos(), "AuthoredStep")
				}
			case workflow + "/actions.WithAuthorText":
				switch owner {
				case "behavior_defined_engine.go:verificationStep", "behavior_defined_engine_execution.go:buildBehaviorDefinedExecutionStep",
					"behavior_defined_engine_execution.go:buildConfigFileStep", "behavior_defined_engine_scripts.go:buildScriptWriteStep",
					"claude_engine.go:prepareExecution", "compiler_safe_outputs_steps.go:buildCustomScriptFilesStep",
					"engine_execution.go:executionHeader", "mcp_setup_gateway.go:gatewayStep", "mcp_setup_scripts.go:generateMCPScriptsSetup",
					"nodejs.go:installCommandStep", "universal_llm_consumer_engine.go:BuildCLIEngineExecutionSteps":
				default:
					report(x.Pos(), obj.Name())
				}
			case "(*" + workflow + "/jobsteps.External[T]).Steps":
				switch owner {
				case "compiler_activation_steps.go:addActivationSecretValidationStep", "installation.go:emit", "mcp_setup_gateway.go:generateMCPGatewaySetupWithPins",
					"compiler_yaml_ai_execution.go:emitEngineExecutionSteps", "compiler_yaml_ai_execution.go:generateEngineInstallAndPreAgentSteps",
					"compiler_yaml_ai_execution.go:generateAgentRunSteps":
				default:
					report(x.Pos(), "External.Steps")
				}
			case "(*" + workflow + "/jobsteps.External[T]).Execution":
				if owner != "compiler_yaml_ai_execution.go:emitEngineExecutionSteps" && owner != "jobsteps/external.go:Steps" {
					report(x.Pos(), "External.Execution")
				}
			case workflow + "/jobsteps.RenderGeneratedStep":
				switch owner {
				case "compiler_yaml_step_conversion.go:ConvertStepToYAML", "jobsteps/actions.go:Indexed", "jobsteps/actions.go:lower",
					"jobsteps/list.go:WithFields", "jobsteps/list.go:Transform":
				default:
					report(x.Pos(), "map-to-step")
				}
			case workflow + "/jobsteps.Authored":
				switch owner {
				case "compiler_yaml_ai_execution.go:appendEngineConfig", "redact_secrets.go:generateCustomSecretMaskingStep",
					"threat_detection_steps.go:buildCustomThreatDetectionSteps", "jobsteps/actions.go:AuthoredSection", "jobsteps/list.go:WithFields":
				default:
					report(x.Pos(), obj.Name())
				}
			case workflow + "/jobsteps.AuthoredSection":
				if owner != "compiler_yaml_step_lifecycle.go:addAgentSection" {
					report(x.Pos(), obj.Name())
				}
			case workflow + "/jobsteps.SourceStep":
				if owner != "compiler_yaml_step_lifecycle.go:setupSection" && owner != "compiler_yaml_runtime_setup.go:writeCustomSteps" {
					report(x.Pos(), obj.Name())
				}
			case workflow + "/jobsteps.Indexed":
				if owner != "compiler_yaml_step_conversion.go:authoredStep" && owner != "jobsteps/actions.go:SourceStep" && owner != "jobsteps/external.go:Execution" {
					report(x.Pos(), obj.Name())
				}
			case workflow + ".authoredStep":
				if owner != "compiler_pre_activation_job.go:extractPreActivationJobSteps" && owner != "compiler_pre_activation_job.go:buildPreActivationJob" && owner != "compiler_job_step_helpers.go:extractPinnedJobSteps" &&
					owner != "safe_jobs.go:prepareSafeJobSteps" && owner != "compiler_safe_outputs_job.go:buildSafeOutputsUserProvidedSteps" &&
					owner != "compiler_work_queue_claim_adapters.go:renderWorkQueuePreparedCustomSteps" && owner != "safe_outputs_actions.go:buildActionStep" {
					report(x.Pos(), "AuthoredStep")
				}

			}
		}
		return true
	})
}

func checkText(info *types.Info, expr ast.Expr, report func(token.Pos, string)) bool {
	value := info.Types[expr].Value
	if value == nil || value.Kind() != constant.String {
		return false
	}
	text := constant.StringVal(value)
	first, _, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(strings.TrimSpace(first), "#") && (strings.HasSuffix(first, ". Example:") || strings.Contains(text, "\ntools:\n") || strings.Contains(text, "\nsandbox:\n") || strings.Contains(text, "\nevals:\n")) {
		return true
	}
	for line := range strings.SplitSeq(text, "\n") {
		if kind := yamlKind(line); kind != "" {
			report(expr.Pos(), kind)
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
	if fragment, ok := strings.CutPrefix(line, "%s"); ok {
		line = strings.TrimLeft(fragment, " ")
		if strings.HasPrefix(fragment, "        ") && fieldLine.MatchString(line) {
			return "step"
		}
		if jobLine.MatchString(line) {
			return "job"
		}
	}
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
