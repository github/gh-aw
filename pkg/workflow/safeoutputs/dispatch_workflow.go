package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var dispatchWorkflowLog = logger.New("workflow:dispatch_workflow")

const DefaultDispatchWorkflowAllowedRef = "refs/heads/${{ github.event.repository.default_branch }}"

// parseDispatchWorkflowConfig handles dispatch-workflow configuration
func (c *safeOutputDecoder) parseDispatchWorkflowConfig(outputMap map[string]any) *model.DispatchWorkflowConfig {
	dispatchWorkflowLog.Print("Parsing dispatch-workflow configuration")
	if configData, exists := outputMap["dispatch-workflow"]; exists {
		dispatchWorkflowConfig := &model.DispatchWorkflowConfig{}

		// Check if it's a list of workflow names (array format)
		if workflowsArray, ok := configData.([]any); ok {
			return parseDispatchWorkflowArray(workflowsArray)
		}

		// Check if it's a map with configuration options
		if configMap, ok := configData.(map[string]any); ok {
			dispatchWorkflowLog.Print("Found dispatch-workflow config map")

			// Parse workflows list
			if workflows, exists := configMap["workflows"]; exists {
				if workflowsArray, ok := workflows.([]any); ok {
					for _, workflow := range workflowsArray {
						if workflowStr, ok := workflow.(string); ok {
							dispatchWorkflowConfig.Workflows = append(dispatchWorkflowConfig.Workflows, workflowStr)
						}
					}
				}
			}

			// Parse common base fields with default max of 1
			ParseBase(configMap, &dispatchWorkflowConfig.BaseSafeOutputConfig, 1)

			// Parse target-ref (optional ref for cross-repo dispatch)
			if targetRef, ok := configMap["target-ref"].(string); ok && targetRef != "" {
				dispatchWorkflowConfig.TargetRef = targetRef
			}

			// Parse target-repo (optional cross-repo dispatch target)
			dispatchWorkflowConfig.TargetRepoSlug = ExtractStringFromMap(configMap, "target-repo", dispatchWorkflowLog)
			dispatchWorkflowConfig.AllowedRepos = ParseStringArrayOrExprFromConfig(configMap, "allowed-repos", dispatchWorkflowLog)
			dispatchWorkflowConfig.AllowedRefs = ParseStringArrayOrExprFromConfig(configMap, "allowed-refs", dispatchWorkflowLog)
			if dispatchWorkflowConfig.AllowedRefs == nil {
				dispatchWorkflowConfig.AllowedRefs = []string{DefaultDispatchWorkflowAllowedRef}
			}

			// Cap max at 50 (absolute maximum allowed) – only for literal integer values
			if maxVal := TemplatableIntValue(dispatchWorkflowConfig.Max); maxVal > 50 {
				dispatchWorkflowLog.Printf("Max value %d exceeds limit, capping at 50", maxVal)
				dispatchWorkflowConfig.Max = DefaultIntStr(50)
			}

			dispatchWorkflowLog.Printf("Parsed dispatch-workflow config: max=%v, workflows=%v",
				dispatchWorkflowConfig.Max, dispatchWorkflowConfig.Workflows)
			return dispatchWorkflowConfig
		}
	}

	return nil
}

func parseDispatchWorkflowArray(workflows []any) *model.DispatchWorkflowConfig {
	dispatchWorkflowLog.Printf("Found dispatch-workflow as array with %d workflows", len(workflows))
	config := &model.DispatchWorkflowConfig{
		BaseSafeOutputConfig: model.BaseSafeOutputConfig{Max: DefaultIntStr(1)},
		AllowedRefs:          []string{DefaultDispatchWorkflowAllowedRef},
	}
	for _, workflow := range workflows {
		if workflowName, ok := workflow.(string); ok {
			config.Workflows = append(config.Workflows, workflowName)
		}
	}
	return config
}
