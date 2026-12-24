package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/jobsteps"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/goccy/go-yaml"
)

var stepConversionLog = logger.New("workflow:compiler_yaml_step_conversion")

// unverifiedCreatorActionPrefixes lists action owner/repo prefixes whose publishers are not
// GitHub-verified on the Marketplace. The compiler injects a zizmor suppression comment before
// any uses: line whose action reference starts with one of these prefixes so that the
// informational github_action_from_unverified_creator_used finding is acknowledged in the
// compiled output. All such actions are already SHA-pinned by the compiler, so the residual
// risk is publisher-identity compromise rather than mutable-ref tampering.
//
// Runtimes handled in generateSetupStep (erlef/, astral-sh/) emit the annotation inline in
// the GitHubActionStep slice and do not rely on this list; they are included here as a
// belt-and-suspenders fallback for any code path that emits those uses: lines outside of
// generateSetupStep.
var unverifiedCreatorActionPrefixes = []string{
	"safedep/",
	"super-linter/",
	"actions-ecosystem/",
	"erlef/",
	"astral-sh/",
}

// injectZizmorUnverifiedCreatorAnnotations scans a YAML string for uses: lines that reference
// actions from known unverified creators and inserts a
// "# zizmor: ignore[github_action_from_unverified_creator_used]" comment on the preceding line.
// This is needed because YAML comments are stripped during parse/marshal round-trips, so the
// annotation cannot be preserved from source .md files — it must be re-injected here.
func injectZizmorUnverifiedCreatorAnnotations(yamlStr string) string {
	lines := strings.Split(yamlStr, "\n")
	result := make([]string, 0, len(lines)+4)
	var blockScalarState yamlBlockScalarState
	for _, line := range lines {
		if blockScalarState.update(line) {
			result = append(result, line)
			continue
		}

		trimmed := strings.TrimLeft(line, " \t")
		if actionRef, ok := strings.CutPrefix(trimmed, "uses: "); ok {
			for _, prefix := range unverifiedCreatorActionPrefixes {
				if strings.HasPrefix(actionRef, prefix) {
					indent := line[:len(line)-len(trimmed)]
					result = append(result, indent+"# zizmor: ignore[github_action_from_unverified_creator_used]")
					break
				}
			}
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}

func renderDetectionStep(step actions.Step, fields map[string]any) (string, error) {
	if _, authored := step.(actions.RawStep); authored {
		// Detection historically emits multiline custom scripts as literal blocks.
		return renderAuthoredStep(fields, DefaultMarshalOptions...)
	}
	return renderGeneratedStep(step, fields)
}

func renderAuthoredStep(fields map[string]any, options ...yaml.EncodeOption) (string, error) {
	section, err := marshalYAMLWithOptions(map[string]any{"steps": stepList{fields}}, options...)
	if err != nil {
		return "", fmt.Errorf("writing authored step: %w", err)
	}
	var out strings.Builder
	writeStepsSection(&out, unquoteUsesWithComments(string(section)))
	return strings.TrimSuffix(out.String(), "\n"), nil
}

func renderGeneratedStep(step actions.Step, fields map[string]any) (string, error) {
	if _, authored := step.(actions.RawStep); authored {
		return renderAuthoredStep(fields)
	}
	if action, ok := step.(actions.ActionStep); ok {
		const annotation = "zizmor: ignore[github_action_from_unverified_creator_used]"
		for _, prefix := range unverifiedCreatorActionPrefixes {
			if strings.HasPrefix(action.Uses, prefix) && !strings.Contains(action.Before["uses"], annotation) {
				before := make(map[string]string)
				maps.Copy(before, action.Before)
				before["uses"] = strings.TrimPrefix(before["uses"]+"\n"+annotation, "\n")
				action.Before = before
				return actions.RenderStep(action, fields)
			}
		}
	}
	text, err := actions.RenderStep(step, fields)
	if err != nil {
		return "", err
	}
	env, _ := fields["env"].(map[string]any)
	if _, prompt := env["GH_AW_PROMPT_CONFIG"]; prompt {
		intended := map[string]string{}
		for key, value := range env {
			if strings.HasPrefix(key, "GH_AW_PROMPT_CONTENT_") {
				content, ok := value.(string)
				if !ok {
					return "", fmt.Errorf("prompt content %s must be a string", key)
				}
				intended[key] = content
			}
		}
		if err := validatePromptContentRoundTrip([]byte(text), 1, intended); err != nil {
			return "", err
		}
	}
	return text, nil
}

func authoredStep(fields map[string]any) jobsteps.List {
	return jobsteps.AuthoredWithRenderer(actions.AuthoredStep(fields), func(_ actions.Step, fields map[string]any) (string, error) {
		return ConvertStepToYAML(fields)
	})
}

// ConvertStepToYAML converts a step map to YAML string with proper indentation.
// This is a shared utility function used by all engines and the compiler.
func ConvertStepToYAML(stepMap map[string]any) (string, error) {
	stepConversionLog.Printf("Converting step to YAML: fields=%d", len(stepMap))
	orderedStep := OrderMapFields(stepMap, constants.PriorityStepFields)

	// Wrap in array for step list format and marshal with proper options
	yamlBytes, err := marshalYAMLWithOptions([]yaml.MapSlice{orderedStep}, DefaultMarshalOptions...)
	if err != nil {
		stepConversionLog.Printf("Step YAML marshal failed: %v", err)
		return "", fmt.Errorf("failed to marshal step to YAML: %w", err)
	}

	// Convert to string and adjust base indentation to match GitHub Actions format
	yamlStr := string(yamlBytes)

	// Post-process to move version comments outside of quoted uses values
	// This handles cases like: uses: "slug@sha # v1"  ->  uses: slug@sha # v1
	if _, hasUses := stepMap["uses"]; hasUses || stepMap["parallel"] != nil {
		yamlStr = unquoteUsesWithComments(yamlStr)
	}
	// Inject zizmor ignore annotations before uses: lines from unverified creators.
	// YAML comments are stripped during parse/marshal, so they must be re-injected here.
	yamlStr = injectZizmorUnverifiedCreatorAnnotations(yamlStr)
	yamlStr = quoteEnvValuesContainingColonSpace(yamlStr)

	// Add 6 spaces to the beginning of each line to match GitHub Actions step indentation
	lines := strings.Split(strings.TrimSpace(yamlStr), "\n")
	var result strings.Builder
	var blockScalarState yamlBlockScalarState

	for _, line := range lines {
		isBS := blockScalarState.update(line)
		appendYAMLLine(&result, "      ", line, isBS)
	}

	stepConversionLog.Printf("Step conversion complete: %d lines generated", len(lines))
	return result.String(), nil
}

// unquoteUsesWithComments removes quotes from uses values that contain version comments.
// Transforms: uses: "slug@sha # v1"  ->  uses: slug@sha # v1
// This is needed because the YAML marshaller quotes strings containing #, but GitHub Actions
// expects unquoted uses values with inline comments.
func unquoteUsesWithComments(yamlStr string) string {
	stepConversionLog.Printf("Post-processing YAML to unquote uses-with-comments: %d chars", len(yamlStr))
	lines := strings.Split(yamlStr, "\n")
	var blockScalarState yamlBlockScalarState
	for i, line := range lines {
		if blockScalarState.update(line) {
			continue
		}
		// Look for uses: followed by a quoted string containing a # comment
		// This handles various indentation levels and formats
		trimmed := strings.TrimSpace(line)

		// Check if line contains uses: with a quoted value
		if !strings.HasPrefix(strings.TrimPrefix(trimmed, "- "), "uses: \"") {
			continue
		}

		// Check if the quoted value contains a version comment
		if !strings.Contains(trimmed, " # ") {
			continue
		}

		// Find the position of uses: " in the original line
		usesIdx := strings.Index(line, "uses: \"")
		if usesIdx == -1 {
			continue
		}

		// Extract the part before uses: (indentation)
		prefix := line[:usesIdx]

		// Find the opening and closing quotes
		quoteStart := usesIdx + 7 // len("uses: \"")
		quoteEnd := strings.Index(line[quoteStart:], "\"")
		if quoteEnd == -1 {
			continue
		}
		quoteEnd += quoteStart

		// Extract the quoted content
		quotedContent := line[quoteStart:quoteEnd]

		// Extract any content after the closing quote
		suffix := line[quoteEnd+1:]

		// Reconstruct the line without quotes
		lines[i] = prefix + "uses: " + quotedContent + suffix
	}
	return strings.Join(lines, "\n")
}

// renderStepFromMap renders a GitHub Actions step from a map to YAML
func (c *compilation) sanitizeStep(step map[string]any) map[string]any {
	// Before rendering, extract any ${{ ... }} expressions from the run: field into
	// env: variables to prevent shell injection attacks.  A compiler warning is emitted
	// for every expression that is moved so that authors know their script was changed.
	if sanitized, warnings, changed := sanitizeRunStepExpressions(step); changed {
		stepConversionLog.Printf("Sanitized run-step expressions: %d warning(s) emitted", len(warnings))
		for _, w := range warnings {
			c.settings.report.Warning(console.FormatWarningMessageStderr(w))
		}
		step = sanitized
	}

	return step
}

func (c *compilation) renderStepFromMap(out *strings.Builder, step map[string]any, data *WorkflowData, indent string) {
	step = c.sanitizeStep(step)
	stepName, _ := step["name"].(string)
	stepConversionLog.Printf("Rendering step from map: name=%q, fields=%d", stepName, len(step))
	// Start the step with a dash
	out.WriteString(indent + "- ")

	// Track if we've written the first line
	firstField := true

	// Order of fields to write (matches GitHub Actions convention)
	fieldOrder := []string{"name", "id", "if", "uses", "with", "run", "env", "working-directory", "continue-on-error", "timeout-minutes", "shell"}

	for _, field := range fieldOrder {
		if value, exists := step[field]; exists {
			// Add proper indentation for non-first fields
			if !firstField {
				out.WriteString(indent + "  ")
			}
			firstField = false

			// Only the 'run' field is rendered as a block scalar for known fields.
			writeStepFieldYAML(out, indent, field, value, field == "run")
		}
	}

	// Add any remaining fields not in the predefined order
	for field, value := range step {
		// Skip fields we've already processed
		skip := slices.Contains(fieldOrder, field)
		if skip {
			continue
		}

		if !firstField {
			out.WriteString(indent + "  ")
		}
		firstField = false

		// Unknown fields render any multi-line string as a block scalar.
		writeStepFieldYAML(out, indent, field, value, true)
	}
}

// writeStepFieldYAML renders a single step field as "field: value" YAML.
// Strings containing newlines are rendered as block scalars when multilineBlock is true.
// Map values are rendered with sorted keys for stable output; "env" values are YAML-quoted as needed.
func writeStepFieldYAML(out *strings.Builder, indent, field string, value any, multilineBlock bool) {
	switch v := value.(type) {
	case string:
		if multilineBlock && strings.Contains(v, "\n") {
			fmt.Fprintf(out, "%s: |\n", field)
			for line := range strings.SplitSeq(v, "\n") {
				fmt.Fprintf(out, "%s    %s\n", indent, line)
			}
		} else {
			fmt.Fprintf(out, "%s: %s\n", field, v)
		}
	case map[string]any:
		fmt.Fprintf(out, "%s:\n", field)
		for _, key := range sliceutil.SortedKeys(v) {
			if field == "env" {
				fmt.Fprintf(out, "%s    %s: %s\n", indent, key, formatStepEnvValueForYAML(v[key]))
			} else {
				fmt.Fprintf(out, "%s    %s: %v\n", indent, key, v[key])
			}
		}
	default:
		fmt.Fprintf(out, "%s: %v\n", field, v)
	}
}

func formatStepEnvValueForYAML(value any) string {
	strValue, ok := value.(string)
	if !ok {
		return fmt.Sprint(value)
	}
	return yamlStringValue(strValue)
}
