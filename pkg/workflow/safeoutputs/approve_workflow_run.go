package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var approveWorkflowRunLog = logger.New("workflow:approve_workflow_run")

// parseApproveWorkflowRunConfig handles approve-workflow-run configuration.
func (c *safeOutputDecoder) parseApproveWorkflowRunConfig(outputMap map[string]any) *model.ApproveWorkflowRunConfig {
	configData, exists := outputMap["approve-workflow-run"]
	if !exists {
		return nil
	}

	approveWorkflowRunLog.Print("Parsing approve-workflow-run configuration")
	config := &model.ApproveWorkflowRunConfig{}
	config.Max = DefaultIntStr(1)
	config.Comment = true
	if configMap, ok := configData.(map[string]any); ok {
		ParseBase(configMap, &config.BaseSafeOutputConfig, 1)
		if comment, ok := configMap["comment"].(bool); ok {
			config.Comment = comment
		}
		config.AllowedRepos = ParseStringArrayFromConfig(configMap, "allowed-repos", approveWorkflowRunLog)
		config.AllowedPullRequests = ParseStringArrayOrExprFromConfig(configMap, "allowed-pull-requests", approveWorkflowRunLog)
		config.AllowedWorkflows = ParseStringArrayFromConfig(configMap, "allowed-workflows", approveWorkflowRunLog)
		config.ProtectedFilesExclude = preprocessProtectedFilesField(configMap, approveWorkflowRunLog)
	}
	return config
}
