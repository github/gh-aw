package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var dispatchRepositoryLog = logger.New("workflow:dispatch_repository")

// parseDispatchRepositoryConfig parses dispatch-repository configuration from the safe-outputs map.
func (c *safeOutputDecoder) parseDispatchRepositoryConfig(outputMap map[string]any) *model.DispatchRepositoryConfig {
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

	dispatchRepoConfig := &model.DispatchRepositoryConfig{
		Tools: make(map[string]*model.DispatchRepositoryToolConfig),
	}
	dispatchRepoConfig.Authorization = ParseLocalAuthorization(configMap["authorization"])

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

func (c *safeOutputDecoder) parseDispatchRepositoryTool(toolKey string, toolMap map[string]any) *model.DispatchRepositoryToolConfig {
	tool := &model.DispatchRepositoryToolConfig{Authorization: ParseLocalAuthorization(toolMap["authorization"])}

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
	var baseCfg model.BaseSafeOutputConfig
	ParseBase(toolMap, &baseCfg, 1)
	tool.Max = baseCfg.Max
	tool.GitHubToken = baseCfg.GitHubToken
	tool.GitHubApp = baseCfg.GitHubApp
	tool.Staged = baseCfg.Staged

	// Cap max at 50
	if maxVal := TemplatableIntValue(tool.Max); maxVal > 50 {
		dispatchRepositoryLog.Printf("Tool %q: max value %d exceeds limit, capping at 50", toolKey, maxVal)
		tool.Max = DefaultIntStr(50)
	}

	dispatchRepositoryLog.Printf("Parsed dispatch-repository tool %q: workflow=%s, event_type=%s, max=%v",
		toolKey, tool.Workflow, tool.EventType, tool.Max)

	return tool
}

func DispatchRepositoryToolAppTokenStepID(toolKey string) string {
	return "dispatch-repository-" + stringutil.NormalizeSafeOutputIdentifier(toolKey) + "-app-token"
}
