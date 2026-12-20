package workflow

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// ========================================
// Safe Output Tools Generation
// ========================================
//
// This file handles tool JSON generation: it takes the full set of
// safe-output tool definitions (from safe-output-tools.json) and produces a
// filtered subset containing only those tools enabled by the workflow's
// SafeOutputsConfig. Dynamic tools (dispatch-workflow, custom jobs) are also
// generated here.
//
// generateToolsMetaJSON generates a small "meta" JSON (description suffixes,
// repo params, dynamic tools) to be written at compile time. At runtime,
// generate_safe_outputs_tools.cjs reads the source safe_outputs_tools.json
// from the actions folder, applies the meta overrides, and writes the final
// tools.json—avoiding inlining the entire file into the compiled workflow YAML.

// generateDynamicTools generates MCP tool definitions for dynamic tools:
// custom safe-jobs, dispatch_workflow targets, and call_workflow targets.
// These tools are not in safe_outputs_tools.json and must be generated from
// the workflow configuration at compile time.
//
//nolint:largefunc // Dynamic tool generation is intentionally kept as one exhaustive flow.
func generateDynamicTools(reads *workflowReadRecorder, data *WorkflowData, markdownPath string, caches ...*parser.ImportCache) ([]map[string]any, error) {
	var dynamicTools []map[string]any

	if data.EffectiveTools().Memory.Ledger != nil {
		ledgerNamesByType := make(map[string][]string)
		for _, ledger := range data.EffectiveTools().Memory.Ledger.Ledgers {
			ledgerNamesByType[ledger.Type] = append(ledgerNamesByType[ledger.Type], ledger.Name)
		}
		for ledgerType := range ledgerNamesByType {
			slices.Sort(ledgerNamesByType[ledgerType])
		}
		for _, spec := range []struct {
			name, ledgerType, operation, field string
			required                           bool
		}{
			{"ledger_map_put", "map", "put", "value", true},
			{"ledger_map_delete", "map", "delete", "", false},
		} {
			ledgerNames := ledgerNamesByType[spec.ledgerType]
			if len(ledgerNames) == 0 {
				continue
			}
			properties := map[string]any{
				"temp_id": map[string]any{"type": "string", "description": "Optional temporary ID for same-batch references."},
			}
			properties["ledger"] = ledgerSelectorProperty(ledgerNames, "Target ledger name; optional when there is only one ledger of this type, required otherwise.")
			required := withLedgerRequired([]string{}, ledgerNames)
			if spec.ledgerType == "map" {
				properties["key"] = map[string]any{"type": "string"}
				required = append(required, "key")
			}
			if spec.field != "" {
				fieldSchema := map[string]any{}
				properties[spec.field] = fieldSchema
				if spec.required {
					required = append(required, spec.field)
				}
			}
			dynamicTools = append(dynamicTools, ledgerToolDefinition(
				spec.name, fmt.Sprintf("%s a %s ledger entry. Persistence follows trusted validation.", spec.operation, spec.ledgerType),
				spec.ledgerType, spec.operation, properties, required,
			))
		}
		if noteLedgers := ledgerNamesByType["notes"]; len(noteLedgers) > 0 {
			dynamicTools = append(dynamicTools, generateNoteLedgerTools(noteLedgers)...)
		}
	}

	// Add custom job tools from SafeOutputs.Jobs
	if isWorkQueueParticipant(data) && len(data.SafeOutputs.Steps) > 0 {
		dynamicTools = append(dynamicTools, generateCustomJobToolDefinition("raw_steps", &SafeJobConfig{
			Description: "Prepare the configured trusted custom steps for one immutable Claim; effects require independent declared delivery verification.",
		}))
	}
	if len(data.SafeOutputs.Jobs) > 0 {
		safeOutputsConfigLog.Printf("Adding %d custom job tools", len(data.SafeOutputs.Jobs))

		// Sort job names for deterministic output
		jobNames := sliceutil.SortedKeys(data.SafeOutputs.Jobs)

		for _, jobName := range jobNames {
			jobConfig := data.SafeOutputs.Jobs[jobName]
			normalizedJobName := stringutil.NormalizeSafeOutputIdentifier(jobName)
			customTool := generateCustomJobToolDefinition(normalizedJobName, jobConfig)
			dynamicTools = append(dynamicTools, customTool)
		}
	}

	// Add custom script tools from SafeOutputs.Scripts
	if len(data.SafeOutputs.Scripts) > 0 {
		safeOutputsConfigLog.Printf("Adding %d custom script tools to dynamic tools", len(data.SafeOutputs.Scripts))

		scriptNames := sliceutil.SortedKeys(data.SafeOutputs.Scripts)

		for _, scriptName := range scriptNames {
			scriptConfig := data.SafeOutputs.Scripts[scriptName]
			normalizedScriptName := stringutil.NormalizeSafeOutputIdentifier(scriptName)
			customTool := generateCustomScriptToolDefinition(normalizedScriptName, scriptConfig)
			dynamicTools = append(dynamicTools, customTool)
		}
	}

	// Add custom action tools from SafeOutputs.Actions
	// Each configured action is exposed as an MCP tool with schema derived from action.yml.
	// The compiler resolves action.yml at compile time; if resolution fails the tool is still
	// added with an empty inputSchema so the agent can still attempt to call it.
	if len(data.SafeOutputs.Actions) > 0 {
		safeOutputsConfigLog.Printf("Adding %d custom action tools to dynamic tools", len(data.SafeOutputs.Actions))

		actionNames := sliceutil.SortedKeys(data.SafeOutputs.Actions)

		for _, actionName := range actionNames {
			actionConfig := data.SafeOutputs.Actions[actionName]
			customTool := generateActionToolDefinition(actionName, actionConfig)
			dynamicTools = append(dynamicTools, customTool)
		}
	}

	// Add dynamic dispatch_workflow tools
	if data.SafeOutputs.DispatchWorkflow != nil && len(data.SafeOutputs.DispatchWorkflow.Workflows) > 0 {
		safeOutputsConfigLog.Printf("Adding %d dispatch_workflow tools", len(data.SafeOutputs.DispatchWorkflow.Workflows))

		if data.SafeOutputs.DispatchWorkflow.WorkflowFiles == nil {
			data.SafeOutputs.DispatchWorkflow.WorkflowFiles = make(map[string]string)
		}

		for _, workflowName := range data.SafeOutputs.DispatchWorkflow.Workflows {
			fileResult, err := findWorkflowFile(reads, workflowName, markdownPath)
			if err != nil {
				safeOutputsConfigLog.Printf("Warning: error finding workflow %s: %v", workflowName, err)
				dynamicTools = append(dynamicTools, generateDispatchWorkflowTool(workflowName, make(map[string]any), data.SafeOutputs.DispatchWorkflow.AllowedRefs, false))
				continue
			}

			var workflowPath string
			var extension string
			var useMD bool
			if fileResult.lockExists {
				workflowPath = fileResult.lockPath
				extension = ".lock.yml"
			} else if fileResult.ymlExists {
				workflowPath = fileResult.ymlPath
				extension = filepath.Ext(fileResult.ymlPath)
			} else if fileResult.mdExists {
				workflowPath = fileResult.mdPath
				extension = ".lock.yml"
				useMD = true
			} else {
				safeOutputsConfigLog.Printf("Warning: no workflow file found for %s (checked .lock.yml, .yml, .md)", workflowName)
				dynamicTools = append(dynamicTools, generateDispatchWorkflowTool(workflowName, make(map[string]any), data.SafeOutputs.DispatchWorkflow.AllowedRefs, false))
				continue
			}

			data.SafeOutputs.DispatchWorkflow.WorkflowFiles[workflowName] = extension

			var workflowInputs map[string]any
			var inputsErr error
			if useMD {
				workflowInputs, inputsErr = extractMDWorkflowDispatchInputs(workflowPath, caches...)
			} else {
				workflowInputs, inputsErr = extractWorkflowDispatchInputs(workflowPath)
			}
			if inputsErr != nil {
				return nil, fmt.Errorf("failed to extract inputs for workflow %s from %s: %w", workflowName, workflowPath, inputsErr)
			}

			queueWorker := slices.Contains(data.SafeOutputs.DispatchWorkflow.WorkQueueWorkflows, workflowName)
			if queueWorker {
				// Queue targets are selected by the installed pool Policy, never an agent's
				// target-specific dispatch tool. The queue MCP exposes dispatch_next.
				continue
			}
			dynamicTools = append(dynamicTools, generateDispatchWorkflowTool(workflowName, workflowInputs, data.SafeOutputs.DispatchWorkflow.AllowedRefs, queueWorker))
		}
	}

	// Add dynamic dispatch_repository tools
	if data.SafeOutputs.DispatchRepository != nil && len(data.SafeOutputs.DispatchRepository.Tools) > 0 {
		safeOutputsConfigLog.Printf("Adding %d dispatch_repository tools to dynamic tools", len(data.SafeOutputs.DispatchRepository.Tools))

		// Sort tool keys for deterministic output
		toolKeys := sliceutil.SortedKeys(data.SafeOutputs.DispatchRepository.Tools)

		for _, toolKey := range toolKeys {
			toolConfig := data.SafeOutputs.DispatchRepository.Tools[toolKey]
			dynamicTools = append(dynamicTools, generateDispatchRepositoryTool(toolKey, toolConfig))
		}
	}

	// Add dynamic call_workflow tools
	if data.SafeOutputs.CallWorkflow != nil && len(data.SafeOutputs.CallWorkflow.Workflows) > 0 {
		safeOutputsConfigLog.Printf("Adding %d call_workflow tools", len(data.SafeOutputs.CallWorkflow.Workflows))

		if data.SafeOutputs.CallWorkflow.WorkflowFiles == nil {
			data.SafeOutputs.CallWorkflow.WorkflowFiles = make(map[string]string)
		}

		for _, workflowName := range data.SafeOutputs.CallWorkflow.Workflows {
			fileResult, err := findWorkflowFile(reads, workflowName, markdownPath)
			if err != nil {
				safeOutputsConfigLog.Printf("Warning: error finding workflow %s: %v", workflowName, err)
				dynamicTools = append(dynamicTools, generateCallWorkflowTool(workflowName, make(map[string]any)))
				continue
			}

			var workflowPath string
			var extension string
			var useMD bool
			if fileResult.lockExists {
				workflowPath = fileResult.lockPath
				extension = ".lock.yml"
			} else if fileResult.ymlExists {
				workflowPath = fileResult.ymlPath
				extension = filepath.Ext(fileResult.ymlPath)
			} else if fileResult.mdExists {
				workflowPath = fileResult.mdPath
				extension = ".lock.yml"
				useMD = true
			} else {
				safeOutputsConfigLog.Printf("Warning: no workflow file found for %s (checked .lock.yml, .yml, .md)", workflowName)
				dynamicTools = append(dynamicTools, generateCallWorkflowTool(workflowName, make(map[string]any)))
				continue
			}

			relativePath := fmt.Sprintf("./.github/workflows/%s%s", workflowName, extension)
			data.SafeOutputs.CallWorkflow.WorkflowFiles[workflowName] = relativePath

			var workflowInputs map[string]any
			var inputsErr error
			if useMD {
				workflowInputs, inputsErr = extractMDWorkflowCallInputs(workflowPath, caches...)
			} else {
				workflowInputs, inputsErr = extractWorkflowCallInputs(workflowPath)
			}
			if inputsErr != nil {
				return nil, fmt.Errorf("failed to extract inputs for workflow %s from %s: %w", workflowName, workflowPath, inputsErr)
			}

			dynamicTools = append(dynamicTools, generateCallWorkflowTool(workflowName, workflowInputs))
		}
	}

	return dynamicTools, nil
}

func generateNoteLedgerTools(ledgerNames []string) []map[string]any {
	fields := []struct {
		name, operation string
		properties      map[string]any
		required        []string
	}{
		{
			name: "ledger_note_add", operation: "note",
			properties: map[string]any{
				"temp_id": map[string]any{"type": "string", "description": "Optional temporary ID for same-batch references."},
				"subject": map[string]any{"type": "string", "minLength": 1, "maxLength": 512},
				"note":    map[string]any{"type": "string", "minLength": 1, "maxLength": 4096},
				"reason":  map[string]any{"type": "string", "minLength": 1, "maxLength": 1024},
				"citations": map[string]any{
					"type": "array", "minItems": 1, "maxItems": 32,
					"items": map[string]any{
						"type": "object", "required": []string{"type", "path"}, "additionalProperties": false,
						"properties": map[string]any{
							"type":       map[string]any{"type": "string", "enum": []string{"repository"}},
							"path":       map[string]any{"type": "string", "minLength": 1, "description": "Repository-relative file path without traversal or encoded separators."},
							"start_line": map[string]any{"type": "integer", "minimum": 1},
							"end_line":   map[string]any{"type": "integer", "minimum": 1},
						},
					},
				},
			},
			required: []string{"subject", "note", "reason", "citations"},
		},
		{
			name: "ledger_note_vote", operation: "vote",
			properties: map[string]any{
				"note_id": map[string]any{"type": "string", "minLength": 1, "maxLength": 128},
				"vote":    map[string]any{"type": "string", "enum": []string{"up", "down"}},
				"reason":  map[string]any{"type": "string", "minLength": 1, "maxLength": 1024},
			},
			required: []string{"note_id", "vote"},
		},
	}
	tools := make([]map[string]any, 0, len(fields))
	actions := map[string]string{"note": "Add", "vote": "Vote on"}
	for _, field := range fields {
		properties := field.properties
		properties["ledger"] = ledgerSelectorProperty(ledgerNames, "Target notes ledger; optional when only one notes ledger exists, required otherwise.")
		required := withLedgerRequired(field.required, ledgerNames)
		tools = append(tools, ledgerToolDefinition(
			field.name, actions[field.operation]+" a note in a notes ledger. Persistence follows trusted validation.",
			"notes", field.operation, properties, required,
		))
	}
	return tools
}

func ledgerSelectorProperty(ledgerNames []string, description string) map[string]any {
	return map[string]any{"type": "string", "description": description, "enum": ledgerNames}
}

func withLedgerRequired(required, ledgerNames []string) []string {
	if len(ledgerNames) > 1 {
		return append(slices.Clone(required), "ledger")
	}
	return required
}

func ledgerToolDefinition(name, description, ledgerType, operation string, properties map[string]any, required []string) map[string]any {
	return map[string]any{
		"name": name, "description": description,
		"_ledger_type": ledgerType, "_ledger_operation": operation,
		"inputSchema": map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false},
	}
}

type ToolsMeta = safeoutputs.ToolsMeta

// generateToolsMetaJSON generates the content for tools_meta.json: a compact file
// that captures the workflow-specific customisations (description constraints,
// repo parameters, dynamic tools) without inlining the entire
// safe_outputs_tools.json into the compiled workflow YAML.
//
// At runtime, generate_safe_outputs_tools.cjs reads safe_outputs_tools.json from
// the actions folder, applies the meta overrides from tools_meta.json, and writes
// the final ${RUNNER_TEMP}/gh-aw/safeoutputs/tools.json.
func generateToolsMetaJSON(reads *workflowReadRecorder, data *WorkflowData, markdownPath string, caches ...*parser.ImportCache) (string, error) {
	if data.SafeOutputs == nil && !data.EffectiveTools().Memory.Ledger.Enabled() {
		empty := safeoutputs.NewToolsMeta(nil)
		result, err := json.Marshal(empty)
		if err != nil {
			return "", fmt.Errorf("unable to marshal empty tools meta to JSON; expected the empty ToolsMeta struct (with empty maps/slices) to be serializable: %w", err)
		}
		return string(result), nil
	}
	if data.SafeOutputs == nil {
		copied := *data
		copied.SafeOutputs = &SafeOutputsConfig{}
		data = &copied
	}

	safeOutputsConfigLog.Print("Generating tools meta JSON for workflow")

	enabledTools := computeEnabledToolNames(data)

	meta := safeoutputs.NewToolsMeta(data.SafeOutputs)
	meta.WorkQueueScoped = isWorkQueueWorker(data)
	for toolName := range enabledTools {
		if suffix := enhanceToolDescription(toolName, "", data.SafeOutputs); suffix != "" {
			meta.DescriptionSuffixes[toolName] = suffix
		}
		if param := safeoutputs.ComputeRepoParamForTool(toolName, data.SafeOutputs); param != nil {
			meta.RepoParams[toolName] = param
		}
	}

	// Generate dynamic tool definitions (custom jobs + dispatch/call workflow tools).
	dynamicTools, err := generateDynamicTools(reads, data, markdownPath, caches...)
	if err != nil {
		return "", fmt.Errorf("generating dynamic tools: %w", err)
	}
	if dynamicTools != nil {
		meta.DynamicTools = dynamicTools
	}
	if data.SafeOutputs.AddLabels != nil && data.SafeOutputs.AddLabels.ItemSchema != nil {
		itemSchema, itemSchemaErr := normalizedAddLabelsItemSchema(
			data.SafeOutputs.AddLabels.ItemSchema,
			safeoutputs.IssueIntentRequired(data.SafeOutputs.AddLabels.IssueIntent),
		)
		if itemSchemaErr != nil {
			return "", itemSchemaErr
		}
		meta.ItemSchemas = map[string]map[string]map[string]any{"add_labels": {"labels": itemSchema}}
	}

	result, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		safeOutputsConfigLog.Printf("Error marshaling tools meta: %v", err)
		return "", fmt.Errorf("unable to marshal tools meta to JSON; expected all computed fields (description suffixes, repo params, dynamic tools) to be serializable: %w", err)
	}

	safeOutputsConfigLog.Printf("Successfully generated tools meta JSON: %d description suffixes, %d repo params, %d dynamic tools",
		len(meta.DescriptionSuffixes), len(meta.RepoParams), len(dynamicTools))
	return string(result), nil
}
