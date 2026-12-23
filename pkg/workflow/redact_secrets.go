package workflow

import (
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/goccy/go-yaml"
)

var secretMaskingLog = logger.New("workflow:secret_masking")

// actionReferencePattern is replaced by a fast string scan in CollectActionReferences.
// Pattern (informational): `(?m)^\s+(?:-\s+)?uses:\s+(\S+)(?:\s+#\s*(.+?))?$`

// escapeSingleQuoteBackslash escapes single quotes and backslashes in a string to prevent
// injection when embedding data in single-quoted YAML strings using backslash escaping.
func escapeSingleQuoteBackslash(s string) string {
	// First escape backslashes, then escape single quotes
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

// CollectSecretReferences extracts all secret references from the workflow YAML
// This scans for patterns like ${{ secrets.SECRET_NAME }} or secrets.SECRET_NAME
func CollectSecretReferences(yamlContent string) []string {
	return jobsteps.CollectSecretReferences(yamlContent)
}
func CollectDynamicSecretReferences(yamlContent string) []string {
	return jobsteps.CollectDynamicSecretReferences(yamlContent)
}

func collectDynamicSecretReferencesFromFrontmatter(yamlContent string) ([]string, error) {
	var frontmatter map[string]any
	if err := yaml.Unmarshal([]byte(yamlContent), &frontmatter); err != nil {
		return nil, err
	}
	references := make(map[string]struct{})
	for key, value := range frontmatter {
		switch key {
		case "description", "docs", "graders", "intent", "redirect", "source":
			continue
		}
		collectDynamicSecretReferencesFromValue(value, references)
	}
	return sliceutil.SortedKeys(references), nil
}

func collectDynamicSecretReferencesFromValue(value any, references map[string]struct{}) {
	switch value := value.(type) {
	case string:
		for _, reference := range ExtractDynamicSecretReferencesFromValue(value) {
			references[reference] = struct{}{}
		}
	case map[string]any:
		for key, item := range value {
			if key == "graders" {
				continue
			}
			collectDynamicSecretReferencesFromValue(item, references)
		}
	case map[string]string:
		for _, item := range value {
			collectDynamicSecretReferencesFromValue(item, references)
		}
	case []any:
		for _, item := range value {
			collectDynamicSecretReferencesFromValue(item, references)
		}
	case []map[string]any:
		for _, item := range value {
			collectDynamicSecretReferencesFromValue(item, references)
		}
	case []string:
		for _, item := range value {
			collectDynamicSecretReferencesFromValue(item, references)
		}
	}
}

// CollectActionReferences extracts all external GitHub Action references from the workflow YAML.
// It returns a sorted, deduplicated list of "uses:" values, excluding local and
// self-repository references that start with "./" or "$/".
// Each entry includes the inline tag comment when present (e.g., "actions/checkout@sha # v4").
func CollectActionReferences(yamlContent string) []string {
	secretMaskingLog.Printf("Scanning workflow YAML (%d bytes) for action references", len(yamlContent))
	actionsMap := make(map[string]struct {
	})

	for line := range strings.SplitSeq(yamlContent, "\n") {
		if entry, ok := actionReferenceFromLine(line); ok {
			actionsMap[entry] = struct{}{}
		}
	}

	actions := sliceutil.SortedKeys(actionsMap)

	secretMaskingLog.Printf("Found %d unique external action reference(s) in workflow", len(actions))
	return actions
}

func actionReferenceFromLine(line string) (string, bool) {
	prefix, afterUses, found := strings.Cut(line, "uses:")
	if !found {
		return "", false
	}
	if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
		return "", false
	}

	trimmedPrefix := strings.TrimSpace(prefix)
	if trimmedPrefix != "" && trimmedPrefix != "-" {
		return "", false
	}

	rest := strings.TrimSpace(afterUses)
	if rest == "" {
		return "", false
	}
	spaceIdx := strings.IndexByte(rest, ' ')
	ref, comment := rest, ""
	if spaceIdx != -1 {
		ref = rest[:spaceIdx]
		afterRef := strings.TrimSpace(rest[spaceIdx:])
		if strings.HasPrefix(afterRef, "#") {
			comment = strings.TrimSpace(afterRef[1:])
		}
	}
	if strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "$/") {
		return "", false
	}
	if comment != "" {
		ref += " # " + comment
	}
	return ref, true
}

type redactionSteps struct {
	step    actions.ActionStep
	options jobsteps.GeneratedOptions
	hooks   string
	guard   actions.ActionStep
}

func (c *compilation) writeSecretRedactionStep(order *StepOrderTracker, refs jobsteps.References, data *WorkflowData, stagedPlan *DurableExecutionPlan) redactionSteps {
	secretReferences := refs.Static
	secretReferences = append(secretReferences, workflowCallSecretNames(data.Triggers.YAML)...)
	secretReferences = sliceutil.Deduplicate(secretReferences)
	dynamicSecretReferences := refs.Dynamic
	dynamicSecretReferences = append(dynamicSecretReferences, c.compileState.dynamicSecretReferences...)
	slices.Sort(dynamicSecretReferences)
	dynamicSecretReferences = slices.Compact(dynamicSecretReferences)

	// Always record that we're adding a secret redaction step, even if no secrets found
	// This is important for validation to ensure the step ordering is correct
	order.RecordSecretRedaction("Redact secrets in logs")

	secretMaskingLog.Printf("Generating redaction step for %d secret(s)", len(secretReferences))
	durableCopilot := stagedPlan != nil && data.Engine != nil && data.Engine.ID == "copilot"
	step := actions.GitHubScript(c.getCachedActionPin("actions/github-script"), secretRedactionScript(hasSecretMaskingSteps(data), durableCopilot))
	step.Name = "Redact secrets in logs"
	step.ID = "redact_secrets"
	step.If = actions.Context("always()")
	if durableCopilot {
		step.SetEnv("GH_AW_DURABLE_FILES", actions.Literal(stagedPlan.filesJSON()))
		step.SetEnv("GH_AW_DURABLE_ENGINE", actions.Literal("copilot"))
		step.SetEnv("GH_AW_DURABLE_STAGED", actions.Literal("${{ steps.stage_durable_files.outputs.present }}"))
	}
	opts := secretRedactionEnvironment(&step, secretReferences, dynamicSecretReferences)
	var hooks strings.Builder
	// Inject custom secret masking steps if configured
	if steps := secretMaskingSteps(data); len(steps) > 0 {
		secretMaskingLog.Printf("Injecting %d custom secret masking steps", len(steps))
		for i, id := range customSecretMaskingStepIDs(data) {
			if i >= 0 && i < len(steps) {
				trackedStep := maps.Clone(steps[i])
				trackedStep["id"] = id
				c.generateCustomSecretMaskingStep(order, &hooks, trackedStep, data)
			}
		}
	}
	return redactionSteps{
		step: step, options: opts, hooks: hooks.String(),
		guard: recoveryValidationStep("validate_recovery_envelopes", "staging uploads", secretMaskingSuccessCondition(data), c.getActionPin("actions/github-script")),
	}
}

func secretRedactionScript(custom, durableCopilot bool) string {
	const setup = `const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
setupGlobals(core, github, context, exec, io, getOctokit);
const { main } = require('${{ runner.temp }}/gh-aw/actions/redact_secrets.cjs');
`
	var options []string
	if custom {
		options = append(options, "prepareForCustomMasking: true")
	}
	if durableCopilot {
		options = append(options, "redactDurableCopilot: process.env.GH_AW_DURABLE_STAGED === 'true'")
	}
	args := ""
	if len(options) != 0 {
		args = "{ " + strings.Join(options, ", ") + " }"
	}
	return workflowyaml.RunnerTempScript(setup + "await main(" + args + ");\n")
}

func secretRedactionEnvironment(step *actions.ActionStep, secrets, dynamic []string) jobsteps.GeneratedOptions {
	var opts jobsteps.GeneratedOptions
	if len(secrets) > 0 {
		const base = "GH_AW_GITHUB_TOKEN_MINTED"
		name := base
		for suffix := 1; slices.Contains(secrets, name); suffix++ {
			name = fmt.Sprintf("%s_%d", base, suffix)
		}
		names := strings.Join(secrets, ",")
		step.SetEnv("GH_AW_SECRET_NAMES", actions.Literal(names))
		opts.Tokens = map[string]jobsteps.TokenField{
			"GH_AW_SECRET_NAMES": {Fallback: names, Minted: mintedToken, SecretName: name},
		}
	}
	for _, name := range secrets {
		step.SetEnv("SECRET_"+name, actions.Literal("${{ secrets."+name+" }}"))
	}
	for index, reference := range dynamic {
		step.SetEnv(fmt.Sprintf("GH_AW_DYNAMIC_SECRET_VALUE_%d", index), actions.Literal(reference))
	}
	return opts
}

// customSecretMaskingStepIDs preserves explicit IDs and assigns stable, non-conflicting
// IDs to unnamed hooks so their actual outcomes can gate artifact uploads.
func customSecretMaskingStepIDs(data *WorkflowData) []string {
	steps := secretMaskingSteps(data)
	if len(steps) == 0 {
		return nil
	}
	ids := make([]string, 0, len(steps))
	used := map[string]struct{}{"redact_secrets": {}}
	for _, step := range steps {
		id := ""
		if configuredID, ok := step["id"].(string); ok {
			id = configuredID
		}
		ids = append(ids, id)
		if id != "" {
			used[id] = struct{}{}
		}
	}
	for i, id := range ids {
		if id != "" {
			continue
		}
		base := fmt.Sprintf("redact_secrets_custom_%d", i)
		candidate := base
		for suffix := 1; ; suffix++ {
			if _, exists := used[candidate]; !exists {
				break
			}
			candidate = base + strings.Repeat("_", suffix)
		}
		ids[i] = candidate
		used[candidate] = struct{}{}
	}
	return ids
}

func secretRedactionSuccessCondition(data *WorkflowData) string {
	return secretMaskingSuccessCondition(data) + " && steps.validate_recovery_envelopes.outcome == 'success'"
}

func secretMaskingSuccessCondition(data *WorkflowData) string {
	var condition strings.Builder
	condition.WriteString("steps.redact_secrets.outcome == 'success'")
	for _, id := range customSecretMaskingStepIDs(data) {
		condition.WriteString(" && steps.")
		condition.WriteString(id)
		condition.WriteString(".outcome == 'success'")
	}
	return condition.String()
}

// generateCustomSecretMaskingStep generates a custom secret masking step from configuration
func (c *compilation) generateCustomSecretMaskingStep(order *StepOrderTracker, yaml *strings.Builder, step map[string]any, data *WorkflowData) {
	// Record the custom secret masking step for validation
	stepName := "Custom secret masking"
	if name, ok := step["name"].(string); ok {
		stepName = name
	}
	order.RecordSecretRedaction(stepName)

	// Generate the step YAML
	c.renderStepFromMap(yaml, step, data, "      ")
}
