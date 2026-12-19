package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var assignToAgentLog = logger.New("workflow:assign_to_agent")

type AssignToAgentConfig = model.AssignToAgentConfig

// parseAssignToAgentConfig handles assign-to-agent configuration
func (c *safeOutputDecoder) parseAssignToAgentConfig(outputMap map[string]any) *AssignToAgentConfig {
	// Check key existence first so we can preprocess templatable fields before YAML unmarshaling
	if _, exists := outputMap["assign-to-agent"]; !exists {
		return nil
	}

	// Get config data for pre-processing before YAML unmarshaling
	var configData map[string]any
	if data, ok := outputMap["assign-to-agent"].(map[string]any); ok {
		configData = data
	}

	// Pre-process templatable int fields
	if err := preprocessIntFieldAsString(configData, "max", assignToAgentLog); err != nil {
		assignToAgentLog.Printf("Invalid max value: %v", err)
		return nil
	}

	config := parseConfigScaffoldWithPostProcess(outputMap, "assign-to-agent", assignToAgentLog,
		func(err error) *AssignToAgentConfig {
			assignToAgentLog.Printf("Failed to unmarshal config: %v", err)
			// Handle null case: create empty config
			return &AssignToAgentConfig{}
		},
		func(config *AssignToAgentConfig) {
			// Set default max if not specified
			if config.Max == nil {
				config.Max = defaultIntStr(1)
			}

			assignToAgentLog.Printf("Parsed assign-to-agent config: default_agent=%s, default_model=%s, default_custom_agent=%s, allowed_count=%d, target=%s, max=%s, pull_request_repo=%s, base_branch=%s",
				config.DefaultAgent, config.DefaultModel, config.DefaultCustomAgent, len(config.Allowed), config.Target, *config.Max, config.PullRequestRepoSlug, config.BaseBranch)
		})

	return config
}
