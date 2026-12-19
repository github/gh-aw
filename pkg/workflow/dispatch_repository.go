package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var dispatchRepositoryLog = logger.New("workflow:dispatch_repository")

type DispatchRepositoryToolConfig = model.DispatchRepositoryToolConfig

type DispatchRepositoryConfig = model.DispatchRepositoryConfig

// parseDispatchRepositoryConfig parses dispatch-repository configuration from the safe-outputs map.
func (c *safeOutputDecoder) parseDispatchRepositoryConfig(outputMap map[string]any) *DispatchRepositoryConfig {
	dispatchRepositoryLog.Print("Parsing dispatch-repository configuration")

	var configData any
	var exists bool

	// dispatch-repository is canonical; keep underscore form as a backward-compatible alias.
	if configData, exists = outputMap["dispatch-repository"]; !exists {
		if configData, exists = outputMap["dispatch_repository"]; !exists {
			return nil
		}
		dispatchRepositoryLog.Print("WARNING: safe-outputs.dispatch_repository is deprecated; rename to dispatch-repository or run `gh aw fix`")
	}

	configMap, ok := configData.(map[string]any)
	if !ok {
		dispatchRepositoryLog.Print("dispatch-repository value is not a map, skipping")
		return nil
	}

	dispatchRepositoryLog.Printf("Parsing dispatch-repository tools map with %d entries", len(configMap))

	dispatchRepoConfig := &DispatchRepositoryConfig{
		Tools: make(map[string]*DispatchRepositoryToolConfig),
	}
	dispatchRepoConfig.Authorization = safeoutputs.ParseLocalAuthorization(configMap["authorization"])

	for toolKey, toolValue := range configMap {
		if toolKey == "authorization" {
			continue
		}
		toolMap, ok := toolValue.(map[string]any)
		if !ok {
			dispatchRepositoryLog.Printf("Skipping tool %q: value is not a map", toolKey)
			continue
		}

		dispatchRepoConfig.Tools[toolKey] = c.parseDispatchRepositoryTool(toolKey, toolMap)
	}

	if len(dispatchRepoConfig.Tools) == 0 {
		dispatchRepositoryLog.Print("No valid tools found in dispatch-repository config")
		return nil
	}

	return dispatchRepoConfig
}

func (c *safeOutputDecoder) parseDispatchRepositoryTool(toolKey string, toolMap map[string]any) *DispatchRepositoryToolConfig {
	tool := &DispatchRepositoryToolConfig{Authorization: safeoutputs.ParseLocalAuthorization(toolMap["authorization"])}

	if desc, ok := toolMap["description"].(string); ok {
		tool.Description = desc
	}

	if workflow, ok := toolMap["workflow"].(string); ok {
		tool.Workflow = workflow
	}

	if eventType, ok := toolMap["event_type"].(string); ok {
		tool.EventType = eventType
	}

	if repo, ok := toolMap["repository"].(string); ok {
		tool.Repository = repo
	}

	// Parse allowed_repositories (list of repos)
	if allowedReposRaw, exists := toolMap["allowed_repositories"]; exists {
		if allowedReposList, ok := allowedReposRaw.([]any); ok {
			for _, r := range allowedReposList {
				if rStr, ok := r.(string); ok {
					tool.AllowedRepositories = append(tool.AllowedRepositories, rStr)
				}
			}
		}
	}

	// Parse inputs (map of input definitions)
	if inputsRaw, exists := toolMap["inputs"]; exists {
		if inputsMap, ok := inputsRaw.(map[string]any); ok {
			tool.Inputs = inputsMap
		}
	}

	// Parse max (templatable int, default 1)
	var baseCfg BaseSafeOutputConfig
	safeoutputs.ParseBase(toolMap, &baseCfg, 1)
	tool.Max = baseCfg.Max
	tool.GitHubToken = baseCfg.GitHubToken
	tool.GitHubApp = baseCfg.GitHubApp
	tool.Staged = baseCfg.Staged

	// Cap max at 50
	if maxVal := templatableIntValue(tool.Max); maxVal > 50 {
		dispatchRepositoryLog.Printf("Tool %q: max value %d exceeds limit, capping at 50", toolKey, maxVal)
		tool.Max = defaultIntStr(50)
	}

	dispatchRepositoryLog.Printf("Parsed dispatch-repository tool %q: workflow=%s, event_type=%s, max=%v",
		toolKey, tool.Workflow, tool.EventType, tool.Max)

	return tool
}

func dispatchRepositoryToolAppTokenStepID(toolKey string) string {
	return "dispatch-repository-" + stringutil.NormalizeSafeOutputIdentifier(toolKey) + "-app-token"
}

// generateDispatchRepositoryTool generates an MCP tool definition for a specific dispatch-repository tool.
// The tool will be named after the tool key (normalized to underscores) and accept
// the tool's declared inputs as parameters.
func generateDispatchRepositoryTool(toolKey string, toolConfig *DispatchRepositoryToolConfig) map[string]any {
	dispatchRepositoryLog.Printf("Generating dispatch-repository tool: key=%s", toolKey)

	// Normalize tool key to use underscores
	toolName := stringutil.NormalizeSafeOutputIdentifier(toolKey)

	description := toolConfig.Description
	if description == "" {
		description = "Dispatch a repository_dispatch event"
		if toolConfig.EventType != "" {
			description += " with event_type: " + toolConfig.EventType
		}
	}

	if toolConfig.Workflow != "" {
		description += " (targets workflow: " + toolConfig.Workflow + ")"
	}

	// Build input schema from the tool's inputs definition
	properties, required := buildInputSchema(toolConfig.Inputs, func(inputName string) string {
		return "Input parameter '" + inputName + "'"
	})

	inputSchema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}

	if len(required) > 0 {
		inputSchema["required"] = required
	}

	tool := map[string]any{
		"name":                      toolName,
		"description":               description,
		"_dispatch_repository_tool": toolKey, // Internal metadata for handler routing
		"inputSchema":               inputSchema,
	}

	dispatchRepositoryLog.Printf("Generated dispatch-repository tool: name=%s, properties=%d", toolName, len(properties))
	return tool
}
