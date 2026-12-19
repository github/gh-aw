package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/conditions"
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

func generateCommandFailureStatusScript() string {
	return generateGitHubScriptSetup(false) +
		"            const { postFailureStatusComment } = require('" + SetupActionDestination + "/add_workflow_run_comment.cjs');\n" +
		"            await postFailureStatusComment();\n"
}

func generateGitHubScriptSetup(withCredentialSource bool) string {
	// Use the setup_globals helper to store GitHub Actions objects in global scope
	setupCall := "            setupGlobals(core, github, context, exec, io, getOctokit"
	if withCredentialSource {
		setupCall += ", process.env.GH_AW_GITHUB_TOKEN_SOURCE"
	}
	return "            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n" +
		setupCall + ");\n"
}

// generatePlaceholderSubstitutionStep generates a JavaScript-based step that performs
// safe placeholder substitution using the substitute_placeholders script.
// This replaces the multiple sed commands with a single JavaScript step.
func generatePlaceholderSubstitutionStep(yaml *strings.Builder, expressionMappings []*ExpressionMapping, indent string, data *WorkflowData, pins ...actionPinServices) {
	generatePlaceholderSubstitutionStepForFile(yaml, expressionMappings, indent, data, "Substitute placeholders", constants.AwPromptsFileExpr, pins...)
}

func generatePlaceholderSubstitutionStepForFile(yaml *strings.Builder, expressionMappings []*ExpressionMapping, indent string, data *WorkflowData, name, promptFile string, pins ...actionPinServices) {
	if len(expressionMappings) == 0 {
		return
	}
	var activePins actionPinServices
	if len(pins) > 0 {
		activePins = pins[0]
	}

	compilerGitHubActionsStepsLog.Printf("Generating placeholder substitution step with %d mappings", len(expressionMappings))

	// Use actions/github-script to perform the substitutions
	yaml.WriteString(indent + "- name: " + name + "\n")
	fmt.Fprintf(yaml, indent+"  uses: %s\n", getCachedActionPinWithPins("actions/github-script", data, activePins)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString(indent + "  env:\n")
	fmt.Fprintf(yaml, indent+"    GH_AW_PROMPT: %s\n", promptFile) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	generatePlaceholderEnvironment(yaml, expressionMappings, indent)
	generatePlaceholderSubstitutionScript(yaml, expressionMappings, indent)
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

func (c *compilation) generateDeferredPromptSubstitutionStep(engines engineBinding, yaml *strings.Builder, data *WorkflowData, bindings []*ExpressionMapping) {
	if len(bindings) == 0 {
		return
	}
	yaml.WriteString("      - name: " + constants.DeferredPromptStepName + "\n")
	yaml.WriteString("        id: " + constants.DeferredPromptStepID.String() + "\n")
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script", data)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        env:\n")
	fmt.Fprintf(yaml, "          GH_AW_PROMPT: %s\n", constants.AwPromptsFile) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	generatePlaceholderEnvironment(yaml, bindings, "      ")
	engineID := ""
	if data.Engine != nil {
		engineID = data.Engine.ID
	}
	baseDir := engines.engineConfigBaseDir(engineID)
	generatePlaceholderSubstitutionScript(yaml, bindings, "      ",
		inlineArtifactSubstitutionTarget{Directory: path.Join(baseDir, "agents"), Extension: parser.GetEngineSubAgentExt(engines.engineRuntimeID(engineID))},
		inlineArtifactSubstitutionTarget{Directory: path.Join(baseDir, "skills"), Extension: engineInlineSkillExt(engines.engineRuntimeID(engineID))},
	)
}

func generatePlaceholderEnvironment(yaml *strings.Builder, expressionMappings []*ExpressionMapping, indent string) {
	// Add all environment variables
	// For static values (wrapped in quotes), output them directly without ${{ }}
	// For GitHub expressions, wrap them in ${{ }}
	for _, mapping := range expressionMappings {
		if mapping.IsLiteral {
			writeYAMLEnv(yaml, indent+"    ", mapping.EnvVar, mapping.Content)
			continue
		}
		content := mapping.Content
		// Check if this is a static quoted value (starts and ends with quotes)
		if (strings.HasPrefix(content, "'") && strings.HasSuffix(content, "'")) ||
			(strings.HasPrefix(content, "\"") && strings.HasSuffix(content, "\"")) {
			// Static value - output directly without ${{ }} wrapper
			// Check if inner value is multi-line; if so use a YAML double-quoted scalar
			// with escaped newlines to avoid invalid YAML.
			innerValue := content[1 : len(content)-1]
			if strings.Contains(innerValue, "\n") {
				escaped := strings.ReplaceAll(innerValue, `\`, `\\`)
				escaped = strings.ReplaceAll(escaped, `"`, `\"`)
				escaped = strings.ReplaceAll(escaped, "\n", `\n`)
				fmt.Fprintf(yaml, indent+"    %s: \"%s\"\n", mapping.EnvVar, escaped) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			} else {
				fmt.Fprintf(yaml, indent+"    %s: %s\n", mapping.EnvVar, content) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			}
		} else {
			// GitHub expression - wrap in ${{ }}
			fmt.Fprintf(yaml, indent+"    %s: ${{ %s }}\n", mapping.EnvVar, content) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}
}

func generatePlaceholderSubstitutionScript(yaml *strings.Builder, expressionMappings []*ExpressionMapping, indent string, inlineArtifacts ...inlineArtifactSubstitutionTarget) {
	yaml.WriteString(indent + "  with:\n")
	yaml.WriteString(indent + "    script: |\n")

	// Use setup_globals helper to make GitHub Actions objects available globally
	yaml.WriteString(indent + "      const { setupGlobals } = require('" + path.Join(SetupActionDestination, "setup_globals.cjs") + "');\n")
	yaml.WriteString(indent + "      setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString(indent + "      \n")
	// Use require() to load script from copied files
	yaml.WriteString(indent + "      const substitutePlaceholders = require('" + path.Join(SetupActionDestination, "substitute_placeholders.cjs") + "');\n")
	yaml.WriteString(indent + "      \n")
	yaml.WriteString(indent + "      // Call the substitution function\n")
	yaml.WriteString(indent + "      return await substitutePlaceholders({\n")
	yaml.WriteString(indent + "        file: process.env.GH_AW_PROMPT,\n")
	if bindings := promptDeferredBindingsJSON(expressionMappings); bindings != "{}" {
		yaml.WriteString(indent + "        deferredBindings: " + bindings + ",\n")
	}
	if len(inlineArtifacts) > 0 {
		targets := make([]string, 0, len(inlineArtifacts))
		for _, target := range inlineArtifacts {
			targets = append(targets, fmt.Sprintf(`{"directory":%q,"extension":%q}`, target.Directory, target.Extension))
		}
		fmt.Fprintf(yaml, indent+"        inlineArtifacts: [%s],\n", strings.Join(targets, ",")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	yaml.WriteString(indent + "        substitutions: {\n")

	for i, mapping := range expressionMappings {
		comma := ","
		if i == len(expressionMappings)-1 {
			comma = ""
		}
		fmt.Fprintf(yaml, indent+"          %s: process.env.%s%s\n", mapping.EnvVar, mapping.EnvVar, comma) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}

	yaml.WriteString(indent + "        }\n")
	yaml.WriteString(indent + "      });\n")
}
