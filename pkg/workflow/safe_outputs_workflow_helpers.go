package workflow

import (
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
)

var safeOutputsWorkflowHelpersLog = logger.New("workflow:safe_outputs_workflow_helpers")

type workflowToolDefinitionOptions struct {
	workflowName      string
	workflowInputs    map[string]any
	descriptionFormat string
	metadataKey       string
}

func generateWorkflowToolDefinition(opts workflowToolDefinitionOptions) map[string]any {
	toolName := stringutil.NormalizeSafeOutputIdentifier(opts.workflowName)
	safeOutputsWorkflowHelpersLog.Printf("Generating workflow tool definition: workflow=%s, tool=%s, inputs=%d", opts.workflowName, toolName, len(opts.workflowInputs))
	description := fmt.Sprintf(opts.descriptionFormat, opts.workflowName)
	properties, required := buildInputSchema(opts.workflowInputs, func(inputName string) string {
		return fmt.Sprintf("Input parameter '%s' for workflow %s", inputName, opts.workflowName)
	})

	inputSchema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}

	if len(required) > 0 {
		slices.Sort(required)
		inputSchema["required"] = required
		safeOutputsWorkflowHelpersLog.Printf("Workflow tool %s has %d required inputs", toolName, len(required))
	}

	tool := map[string]any{
		"name":           toolName,
		"description":    description,
		opts.metadataKey: opts.workflowName,
		"inputSchema":    inputSchema,
	}

	return tool
}

func resolveWorkflowExtension(fileResult *findWorkflowFileResult) (string, bool) {
	_, extension, _, found := fileResult.toolSource()
	if !found {
		safeOutputsWorkflowHelpersLog.Print("Failed to resolve workflow extension: no candidate files exist")
		return "", false
	}

	safeOutputsWorkflowHelpersLog.Printf("Resolved workflow extension: %s", extension)
	return extension, true
}
