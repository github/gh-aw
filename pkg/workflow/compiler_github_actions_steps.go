package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var compilerGitHubActionsStepsLog = logger.New("workflow:compiler_github_actions_steps")

// generateGitHubScriptWithRequire generates a github-script step that loads a module using require().
// Instead of repeating the global variable assignments inline, it uses the setup_globals helper function.
//
// Parameters:
//   - scriptPath: The path to the .cjs file to require (e.g., "check_stop_time.cjs")
//
// Returns a string containing the complete script content to be used in a github-script action's "script:" field.
func generateGitHubScriptWithRequire(scriptPath string) string {
	return generateGitHubScriptWithCredentialSource(scriptPath, false)
}

func generateGitHubScriptWithCredentialSource(scriptPath string, withCredentialSource bool) string {
	compilerGitHubActionsStepsLog.Printf("Generating GitHub script step with require: %s", scriptPath)
	return generateGitHubScriptSetup(withCredentialSource) +
		"            const { main } = require('" + path.Join(SetupActionDestination, scriptPath) + "');\n" +
		"            await main();\n"
}

func scriptMain(module string) string {
	return workflowyaml.RunnerTempScript(workflowyaml.GitHubScriptSetupBody(false) +
		"const { main } = require('" + path.Join(SetupActionDestination, module) + "');\nawait main();\n")
}

func generateCommandFailureStatusScript() string {
	return workflowyaml.RunnerTempScript(workflowyaml.GitHubScriptSetupBody(false) +
		"const { postFailureStatusComment } = require('" + SetupActionDestination + "/add_workflow_run_comment.cjs');\nawait postFailureStatusComment();\n")
}

func generateGitHubScriptSetup(withCredentialSource bool) string {
	return workflowyaml.GitHubScriptSetup(withCredentialSource)
}

func placeholderEnvironment(mappings []*ExpressionMapping, file string) map[string]string {
	env := map[string]string{"GH_AW_PROMPT": file}
	for _, mapping := range mappings {
		value := mapping.Content
		if !mapping.IsLiteral && len(value) >= 2 && (value[0] == '\'' || value[0] == '"') && value[len(value)-1] == value[0] {
			quoted := value
			value = value[1 : len(value)-1]
			if quoted[0] == '\'' && !strings.Contains(value, "\n") {
				value = strings.ReplaceAll(value, "''", "'")
			}
		} else {
			value = mapping.environmentValue()
		}
		env[mapping.EnvVar] = value
	}
	return env
}

func placeholderStep(ref string, mappings []*ExpressionMapping) WorkflowStep {
	return WorkflowStep{
		Name: "Substitute placeholders", Uses: ref,
		Env:  placeholderEnvironment(mappings, constants.AwPromptsFileExpr),
		With: map[string]any{"script": placeholderScript(mappings)},
	}
}

type inlineArtifactSubstitutionTarget struct {
	Directory string
	Extension string
}

func promptAuthorExpressions(mappings []*ExpressionMapping) map[string]string {
	bindings := make(map[string]string)
	for _, mapping := range mappings {
		if mapping.Original == "" {
			continue
		}
		binding := mapping.EnvVar
		if mapping.IsLiteral {
			binding = "__" + binding + "__"
		}
		bindings[conditions.StripExpressionWrapper(mapping.Original)] = binding
	}
	return bindings
}

func promptInterpolationOptions(mappings []*ExpressionMapping) string {
	var options []string
	if bindings := promptDeferredBindingsJSON(mappings); bindings != "{}" {
		options = append(options, "deferredBindings: "+bindings)
	}
	if bindings := promptAuthorExpressions(mappings); len(bindings) > 0 {
		encoded, _ := json.Marshal(bindings) //nolint:jsonmarshalignoredeerror // Marshaling string bindings cannot fail.
		options = append(options, "authorExpressions: "+string(encoded))
	}
	return strings.Join(options, ", ")
}

// Only compiler-authored late bindings remain substitutable after interpolation.
// Runtime values that merely resemble these placeholders stay literal.
func promptDeferredBindingsJSON(mappings []*ExpressionMapping) string {
	var bindings []string
	for _, mapping := range mappings {
		if mapping.IsLiteral && strings.HasPrefix(mapping.Content, "__GH_AW_DEFERRED_") && strings.HasSuffix(mapping.Content, "__") {
			bindings = append(bindings, fmt.Sprintf("%q:%q", mapping.EnvVar, mapping.Content))
		}
	}
	return "{" + strings.Join(bindings, ",") + "}"
}

func runnerTempScriptStep(ref, script string) actions.ActionStep {
	return actions.GitHubScript(ref, workflowyaml.RunnerTempScript(script))
}

func deferredPromptStep(engines engineBinding, engineID, ref string, bindings []*ExpressionMapping) actions.ActionStep {
	baseDir := engines.engineConfigBaseDir(engineID)
	script := placeholderScript(bindings,
		inlineArtifactSubstitutionTarget{Directory: path.Join(baseDir, "agents"), Extension: parser.GetEngineSubAgentExt(engines.engineRuntimeID(engineID))},
		inlineArtifactSubstitutionTarget{Directory: path.Join(baseDir, "skills"), Extension: engineInlineSkillExt(engines.engineRuntimeID(engineID))},
	)
	step := runnerTempScriptStep(ref, script)
	step.Name = constants.DeferredPromptStepName
	step.ID = actions.StepID(constants.DeferredPromptStepID.String())
	env := placeholderEnvironment(bindings, constants.AwPromptsFile)
	step.SetEnv("GH_AW_PROMPT", actions.Literal(env["GH_AW_PROMPT"]))
	for _, mapping := range bindings {
		step.SetEnv(mapping.EnvVar, actions.Literal(env[mapping.EnvVar]))
	}
	return step
}

func placeholderScript(expressionMappings []*ExpressionMapping, inlineArtifacts ...inlineArtifactSubstitutionTarget) string {
	var script strings.Builder
	script.WriteString("const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	script.WriteString("setupGlobals(core, github, context, exec, io, getOctokit);\n\n")
	script.WriteString("const substitutePlaceholders = require('" + SetupActionDestination + "/substitute_placeholders.cjs');\n\n")
	script.WriteString("// Call the substitution function\n")
	script.WriteString("return await substitutePlaceholders({\n")
	script.WriteString("  file: process.env.GH_AW_PROMPT,\n")
	if bindings := promptDeferredBindingsJSON(expressionMappings); bindings != "{}" {
		script.WriteString("  deferredBindings: " + bindings + ",\n")
	}
	if len(inlineArtifacts) > 0 {
		targets := make([]string, 0, len(inlineArtifacts))
		for _, target := range inlineArtifacts {
			targets = append(targets, fmt.Sprintf(`{"directory":%q,"extension":%q}`, target.Directory, target.Extension))
		}
		fmt.Fprintf(&script, "  inlineArtifacts: [%s],\n", strings.Join(targets, ",")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	script.WriteString("  substitutions: {\n")

	for i, mapping := range expressionMappings {
		comma := ","
		if i == len(expressionMappings)-1 {
			comma = ""
		}
		fmt.Fprintf(&script, "    %s: process.env.%s%s\n", mapping.EnvVar, mapping.EnvVar, comma) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	script.WriteString("  }\n")
	script.WriteString("});\n")
	return script.String()
}
