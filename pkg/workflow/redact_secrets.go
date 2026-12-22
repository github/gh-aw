package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/goccy/go-yaml"
)

var secretMaskingLog = logger.New("workflow:secret_masking")

// secretsPrefix is the literal string used to locate secret references.
// Pattern (informational): `secrets\.([A-Z][A-Z0-9_]*)`
const secretsPrefix = "secrets."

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
	secretMaskingLog.Printf("Scanning workflow YAML (%d bytes) for secret references", len(yamlContent))
	secretsMap := make(map[string]struct {
	})

	// Walk through the content looking for every occurrence of "secrets."
	// followed by an uppercase identifier [A-Z][A-Z0-9_]*.
	rest := yamlContent
	for {
		idx := strings.Index(rest, secretsPrefix)
		if idx == -1 {
			break
		}
		// Advance past "secrets."
		rest = rest[idx+len(secretsPrefix):]

		// First character of the name must be an uppercase letter
		first, _ := utf8.DecodeRuneInString(rest)
		if first < 'A' || first > 'Z' {
			continue
		}

		// Consume [A-Z0-9_]* for the rest of the name
		end := 1
		for i := range rest {
			if i == 0 {
				continue
			}
			c := rest[i]
			if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
				end = i + 1
				continue
			}
			end = i
			break
		}
		secretsMap[rest[:end]] = struct {
		}{}
		rest = rest[end:]
	}

	for name := range ExtractSecretsFromValue(yamlContent) {
		if name == strings.ToUpper(name) {
			secretsMap[name] = struct{}{}
		}
	}

	// Convert map to sorted slice for consistent ordering
	secrets := sliceutil.SortedKeys(secretsMap)

	secretMaskingLog.Printf("Found %d unique secret reference(s) in workflow", len(secrets))

	return secrets
}

func CollectDynamicSecretReferences(yamlContent string) []string {
	references := make(map[string]struct{})
	for _, reference := range ExtractDynamicSecretReferencesFromValue(yamlContent) {
		references[reference] = struct{}{}
	}
	return sliceutil.SortedKeys(references)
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

func (c *compilation) generateSecretRedactionStep(order *StepOrderTracker, yaml *strings.Builder, yamlContent string, data *WorkflowData, stagedPlan *DurableExecutionPlan) tokenFields {
	// Extract secret references from the generated YAML
	secretReferences := CollectSecretReferences(yamlContent)
	secretReferences = append(secretReferences, workflowCallSecretNames(data.Triggers.YAML)...)
	secretReferences = sliceutil.Deduplicate(secretReferences)
	dynamicSecretReferences := CollectDynamicSecretReferences(yamlContent)
	dynamicSecretReferences = append(dynamicSecretReferences, c.compileState.dynamicSecretReferences...)
	slices.Sort(dynamicSecretReferences)
	dynamicSecretReferences = slices.Compact(dynamicSecretReferences)

	// Always record that we're adding a secret redaction step, even if no secrets found
	// This is important for validation to ensure the step ordering is correct
	order.RecordSecretRedaction("Redact secrets in logs")

	secretMaskingLog.Printf("Generating redaction step for %d secret(s)", len(secretReferences))
	yaml.WriteString("      - name: Redact secrets in logs\n")
	yaml.WriteString("        id: redact_secrets\n")
	yaml.WriteString("        if: always()\n")
	yaml.WriteString("        uses: " + c.getCachedActionPin("actions/github-script", data) + "\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	durableCopilot := stagedPlan != nil && data.Engine != nil && data.Engine.ID == "copilot"
	writeSecretRedactionScript(yaml, data, durableCopilot)

	if durableCopilot || len(secretReferences) > 0 || len(dynamicSecretReferences) > 0 {
		yaml.WriteString("        env:\n")
	}
	if durableCopilot {
		generateCopilotCheckpointRedactionEnv(yaml, stagedPlan)
	}
	fields := writeSecretRedactionEnvironment(yaml, secretReferences, dynamicSecretReferences)

	// Inject custom secret masking steps if configured
	if steps := secretMaskingSteps(data); len(steps) > 0 {
		secretMaskingLog.Printf("Injecting %d custom secret masking steps", len(steps))
		for i, id := range customSecretMaskingStepIDs(data) {
			if i >= 0 && i < len(steps) {
				trackedStep := maps.Clone(steps[i])
				trackedStep["id"] = id
				c.generateCustomSecretMaskingStep(order, yaml, trackedStep, data)
			}
			return fields
		}
	}
}

func writeSecretRedactionScript(yaml *strings.Builder, data *WorkflowData, durableCopilot bool) {
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/redact_secrets.cjs');\n")

	var options []string
	if hasSecretMaskingSteps(data) {
		options = append(options, "prepareForCustomMasking: true")
	}
	if durableCopilot {
		options = append(options, "redactDurableCopilot: process.env.GH_AW_DURABLE_STAGED === 'true'")
	}
	if len(options) > 0 {
		yaml.WriteString("            await main({ " + strings.Join(options, ", ") + " });\n")
		return
	}
	yaml.WriteString("            await main();\n")
}

func writeSecretRedactionEnvironment(yaml *strings.Builder, secretReferences, dynamicSecretReferences []string) tokenFields {
	var fields tokenFields
	escapedRefs := make([]string, 0, len(secretReferences))
	for _, ref := range secretReferences {
		escapedRefs = append(escapedRefs, escapeSingleQuoteBackslash(ref))
	}
	if len(escapedRefs) > 0 {
		const base = "GH_AW_GITHUB_TOKEN_MINTED"
		name := base
		for suffix := 1; slices.Contains(secretReferences, name); suffix++ {
			name = fmt.Sprintf("%s_%d", base, suffix)
		}
		yaml.WriteString("          GH_AW_SECRET_NAMES: '" + strings.Join(escapedRefs, ","))
		fields.add(yaml.Len(), "'\n", ","+name+"'\n          SECRET_"+name+": "+mintedToken+"\n")
		yaml.WriteString("'\n")
	}

	for _, secretName := range secretReferences {
		escapedSecretName := escapeSingleQuoteBackslash(secretName)
		yaml.WriteString("          SECRET_" + escapedSecretName + ": ${{ secrets." + secretName + " }}\n")
	}
	for index, reference := range dynamicSecretReferences {
		fmt.Fprintf(yaml, "          GH_AW_DYNAMIC_SECRET_VALUE_%d: %q\n", index, reference) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	return fields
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
func (c *compilerInputs) generateCustomSecretMaskingStep(order *StepOrderTracker, yaml *strings.Builder, step map[string]any, data *WorkflowData) {
	// Record the custom secret masking step for validation
	stepName := "Custom secret masking"
	if name, ok := step["name"].(string); ok {
		stepName = name
	}
	order.RecordSecretRedaction(stepName)

	// Generate the step YAML
	c.renderStepFromMap(yaml, step, data, "      ")
}
