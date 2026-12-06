package workflow

import (
	"fmt"
	"path/filepath"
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

// resolveWorkflowToolSource selects the input source and delivered workflow extension.
// Markdown-only same-batch targets use Markdown for input extraction but will
// produce a .lock.yml file. Compiled locks take precedence over YAML and Markdown.
func resolveWorkflowToolSource(fileResult *findWorkflowFileResult) (path, extension string, useMD, found bool) {
	if fileResult.lockExists {
		return fileResult.lockPath, ".lock.yml", false, true
	}
	if fileResult.ymlExists {
		return fileResult.ymlPath, filepath.Ext(fileResult.ymlPath), false, true
	}
	if fileResult.mdExists {
		return fileResult.mdPath, ".lock.yml", true, true
	}
	return "", "", false, false
}

func resolveWorkflowExtension(fileResult *findWorkflowFileResult) (string, bool) {
	_, extension, useMD, found := resolveWorkflowToolSource(fileResult)
	safeOutputsWorkflowHelpersLog.Printf("Resolved workflow extension: extension=%s, markdown=%t, found=%t", extension, useMD, found)
	return extension, found
}
